package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

func main() {
	if len(os.Args) < 2 {
		usage()
		os.Exit(2)
	}
	var err error
	switch os.Args[1] {
	case "keygen":
		err = cmdKeygen(os.Args[2:])
	case "pubkey":
		err = cmdPubkey(os.Args[2:])
	case "sign-manifest":
		err = cmdSignManifest(os.Args[2:])
	case "verify-manifest":
		err = cmdVerifyManifest(os.Args[2:])
	case "issue-license":
		err = cmdIssueLicense(os.Args[2:])
	default:
		usage()
		os.Exit(2)
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		os.Exit(1)
	}
}

func usage() {
	fmt.Fprintln(os.Stderr, `Lavisto Release & License Signing Tool (Ed25519)

Usage:
  go run ./tools/release-sign keygen -out <private-key-file> [-force]
  go run ./tools/release-sign pubkey (-key-file <file> | -key-env <ENV>)
  go run ./tools/release-sign sign-manifest -manifest version.json (-key-file <file> | -key-env <ENV>) [-expected-pubkey <b64>]
  go run ./tools/release-sign verify-manifest -manifest version.json -pubkey <b64>
  go run ./tools/release-sign issue-license -tier <pro|team|free> -account <ALNUM> [-expires YYYYMMDD] (-key-file <file> | -key-env <ENV>)`)
}

func loadPrivateKey(keyFile, keyEnv string) (ed25519.PrivateKey, error) {
	var rawB64 string
	if strings.TrimSpace(keyEnv) != "" {
		rawB64 = strings.TrimSpace(os.Getenv(strings.TrimSpace(keyEnv)))
	}
	if rawB64 == "" && strings.TrimSpace(keyFile) != "" {
		b, err := os.ReadFile(strings.TrimSpace(keyFile))
		if err != nil {
			return nil, fmt.Errorf("read private key file: %w", err)
		}
		rawB64 = strings.TrimSpace(string(b))
	}
	if rawB64 == "" {
		return nil, errors.New("no Ed25519 private key provided (set -key-file or -key-env)")
	}
	decoded, err := base64.StdEncoding.DecodeString(rawB64)
	if err != nil {
		return nil, fmt.Errorf("decode base64 private key: %w", err)
	}
	switch len(decoded) {
	case ed25519.SeedSize:
		return ed25519.NewKeyFromSeed(decoded), nil
	case ed25519.PrivateKeySize:
		return ed25519.PrivateKey(decoded), nil
	default:
		return nil, fmt.Errorf("invalid Ed25519 private key length %d (expected 32-byte seed or 64-byte key)", len(decoded))
	}
}

func cmdKeygen(args []string) error {
	fs := flag.NewFlagSet("keygen", flag.ContinueOnError)
	outPath := fs.String("out", "", "path to write base64-encoded private key (mode 0600, keep OUTSIDE git)")
	force := fs.Bool("force", false, "overwrite existing private key file")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if strings.TrimSpace(*outPath) == "" {
		return errors.New("-out is required")
	}
	cleanOut := filepath.Clean(*outPath)
	if !*force {
		if _, err := os.Stat(cleanOut); err == nil {
			return fmt.Errorf("key file already exists at %s (pass -force to overwrite)", cleanOut)
		}
	}
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(cleanOut), 0o700); err != nil {
		return err
	}
	privB64 := base64.StdEncoding.EncodeToString(priv) + "\n"
	if err := os.WriteFile(cleanOut, []byte(privB64), 0o600); err != nil {
		return err
	}
	fmt.Println(base64.StdEncoding.EncodeToString(pub))
	return nil
}

func cmdPubkey(args []string) error {
	fs := flag.NewFlagSet("pubkey", flag.ContinueOnError)
	keyFile := fs.String("key-file", "", "path to private key file")
	keyEnv := fs.String("key-env", "", "env var containing base64 private key")
	if err := fs.Parse(args); err != nil {
		return err
	}
	priv, err := loadPrivateKey(*keyFile, *keyEnv)
	if err != nil {
		return err
	}
	pub := priv.Public().(ed25519.PublicKey)
	fmt.Println(base64.StdEncoding.EncodeToString(pub))
	return nil
}

func manifestSigningMessage(version, downloadURL, sha256Hex string) ([]byte, error) {
	v := strings.TrimSpace(version)
	dl := strings.TrimSpace(downloadURL)
	h := strings.ToLower(strings.TrimSpace(sha256Hex))
	if v == "" || dl == "" {
		return nil, errors.New("manifest must have non-empty version and downloadUrl")
	}
	if len(h) != 64 {
		return nil, errors.New("manifest sha256 must be a 64-character hex string")
	}
	if _, err := hex.DecodeString(h); err != nil {
		return nil, errors.New("manifest sha256 must be valid hex")
	}
	return []byte(fmt.Sprintf("%s|%s|%s", v, dl, h)), nil
}

