package main

import (
	"fmt"
	"log"
	"net"
	"net/http"
)

func main() {
	store := NewConfigStore()
	host := newPlatformHost(store)
	if host == nil {
		// Another instance is already running and has been brought to focus
		return
	}

	srv := NewServer(store, host)

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		log.Fatalf("Failed to listen on localhost: %v", err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	// Use http://localhost:<port> so Chromium/WebView2 treats it as a Secure Context for Camera & Mic
	appURL := fmt.Sprintf("http://localhost:%d/", port)

	go func() {
		httpServer := &http.Server{Handler: srv.Handler()}
		if err := httpServer.Serve(ln); err != nil && err != http.ErrServerClosed {
			log.Printf("HTTP server error: %v", err)
		}
	}()

	host.Run(appURL)
}
