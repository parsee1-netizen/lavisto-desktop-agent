package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	"strings"
)

// MaxLiveDataChannelJPEGBytes keeps raw JPEG frames safely under the 64 KiB
// WebRTC DataChannel SCTP limit after base64 expansion (~33%) + JSON envelope.
const MaxLiveDataChannelJPEGBytes = 44 * 1024

type languageInfo struct {
	Code string
	Name string
}

var supportedLiveLanguages = map[string]languageInfo{
	"auto":  {Code: "en-US", Name: "Auto-Detect (70+ Languages)"},
	"en-us": {Code: "en-US", Name: "English (US)"},
	"en-gb": {Code: "en-GB", Name: "English (UK)"},
	"fa-ir": {Code: "fa-IR", Name: "Persian (Farsi)"},
	"es-es": {Code: "es-ES", Name: "Spanish"},
	"es-mx": {Code: "es-MX", Name: "Spanish (Mexico)"},
	"fr-fr": {Code: "fr-FR", Name: "French"},
	"de-de": {Code: "de-DE", Name: "German"},
	"ar-xa": {Code: "ar-XA", Name: "Arabic"},
	"zh-cn": {Code: "zh-CN", Name: "Chinese (Mandarin)"},
	"ja-jp": {Code: "ja-JP", Name: "Japanese"},
	"ko-kr": {Code: "ko-KR", Name: "Korean"},
	"tr-tr": {Code: "tr-TR", Name: "Turkish"},
	"pt-br": {Code: "pt-BR", Name: "Portuguese (Brazil)"},
	"it-it": {Code: "it-IT", Name: "Italian"},
	"ru-ru": {Code: "ru-RU", Name: "Russian"},
	"hi-in": {Code: "hi-IN", Name: "Hindi"},
	"nl-nl": {Code: "nl-NL", Name: "Dutch"},
	"pl-pl": {Code: "pl-PL", Name: "Polish"},
	"uk-ua": {Code: "uk-UA", Name: "Ukrainian"},
	"vi-vn": {Code: "vi-VN", Name: "Vietnamese"},
	"id-id": {Code: "id-ID", Name: "Indonesian"},
}

// NormalizeLanguageConfig maps user language settings into a valid Gemini Live
// BCP-47 speech_config language code, display name, and auto-detect flag.
func NormalizeLanguageConfig(raw string) (speechLang string, displayName string, autoDetect bool) {
	k := strings.ToLower(strings.TrimSpace(raw))
	if k == "" || k == "auto" {
		return "en-US", "Auto-Detect (70+ Languages)", true
	}
	if info, ok := supportedLiveLanguages[k]; ok {
		return info.Code, info.Name, false
	}
	// Accept clean BCP-47 tags like xx-YY
	if len(k) == 5 && k[2] == '-' {
		p1, p2 := k[:2], k[3:]
		valid := true
		for _, r := range p1 + p2 {
			if r < 'a' || r > 'z' {
				valid = false
				break
			}
		}
		if valid {
			code := p1 + "-" + strings.ToUpper(p2)
			return code, code, false
		}
	}
	return "en-US", "Auto-Detect (70+ Languages)", true
}

// NormalizeVoiceSensitivity validates voice start-of-speech sensitivity.
func NormalizeVoiceSensitivity(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "high":
		return "high"
	case "low":
		return "low"
	default:
		return "balanced"
	}
}

// BuildMultilingualGuidance generates clear multilingual & live-translation instructions
// so Gemini Live switches languages naturally without awkward phrasing or latency.
func BuildMultilingualGuidance(lang, translateTarget string) string {
	_, name, auto := NormalizeLanguageConfig(lang)
	var sb strings.Builder
	if auto {
		sb.WriteString("\n\nMultilingual Voice Mode (Auto-Detect): Listen for whichever language the user speaks (English, Persian/Farsi, Arabic, Spanish, French, German, Turkish, Chinese, Japanese, Korean, Hindi, Russian, etc.) and immediately reply in that same language with natural native phrasing. Seamlessly follow mid-conversation language switches.")
	} else {
		sb.WriteString(fmt.Sprintf("\n\nPreferred Language (%s): Speak naturally and concisely in %s by default. If the user clearly switches to another language, reply smoothly in the language they just spoke.", name, name))
	}
	if t := strings.TrimSpace(translateTarget); t != "" {
		sb.WriteString(fmt.Sprintf("\n\nLIVE TRANSLATION MODE ACTIVE (%s): Whenever you hear speech in another language (from the user or their PC speakers), immediately translate it concisely and naturally into %s.", t, t))
	}
	return sb.String()
}

