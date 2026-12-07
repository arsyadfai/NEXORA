package testutil

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"nexora/backend/internal/config"
	"nexora/backend/internal/database"

	"github.com/joho/godotenv"
)

// LoadIntegrationDatabaseConfig loads the backend environment and returns the
// application's database settings after verifying that the database is a test database.
func LoadIntegrationDatabaseConfig() (database.Config, error) {
	_, sourceFile, _, ok := runtime.Caller(0)
	if !ok {
		return database.Config{}, fmt.Errorf("unable to locate integration database configuration")
	}
	backendRoot, err := findBackendRoot(sourceFile)
	if err != nil {
		return database.Config{}, fmt.Errorf("unable to locate integration database configuration")
	}
	envPath := filepath.Join(backendRoot, ".env")
	if err := godotenv.Load(envPath); err != nil && !errors.Is(err, os.ErrNotExist) {
		return database.Config{}, fmt.Errorf("unable to load backend environment configuration")
	}

	cfg, err := config.LoadDatabase()
	if err != nil {
		return database.Config{}, fmt.Errorf("unable to load database configuration: %w", err)
	}
	if !strings.HasSuffix(strings.ToLower(cfg.DBName), "_test") {
		return database.Config{}, fmt.Errorf("integration database name must end in _test")
	}

	return database.Config{
		Host:         cfg.DBHost,
		Port:         cfg.DBPort,
		User:         cfg.DBUser,
		Password:     cfg.DBPassword,
		Name:         cfg.DBName,
		MaxOpenConns: cfg.DBMaxOpenConns,
		MaxIdleConns: cfg.DBMaxIdleConns,
	}, nil
}

func findBackendRoot(sourceFile string) (string, error) {
	// runtime.Caller normally returns an absolute source path. Resolve it before
	// walking to the module root so filepath.Join cannot make .env depend on the
	// test process's working directory.
	sourcePath, err := filepath.Abs(sourceFile)
	if err != nil {
		return "", err
	}
	if root, ok := moduleRoot(filepath.Dir(sourcePath)); ok {
		return root, nil
	}

	// With -trimpath, runtime.Caller may return a module-relative source path.
	// In that case, locate the module from the test process directory.
	workingDir, err := os.Getwd()
	if err != nil {
		return "", err
	}
	if root, ok := moduleRoot(workingDir); ok {
		return root, nil
	}
	return "", fmt.Errorf("backend module root not found")
}

func moduleRoot(start string) (string, bool) {
	dir := filepath.Clean(start)
	for {
		if info, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil && !info.IsDir() {
			return dir, true
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", false
		}
		dir = parent
	}
}
