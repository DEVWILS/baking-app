// Package auth handles accounts and server-side sessions. A session is a
// random token in an HttpOnly cookie; only its SHA-256 is stored, so a
// database leak does not leak usable sessions, and logout deletes the row.
package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"net/http"
	"net/mail"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/devwils/baking-app/backend/internal/db"
	"github.com/devwils/baking-app/backend/internal/httpx"
)

const (
	RoleCustomer = "customer"
	RoleAdmin    = "admin"

	SessionTTL = 14 * 24 * time.Hour

	minPasswordLen = 8
	maxPasswordLen = 128
)

var (
	ErrInvalidCredentials = httpx.E(http.StatusUnauthorized, "invalid_credentials", "That email and password don't match an account.")
	ErrEmailTaken         = httpx.E(http.StatusConflict, "email_taken", "An account with that email already exists. Try logging in.")
)

// dummyHash is verified against when an email is unknown, so a login for
// a missing account costs the same time as one with a wrong password.
var dummyHash = func() string {
	h, err := HashPassword("timing-equaliser-not-a-real-password")
	if err != nil {
		panic(err)
	}
	return h
}()

type Service struct {
	store *db.Store
	now   func() time.Time
}

func NewService(store *db.Store) *Service {
	return &Service{store: store, now: time.Now}
}

// RegisterInput is the body of POST /auth/register.
type RegisterInput struct {
	Email    string `json:"email"`
	Password string `json:"password"`
	Name     string `json:"name"`
}

// Register creates a customer account and starts a session for it.
func (s *Service) Register(ctx context.Context, in RegisterInput) (db.User, string, error) {
	email, err := signUpEmail(in.Email)
	if err != nil {
		return db.User{}, "", err
	}
	name := strings.TrimSpace(in.Name)
	if n := utf8.RuneCountInString(name); n < 1 || n > 100 {
		return db.User{}, "", httpx.Invalid("Please enter your name (up to 100 characters).")
	}
	if err := checkPassword(in.Password); err != nil {
		return db.User{}, "", err
	}
	hash, err := HashPassword(in.Password)
	if err != nil {
		return db.User{}, "", err
	}
	user, err := s.store.CreateUser(ctx, db.CreateUserParams{
		Email: email, PasswordHash: hash, Name: name, Role: RoleCustomer,
	})
	if db.IsUniqueViolation(err) {
		return db.User{}, "", ErrEmailTaken
	}
	if err != nil {
		return db.User{}, "", err
	}
	token, err := s.startSession(ctx, user)
	return user, token, err
}

// LoginInput is the body of POST /auth/login.
type LoginInput struct {
	Email    string `json:"email"`
	Password string `json:"password"`
}

// Login checks credentials and starts a new session.
func (s *Service) Login(ctx context.Context, in LoginInput) (db.User, string, error) {
	if len(in.Password) > maxPasswordLen*4 {
		return db.User{}, "", ErrInvalidCredentials
	}
	user, err := s.store.GetUserByEmail(ctx, strings.TrimSpace(in.Email))
	if db.IsNoRows(err) {
		_, _ = VerifyPassword(in.Password, dummyHash)
		return db.User{}, "", ErrInvalidCredentials
	}
	if err != nil {
		return db.User{}, "", err
	}
	ok, err := VerifyPassword(in.Password, user.PasswordHash)
	if err != nil {
		return db.User{}, "", err
	}
	if !ok {
		return db.User{}, "", ErrInvalidCredentials
	}
	token, err := s.startSession(ctx, user)
	return user, token, err
}

// Logout deletes the session behind token. An unknown token is not an
// error: the outcome the caller wants already holds.
func (s *Service) Logout(ctx context.Context, token string) error {
	if token == "" {
		return nil
	}
	return s.store.DeleteSession(ctx, hashToken(token))
}

// UserForToken returns the user behind a live session token.
func (s *Service) UserForToken(ctx context.Context, token string) (db.User, error) {
	if token == "" {
		return db.User{}, httpx.ErrUnauthenticated
	}
	row, err := s.store.GetSessionUser(ctx, hashToken(token))
	if db.IsNoRows(err) {
		return db.User{}, httpx.ErrUnauthenticated
	}
	if err != nil {
		return db.User{}, err
	}
	return row.User, nil
}

func (s *Service) startSession(ctx context.Context, user db.User) (string, error) {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	token := base64.RawURLEncoding.EncodeToString(raw)
	err := s.store.CreateSession(ctx, db.CreateSessionParams{
		TokenHash: hashToken(token),
		UserID:    user.ID,
		ExpiresAt: s.now().Add(SessionTTL),
	})
	if err != nil {
		return "", err
	}
	return token, nil
}

func hashToken(token string) []byte {
	sum := sha256.Sum256([]byte(token))
	return sum[:]
}

func normaliseEmail(raw string) (string, error) {
	email := strings.ToLower(strings.TrimSpace(raw))
	addr, err := mail.ParseAddress(email)
	if err != nil || addr.Address != email || len(email) > 254 || !strings.Contains(email[strings.LastIndex(email, "@"):], ".") {
		return "", errInvalidEmail
	}
	return email, nil
}

var errInvalidEmail = httpx.Invalid("Please enter a valid email address.")

// reservedEndings are top-level names reserved for testing, examples,
// local networks or private use, never public mail domains. Payment
// providers refuse such addresses, so an account using one could never pay.
var reservedEndings = map[string]bool{
	"test": true, "example": true, "invalid": true, "localhost": true, "local": true, "internal": true,
}

// signUpEmail normalises an email for a new account and refuses one whose
// last domain label is reserved. Only sign-up uses it: logging in and the
// demo seed accept any address already in the database.
func signUpEmail(raw string) (string, error) {
	email, err := normaliseEmail(raw)
	if err != nil {
		return "", err
	}
	if reservedEndings[email[strings.LastIndex(email, ".")+1:]] {
		return "", errInvalidEmail
	}
	return email, nil
}

func checkPassword(pw string) error {
	n := utf8.RuneCountInString(pw)
	if n < minPasswordLen {
		return httpx.Invalid("Passwords need at least 8 characters.")
	}
	if n > maxPasswordLen {
		return httpx.Invalid("Passwords can be at most 128 characters.")
	}
	return nil
}

// UserDTO is how a user appears in API responses.
type UserDTO struct {
	ID    string `json:"id"`
	Email string `json:"email"`
	Name  string `json:"name"`
	Role  string `json:"role"`
}

func ToDTO(u db.User) UserDTO {
	return UserDTO{ID: u.ID.String(), Email: u.Email, Name: u.Name, Role: u.Role}
}

var errNoUser = errors.New("auth: no user in context")
