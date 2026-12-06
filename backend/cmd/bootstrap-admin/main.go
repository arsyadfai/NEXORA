package main

import (
	"bufio"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"os"
	"regexp"
	"strings"
	"time"

	"golang.org/x/term"

	"nexora/backend/internal/config"
	"nexora/backend/internal/database"
	"nexora/backend/internal/repository/audit"
	"nexora/backend/internal/repository/identity"
	"nexora/backend/internal/security/password"
)

const operationTimeout = 30 * time.Second

var emailPattern = regexp.MustCompile(`^[A-Za-z0-9.!#$%&'*+/=?^_` + "`" + `{|}~-]+@[A-Za-z0-9](?:[A-Za-z0-9-]{0,61}[A-Za-z0-9])?(?:\.[A-Za-z0-9](?:[A-Za-z0-9-]{0,61}[A-Za-z0-9])?)+$`)

func main() {
	if err := run(os.Stdin, os.Stdout, os.Stderr); err != nil {
		fmt.Fprintln(os.Stderr, "Bootstrap Administrator gagal:", operatorError(err))
		os.Exit(1)
	}
}

func run(input *os.File, output, errorOutput io.Writer) error {
	cfg, err := config.LoadDatabase()
	if err != nil {
		return err
	}
	reader := bufio.NewReader(input)
	email, err := promptLine(reader, output, "Email Administrator: ")
	if err != nil {
		return err
	}
	if err := validateEmail(email); err != nil {
		return err
	}
	displayName, err := promptLine(reader, output, "Nama tampilan: ")
	if err != nil {
		return err
	}
	if err := validateDisplayName(displayName); err != nil {
		return err
	}

	passwordValue, err := readSecret(input, output, errorOutput, "Password (min. 12 karakter): ")
	if err != nil {
		return err
	}
	confirmation, err := readSecret(input, output, errorOutput, "Konfirmasi password: ")
	if err != nil {
		return err
	}
	if passwordValue != confirmation {
		return errors.New("password dan konfirmasi tidak cocok")
	}
	hash, err := password.Hash(passwordValue)
	if err != nil {
		return fmt.Errorf("password tidak valid: %w", err)
	}
	// Clear references to the plaintext as soon as hashing completes.
	passwordValue, confirmation = "", ""

	ctx, cancel := context.WithTimeout(context.Background(), operationTimeout)
	defer cancel()
	db, err := database.Open(ctx, database.Config{Host: cfg.DBHost, Port: cfg.DBPort, User: cfg.DBUser, Password: cfg.DBPassword, Name: cfg.DBName, MaxOpenConns: cfg.DBMaxOpenConns, MaxIdleConns: cfg.DBMaxIdleConns})
	if err != nil {
		return fmt.Errorf("tidak dapat membuka koneksi database: %w", err)
	}
	defer db.Close()
	return bootstrap(ctx, db, email, displayName, hash)
}

// operatorError only exposes errors whose text is deliberately safe for CLI output.
// The original error remains available to callers and tests through run/bootstrap.
func operatorError(err error) string {
	if err == nil {
		return "terjadi kesalahan yang tidak diketahui"
	}
	if errors.Is(err, identity.ErrAdministratorAlreadyBootstrapped) {
		return "Administrator sudah pernah dibuat"
	}
	switch {
	case errors.Is(err, password.ErrPasswordTooShort):
		return "password harus memiliki minimal 12 karakter"
	case errors.Is(err, password.ErrPasswordTooLong):
		return "password melebihi batas 128 byte"
	case errors.Is(err, password.ErrInvalidUTF8):
		return "password harus menggunakan teks UTF-8 yang valid"
	case errors.Is(err, password.ErrEmptyPassword):
		return "password tidak boleh kosong"
	}
	switch err.Error() {
	case "input tidak boleh kosong", "gagal membaca input", "format email tidak valid",
		"nama tampilan tidak valid", "password hanya dapat dimasukkan melalui terminal interaktif",
		"gagal membaca password dari terminal", "password dan konfirmasi tidak cocok",
		"tidak dapat membuka koneksi database":
		return err.Error()
	default:
		return "proses gagal. Periksa konfigurasi dan koneksi database, lalu coba lagi"
	}
}

func bootstrap(ctx context.Context, db *sql.DB, email, displayName, hash string) error {
	return database.WithinTransaction(ctx, db, func(tx *sql.Tx) error {
		repo := identity.NewRepository(tx)
		roleID, err := repo.LockAdministratorRole(ctx)
		if err != nil {
			return err
		}
		exists, err := repo.HasAdministratorAssignment(ctx, roleID)
		if err != nil {
			return err
		}
		if exists {
			return identity.ErrAdministratorAlreadyBootstrapped
		}
		publicID, err := identity.NewUUIDv4()
		if err != nil {
			return err
		}
		userID, err := repo.CreateUser(ctx, publicID, email, displayName, hash)
		if err != nil {
			return err
		}
		if err := repo.CreateAdministratorAssignment(ctx, userID, roleID); err != nil {
			return err
		}
		if err := audit.NewRepository(tx).Insert(ctx, audit.Event{Action: "user.bootstrap_administrator", TargetType: "user", TargetPublicID: publicID, Outcome: "success", Metadata: map[string]any{"role_code": "administrator"}}); err != nil {
			return fmt.Errorf("insert bootstrap audit log: %w", err)
		}
		return nil
	})
}

func promptLine(reader *bufio.Reader, output io.Writer, prompt string) (string, error) {
	fmt.Fprint(output, prompt)
	value, err := reader.ReadString('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		return "", errors.New("gagal membaca input")
	}
	value = strings.TrimSpace(value)
	if value == "" {
		return "", errors.New("input tidak boleh kosong")
	}
	return value, nil
}

func readSecret(input *os.File, output, errorOutput io.Writer, prompt string) (string, error) {
	if input == nil || !term.IsTerminal(int(input.Fd())) {
		return "", errors.New("password hanya dapat dimasukkan melalui terminal interaktif")
	}
	fmt.Fprint(output, prompt)
	value, err := term.ReadPassword(int(input.Fd()))
	fmt.Fprintln(output)
	if err != nil {
		fmt.Fprintln(errorOutput, "")
		return "", errors.New("gagal membaca password dari terminal")
	}
	return string(value), nil
}

func validateEmail(value string) error {
	if len(value) > 254 || !emailPattern.MatchString(value) {
		return errors.New("format email tidak valid")
	}
	return nil
}

func validateDisplayName(value string) error {
	if len(value) > 160 || strings.TrimSpace(value) != value {
		return errors.New("nama tampilan tidak valid")
	}
	for _, r := range value {
		if r < 0x20 || r == 0x7f {
			return errors.New("nama tampilan tidak valid")
		}
	}
	return nil
}
