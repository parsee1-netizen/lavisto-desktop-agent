package main

import (
	"net/http"
	"strings"
	"testing"
)

// =========================================================================
// STAGE 3: Desktop Experience — Multi-Monitor Bounds, Window Snapping & Startup
// =========================================================================

func TestStage3WindowGeometryAndMultiMonitorClamping(t *testing.T) {
	primary := WorkArea{Left: 0, Top: 0, Right: 1920, Bottom: 1040}

	// 1. Disconnected secondary monitor coordinates (e.g. X=3400, Y=1200) must clamp cleanly inside primary monitor
	offscreen := ClampWindowToWorkArea(WindowRect{X: 3400, Y: 1200, Width: 370, Height: 576}, primary)
	if offscreen.X < primary.Left || offscreen.X+offscreen.Width > primary.Right ||
		offscreen.Y < primary.Top || offscreen.Y+offscreen.Height > primary.Bottom {
		t.Fatalf("off-screen floating window was not clamped inside work area: %+v", offscreen)
	}

	// 2. Left-hand secondary monitor with negative X coordinates is preserved cleanly
	leftMonitor := WorkArea{Left: -1920, Top: 0, Right: 0, Bottom: 1040}
	snappedLeft := ComputeSnapRect("floating", leftMonitor, "bottom-left")
	if snappedLeft.X != leftMonitor.Left+20 || snappedLeft.Y != leftMonitor.Bottom-576-20 {
		t.Fatalf("unexpected bottom-left snap on negative-X monitor: %+v", snappedLeft)
	}

	// 3. All snap corners stay strictly within work area bounds
	for _, corner := range []string{"top-left", "top-right", "bottom-left", "bottom-right", "center", "reset"} {
		if _, err := ValidateSnapCorner(corner); err != nil {
			t.Fatalf("expected valid snap corner %q, got %v", corner, err)
		}
		for _, mode := range []string{"mini", "floating", "docked", "studio"} {
			r := ComputeSnapRect(mode, primary, corner)
			if r.X < primary.Left || r.Y < primary.Top || r.X+r.Width > primary.Right || r.Y+r.Height > primary.Bottom {
				t.Fatalf("mode=%s corner=%s escaped work area: %+v", mode, corner, r)
			}
		}
	}
	if _, err := ValidateSnapCorner("invalid-corner"); err == nil {
		t.Fatal("expected invalid snap corner to fail validation")
	}

	// 4. Saved floating position is restored when present, and clamped if monitor shrank
	restored := ComputeWindowRect("floating", primary, "bottom-right", 420, 180, true)
	if restored.X != 420 || restored.Y != 180 {
		t.Fatalf("expected saved floating position (420, 180), got (%d, %d)", restored.X, restored.Y)
	}
	shrunk := WorkArea{Left: 0, Top: 0, Right: 800, Bottom: 600}
	clampedRestored := ComputeWindowRect("floating", shrunk, "bottom-right", 1500, 900, true)
	if clampedRestored.X+clampedRestored.Width > shrunk.Right || clampedRestored.Y+clampedRestored.Height > shrunk.Bottom {
		t.Fatalf("saved position failed to clamp onto smaller display: %+v", clampedRestored)
	}

	// 5. Small display clamps studio mode cleanly without overflowing
	smallStudio := ComputeWindowRect("studio", shrunk, "center", 0, 0, false)
	if smallStudio.Width > shrunk.Width() || smallStudio.Height > shrunk.Height() {
		t.Fatalf("studio window overflowed small display: %+v", smallStudio)
	}

	// 6. Mode normalization
	if NormalizeWindowMode("MINI") != "mini" || NormalizeWindowMode("unknown") != "floating" {
		t.Fatal("NormalizeWindowMode did not normalize as expected")
	}
}

func TestStage3StartupFlagsAndWindowSnapAPI(t *testing.T) {
	// 1. CLI startup flags & config StartMinimized precedence
	if ShouldStartMinimized(nil, AppConfig{StartMinimized: false}) {
		t.Fatal("expected visible startup by default")
	}
	if !ShouldStartMinimized([]string{"--minimized"}, AppConfig{StartMinimized: false}) {
		t.Fatal("expected --minimized to start in tray")
	}
	if !ShouldStartMinimized([]string{"--background"}, AppConfig{StartMinimized: false}) {
		t.Fatal("expected --background to start in tray")
	}
	if !ShouldStartMinimized(nil, AppConfig{StartMinimized: true}) {
		t.Fatal("expected StartMinimized config to start in tray")
	}
	if ShouldStartMinimized([]string{"--show"}, AppConfig{StartMinimized: true}) {
		t.Fatal("expected --show flag to override StartMinimized config")
	}

	// 2. /api/window/snap requires auth, validates corner, persists SnapCorner, and clears custom drag coords
	host := newSpyHost(t)
	srv, handler, _ := newSpyTestServer(t, host)
	tok := srv.SessionToken()

	_ = srv.store.Update(func(c *AppConfig) {
		c.FloatingX = 500
		c.FloatingY = 250
		c.HasFloatingPos = true
	})

	if rr := doRawReq(handler, http.MethodPost, "/api/window/snap", "", "application/json", []byte(`{"corner":"top-left"}`)); rr.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 without token on /api/window/snap, got %d", rr.Code)
	}
	if rr := doAuthReq(handler, http.MethodPost, "/api/window/snap", tok, map[string]string{"corner": "nowhere"}); rr.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 on invalid snap corner, got %d", rr.Code)
	}
	if rr := doAuthReq(handler, http.MethodPost, "/api/window/snap", tok, map[string]string{"corner": "top-left"}); rr.Code != http.StatusOK {
		t.Fatalf("expected 200 on valid snap corner, got %d: %s", rr.Code, rr.Body.String())
	}
	cfg := srv.store.Get()
	if cfg.SnapCorner != "top-left" || cfg.HasFloatingPos {
		t.Fatalf("expected SnapCorner=top-left and HasFloatingPos=false after snap, got %+v", cfg)
	}

	// 3. startMinimized persists via POST /api/config
	if rr := doAuthReq(handler, http.MethodPost, "/api/config", tok, map[string]any{"startMinimized": true}); rr.Code != http.StatusOK {
		t.Fatalf("expected 200 updating startMinimized, got %d", rr.Code)
	}
	if !srv.store.Get().StartMinimized {
		t.Fatal("expected StartMinimized=true after config update")
	}

	// 4. Served UI HTML includes Quick Companion Snap row and Start Minimized toggle
	uiRR := doAuthReq(handler, http.MethodGet, "/", "", nil)
	body := uiRR.Body.String()
	for _, needle := range []string{`id="snap-corner-row"`, `id="toggle-start-minimized"`, `data-snap="top-left"`, `data-snap="bottom-right"`} {
		if !strings.Contains(body, needle) {
			t.Fatalf("expected UI HTML to contain %s", needle)
		}
	}
}
