package admin

import (
	"context"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/Lipford-Dutch/penciled/internal/config"
	"github.com/Lipford-Dutch/penciled/internal/store"
)

const (
	// PasswordSecretName is the file name under <data>/secrets/ holding the password hash.
	PasswordSecretName = "admin-password"
	// MinPasswordLen is the shortest accepted owner password.
	MinPasswordLen = 12
	// MaxPasswordBytes is the longest accepted owner password.
	MaxPasswordBytes = 1024
	// DefaultPBKDF2Iterations is the iteration count for PBKDF2-HMAC-SHA256.
	DefaultPBKDF2Iterations = 600_000
	pbkdf2SaltLen           = 16
	pbkdf2KeyLen            = 32
)

var dummySalt = []byte("penciled-dummy16")

// ValidatePassword checks the password length rules (12..1024 bytes, no composition rules).
func ValidatePassword(password string) error {
	if len(password) < MinPasswordLen {
		return fmt.Errorf("password must be at least %d characters", MinPasswordLen)
	}
	if len(password) > MaxPasswordBytes {
		return fmt.Errorf("password must be at most %d bytes", MaxPasswordBytes)
	}
	return nil
}

// HashPassword hashes password with PBKDF2-HMAC-SHA256, 600,000 iterations and a 16-byte random salt.
func HashPassword(password string) (string, error) {
	if err := ValidatePassword(password); err != nil {
		return "", err
	}
	salt := make([]byte, pbkdf2SaltLen)
	if _, err := rand.Read(salt); err != nil {
		return "", err
	}
	dk, err := pbkdf2.Key(sha256.New, password, salt, DefaultPBKDF2Iterations, pbkdf2KeyLen)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("pbkdf2-sha256$%d$%s$%s",
		DefaultPBKDF2Iterations,
		base64.RawStdEncoding.EncodeToString(salt),
		base64.RawStdEncoding.EncodeToString(dk),
	), nil
}

// VerifyPassword compares password against an encoded PBKDF2 hash in constant time.
// It always runs PBKDF2 even if password is too long or encoded is malformed.
func VerifyPassword(password, encoded string) bool {
	pw := password
	overLimit := len(pw) > MaxPasswordBytes
	if overLimit {
		pw = pw[:MaxPasswordBytes]
	}

	parts := strings.Split(strings.TrimSpace(encoded), "$")
	if len(parts) != 4 || parts[0] != "pbkdf2-sha256" {
		_, _ = pbkdf2.Key(sha256.New, pw, dummySalt, DefaultPBKDF2Iterations, pbkdf2KeyLen)
		return false
	}
	iters, err1 := strconv.Atoi(parts[1])
	salt, err2 := base64.RawStdEncoding.DecodeString(parts[2])
	want, err3 := base64.RawStdEncoding.DecodeString(parts[3])
	if err1 != nil || err2 != nil || err3 != nil || iters < DefaultPBKDF2Iterations || len(salt) == 0 || len(want) == 0 {
		_, _ = pbkdf2.Key(sha256.New, pw, dummySalt, DefaultPBKDF2Iterations, pbkdf2KeyLen)
		return false
	}

	got, err := pbkdf2.Key(sha256.New, pw, salt, iters, len(want))
	if err != nil {
		return false
	}
	match := subtle.ConstantTimeCompare(got, want) == 1
	return match && !overLimit
}

// PasswordFilePath returns <dataDir>/secrets/admin-password.
func PasswordFilePath(dataDir string) string {
	return filepath.Join(dataDir, "secrets", PasswordSecretName)
}

// HasPassword reports whether the owner password file exists.
func HasPassword(dataDir string) bool {
	info, err := os.Stat(PasswordFilePath(dataDir))
	return err == nil && info.Mode().IsRegular()
}

// ErrPasswordExists is returned by CreatePasswordExclusive when a password file
// already exists on disk.
var ErrPasswordExists = errors.New("owner password already exists")

// CreatePasswordExclusive creates <dataDir>/secrets/admin-password with O_EXCL
// (mode 0600, dir 0700) so two concurrent setups cannot both succeed.
func CreatePasswordExclusive(ctx context.Context, dataDir string, st *store.Store, password string) error {
	encoded, err := HashPassword(password)
	if err != nil {
		return err
	}
	secDir := filepath.Join(dataDir, "secrets")
	if err := os.MkdirAll(secDir, 0o700); err != nil {
		return err
	}
	if err := os.Chmod(secDir, 0o700); err != nil {
		return err
	}
	path := PasswordFilePath(dataDir)
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if errors.Is(err, os.ErrExist) {
		return ErrPasswordExists
	}
	if err != nil {
		return err
	}
	ok := false
	defer func() {
		if !ok {
			_ = os.Remove(path)
		}
	}()
	if _, err := f.Write([]byte(encoded + "\n")); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	ok = true
	if st != nil {
		if err := st.DeleteAllAdminSessions(ctx); err != nil {
			return err
		}
	}
	return nil
}

// SetPassword validates, hashes and writes the owner password (mode 0600),
// then signs out every active admin session.
func SetPassword(ctx context.Context, dataDir string, st *store.Store, password string) error {
	encoded, err := HashPassword(password)
	if err != nil {
		return err
	}
	if _, err := config.WriteSecret(dataDir, PasswordSecretName, encoded); err != nil {
		return err
	}
	if st != nil {
		if err := st.DeleteAllAdminSessions(ctx); err != nil {
			return err
		}
	}
	return nil
}

// CheckPassword verifies password against <dataDir>/secrets/admin-password.
// Always performs PBKDF2 work to keep failure timing uniform.
func CheckPassword(dataDir, password string) (bool, error) {
	data, err := os.ReadFile(PasswordFilePath(dataDir))
	if errors.Is(err, os.ErrNotExist) {
		VerifyPassword(password, "")
		return false, nil
	}
	if err != nil {
		VerifyPassword(password, "")
		return false, err
	}
	return VerifyPassword(password, string(data)), nil
}
