package main

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestStage7ReleaseVersionAndMetadataConsistency(t *testing.T) {
	// 0. Embedded compile-time Ed25519 public keys MUST be configured and valid 32-byte keys
	for label, pubB64 := range map[string]string{
		"releaseManifestPubKeyB64": releaseManifestPubKeyB64,
		"licenseVerifyPubKeyB64":   licenseVerifyPubKeyB64,
	} {
		rawPub, err := base64.StdEncoding.DecodeString(strings.TrimSpace(pubB64))
		if err != nil || len(rawPub) != ed25519.PublicKeySize {
			t.Fatalf("%s must be a valid 32-byte base64 Ed25519 public key (got %q)", label, pubB64)
		}
	}

	// 1. version.json must match AppVersion, point to GitHub Releases, carry valid 64-char SHA-256 hashes,
	//    and carry a valid Ed25519 signature verified by the embedded releaseManifestPubKeyB64!
	rawVer, err := os.ReadFile("version.json")
	if err != nil {
		t.Fatalf("failed reading version.json: %v", err)
	}
	var manifest struct {
		Version     string `json:"version"`
		DownloadURL string `json:"downloadUrl"`
		SHA256      string `json:"sha256"`
		ExeSHA256   string `json:"exeSha256"`
		Signature   string `json:"signature"`
		Notes       string `json:"notes"`
	}
	if err := json.Unmarshal(rawVer, &manifest); err != nil {
		t.Fatalf("invalid version.json: %v", err)
	}
	if manifest.Version != AppVersion {
		t.Fatalf("version.json (%s) != AppVersion (%s)", manifest.Version, AppVersion)
	}
	expectedReleasePrefix := "https://github.com/" + githubRepo + "/releases/download/v" + AppVersion + "/"
	if !strings.HasPrefix(manifest.DownloadURL, expectedReleasePrefix) {
		t.Fatalf("version.json downloadUrl (%s) should point to GitHub Releases (%s...)", manifest.DownloadURL, expectedReleasePrefix)
	}
	if !IsAllowedUpdateURL(manifest.DownloadURL) {
		t.Fatalf("version.json downloadUrl rejected by pinned HTTPS policy: %s", manifest.DownloadURL)
	}
	// Verify GitHub Releases 2-hop redirect chain (releases/latest -> releases/download/vX -> objects.githubusercontent.com)
	hop0, _ := http.NewRequest(http.MethodGet, installerRawURL, nil)
	hop1, _ := http.NewRequest(http.MethodGet, manifest.DownloadURL, nil)
	if !IsAllowedUpdateRedirectURL(manifest.DownloadURL, []*http.Request{hop0}) {
		t.Fatalf("expected GitHub Releases redirect to %s to be allowed", manifest.DownloadURL)
	}
	if !IsAllowedUpdateRedirectURL("https://objects.githubusercontent.com/github-production-release-asset/123", []*http.Request{hop0, hop1}) {
		t.Fatal("expected GitHub Releases asset CDN redirect to be allowed")
	}
	if len(manifest.SHA256) != 64 || len(manifest.ExeSHA256) != 64 {
		t.Fatalf("version.json must include valid 64-char hex sha256 and exeSha256")
	}
	if err := VerifyUpdateManifestSignature(manifest.Version, manifest.DownloadURL, manifest.SHA256, manifest.Signature, releaseManifestPubKeyB64); err != nil {
		t.Fatalf("version.json Ed25519 signature failed verification against embedded releaseManifestPubKeyB64: %v", err)
	}

	// 2. Windows resource, manifest, installers, and UI HTML must all match AppVersion
	commaVer := strings.ReplaceAll(AppVersion, ".", ",") + ",0"
	checks := []struct {
		file     string
		expected string
	}{
		{"web/index.html", "Lavisto Desktop Agent v" + AppVersion},
		{"resource.rc", "FILEVERSION     " + commaVer},
		{"resource.rc", `VALUE "ProductVersion",   "` + AppVersion + `"`},
		{"lavisto.manifest", `version="` + AppVersion + `.0"`},
		{"installer/LavistoSetup.wxs", `Version="` + AppVersion + `"`},
		{"installer/LavistoSetup.nsi", `!define APP_VERSION "` + AppVersion + `"`},
		{"installer/LavistoSetup.nsi", `VIProductVersion "` + AppVersion + `.0"`},
		{"CHANGELOG.md", "## [" + AppVersion + "]"},
		{"SECURITY.md", "Lavisto Desktop Agent"},
	}
	for _, c := range checks {
		data, err := os.ReadFile(c.file)
		if err != nil {
			t.Fatalf("failed reading %s: %v", c.file, err)
		}
		if !strings.Contains(string(data), c.expected) {
			t.Fatalf("%s missing expected release token %q", c.file, c.expected)
		}
	}

	// 3. SHA256SUMS.txt must agree with version.json and dist/ installers when present locally
	rawSums, err := os.ReadFile("SHA256SUMS.txt")
	if err != nil {
		t.Fatalf("failed reading SHA256SUMS.txt: %v", err)
	}
	sumMap := map[string]string{}
	for _, line := range strings.Split(strings.TrimSpace(string(rawSums)), "\n") {
		fields := strings.Fields(line)
		if len(fields) == 2 {
			sumMap[fields[1]] = strings.ToLower(fields[0])
		}
	}
	if sumMap["Lavisto-Agent-Setup.msi"] != strings.ToLower(manifest.SHA256) {
		t.Fatalf("SHA256SUMS.txt MSI hash (%s) != version.json sha256 (%s)", sumMap["Lavisto-Agent-Setup.msi"], manifest.SHA256)
	}
	if sumMap["Lavisto-Agent-Setup.exe"] != strings.ToLower(manifest.ExeSHA256) {
		t.Fatalf("SHA256SUMS.txt EXE hash (%s) != version.json exeSha256 (%s)", sumMap["Lavisto-Agent-Setup.exe"], manifest.ExeSHA256)
	}

	// Verify actual staged dist/ installer files match SHA256SUMS.txt if present locally,
	// and verify duplicate root-level installers do not exist.
	for _, fname := range []string{"Lavisto-Agent-Setup.msi", "Lavisto-Agent-Setup.exe"} {
		if _, err := os.Stat(fname); err == nil {
			t.Fatalf("duplicate root-level installer %s should not exist (installers belong in dist/ and GitHub Releases)", fname)
		}
		if raw, err := os.ReadFile(filepath.Join("dist", fname)); err == nil {
			h := sha256.Sum256(raw)
			actual := hex.EncodeToString(h[:])
			if actual != sumMap[fname] {
				t.Fatalf("on-disk dist/%s SHA-256 (%s) does not match SHA256SUMS.txt (%s)", fname, actual, sumMap[fname])
			}
		}
	}

	// 4. .gitignore must exclude dist/, installers, and private key/cert files
	gitignoreRaw, err := os.ReadFile(".gitignore")
	if err != nil {
		t.Fatalf("failed reading .gitignore: %v", err)
	}
	gi := string(gitignoreRaw)
	for _, required := range []string{"dist/", "Lavisto-Agent-Setup.msi", "Lavisto-Agent-Setup.exe", "*.key", "*.pfx"} {
		if !strings.Contains(gi, required) {
			t.Fatalf(".gitignore missing required entry %q", required)
		}
	}
}
