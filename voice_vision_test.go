package main

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/color"
	"image/jpeg"
	"math/rand"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// =========================================================================
// STAGE 4: Voice & Vision — DataChannel Frame Budget, Screen Dedup,
// Multilingual Config, Voice Sensitivity & Camera Recognition
// =========================================================================

func encodeLargeNoisyJPEG(t *testing.T, w, h int) []byte {
	t.Helper()
	rng := rand.New(rand.NewSource(42))
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetRGBA(x, y, color.RGBA{
				R: uint8(rng.Intn(256)),
				G: uint8(rng.Intn(256)),
				B: uint8(rng.Intn(256)),
				A: 255,
			})
		}
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 92}); err != nil {
		t.Fatalf("jpeg.Encode failed: %v", err)
	}
	return buf.Bytes()
}

func TestStage4DataChannelJPEGCompressionAndScreenDedup(t *testing.T) {
	// 1. Large high-entropy desktop JPEG (>80 KiB) is safely compressed under 44 KiB for WebRTC DataChannel
	bigRaw := encodeLargeNoisyJPEG(t, 1280, 720)
	if len(bigRaw) <= MaxLiveDataChannelJPEGBytes {
		t.Fatalf("expected test noisy JPEG > %d bytes, got %d", MaxLiveDataChannelJPEGBytes, len(bigRaw))
	}
	bigB64 := base64.StdEncoding.EncodeToString(bigRaw)

	fittedB64, rawLen, hash1, err := FitJPEGForDataChannel(bigB64, MaxLiveDataChannelJPEGBytes)
	if err != nil {
		t.Fatalf("FitJPEGForDataChannel failed: %v", err)
	}
	if rawLen > MaxLiveDataChannelJPEGBytes {
		t.Fatalf("CRITICAL: compressed frame still exceeds %d-byte DataChannel budget: %d", MaxLiveDataChannelJPEGBytes, rawLen)
	}
	if hash1 == "" {
		t.Fatal("expected non-empty frame hash")
	}
	decoded, err := base64.StdEncoding.DecodeString(fittedB64)
	if err != nil {
		t.Fatalf("fitted base64 invalid: %v", err)
	}
	if _, err := jpeg.Decode(bytes.NewReader(decoded)); err != nil {
		t.Fatalf("fitted frame is not a valid JPEG: %v", err)
	}

	// 2. /api/desktop/screenshot?mode=live compresses large frames & deduplicates identical screens via lastHash
	host := newSpyHost(t)
	host.shotB64 = bigB64
	srv, handler, _ := newSpyTestServer(t, host)
	tok := srv.SessionToken()

	rr1 := doAuthReq(handler, http.MethodGet, "/api/desktop/screenshot?mode=live", tok, nil)
	if rr1.Code != http.StatusOK {
		t.Fatalf("expected 200 on live screenshot, got %d: %s", rr1.Code, rr1.Body.String())
	}
	var resp1 struct {
		Data      string `json:"data"`
		Bytes     int    `json:"bytes"`
		Hash      string `json:"hash"`
		Unchanged bool   `json:"unchanged"`
	}
	_ = json.Unmarshal(rr1.Body.Bytes(), &resp1)
	if resp1.Data == "" || resp1.Unchanged || resp1.Hash == "" || resp1.Bytes > MaxLiveDataChannelJPEGBytes {
		t.Fatalf("unexpected live screenshot response: bytes=%d hash=%q unchanged=%v", resp1.Bytes, resp1.Hash, resp1.Unchanged)
	}

	// Second call with same lastHash returns unchanged:true without redundant image bytes
	rr2 := doAuthReq(handler, http.MethodGet, "/api/desktop/screenshot?mode=live&lastHash="+resp1.Hash, tok, nil)
	if rr2.Code != http.StatusOK {
		t.Fatalf("expected 200 on dedup screenshot, got %d", rr2.Code)
	}
	var resp2 struct {
		Data      string `json:"data"`
		Hash      string `json:"hash"`
		Unchanged bool   `json:"unchanged"`
	}
	_ = json.Unmarshal(rr2.Body.Bytes(), &resp2)
	if !resp2.Unchanged || resp2.Data != "" || resp2.Hash != resp1.Hash {
		t.Fatalf("expected unchanged:true with empty data on duplicate frame, got %+v", resp2)
	}

	// Privacy Pause still blocks mode=live screenshots (403)
	doAuthReq(handler, http.MethodPost, "/api/privacy", tok, map[string]any{"privacyPaused": true})
	if rr3 := doAuthReq(handler, http.MethodGet, "/api/desktop/screenshot?mode=live", tok, nil); rr3.Code != http.StatusForbidden {
		t.Fatalf("expected 403 on live screenshot during Privacy Pause, got %d", rr3.Code)
	}
}

