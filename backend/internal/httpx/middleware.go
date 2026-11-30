package httpx

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"regexp"
	"runtime/debug"
	"strings"
	"time"
)

type ctxKey int

const (
	loggerKey ctxKey = iota
	requestIDKey
)

// Middleware wraps a handler.
type Middleware func(http.Handler) http.Handler

// Chain applies middleware so that the first one listed runs first.
func Chain(h http.Handler, mw ...Middleware) http.Handler {
	for i := len(mw) - 1; i >= 0; i-- {
		h = mw[i](h)
	}
	return h
}

// Logger returns the request-scoped logger, which carries the request id.
func Logger(ctx context.Context) *slog.Logger {
	if l, ok := ctx.Value(loggerKey).(*slog.Logger); ok {
		return l
	}
	return slog.Default()
}

// WithLogger stores a logger in ctx.
func WithLogger(ctx context.Context, l *slog.Logger) context.Context {
	return context.WithValue(ctx, loggerKey, l)
}

// RequestIDFrom returns the id assigned to the request.
func RequestIDFrom(ctx context.Context) string {
	id, _ := ctx.Value(requestIDKey).(string)
	return id
}

var validRequestID = regexp.MustCompile(`^[A-Za-z0-9._-]{8,64}$`)

// RequestID gives every request an id, reusing a well-formed incoming
// X-Request-Id so one id can follow a request across services, and puts a
// logger carrying it in the context.
func RequestID(base *slog.Logger) Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			id := r.Header.Get("X-Request-Id")
			if !validRequestID.MatchString(id) {
				id = newRequestID()
			}
			w.Header().Set("X-Request-Id", id)
			ctx := context.WithValue(r.Context(), requestIDKey, id)
			ctx = WithLogger(ctx, base.With("request_id", id))
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}

func newRequestID() string {
	b := make([]byte, 12)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

type statusRecorder struct {
	http.ResponseWriter
	status int
	bytes  int
}

func (s *statusRecorder) WriteHeader(code int) {
	if s.status == 0 {
		s.status = code
	}
	s.ResponseWriter.WriteHeader(code)
}

func (s *statusRecorder) Write(b []byte) (int, error) {
	if s.status == 0 {
		s.status = http.StatusOK
	}
	n, err := s.ResponseWriter.Write(b)
	s.bytes += n
	return n, err
}

func (s *statusRecorder) Unwrap() http.ResponseWriter { return s.ResponseWriter }

// AccessLog writes one structured line per request.
//
// It records the address rate limits key on, so after a deploy one log line
// shows whether TRUST_PROXY matches the proxies really in front of the API.
func AccessLog(proxyHops int) Middleware {
	return func(next http.Handler) http.Handler {
		return accessLog(next, proxyHops)
	}
}

func accessLog(next http.Handler, proxyHops int) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rec := &statusRecorder{ResponseWriter: w}
		next.ServeHTTP(rec, r)
		if rec.status == 0 {
			rec.status = http.StatusOK
		}
		level := slog.LevelInfo
		if rec.status >= 500 {
			level = slog.LevelError
		}
		Logger(r.Context()).Log(r.Context(), level, "request",
			"method", r.Method,
			"path", r.URL.Path,
			"status", rec.status,
			"ip", ClientIP(r, proxyHops),
			"bytes", rec.bytes,
			"duration_ms", time.Since(start).Milliseconds(),
		)
	})
}

// Recover turns a panic into a logged 500 instead of a dropped connection.
func Recover(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if v := recover(); v != nil {
				if err, ok := v.(error); ok && errors.Is(err, http.ErrAbortHandler) {
					panic(v)
				}
				Logger(r.Context()).Error("panic", "value", v, "stack", string(debug.Stack()))
				WriteError(w, r, errInternal)
			}
		}()
		next.ServeHTTP(w, r)
	})
}

// LimitBody caps every request body at MaxBodyBytes.
func LimitBody(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.ContentLength > MaxBodyBytes {
			WriteError(w, r, E(http.StatusRequestEntityTooLarge, "payload_too_large", "The request body is too large."))
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, MaxBodyBytes)
		next.ServeHTTP(w, r)
	})
}

