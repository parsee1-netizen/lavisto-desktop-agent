//go:build !windows

package main

// protectSecret fails securely on non-Windows operating systems where Windows
// DPAPI is unavailable. Lavisto never falls back to plaintext, Base64 encoding,
// or an unprotected local key file next to config.json.
func protectSecret(plain string) (string, error) {
	if plain == "" {
		return "", nil
	}
	return "", ErrUnsupportedSecretStorage
}

// unprotectSecret fails securely on non-Windows operating systems where Windows
// DPAPI is unavailable.
func unprotectSecret(encoded string) (string, error) {
	if encoded == "" {
		return "", nil
	}
	return "", ErrUnsupportedSecretStorage
}
