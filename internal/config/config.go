package config

import (
	"strconv"
	"strings"

	"github.com/amarnathdbg101-coder/gox/envx"
)

// Config saare coursebot environment variables aur secrets hold karta hai.
type Config struct {
	TelegramToken envx.Secret `env:"TELEGRAM_BOT_TOKEN" required:"true"`
	DatabaseURL   envx.Secret `env:"DATABASE_URL" required:"true"`
	AdminIDsRaw   string      `env:"ADMIN_IDS" required:"true"`
	UPIID         string      `env:"UPI_ID" required:"true"`
	UPIName       string      `env:"UPI_NAME" default:"CourseStore"`
}

// Load .env aur OS env se Config load aur validate karta hai.
func Load() (Config, []int64, error) {
	var cfg Config
	if err := envx.Load(&cfg); err != nil {
		return cfg, nil, err
	}
	var admins []int64
	for _, part := range strings.Split(cfg.AdminIDsRaw, ",") {
		if id, err := strconv.ParseInt(strings.TrimSpace(part), 10, 64); err == nil && id > 0 {
			admins = append(admins, id)
		}
	}
	return cfg, admins, nil
}
