//go:build windows

package main

import (
	"encoding/base64"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	modCrypt32              = windows.NewLazySystemDLL("crypt32.dll")
	procCryptProtectData    = modCrypt32.NewProc("CryptProtectData")
	procCryptUnprotectData  = modCrypt32.NewProc("CryptUnprotectData")
	procLocalFree           = modKernel32.NewProc("LocalFree")
)

type dataBlob struct {
	cbData uint32
	pbData *byte
}

func setSecretKeyDir(_ string) {}

// protectSecret encrypts sensitive data using Windows DPAPI tied to the current Windows user account.
func protectSecret(plain string) (string, error) {
	if plain == "" {
		return "", nil
	}
	inBytes := []byte(plain)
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
		return "", err
	}
	defer procLocalFree.Call(uintptr(unsafe.Pointer(outBlob.pbData)))
	enc := unsafe.Slice(outBlob.pbData, outBlob.cbData)
	out := make([]byte, len(enc))
	copy(out, enc)
	return base64.StdEncoding.EncodeToString(out), nil
}

// unprotectSecret decrypts a Windows DPAPI base64 blob back to plaintext.
func unprotectSecret(encoded string) (string, error) {
	if encoded == "" {
		return "", nil
	}
	raw, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil || len(raw) == 0 {
		return "", err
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
		return "", err
	}
	defer procLocalFree.Call(uintptr(unsafe.Pointer(outBlob.pbData)))
	dec := unsafe.Slice(outBlob.pbData, outBlob.cbData)
	return string(dec), nil
}
