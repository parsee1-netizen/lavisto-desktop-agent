package main

import (
	"context"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"time"
)

func main() {
	store := NewConfigStore()
	assistant := NewAssistantStore(store.Dir())
	workflows := NewWorkflowStore(store.Dir())
	routines := NewRoutineStore(store.Dir())
	usage := NewUsageStore(store.Dir())
	host := newPlatformHost(store)
	if host == nil {
		return
	}
	host.SetStartMinimized(ShouldStartMinimized(os.Args[1:], store.Get()))

	// Bind exclusively to IPv4 loopback 127.0.0.1 on an ephemeral port.
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		log.Fatalf("Failed to bind exclusively to 127.0.0.1: %v", err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	expectedHost := fmt.Sprintf("127.0.0.1:%d", port)
	expectedOrigin := fmt.Sprintf("http://%s", expectedHost)
	appURL := expectedOrigin + "/"

	srv, err := NewServer(store, assistant, workflows, routines, usage, host, expectedHost, expectedOrigin)
	if err != nil {
		log.Fatalf("Failed to initialize secure API server: %v", err)
	}
	host.SetEmergencyStopHandler(func() {
		srv.TriggerEmergencyStop()
	})

	httpServer := &http.Server{
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      60 * time.Second,
		IdleTimeout:       120 * time.Second,
		MaxHeaderBytes:    64 << 10, // 64 KB
	}

	go func() {
		if err := httpServer.Serve(ln); err != nil && err != http.ErrServerClosed {
			log.Printf("HTTP server error: %v", err)
		}
	}()

	// Deliver session token strictly inside the trusted embedded WebView (never in URL, HTML, logs, or disk).
	host.Run(appURL, srv.SessionToken())

	// Gracefully drain in-flight local API requests on window exit.
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	_ = httpServer.Shutdown(ctx)
}
