//go:build !windows

package main

import (
	"context"
	"io"
	"time"
)

// StreamSystemAudioLoopback streams quiet PCM frames on Linux preview builds.
func (h *LinuxDevHost) StreamSystemAudioLoopback(ctx context.Context, w io.Writer, flush func()) error {
	ticker := time.NewTicker(100 * time.Millisecond)
	defer ticker.Stop()
	silent := make([]byte, 3200) // 100ms of 16kHz 16-bit mono PCM
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
			if _, err := w.Write(silent); err != nil {
				return nil
			}
			if flush != nil {
				flush()
			}
		}
	}
}
