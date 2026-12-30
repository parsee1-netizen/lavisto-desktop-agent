//go:build windows

package main

import (
	"encoding/base64"
	"errors"
	"fmt"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	modCrypt32             = windows.NewLazySystemDLL("crypt32.dll")
	procCryptProtectData   = modCrypt32.NewProc("CryptProtectData")
	procCryptUnprotectData = modCrypt32.NewProc("CryptUnprotectData")
	procLocalFree          = modKernel32.NewProc("LocalFree")
)

type dataBlob struct {
	cbData uint32
	pbData *byte
}

// protectSecret encrypts sensitive data using Windows DPAPI (CryptProtectData)
// bound to the current Windows user account. Base64 is used solely to serialize
// the binary DPAPI ciphertext blob for JSON storage, never as encryption.
func protectSecret(plain string) (string, error) {
	if plain == "" {
		return "", nil
	}
	inBytes := []byte(plain)
	defer clear(inBytes)

	inBlob := dataBlob{cbData: uint32(len(inBytes)), pbData: &inBytes[0]}
	var outBlob dataBlob
	const cryptProtectUIForbidden = 0x1
	r, _, err := procCryptProtectData.Call(
		uintptr(unsafe.Pointer(&inBlob)),
		0, 0, 0, 0,
		cryptProtectUIForbidden,
		uintptr(unsafe.Pointer(&outBlob)),
	)
	if r == 0 {
		return "", fmt.Errorf("windows DPAPI CryptProtectData failed: %w", err)
	}
	if outBlob.pbData == nil || outBlob.cbData == 0 {
		if outBlob.pbData != nil {
			_, _, _ = procLocalFree.Call(uintptr(unsafe.Pointer(outBlob.pbData)))
		}
		return "", errors.New("windows DPAPI returned empty ciphertext")
	}
	defer procLocalFree.Call(uintptr(unsafe.Pointer(outBlob.pbData)))

	enc := unsafe.Slice(outBlob.pbData, outBlob.cbData)
	out := make([]byte, len(enc))
	copy(out, enc)
	return base64.StdEncoding.EncodeToString(out), nil
}

// unprotectSecret decrypts a Windows DPAPI ciphertext blob (encoded as Base64
// for JSON transport) back to plaintext. Plain Base64 strings that are not valid
// DPAPI blobs are rejected by CryptUnprotectData.
func unprotectSecret(encoded string) (string, error) {
	if encoded == "" {
		return "", nil
	}
	raw, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		return "", errors.New("invalid encrypted secret encoding")
	}
	if len(raw) == 0 {
		return "", errors.New("empty encrypted secret payload")
	}
	inBlob := dataBlob{cbData: uint32(len(raw)), pbData: &raw[0]}
	var outBlob dataBlob
	const cryptProtectUIForbidden = 0x1
	r, _, err := procCryptUnprotectData.Call(
		uintptr(unsafe.Pointer(&inBlob)),
		0, 0, 0, 0,
		cryptProtectUIForbidden,
		uintptr(unsafe.Pointer(&outBlob)),
	)
	if r == 0 {
		return "", fmt.Errorf("windows DPAPI CryptUnprotectData failed: %w", err)
	}
	if outBlob.pbData == nil {
		return "", errors.New("windows DPAPI returned empty plaintext buffer")
	}
	defer procLocalFree.Call(uintptr(unsafe.Pointer(outBlob.pbData)))

	dec := unsafe.Slice(outBlob.pbData, outBlob.cbData)
	defer clear(dec)
	return string(dec), nil
}
