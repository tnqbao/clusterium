package main

import (
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"sync"
	"time"
)

const (
	controlTTL  = 10 * time.Minute
	loginWindow = 15 * time.Minute
	kdfRounds   = 600000
)

var usernamePattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]{0,63}$`)

type credentials struct {
	Username string `json:"username"`
	Salt     []byte `json:"salt"`
	Hash     []byte `json:"hash"`
}

type stepUp struct {
	authMu       sync.Mutex
	account      credentials
	tryUntil     time.Time
	attempts     int
	sessionMu    sync.Mutex
	session      [32]byte
	sessionUntil time.Time
}

func key(password string, salt []byte) ([]byte, error) {
	return pbkdf2.Key(sha256.New, password, salt, kdfRounds, 32)
}

func (s *stepUp) load(path string) error {
	raw, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	var c credentials
	if len(raw) > 512 || json.Unmarshal(raw, &c) != nil || !usernamePattern.MatchString(c.Username) || len(c.Salt) != 16 || len(c.Hash) != 32 {
		return errors.New("invalid control credential file")
	}
	s.account = c
	return nil
}

func (s *stepUp) configured() bool {
	s.authMu.Lock()
	defer s.authMu.Unlock()
	return s.account.Username != ""
}

func configuredAccount(username, password string) (credentials, error) {
	if !usernamePattern.MatchString(username) || len(password) < 15 || len(password) > 128 {
		return credentials{}, errors.New("invalid username or password length")
	}
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return credentials{}, err
	}
	hash, err := key(password, salt)
	return credentials{Username: username, Salt: salt, Hash: hash}, err
}

func (s *stepUp) set(path, username, password string) error {
	s.authMu.Lock()
	defer s.authMu.Unlock()
	c, err := configuredAccount(username, password)
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".credential-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	err = json.NewEncoder(f).Encode(c)
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	if err := os.Rename(f.Name(), path); err != nil {
		return err
	}
	s.account, s.attempts, s.tryUntil = c, 0, time.Time{}
	s.sessionMu.Lock()
	s.session, s.sessionUntil = [32]byte{}, time.Time{}
	s.sessionMu.Unlock()
	return nil
}

func (s *stepUp) exchange(now time.Time, username, password string) (token string, expiry time.Time, httpCode int) {
	s.authMu.Lock()
	defer s.authMu.Unlock()
	if s.account.Username == "" {
		return "", time.Time{}, 503
	}
	if !now.Before(s.tryUntil) {
		s.attempts, s.tryUntil = 0, now.Add(loginWindow)
	}
	if s.attempts >= 5 {
		return "", time.Time{}, 429
	}
	sum, err := key(password, s.account.Salt)
	if err != nil {
		return "", time.Time{}, 503
	}
	if subtle.ConstantTimeCompare(s.account.Hash, sum)&subtle.ConstantTimeCompare([]byte(s.account.Username), []byte(username)) != 1 {
		s.attempts++
		return "", time.Time{}, 401
	}
	s.attempts, s.tryUntil = 0, time.Time{}
	var opaque [32]byte
	if _, err := rand.Read(opaque[:]); err != nil {
		return "", time.Time{}, 503
	}
	token = hex.EncodeToString(opaque[:])
	s.sessionMu.Lock()
	defer s.sessionMu.Unlock()
	s.session, s.sessionUntil = sha256.Sum256([]byte(token)), now.Add(controlTTL)
	return token, s.sessionUntil, 200
}

func (s *stepUp) active(now time.Time, token string, clear bool) time.Time {
	s.sessionMu.Lock()
	defer s.sessionMu.Unlock()
	if len(token) != 64 || !now.Before(s.sessionUntil) {
		return time.Time{}
	}
	sum := sha256.Sum256([]byte(token))
	if subtle.ConstantTimeCompare(s.session[:], sum[:]) != 1 {
		return time.Time{}
	}
	until := s.sessionUntil
	if clear {
		s.session, s.sessionUntil = [32]byte{}, time.Time{}
	}
	return until
}