// SecurityHeaders sets headers that suit a JSON API.
func SecurityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Cache-Control", "no-store")
		next.ServeHTTP(w, r)
	})
}

// CheckOrigin is the CSRF defence that pairs with SameSite=Lax cookies:
// a state-changing request that carries an Origin must come from an
// allowed origin, and one marked cross-site by the browser is refused.
// Requests under exempt path prefixes (webhooks) skip the check because
// they authenticate by signature, not by cookie.
func CheckOrigin(allowed []string, exempt ...string) Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if isSafeMethod(r.Method) || hasPrefix(r.URL.Path, exempt) {
				next.ServeHTTP(w, r)
				return
			}
			origin := r.Header.Get("Origin")
			switch {
			case origin != "":
				if !OriginAllowed(origin, allowed) {
					WriteError(w, r, E(http.StatusForbidden, "bad_origin", "This request came from a site that isn't allowed."))
					return
				}
			case r.Header.Get("Sec-Fetch-Site") == "cross-site":
				WriteError(w, r, E(http.StatusForbidden, "bad_origin", "This request came from a site that isn't allowed."))
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// OriginAllowed matches origin against patterns. A pattern may contain one
// "*", which matches a run of characters other than "." and "/".
func OriginAllowed(origin string, patterns []string) bool {
	for _, p := range patterns {
		if p == origin {
			return true
		}
		before, after, ok := strings.Cut(p, "*")
		if !ok || !strings.HasPrefix(origin, before) || !strings.HasSuffix(origin, after) {
			continue
		}
		if len(origin) < len(before)+len(after) {
			continue
		}
		middle := origin[len(before) : len(origin)-len(after)]
		if middle != "" && !strings.ContainsAny(middle, "./:") {
			return true
		}
	}
	return false
}

func isSafeMethod(m string) bool {
	return m == http.MethodGet || m == http.MethodHead || m == http.MethodOptions
}

func hasPrefix(path string, prefixes []string) bool {
	for _, p := range prefixes {
		if strings.HasPrefix(path, p) {
			return true
		}
	}
	return false
}

// ClientIP returns the caller's address, given how many proxies in front of
// the API are trusted to append to X-Forwarded-For. With none, forwarded
// headers are ignored because any caller can set them.
func ClientIP(r *http.Request, proxyHops int) string {
	if proxyHops > 0 {
		// Each trusted proxy appends the address it saw, and the client
		// controls everything to the left of those entries, so count from
		// the right. With fewer entries than proxies the request skipped
		// one (say, straight to Render instead of through Vercel), and the
		// leftmost entry is the furthest address a trusted proxy saw.
		var chain []string
		for _, h := range r.Header.Values("X-Forwarded-For") {
			for _, part := range strings.Split(h, ",") {
				if part = strings.TrimSpace(part); part != "" {
					chain = append(chain, part)
				}
			}
		}
		if len(chain) > 0 {
			if ip := net.ParseIP(chain[max(len(chain)-proxyHops, 0)]); ip != nil {
				return ip.String()
			}
		}
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

// JSONMux makes the router's own 404 and 405 replies use the API's error
// shape instead of plain text.
func JSONMux(mux *http.ServeMux) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, pattern := mux.Handler(r); pattern != "" {
			mux.ServeHTTP(w, r)
			return
		}
		rec := &discardRecorder{header: http.Header{}}
		mux.ServeHTTP(rec, r)
		if allow := rec.header.Get("Allow"); allow != "" {
			w.Header().Set("Allow", allow)
		}
		if rec.code == http.StatusMethodNotAllowed {
			WriteError(w, r, E(http.StatusMethodNotAllowed, "method_not_allowed", "That method isn't supported here."))
			return
		}
		WriteError(w, r, ErrNotFound)
	})
}

// discardRecorder captures the status and headers of the mux's built-in
// error reply and throws its plain-text body away.
type discardRecorder struct {
	header http.Header
	code   int
}

func (d *discardRecorder) Header() http.Header         { return d.header }
func (d *discardRecorder) Write(b []byte) (int, error) { return len(b), nil }
func (d *discardRecorder) WriteHeader(code int)        { d.code = code }
