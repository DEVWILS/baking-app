// Package menu serves the daily menu and lets admins edit products and
// each day's stock.
package menu

import (
	"context"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/devwils/baking-app/backend/internal/bakery"
	"github.com/devwils/baking-app/backend/internal/db"
	"github.com/devwils/baking-app/backend/internal/httpx"
)

// Accents are the colour swatches the web app knows how to draw.
var Accents = []string{"sunrise", "wheat", "lemon", "cocoa", "herb", "berry"}

var slugPattern = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)

type Service struct {
	store    *db.Store
	calendar bakery.Calendar
	currency string
}

func NewService(store *db.Store, calendar bakery.Calendar, currency string) *Service {
	return &Service{store: store, calendar: calendar, currency: currency}
}

// OpenBakeDays makes sure every day in the pickup window has stock rows,
// using each product's daily batch size. Days that already exist keep the
// capacity an admin gave them.
func (s *Service) OpenBakeDays(ctx context.Context) error {
	for _, day := range s.calendar.PickupDates() {
		if _, err := s.store.OpenBakeDay(ctx, day); err != nil {
			return err
		}
	}
	return nil
}

// ProductDTO is a product as the menu shows it for one day.
type ProductDTO struct {
	ID          int64  `json:"id"`
	Slug        string `json:"slug"`
	Name        string `json:"name"`
	Description string `json:"description"`
	Category    string `json:"category"`
	PriceMinor  int64  `json:"priceMinor"`
	Accent      string `json:"accent"`
	Capacity    int32  `json:"capacity"`
	Remaining   int32  `json:"remaining"`
	SoldOut     bool   `json:"soldOut"`
}

type MenuDTO struct {
	Date        string       `json:"date"`
	Currency    string       `json:"currency"`
	PickupDates []string     `json:"pickupDates"`
	Products    []ProductDTO `json:"products"`
}

func menuProduct(id int64, slug, name, desc, category string, price int64, accent string, capacity, reserved int32) ProductDTO {
	remaining := max(capacity-reserved, 0)
	return ProductDTO{
		ID: id, Slug: slug, Name: name, Description: desc, Category: category,
		PriceMinor: price, Accent: accent, Capacity: capacity, Remaining: remaining, SoldOut: remaining == 0,
	}
}

// dateParam reads ?date=, defaulting to today and refusing days outside
// the pickup window.
func (s *Service) dateParam(r *http.Request) (time.Time, error) {
	raw := r.URL.Query().Get("date")
	if raw == "" {
		return s.calendar.Today(), nil
	}
	day, err := bakery.ParseDate(raw)
	if err != nil {
		return time.Time{}, httpx.E(http.StatusBadRequest, "invalid_date", "Dates must look like 2026-11-28.")
	}
	if !s.calendar.InWindow(day) {
		return time.Time{}, httpx.E(http.StatusBadRequest, "invalid_date", "That day isn't open for orders.")
	}
	return day, nil
}

func (s *Service) pickupDates() []string {
	days := s.calendar.PickupDates()
	out := make([]string, len(days))
	for i, d := range days {
		out[i] = bakery.FormatDate(d)
	}
	return out
}

// ListProducts serves GET /api/v1/products?date=.
func (s *Service) ListProducts(w http.ResponseWriter, r *http.Request) {
	day, err := s.dateParam(r)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	rows, err := s.store.ListMenu(r.Context(), day)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	products := make([]ProductDTO, len(rows))
	for i, p := range rows {
		products[i] = menuProduct(p.ID, p.Slug, p.Name, p.Description, p.Category, p.PriceMinor, p.Accent, p.Capacity, p.Reserved)
	}
	httpx.WriteJSON(w, http.StatusOK, MenuDTO{
		Date: bakery.FormatDate(day), Currency: s.currency, PickupDates: s.pickupDates(), Products: products,
	})
}

// GetProduct serves GET /api/v1/products/{slug}?date=.
func (s *Service) GetProduct(w http.ResponseWriter, r *http.Request) {
	day, err := s.dateParam(r)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	p, err := s.store.GetMenuProduct(r.Context(), db.GetMenuProductParams{BakeDate: day, Slug: r.PathValue("slug")})
	if db.IsNoRows(err) {
		httpx.WriteError(w, r, httpx.ErrNotFound)
		return
	}
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{
		"date":     bakery.FormatDate(day),
		"currency": s.currency,
		"product":  menuProduct(p.ID, p.Slug, p.Name, p.Description, p.Category, p.PriceMinor, p.Accent, p.Capacity, p.Reserved),
	})
}

