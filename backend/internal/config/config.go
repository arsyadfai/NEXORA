package config

import (
	"fmt"
	"net"
	"os"
	"strconv"
)

const (
	defaultHost = "127.0.0.1"
	defaultPort = 8080
)

// Config contains the runtime settings needed to start the HTTP server.
type Config struct {
	Host string
	Port int
}

// Load reads server settings from the environment and applies safe defaults.
func Load() (Config, error) {
	cfg := Config{Host: defaultHost, Port: defaultPort}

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

	if cfg.Host == "" {
		return Config{}, fmt.Errorf("NEXORA_HOST must not be empty")
	}

	return cfg, nil
}

// Address returns the host and port formatted for a TCP listener.
func (c Config) Address() string {
	return net.JoinHostPort(c.Host, strconv.Itoa(c.Port))
}