func TestStage4MultilingualVoiceSensitivityAndCameraGuidance(t *testing.T) {
	// 1. Language & sensitivity normalization
	if code, _, auto := NormalizeLanguageConfig("auto"); code != "en-US" || !auto {
		t.Fatalf("unexpected auto language config: code=%q auto=%v", code, auto)
	}
	if code, name, auto := NormalizeLanguageConfig("fa-IR"); code != "fa-IR" || auto || !strings.Contains(name, "Persian") {
		t.Fatalf("unexpected fa-IR config: code=%q name=%q auto=%v", code, name, auto)
	}
	if code, _, auto := NormalizeLanguageConfig("pt-pt"); code != "pt-PT" || auto {
		t.Fatalf("expected valid custom BCP-47 pt-PT, got %q auto=%v", code, auto)
	}
	if NormalizeVoiceSensitivity("HIGH") != "high" || NormalizeVoiceSensitivity("LOW") != "low" || NormalizeVoiceSensitivity("other") != "balanced" {
		t.Fatal("NormalizeVoiceSensitivity failed")
	}

	// 2. End-to-end /api/live/session payload verification for multilingual + VAD sensitivity + camera guidance
	var lastCreate map[string]any
	mockGemini := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/v1beta/interactions":
			_ = json.NewDecoder(r.Body).Decode(&lastCreate)
			_, _ = w.Write([]byte(`{"id":"int_stage4_voice_01"}`))
		case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/auth_tokens"):
			_, _ = w.Write([]byte(`{"auth_token":"auth_tokens/stage4_tok"}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer mockGemini.Close()

	srv, handler, _ := newSpyTestServer(t, newSpyHost(t))
	srv.geminiBaseURL = mockGemini.URL
	srv.http = mockGemini.Client()
	tok := srv.SessionToken()

	doAuthReq(handler, http.MethodPost, "/api/config", tok, map[string]any{
		"apiKey":           "AIzaSyStage4VoiceKey123456",
		"language":         "fa-IR",
		"voiceSensitivity": "high",
	})
	if rr := doAuthReq(handler, http.MethodPost, "/api/live/session", tok, nil); rr.Code != http.StatusOK {
		t.Fatalf("expected 200 creating live session, got %d: %s", rr.Code, rr.Body.String())
	}
	genCfg, _ := lastCreate["generation_config"].(map[string]any)
	speechArr, _ := genCfg["speech_config"].([]any)
	if len(speechArr) != 1 || speechArr[0].(map[string]any)["language"] != "fa-IR" {
		t.Fatalf("expected speech_config language=fa-IR, got %+v", speechArr)
	}
	audioCfg, _ := genCfg["audio_config"].(map[string]any)
	if audioCfg == nil || audioCfg["start_of_speech_sensitivity"] != "high" {
		t.Fatalf("expected audio_config.start_of_speech_sensitivity=high, got %+v", audioCfg)
	}
	sysInstr, _ := lastCreate["system_instruction"].(string)
	if !strings.Contains(sysInstr, "Camera & Visual Recognition") || !strings.Contains(sysInstr, "Persian") {
		t.Fatal("expected camera recognition and Persian language guidance in system_instruction")
	}

	// Switching to auto + balanced omits audio_config and uses Auto-Detect multilingual mode
	doAuthReq(handler, http.MethodPost, "/api/config", tok, map[string]any{
		"language":         "auto",
		"voiceSensitivity": "balanced",
	})
	if rr := doAuthReq(handler, http.MethodPost, "/api/live/session", tok, nil); rr.Code != http.StatusOK {
		t.Fatalf("expected 200 on auto/balanced live session, got %d", rr.Code)
	}
	genCfg2, _ := lastCreate["generation_config"].(map[string]any)
	if _, hasAudioCfg := genCfg2["audio_config"]; hasAudioCfg {
		t.Fatalf("expected balanced voiceSensitivity to omit audio_config, got %+v", genCfg2["audio_config"])
	}
	sysInstr2, _ := lastCreate["system_instruction"].(string)
	if !strings.Contains(sysInstr2, "Auto-Detect") {
		t.Fatal("expected Auto-Detect multilingual guidance in system_instruction")
	}

	// 3. UI HTML exposes Auto-Detect language and Voice Sensitivity selector
	uiRR := doAuthReq(handler, http.MethodGet, "/", "", nil)
	for _, needle := range []string{`id="select-voice-sensitivity"`, `value="auto"`, `value="fa-IR"`, `value="ko-KR"`} {
		if !strings.Contains(uiRR.Body.String(), needle) {
			t.Fatalf("expected UI HTML to contain %s", needle)
		}
	}
}
