// Command server runs the Cribby API.
//
// It applies pending database migrations on boot (the old Render start command
// ran `alembic upgrade head` before uvicorn), then serves on $PORT.
package main

import (
	"context"
	"errors"
	"flag"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"campus-backend/internal/ai"
	"campus-backend/internal/api"
	"campus-backend/internal/config"
	"campus-backend/internal/db"
	"campus-backend/internal/email"
	"campus-backend/internal/google"
	"campus-backend/internal/schools"
	"campus-backend/internal/storage"
	"campus-backend/internal/store"
)

func main() {
	migrateOnly := flag.Bool("migrate-only", false, "apply migrations and exit")
	skipMigrate := flag.Bool("skip-migrate", false, "don't apply migrations on boot")
	flag.Parse()

	log := slog.New(slog.NewTextHandler(os.Stderr, nil))
	cfg := config.Load()

	database, err := db.Open(cfg.DatabaseURL)
	if err != nil {
		log.Error("database", "err", err)
		os.Exit(1)
	}
	defer database.Close()

	if !*skipMigrate {
		if err := database.Migrate(context.Background()); err != nil {
			log.Error("migrations failed", "err", err)
			os.Exit(1)
		}
		log.Info("database at head", "revision", db.HeadRevision())
		if loaded, err := store.SyncSchools(context.Background(), database); err != nil {
			log.Error("loading schools failed", "err", err)
			os.Exit(1)
		} else if loaded {
			log.Info("school directory loaded", "version", schools.Version())
		}
	}
	if *migrateOnly {
		return
	}
	// Only a server that will actually issue sign-in tokens needs a real secret.
	if err := cfg.Validate(); err != nil {
		log.Error("refusing to start with unsafe settings", "err", err)
		os.Exit(1)
	}

	if cfg.SecretKey == "change-me-in-production" {
		log.Warn("SECRET_KEY is the insecure default — set it before deploying")
	}
	mailer := email.NewResend(cfg.ResendAPIKey, cfg.EmailFrom, cfg.EmailVerifyExpireMinutes, cfg.PasswordResetExpireMinutes)
	mailer.MarketingReplyTo = cfg.MarketingReplyTo
	srv := api.New(cfg, database,
		mailer,
		storage.NewCloudinary(cfg.CloudinaryCloudName, cfg.CloudinaryAPIKey, cfg.CloudinaryAPISecret),
		google.New(cfg.GoogleMapsAPIKey),
		withAILog(ai.New(cfg.OpenRouterAPIKey, cfg.OpenRouterModel, cfg.OpenRouterReasoning).WithFallback(strings.Split(cfg.OpenRouterFallbackModel, ",")...).WithExtraProvider("edenai/"+cfg.EdenAIChatModel, "https://api.edenai.run/v3/chat/completions", cfg.EdenAIAPIKey, cfg.EdenAIChatModel), log),
		log).WithImages(withImageLog(ai.NewImageSet(
		ai.NewImages(cfg.EdenAIAPIKey, cfg.EdenAIImageModel),
		ai.NewAIMLImages(cfg.AIMLAPIKey, cfg.AIMLAPIImageModel)), log))

	httpSrv := &http.Server{
		Addr:              ":" + cfg.Port,
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       60 * time.Second,
		WriteTimeout:      130 * time.Second,
		IdleTimeout:       120 * time.Second,
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	// BACKGROUND_JOBS=off lets a second copy run against the same database
	// without sending the timed emails twice.
	if os.Getenv("BACKGROUND_JOBS") == "off" {
		log.Warn("background jobs are off")
	} else {
		go srv.RunOrderSweeper(ctx)
		go srv.RunSearchAlerts(ctx)
		go srv.RunEmailCampaigns(ctx)
		go srv.RunWeeklySummary(ctx)
		go srv.RunWeeklyPosts(ctx)
		go srv.RunAgentRewards(ctx)
	}
	go func() {
		log.Info("listening", "addr", httpSrv.Addr)
		if err := httpSrv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Error("server", "err", err)
			stop()
		}
	}()

	<-ctx.Done()
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if err := httpSrv.Shutdown(shutdownCtx); err != nil {
		log.Error("shutdown", "err", err)
	}
}

// withImageLog lets the picture drawer say when a backup provider had to draw.
func withImageLog(s *ai.ImageSet, log *slog.Logger) *ai.ImageSet {
	s.Log = log
	return s
}

// withAILog lets the assistant say when a backup model had to answer.
func withAILog(c *ai.Client, log *slog.Logger) *ai.Client {
	c.Log = log
	return c
}