// AdminProductDTO is a product with its settings and one day's stock.
type AdminProductDTO struct {
	ID            int64  `json:"id"`
	Slug          string `json:"slug"`
	Name          string `json:"name"`
	Description   string `json:"description"`
	Category      string `json:"category"`
	PriceMinor    int64  `json:"priceMinor"`
	Accent        string `json:"accent"`
	DailyCapacity int32  `json:"dailyCapacity"`
	Active        bool   `json:"active"`
	Stock         *Stock `json:"stock,omitempty"`
}

type Stock struct {
	Date     string `json:"date"`
	Capacity int32  `json:"capacity"`
	Reserved int32  `json:"reserved"`
}

func adminProduct(p db.Product) AdminProductDTO {
	return AdminProductDTO{
		ID: p.ID, Slug: p.Slug, Name: p.Name, Description: p.Description, Category: p.Category,
		PriceMinor: p.PriceMinor, Accent: p.Accent, DailyCapacity: p.DailyCapacity, Active: p.Active,
	}
}

// AdminListProducts serves GET /api/v1/admin/products?date=, listing
// inactive products too, with the day's stock.
func (s *Service) AdminListProducts(w http.ResponseWriter, r *http.Request) {
	day, err := s.dateParam(r)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	rows, err := s.store.ListProductsForAdmin(r.Context(), day)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	out := make([]AdminProductDTO, len(rows))
	for i, row := range rows {
		out[i] = adminProduct(row.Product)
		if row.HasInventory {
			out[i].Stock = &Stock{Date: bakery.FormatDate(day), Capacity: row.Capacity, Reserved: row.Reserved}
		}
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{
		"date": bakery.FormatDate(day), "currency": s.currency, "pickupDates": s.pickupDates(), "products": out,
	})
}

// ProductInput is the body of POST and PATCH /admin/products. On PATCH
// every field is optional; on POST all but description and active are
// required.
type ProductInput struct {
	Slug          *string `json:"slug"`
	Name          *string `json:"name"`
	Description   *string `json:"description"`
	Category      *string `json:"category"`
	PriceMinor    *int64  `json:"priceMinor"`
	Accent        *string `json:"accent"`
	DailyCapacity *int32  `json:"dailyCapacity"`
	Active        *bool   `json:"active"`
}

func (in *ProductInput) validate(creating bool) error {
	trim := func(p *string) {
		if p != nil {
			*p = strings.TrimSpace(*p)
		}
	}
	trim(in.Slug)
	trim(in.Name)
	trim(in.Description)
	trim(in.Category)
	trim(in.Accent)

	if creating {
		switch {
		case in.Slug == nil:
			return httpx.Invalid("A slug is required.")
		case in.Name == nil:
			return httpx.Invalid("A name is required.")
		case in.Category == nil:
			return httpx.Invalid("A category is required.")
		case in.PriceMinor == nil:
			return httpx.Invalid("A price is required.")
		}
	} else if in.Slug != nil {
		return httpx.Invalid("A product's slug can't be changed, because links use it.")
	}
	if in.Slug != nil && (!slugPattern.MatchString(*in.Slug) || len(*in.Slug) > 80) {
		return httpx.Invalid("Slugs use lowercase letters, digits and single dashes, like morning-bun.")
	}
	if in.Name != nil && (*in.Name == "" || utf8.RuneCountInString(*in.Name) > 120) {
		return httpx.Invalid("Names need 1 to 120 characters.")
	}
	if in.Description != nil && utf8.RuneCountInString(*in.Description) > 1000 {
		return httpx.Invalid("Descriptions can be at most 1000 characters.")
	}
	if in.Category != nil && (*in.Category == "" || utf8.RuneCountInString(*in.Category) > 60) {
		return httpx.Invalid("Categories need 1 to 60 characters.")
	}
	if in.PriceMinor != nil && (*in.PriceMinor < 0 || *in.PriceMinor > 100_000_000) {
		return httpx.Invalid("Prices are whole numbers of the smallest currency unit, from 0 to 100,000,000.")
	}
	if in.Accent != nil && !validAccent(*in.Accent) {
		return httpx.Invalid("Accent must be one of " + strings.Join(Accents, ", ") + ".")
	}
	if in.DailyCapacity != nil && (*in.DailyCapacity < 0 || *in.DailyCapacity > 10000) {
		return httpx.Invalid("Daily capacity must be from 0 to 10000.")
	}
	return nil
}

func validAccent(a string) bool {
	for _, v := range Accents {
		if v == a {
			return true
		}
	}
	return false
}

func orDefault[T any](p *T, fallback T) T {
	if p == nil {
		return fallback
	}
	return *p
}

