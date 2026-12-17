package coursebot

import "embed"

// MigrationsFS embedded SQL migration files hold karta hai.
//
//go:embed migrations/*.sql
var MigrationsFS embed.FS
