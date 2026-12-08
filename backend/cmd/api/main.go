package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"nexora/backend/internal/config"
	"nexora/backend/internal/database"
	"nexora/backend/internal/repository/audit"
	"nexora/backend/internal/repository/identity"
	"nexora/backend/internal/repository/session"
	"nexora/backend/internal/security/ratelimit"
	"nexora/backend/internal/security/sessiontoken"
	"nexora/backend/internal/service/authentication"
	httptransport "nexora/backend/internal/transport/http"

	"github.com/joho/godotenv"
)

const shutdownTimeout = 10 * time.Second

type systemClock struct{}

func (systemClock) Now() time.Time { return time.Now() }

func main() {
	if err := run(); err != nil {
		log.Printf("API stopped: %v", err)
		os.Exit(1)
	}
}

func run() error {
	if err := loadEnvironment(); err != nil {
		return err
	}
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	db, err := database.Open(context.Background(), database.Config{
		Host: cfg.DBHost, Port: cfg.DBPort, User: cfg.DBUser, Password: cfg.DBPassword, Name: cfg.DBName,
		MaxOpenConns: cfg.DBMaxOpenConns, MaxIdleConns: cfg.DBMaxIdleConns,
	})
	if err != nil {
		return fmt.Errorf("database startup failed: %w", err)
	}
	defer func() {
		if err := db.Close(); err != nil {
			log.Printf("database shutdown failed")
		}
	}()

	limiter, err := ratelimit.New()
	if err != nil {
		return fmt.Errorf("authentication rate limiter initialization failed")
	}
	auth, err := authentication.NewService(authentication.Dependencies{
		Users: identity.NewDBRepository(db), Passwords: authentication.Argon2PasswordVerifier{},
		Transactions: authentication.SQLTransactionRunner{DB: db}, Sessions: session.NewRepository(),
		Audit: audit.NewRepository(db), Tokens: sessiontoken.NewGenerator(), Clock: systemClock{},
	})
	if err != nil {
		return fmt.Errorf("authentication service initialization failed")
	}
	server := &http.Server{
		Addr:              cfg.Address(),
		Handler:           httptransport.NewRouter(httptransport.RouterConfig{Authentication: auth, LoginLimiter: limiter, SecureCookie: cfg.CookieSecure}),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      15 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	serverErrors := make(chan error, 1)
	go func() {
		serverErrors <- server.ListenAndServe()
	}()

	select {
	case err := <-serverErrors:
		if !errors.Is(err, http.ErrServerClosed) {
			return fmt.Errorf("HTTP server failed: %w", err)
		}
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
		defer cancel()
		if err := shutdownServer(shutdownCtx, server.Shutdown, server.Close); err != nil {
			return err
		}
	}
	return nil
}

func loadEnvironment() error {
	executablePath, err := os.Executable()
	if err != nil {
		return fmt.Errorf("unable to locate API executable for environment configuration")
	}
	return loadEnvironmentFile(environmentFilePath(executablePath, os.Getenv("NEXORA_ENV_FILE")))
}

func environmentFilePath(executablePath, configuredPath string) string {
	configuredPath = strings.TrimSpace(configuredPath)
	if configuredPath == "" {
		configuredPath = ".env"
	}
	if filepath.IsAbs(configuredPath) {
		return filepath.Clean(configuredPath)
	}
	return filepath.Clean(filepath.Join(filepath.Dir(executablePath), configuredPath))
}

func loadEnvironmentFile(envPath string) error {
	if _, err := os.Stat(envPath); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return fmt.Errorf("unable to check backend .env configuration")
	}
	if err := godotenv.Load(envPath); err != nil {
		// Do not include the parser or filesystem error: it may contain file content.
		return fmt.Errorf("unable to load backend .env configuration")
	}
	return nil
}

func shutdownServer(ctx context.Context, shutdown func(context.Context) error, closeServer func() error) error {
	if err := shutdown(ctx); err != nil {
		closeErr := closeServer()
		if closeErr != nil {
			return fmt.Errorf("HTTP server shutdown failed: %w", errors.Join(err, closeErr))
		}
		return fmt.Errorf("HTTP server shutdown failed: %w", err)
	}
	return nil
}
