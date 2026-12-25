package main

import (
	"context"
	"log"
	"net/http"
	"os"
	"strings"
	"time"
)

// keepAlive stops a Render free instance from going to sleep. Render sets RENDER_EXTERNAL_URL itself;
// hitting our own PUBLIC url counts as inbound traffic, so the 15-minute idle timer keeps resetting.
// (An instance that is already asleep still needs one outside request - the frontend sends it.)
// Set KEEPALIVE_URL to override, or KEEPALIVE_URL=off to disable. Does nothing on a local machine.
func keepAlive(ctx context.Context) {
	base := strings.TrimRight(os.Getenv("KEEPALIVE_URL"), "/")
	if base == "" {
		base = strings.TrimRight(os.Getenv("RENDER_EXTERNAL_URL"), "/")
	}
	if base == "" || base == "off" {
		return
	}
	client := &http.Client{Timeout: 20 * time.Second}
	t := time.NewTicker(10 * time.Minute)
	defer t.Stop()
	log.Printf("keep-alive: pinging %s/livez every 10 minutes (no database call)", base)
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			resp, err := client.Get(base + "/livez")
			if err != nil {
				log.Printf("keep-alive: %v", err)
				continue
			}
			resp.Body.Close()
		}
	}
}
