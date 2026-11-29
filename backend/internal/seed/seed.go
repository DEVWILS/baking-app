// Package seed loads the demo bakery: its menu and two demo accounts.
// Every step is idempotent, so it runs safely on each start.
package seed

import (
	"context"
	"fmt"

	"github.com/devwils/baking-app/backend/internal/auth"
	"github.com/devwils/baking-app/backend/internal/db"
)

// Products is the starting menu. Prices are in kobo: 250000 is ₦2,500.
var Products = []db.InsertProductIfMissingParams{
	{Slug: "morning-bun", Name: "Cinnamon Morning Bun", Category: "Pastries", Description: "Brown sugar, cinnamon, and orange glaze.", PriceMinor: 250000, Accent: "sunrise", DailyCapacity: 24},
	{Slug: "sourdough", Name: "Country Sourdough", Category: "Breads", Description: "Naturally leavened with a crisp, caramel crust.", PriceMinor: 600000, Accent: "wheat", DailyCapacity: 12},
	{Slug: "lemon-tart", Name: "Meyer Lemon Tart", Category: "Tarts", Description: "Silky lemon curd with a toasted almond crust.", PriceMinor: 450000, Accent: "lemon", DailyCapacity: 10},
	{Slug: "chocolate-cake", Name: "Dark Chocolate Cake", Category: "Cakes", Description: "Dark ganache, espresso, and sea salt.", PriceMinor: 750000, Accent: "cocoa", DailyCapacity: 6},
	{Slug: "focaccia", Name: "Rosemary Focaccia", Category: "Breads", Description: "Olive oil, rosemary, and flaky salt.", PriceMinor: 350000, Accent: "herb", DailyCapacity: 16},
	{Slug: "berry-galette", Name: "Seasonal Berry Galette", Category: "Tarts", Description: "Jammy berries folded into a buttery pastry.", PriceMinor: 500000, Accent: "berry", DailyCapacity: 8},
}

type Account struct {
	Email, Password, Name, Role string
}

// Run inserts any missing menu items and sets the demo accounts'
// passwords and roles to the configured values.
func Run(ctx context.Context, store *db.Store, accounts []Account) error {
	for _, p := range Products {
		if err := store.InsertProductIfMissing(ctx, p); err != nil {
			return fmt.Errorf("seed product %s: %w", p.Slug, err)
		}
	}
	for _, a := range accounts {
		hash, err := auth.HashPassword(a.Password)
		if err != nil {
			return err
		}
		if _, err := store.UpsertUserByEmail(ctx, db.UpsertUserByEmailParams{
			Email: a.Email, PasswordHash: hash, Name: a.Name, Role: a.Role,
		}); err != nil {
			return fmt.Errorf("seed account %s: %w", a.Email, err)
		}
	}
	return nil
}
