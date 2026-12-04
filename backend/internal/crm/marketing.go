package crm

import (
	"crypto/subtle"
	"errors"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/crew/online-pos/backend/internal/auth"
	"github.com/crew/online-pos/backend/internal/httpx"
)

// Lead capture for our website, landing pages, WhatsApp bot and ad forms. They call this from a SERVER (never from
// a browser page, the token must stay secret) with the header X-Service-Token. The token can only create leads:
// it cannot read or change anything else. New leads are unowned and hot; a known phone number becomes a re-enquiry.

type captureLimiter struct {
	mu   sync.Mutex
	hits map[string][]time.Time
}

// allow lets at most n calls per minute per key.
func (c *captureLimiter) allow(key string, n int) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.hits == nil {
		c.hits = map[string][]time.Time{}
	}
	cut := time.Now().Add(-time.Minute)
	kept := c.hits[key][:0]
	for _, t := range c.hits[key] {
		if t.After(cut) {
			kept = append(kept, t)
		}
	}
	if len(kept) >= n {
		c.hits[key] = kept
		return false
	}
	c.hits[key] = append(kept, time.Now())
	return true
}

var captureRate captureLimiter

// MarketingAuth guards the capture route with the shared service token (MARKETING_SERVICE_TOKEN).
// An empty token switches the route off.
func MarketingAuth(token string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if len(token) < 16 {
				httpx.Error(w, http.StatusNotFound, "not found")
				return
			}
			got := strings.TrimSpace(r.Header.Get("X-Service-Token"))
			if subtle.ConstantTimeCompare([]byte(got), []byte(token)) != 1 {
				httpx.Error(w, http.StatusUnauthorized, "invalid token")
				return
			}
			if !captureRate.allow(auth.ClientIP(r), 60) {
				httpx.Error(w, http.StatusTooManyRequests, "too many requests, slow down")
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// CaptureLead creates (or re-opens) a lead from an inbound channel.
func (h *Handler) CaptureLead(w http.ResponseWriter, r *http.Request) {
	var in struct {
		leadIn
		Message string `json:"message"`
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	li := &in.leadIn
	// a form often has only one name field
	li.BusinessName, li.ContactName = clean(li.BusinessName), clean(li.ContactName)
	if li.BusinessName == "" {
		li.BusinessName = li.ContactName
	}
	if li.ContactName == "" {
		li.ContactName = li.BusinessName
	}
	if li.Source == "" || li.Source == "manual" {
		li.Source = "website"
	}
	// the caller decides the channel, but never the owner or the stage
	li.OwnerID, li.Stage, li.LostReason = nil, "", ""
	if msg := clean(in.Message); msg != "" {
		if tooLong(msg, 1000) {
			bad(w, "message is too long")
			return
		}
		li.Notes = msg
	}
	if msg := li.validate(); msg != "" {
		bad(w, msg)
		return
	}
	id, created, err := h.saveNewLead(r.Context(), li, "", true)
	if errors.Is(err, errBadPhone) {
		bad(w, err.Error())
		return
	}
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	status := http.StatusOK
	if created {
		status = http.StatusCreated
	}
	httpx.JSON(w, status, map[string]any{"id": id, "created": created})
}
