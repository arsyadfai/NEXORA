package config

import (
	"fmt"
	"net"
	"os"
	"strconv"
	"strings"
)

const (
	defaultHost           = "127.0.0.1"
	defaultPort           = 8080
	defaultDBHost         = "127.0.0.1"
	defaultDBPort         = 3306
	defaultDBUser         = "nexora_app"
	defaultDBName         = "nexora_dev"
	defaultDBMaxOpenConns = 10
	defaultDBMaxIdleConns = 5
	// Development laptops should keep the pool small; larger pools can exhaust
	// MariaDB connections and local resources. Production tuning needs a separate budget.
	maxDBConnections = 20
)

// Config contains the runtime settings needed to start the HTTP server.
type Config struct {
	Host           string
	Port           int
	DBHost         string
	DBPort         int
	DBUser         string
	DBPassword     string
	DBName         string
	DBMaxOpenConns int
	DBMaxIdleConns int
	CookieSecure   bool
}

// Load reads server settings from the environment and applies safe defaults.
func Load() (Config, error) {
	cfg := defaults()
	if raw := os.Getenv("NEXORA_COOKIE_SECURE"); raw != "" {
		value, err := strconv.ParseBool(raw)
		if err != nil {
			return Config{}, fmt.Errorf("NEXORA_COOKIE_SECURE must be true or false")
		}
		cfg.CookieSecure = value
	}

	if host := os.Getenv("NEXORA_HOST"); host != "" {
		cfg.Host = host
	}

	if rawPort := os.Getenv("NEXORA_PORT"); rawPort != "" {
		port, err := strconv.Atoi(rawPort)
		if err != nil || port < 1 || port > 65535 {
			return Config{}, fmt.Errorf("NEXORA_PORT must be an integer between 1 and 65535")
		}
		cfg.Port = port
	}

	if strings.TrimSpace(cfg.Host) == "" {
		return Config{}, fmt.Errorf("NEXORA_HOST must not be empty")
	}

	dbCfg, err := loadDatabase(cfg)
	if err != nil {
		return Config{}, err
	}
	cfg.DBHost, cfg.DBPort, cfg.DBUser, cfg.DBPassword, cfg.DBName = dbCfg.DBHost, dbCfg.DBPort, dbCfg.DBUser, dbCfg.DBPassword, dbCfg.DBName
	cfg.DBMaxOpenConns, cfg.DBMaxIdleConns = dbCfg.DBMaxOpenConns, dbCfg.DBMaxIdleConns
	return cfg, nil
}

// LoadDatabase reads database settings without validating HTTP server settings.
func LoadDatabase() (Config, error) {
	return loadDatabase(defaults())
}

func loadDatabase(cfg Config) (Config, error) {

	if value := os.Getenv("NEXORA_DB_HOST"); value != "" {
		cfg.DBHost = value
	}
	if value := os.Getenv("NEXORA_DB_USER"); value != "" {
		cfg.DBUser = value
	}
	if value := os.Getenv("NEXORA_DB_PASSWORD"); value != "" {
		cfg.DBPassword = value
	}
	if value := os.Getenv("NEXORA_DB_NAME"); value != "" {
		cfg.DBName = value
	}
	if raw := os.Getenv("NEXORA_DB_PORT"); raw != "" {
		port, err := strconv.Atoi(raw)
		if err != nil || port < 1 || port > 65535 {
			return Config{}, fmt.Errorf("NEXORA_DB_PORT must be an integer between 1 and 65535")
		}
		cfg.DBPort = port
	}
	if raw := os.Getenv("NEXORA_DB_MAX_OPEN_CONNS"); raw != "" {
		value, err := strconv.Atoi(raw)
		if err != nil || value < 1 {
			return Config{}, fmt.Errorf("NEXORA_DB_MAX_OPEN_CONNS must be a positive integer")
		}
		cfg.DBMaxOpenConns = value
	}
	if raw := os.Getenv("NEXORA_DB_MAX_IDLE_CONNS"); raw != "" {
		value, err := strconv.Atoi(raw)
		if err != nil || value < 0 {
			return Config{}, fmt.Errorf("NEXORA_DB_MAX_IDLE_CONNS must be a non-negative integer")
		}
		cfg.DBMaxIdleConns = value
	}
	if cfg.DBMaxOpenConns > maxDBConnections {
		return Config{}, fmt.Errorf("NEXORA_DB_MAX_OPEN_CONNS must not exceed %d", maxDBConnections)
	}
	if cfg.DBMaxIdleConns > cfg.DBMaxOpenConns {
		return Config{}, fmt.Errorf("NEXORA_DB_MAX_IDLE_CONNS must not exceed NEXORA_DB_MAX_OPEN_CONNS")
	}
	if strings.TrimSpace(cfg.DBHost) == "" || strings.TrimSpace(cfg.DBUser) == "" || strings.TrimSpace(cfg.DBName) == "" {
		return Config{}, fmt.Errorf("database host, user, and name must not be empty or whitespace")
	}
	if strings.TrimSpace(cfg.DBPassword) == "" {
		return Config{}, fmt.Errorf("NEXORA_DB_PASSWORD is required")
	}

	return cfg, nil
}

func defaults() Config {
	return Config{Host: defaultHost, Port: defaultPort, DBHost: defaultDBHost, DBPort: defaultDBPort, DBUser: defaultDBUser, DBName: defaultDBName, DBMaxOpenConns: defaultDBMaxOpenConns, DBMaxIdleConns: defaultDBMaxIdleConns, CookieSecure: true}
}

// Address returns the host and port formatted for a TCP listener.
func (c Config) Address() string {
	return net.JoinHostPort(c.Host, strconv.Itoa(c.Port))
}
