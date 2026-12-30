package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"strings"
	"testing"
)

func TestStage7ReleaseVersionAndMetadataConsistency(t *testing.T) {
	// 1. version.json must match AppVersion and carry valid 64-char SHA-256 hashes
	rawVer, err := os.ReadFile("version.json")
	if err != nil {
		t.Fatalf("failed reading version.json: %v", err)
	}
	var manifest struct {
		Version     string `json:"version"`
		DownloadURL string `json:"downloadUrl"`
		SHA256      string `json:"sha256"`
		ExeSHA256   string `json:"exeSha256"`
		Notes       string `json:"notes"`
	}
	if err := json.Unmarshal(rawVer, &manifest); err != nil {
		t.Fatalf("invalid version.json: %v", err)
	}
	if manifest.Version != AppVersion {
		t.Fatalf("version.json (%s) != AppVersion (%s)", manifest.Version, AppVersion)
	}
	if !IsAllowedUpdateURL(manifest.DownloadURL) {
		t.Fatalf("version.json downloadUrl rejected by pinned HTTPS policy: %s", manifest.DownloadURL)
	}
	if len(manifest.SHA256) != 64 || len(manifest.ExeSHA256) != 64 {
		t.Fatalf("version.json must include valid 64-char hex sha256 and exeSha256")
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

	// 3. SHA256SUMS.txt must agree with version.json and on-disk installers when present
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

	// Verify actual staged installer files match SHA256SUMS.txt if present locally
	for _, fname := range []string{"Lavisto-Agent-Setup.msi", "Lavisto-Agent-Setup.exe"} {
		if raw, err := os.ReadFile(fname); err == nil {
			h := sha256.Sum256(raw)
			actual := hex.EncodeToString(h[:])
			if actual != sumMap[fname] {
				t.Fatalf("on-disk %s SHA-256 (%s) does not match SHA256SUMS.txt (%s)", fname, actual, sumMap[fname])
			}
		}
	}
}
