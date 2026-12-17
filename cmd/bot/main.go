package main

import (
	"context"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/amarnathdbg101-coder/gox/botx"
	"github.com/amarnathdbg101-coder/gox/concx"
	"github.com/amarnathdbg101-coder/gox/dbx"
	"github.com/amarnathdbg101-coder/gox/tgx"
	_ "github.com/jackc/pgx/v5/stdlib"

	"coursebot"
	"coursebot/internal/config"
	"coursebot/internal/handler"
	"coursebot/internal/repository"
	"coursebot/internal/service"
)

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))

	// 1. Config load (envx)
	cfg, adminIDs, err := config.Load()
	if err != nil {
		logger.Error("config load failed", "err", err)
		os.Exit(1)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	// 2. PostgreSQL connect + auto migration (dbx)
	db, err := dbx.Connect(ctx, "pgx", cfg.DatabaseURL.Reveal())
	if err != nil {
		logger.Error("postgres connect failed", "err", err)
		os.Exit(1)
	}
	if err := dbx.Migrate(ctx, db, coursebot.MigrationsFS, "migrations"); err != nil {
		logger.Error("postgres migration failed", "err", err)
		_ = db.Close()
		os.Exit(1)
	}

	// 3. Layers wiring (Repository -> Service -> Handler)
	repo := repository.NewRepo(db)
	tg, err := tgx.New(cfg.TelegramToken.Reveal())
	if err != nil {
		logger.Error("telegram client init failed", "err", err)
		_ = db.Close()
		os.Exit(1)
	}
	svc := service.NewCourseService(repo, tg, cfg.UPIID, cfg.UPIName)

	bot := botx.New(botx.WithLogger(logger), botx.WithSessionTTL(15*time.Minute))
	bot.Use(
		botx.Recover(logger),
		botx.Logger(logger),
		botx.Deduplicate(5*time.Minute),
		botx.RateLimit(3, 8),
	)

	h := handler.NewHandler(tg, repo, svc, adminIDs, cfg.UPIID, logger)
	h.Register(bot)

	// 4. LIFO Graceful Shutdown (concx)
	sd := concx.NewShutdown()
	sd.Register("postgres", func(_ context.Context) error { return db.Close() })

	logger.Info("CourseBot started", "admins", len(adminIDs))
	if err := tg.Poll(ctx, bot, logger); err != nil {
		logger.Error("polling error", "err", err)
	}

	if err := sd.Run(10 * time.Second); err != nil {
		logger.Error("shutdown error", "err", err)
	}
	logger.Info("CourseBot stopped cleanly")
}