func cmdSignManifest(args []string) error {
	fs := flag.NewFlagSet("sign-manifest", flag.ContinueOnError)
	manifestPath := fs.String("manifest", "version.json", "path to version.json")
	keyFile := fs.String("key-file", "", "path to Ed25519 update private key file")
	keyEnv := fs.String("key-env", "LAVISTO_UPDATE_PRIVATE_KEY_B64", "env var holding base64 Ed25519 update private key")
	expectedPub := fs.String("expected-pubkey", "", "optional base64 public key that the private key must match")
	if err := fs.Parse(args); err != nil {
		return err
	}
	priv, err := loadPrivateKey(*keyFile, *keyEnv)
	if err != nil {
		return err
	}
	pub := priv.Public().(ed25519.PublicKey)
	pubB64 := base64.StdEncoding.EncodeToString(pub)
	if exp := strings.TrimSpace(*expectedPub); exp != "" && exp != pubB64 {
		return fmt.Errorf("private key public component (%s) does not match expected embedded public key (%s)", pubB64, exp)
	}

	raw, err := os.ReadFile(*manifestPath)
	if err != nil {
		return err
	}
	var doc map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil {
		return fmt.Errorf("parse manifest JSON: %w", err)
	}
	ver, _ := doc["version"].(string)
	dl, _ := doc["downloadUrl"].(string)
	sha, _ := doc["sha256"].(string)
	msg, err := manifestSigningMessage(ver, dl, sha)
	if err != nil {
		return err
	}
	sig := ed25519.Sign(priv, msg)
	sigB64 := base64.StdEncoding.EncodeToString(sig)
	if !ed25519.Verify(pub, msg, sig) {
		return errors.New("internal verification failed after signing")
	}

	doc["signature"] = sigB64
	out, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return err
	}
	out = append(out, '\n')
	tmp := *manifestPath + ".tmp"
	if err := os.WriteFile(tmp, out, 0o644); err != nil {
		return err
	}
	if err := os.Rename(tmp, *manifestPath); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	fmt.Printf("Signed %s (version=%s, pubkey=%s)\n", *manifestPath, ver, pubB64)
	return nil
}

func cmdVerifyManifest(args []string) error {
	fs := flag.NewFlagSet("verify-manifest", flag.ContinueOnError)
	manifestPath := fs.String("manifest", "version.json", "path to version.json")
	pubKeyB64 := fs.String("pubkey", "", "base64-encoded Ed25519 public key")
	if err := fs.Parse(args); err != nil {
		return err
	}
	pubBytes, err := base64.StdEncoding.DecodeString(strings.TrimSpace(*pubKeyB64))
	if err != nil || len(pubBytes) != ed25519.PublicKeySize {
		return errors.New("invalid -pubkey base64 Ed25519 public key")
	}
	raw, err := os.ReadFile(*manifestPath)
	if err != nil {
		return err
	}
	var m struct {
		Version     string `json:"version"`
		DownloadURL string `json:"downloadUrl"`
		SHA256      string `json:"sha256"`
		Signature   string `json:"signature"`
	}
	if err := json.Unmarshal(raw, &m); err != nil {
		return err
	}
	msg, err := manifestSigningMessage(m.Version, m.DownloadURL, m.SHA256)
	if err != nil {
		return err
	}
	sigBytes, err := base64.StdEncoding.DecodeString(strings.TrimSpace(m.Signature))
	if err != nil || len(sigBytes) != ed25519.SignatureSize {
		return errors.New("missing or invalid base64 signature in manifest")
	}
	if !ed25519.Verify(ed25519.PublicKey(pubBytes), msg, sigBytes) {
		return errors.New("manifest Ed25519 signature verification failed")
	}
	fmt.Printf("Verified %s (version=%s)\n", *manifestPath, m.Version)
	return nil
}

func cmdIssueLicense(args []string) error {
	fs := flag.NewFlagSet("issue-license", flag.ContinueOnError)
	tier := fs.String("tier", "pro", "subscription tier: pro, team, or free")
	account := fs.String("account", "", "alphanumeric account ID (6-24 chars)")
	expires := fs.String("expires", "", "optional expiration date YYYYMMDD")
	keyFile := fs.String("key-file", "", "path to Ed25519 license private key file")
	keyEnv := fs.String("key-env", "LAVISTO_LICENSE_PRIVATE_KEY_B64", "env var holding base64 Ed25519 license private key")
	if err := fs.Parse(args); err != nil {
		return err
	}
	t := strings.ToUpper(strings.TrimSpace(*tier))
	if t != "PRO" && t != "TEAM" && t != "FREE" {
		return errors.New("-tier must be pro, team, or free")
	}
	acct := strings.ToUpper(strings.TrimSpace(*account))
	if len(acct) < 6 || len(acct) > 24 {
		return errors.New("-account must be 6-24 alphanumeric characters")
	}
	for i := 0; i < len(acct); i++ {
		c := acct[i]
		if !((c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9')) {
			return errors.New("-account must contain only A-Z and 0-9")
		}
	}
	payload := fmt.Sprintf("LAVISTO-%s-%s", t, acct)
	if exp := strings.TrimSpace(*expires); exp != "" {
		if _, err := time.Parse("20060102", exp); err != nil {
			return errors.New("-expires must be in YYYYMMDD format")
		}
		payload += "-" + exp
	}
	priv, err := loadPrivateKey(*keyFile, *keyEnv)
	if err != nil {
		return err
	}
	sig := ed25519.Sign(priv, []byte(payload))
	fmt.Printf("%s-%s\n", payload, strings.ToUpper(hex.EncodeToString(sig)))
	return nil
}
