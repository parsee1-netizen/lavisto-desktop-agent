package main

import (
	"fmt"
	"log"
	"net"
	"net/http"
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

	srv := NewServer(store, assistant, workflows, routines, usage, host)

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		log.Fatalf("Failed to listen on localhost: %v", err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	appURL := fmt.Sprintf("http://localhost:%d/", port)

	go func() {
		httpServer := &http.Server{Handler: srv.Handler()}
		if err := httpServer.Serve(ln); err != nil && err != http.ErrServerClosed {
			log.Printf("HTTP server error: %v", err)
		}
	}()

	host.Run(appURL)
}