// BuildCameraVisionGuidance improves webcam object, text, and gesture recognition
// while preventing hallucination when the camera is off or unclear.
func BuildCameraVisionGuidance(proactive bool) string {
	base := "\n\nCamera & Visual Recognition: When the user holds an object, handwritten note, sketch, book, or screen up to the webcam, inspect fine details carefully and describe or answer accurately. Never guess or invent details if the image is blurry, dark, or out of frame — briefly ask them to hold it closer or steady."
	if proactive {
		base += " Proactive Vision is ON: If you clearly see the user wave at you, hold an object up to show you, or return to their desk after being away, greet them or comment briefly and naturally."
	}
	return base
}

func downscaleToRGBA(src image.Image, maxW int) *image.RGBA {
	sb := src.Bounds()
	sw, sh := sb.Dx(), sb.Dy()
	if sw <= 0 || sh <= 0 {
		return image.NewRGBA(image.Rect(0, 0, 1, 1))
	}
	dw, dh := sw, sh
	if sw > maxW && maxW > 0 {
		dw = maxW
		dh = max(1, (sh*maxW)/sw)
	}
	dst := image.NewRGBA(image.Rect(0, 0, dw, dh))
	for y := 0; y < dh; y++ {
		sy := sb.Min.Y + (y*sh)/dh
		for x := 0; x < dw; x++ {
			sx := sb.Min.X + (x*sw)/dw
			dst.Set(x, y, src.At(sx, sy))
		}
	}
	return dst
}

// FitJPEGForDataChannel ensures a base64-encoded JPEG fits strictly within maxRawBytes
// (default 44 KiB) so WebRTC DataChannel input.video.append frames never exceed the
// 64 KiB SCTP message cap, and returns a SHA-256 hash for change deduplication.
func FitJPEGForDataChannel(b64 string, maxRawBytes int) (string, int, string, error) {
	if maxRawBytes <= 0 {
		maxRawBytes = MaxLiveDataChannelJPEGBytes
	}
	raw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(b64))
	if err != nil || len(raw) == 0 {
		return "", 0, "", errors.New("invalid base64 JPEG frame")
	}
	sum := sha256.Sum256(raw)
	origHash := hex.EncodeToString(sum[:12]) // 24-hex-char compact change fingerprint
	if len(raw) <= maxRawBytes {
		return base64.StdEncoding.EncodeToString(raw), len(raw), origHash, nil
	}

	img, err := jpeg.Decode(bytes.NewReader(raw))
	if err != nil {
		return "", 0, "", fmt.Errorf("failed decoding screenshot JPEG: %w", err)
	}

	widths := []int{960, 768, 640, 512, 384}
	qualities := []int{70, 58, 48, 38}
	var best []byte
	for _, mw := range widths {
		scaled := downscaleToRGBA(img, mw)
		for _, q := range qualities {
			var buf bytes.Buffer
			if encErr := jpeg.Encode(&buf, scaled, &jpeg.Options{Quality: q}); encErr != nil {
				continue
			}
			best = buf.Bytes()
			if len(best) <= maxRawBytes {
				s2 := sha256.Sum256(best)
				return base64.StdEncoding.EncodeToString(best), len(best), hex.EncodeToString(s2[:12]), nil
			}
		}
	}
	if len(best) == 0 {
		return "", 0, "", errors.New("failed compressing JPEG frame for WebRTC DataChannel")
	}
	s2 := sha256.Sum256(best)
	return base64.StdEncoding.EncodeToString(best), len(best), hex.EncodeToString(s2[:12]), nil
}

// NormalizeTypedTextRunes normalizes line endings and truncates strictly by Unicode
// runes (never raw UTF-8 bytes) so Persian, Arabic, CJK, and emoji dictation is
// never cut in half or split mid-character.
func NormalizeTypedTextRunes(text string, maxRunes int) []rune {
	normalized := strings.ReplaceAll(text, "\r\n", "\n")
	normalized = strings.ReplaceAll(normalized, "\r", "\n")
	runes := []rune(normalized)
	if maxRunes > 0 && len(runes) > maxRunes {
		runes = runes[:maxRunes]
	}
	return runes
}
