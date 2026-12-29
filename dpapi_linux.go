//go:build !windows

package main

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

const gcmSecretPrefix = "v2:gcm:"

var (
	linuxKeyMu   sync.Mutex
	linuxKeyPath string
)

// setSecretKeyDir configures where the 0600 AES-256 master key lives (for non-Windows platforms/tests).
func setSecretKeyDir(dir string) {
	linuxKeyMu.Lock()
	defer linuxKeyMu.Unlock()
	if dir != "" {
		linuxKeyPath = filepath.Join(dir, ".master.key")
	}
}

func loadOrCreateMasterKey() ([]byte, error) {
	linuxKeyMu.Lock()
	defer linuxKeyMu.Unlock()

	p := linuxKeyPath
	if p == "" {
		base, err := os.UserConfigDir()
		if err != nil || base == "" {
			return nil, errors.New("cannot resolve user config directory for encryption key")
		}
		dir := filepath.Join(base, "LavistoDesktopAgent")
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return nil, err
		}
		p = filepath.Join(dir, ".master.key")
		linuxKeyPath = p
	}

	if raw, err := os.ReadFile(p); err == nil && len(raw) == 32 {
		return raw, nil
	}

	key := make([]byte, 32)
	if _, err := io.ReadFull(rand.Reader, key); err != nil {
		return nil, fmt.Errorf("failed to generate random master key: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return nil, err
	}
	if err := os.WriteFile(p, key, 0o600); err != nil {
		return nil, fmt.Errorf("failed to store master key: %w", err)
	}
	return key, nil
}

// protectSecret encrypts sensitive data using AES-256-GCM with a local 0600 master key.
func protectSecret(plain string) (string, error) {
	if plain == "" {
		return "", nil
	}
	key, err := loadOrCreateMasterKey()
	if err != nil {
		return "", err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return "", err
	}
	sealed := gcm.Seal(nonce, nonce, []byte(plain), nil)
	return gcmSecretPrefix + base64.StdEncoding.EncodeToString(sealed), nil
}

// unprotectSecret decrypts an AES-256-GCM protected blob back to plaintext.
func unprotectSecret(encoded string) (string, error) {
	if encoded == "" {
		return "", nil
	}
	if !strings.HasPrefix(encoded, gcmSecretPrefix) {
		return "", errors.New("unsupported or unencrypted secret format")
	}
	key, err := loadOrCreateMasterKey()
	if err != nil {
		return "", err
	}
	raw, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(encoded, gcmSecretPrefix))
	if err != nil {
		return "", err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	if len(raw) < gcm.NonceSize() {
		return "", errors.New("corrupted ciphertext")
	}
	nonce := raw[:gcm.NonceSize()]
	ciphertext := raw[gcm.NonceSize():]
	plain, err := gcm.Open(nil, nonce, ciphertext, nil)
	if err != nil {
		return "", err
	}
	return string(plain), nil
}