// AdminCreateProduct serves POST /api/v1/admin/products.
func (s *Service) AdminCreateProduct(w http.ResponseWriter, r *http.Request) {
	var in ProductInput
	if err := httpx.DecodeJSON(r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if err := in.validate(true); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	p, err := s.store.CreateProduct(r.Context(), db.CreateProductParams{
		Slug: *in.Slug, Name: *in.Name, Description: orDefault(in.Description, ""), Category: *in.Category,
		PriceMinor: *in.PriceMinor, Accent: orDefault(in.Accent, "wheat"),
		DailyCapacity: orDefault(in.DailyCapacity, 12), Active: orDefault(in.Active, true),
	})
	if db.IsUniqueViolation(err) {
		httpx.WriteError(w, r, httpx.E(http.StatusConflict, "slug_taken", "Another product already uses that slug."))
		return
	}
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	// Open the pickup window for the new product straight away.
	if err := s.OpenBakeDays(r.Context()); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.Logger(r.Context()).Info("product created", "product_id", p.ID, "slug", p.Slug)
	httpx.WriteJSON(w, http.StatusCreated, map[string]any{"product": adminProduct(p)})
}

// AdminUpdateProduct serves PATCH /api/v1/admin/products/{id}.
func (s *Service) AdminUpdateProduct(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		httpx.WriteError(w, r, httpx.ErrNotFound)
		return
	}
	var in ProductInput
	if err := httpx.DecodeJSON(r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if err := in.validate(false); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	p, err := s.store.UpdateProduct(r.Context(), db.UpdateProductParams{
		ID: id, Name: in.Name, Description: in.Description, Category: in.Category, PriceMinor: in.PriceMinor,
		Accent: in.Accent, DailyCapacity: in.DailyCapacity, Active: in.Active,
	})
	if db.IsNoRows(err) {
		httpx.WriteError(w, r, httpx.ErrNotFound)
		return
	}
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if p.Active {
		if err := s.OpenBakeDays(r.Context()); err != nil {
			httpx.WriteError(w, r, err)
			return
		}
	}
	httpx.Logger(r.Context()).Info("product updated", "product_id", p.ID)
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"product": adminProduct(p)})
}

// InventoryInput is the body of PUT /admin/inventory.
type InventoryInput struct {
	ProductID int64  `json:"productId"`
	Date      string `json:"date"`
	Capacity  *int32 `json:"capacity"`
}

// AdminPutInventory serves PUT /api/v1/admin/inventory, setting one
// product's capacity for one day.
func (s *Service) AdminPutInventory(w http.ResponseWriter, r *http.Request) {
	var in InventoryInput
	if err := httpx.DecodeJSON(r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	day, err := bakery.ParseDate(in.Date)
	if err != nil {
		httpx.WriteError(w, r, httpx.E(http.StatusBadRequest, "invalid_date", "Dates must look like 2026-11-28."))
		return
	}
	if day.Before(s.calendar.Today()) {
		httpx.WriteError(w, r, httpx.E(http.StatusBadRequest, "invalid_date", "Past days can't be changed."))
		return
	}
	if in.Capacity == nil || *in.Capacity < 0 || *in.Capacity > 10000 {
		httpx.WriteError(w, r, httpx.Invalid("Capacity must be from 0 to 10000."))
		return
	}
	inv, err := s.store.SetInventoryCapacity(r.Context(), db.SetInventoryCapacityParams{
		ProductID: in.ProductID, BakeDate: day, Capacity: *in.Capacity,
	})
	switch {
	case db.IsCheckViolation(err, "inventory_reserved_within_capacity"):
		current, _ := s.store.GetInventory(r.Context(), db.GetInventoryParams{ProductID: in.ProductID, BakeDate: day})
		httpx.WriteError(w, r, httpx.E(http.StatusConflict, "capacity_below_reserved",
			"Customers already hold "+strconv.Itoa(int(current.Reserved))+" of these for that day, so capacity can't go lower."))
		return
	case db.IsForeignKeyViolation(err):
		httpx.WriteError(w, r, httpx.ErrNotFound)
		return
	case err != nil:
		httpx.WriteError(w, r, err)
		return
	}
	httpx.Logger(r.Context()).Info("inventory set", "product_id", inv.ProductID, "date", in.Date, "capacity", inv.Capacity)
	httpx.WriteJSON(w, http.StatusOK, map[string]any{
		"productId": inv.ProductID,
		"stock":     Stock{Date: bakery.FormatDate(inv.BakeDate), Capacity: inv.Capacity, Reserved: inv.Reserved},
	})
}
