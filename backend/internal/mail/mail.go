// Package mail sends plain-text email through Brevo's HTTPS API. HTTPS is used instead of SMTP because
// free hosting plans (Render) block the SMTP ports.
package mail

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"
)

type Brevo struct {
	APIKey string
	From   string // a sender address verified in Brevo
}

var client = &http.Client{Timeout: 15 * time.Second}

func (b Brevo) Send(ctx context.Context, to, subject, text string) error {
	body, err := json.Marshal(map[string]any{
		"sender":      map[string]string{"email": b.From, "name": "Vyoma"},
		"to":          []map[string]string{{"email": to}},
		"subject":     subject,
		"textContent": text,
	})
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://api.brevo.com/v3/smtp/email", bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("api-key", b.APIKey)
	req.Header.Set("Content-Type", "application/json")
	res, err := client.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode >= 300 {
		msg, _ := io.ReadAll(io.LimitReader(res.Body, 500))
		return fmt.Errorf("brevo answered %d: %s", res.StatusCode, msg)
	}
	return nil
}
