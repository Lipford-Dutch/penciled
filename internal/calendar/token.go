package calendar

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"

	"golang.org/x/oauth2"
)

// TokenFile is where `penciled connect google` keeps the Google token,
// relative to the data folder. It is never printed, logged, or put in the
// config file or the database.
const TokenFile = "secrets/google-token.json"

// statusError is an error whose text is shown to the owner as is.
type statusError string

func (e statusError) Error() string { return string(e) }

// Errors the owner fixes by signing in again.
const (
	ErrNotConnected  statusError = "Google is not connected; run `penciled connect google`"
	ErrSignInExpired statusError = "Google sign-in has expired; run `penciled connect google`"
)

// loadToken reads the stored token; ErrNotConnected when there is none.
func loadToken(dataDir string) (*oauth2.Token, error) {
	data, err := os.ReadFile(filepath.Join(dataDir, TokenFile))
	if errors.Is(err, os.ErrNotExist) {
		return nil, ErrNotConnected
	}
	if err != nil {
		return nil, err
	}
	var tok oauth2.Token
	if err := json.Unmarshal(data, &tok); err != nil || tok.RefreshToken == "" {
		return nil, ErrNotConnected
	}
	return &tok, nil
}

// SaveToken writes tok to the token file (mode 0600, its folder 0700),
// replacing it atomically.
func SaveToken(dataDir string, tok *oauth2.Token) error {
	dir := filepath.Join(dataDir, filepath.Dir(TokenFile))
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	if err := os.Chmod(dir, 0o700); err != nil {
		return err
	}
	data, err := json.Marshal(tok)
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".google-token-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if err := f.Chmod(0o600); err != nil {
		f.Close()
		return err
	}
	if _, err := f.Write(data); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Rename(f.Name(), filepath.Join(dataDir, TokenFile))
}

// DeleteToken removes the stored token; it is not an error if there is none.
func DeleteToken(dataDir string) error {
	err := os.Remove(filepath.Join(dataDir, TokenFile))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

// Connected reports whether a Google token is stored.
func Connected(dataDir string) bool {
	_, err := loadToken(dataDir)
	return err == nil
}

// savingSource persists each new token the wrapped source returns, and
// turns a revoked or expired refresh token into ErrSignInExpired.
type savingSource struct {
	src     oauth2.TokenSource
	dataDir string
	last    string // access token last saved
}

func (s *savingSource) Token() (*oauth2.Token, error) {
	tok, err := s.src.Token()
	if err != nil {
		var re *oauth2.RetrieveError
		if errors.As(err, &re) && re.ErrorCode == "invalid_grant" {
			return nil, ErrSignInExpired
		}
		return nil, err
	}
	if tok.AccessToken != s.last {
		s.last = tok.AccessToken
		// A failed save only costs a refresh next time.
		_ = SaveToken(s.dataDir, tok)
	}
	return tok, nil
}
