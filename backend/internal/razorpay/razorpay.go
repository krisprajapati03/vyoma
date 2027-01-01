// Package razorpay talks to the restaurant's own Razorpay account and keeps its secret key encrypted.
//
// We never believe a browser that says "paid": the answer always comes from Razorpay itself (PaidWith).
package razorpay

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// ---------------- secret storage ----------------

// Vault encrypts gateway secrets with a key derived from JWT_SECRET (AES-256-GCM).
// If JWT_SECRET changes, the owner has to enter the Razorpay keys again.
type Vault struct{ gcm cipher.AEAD }

func NewVault(secret string) *Vault {
	key := sha256.Sum256([]byte("payment-gateway:" + secret))
	block, err := aes.NewCipher(key[:])
	if err != nil {
		panic(err) // cannot happen: the key is always 32 bytes
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		panic(err)
	}
	return &Vault{gcm: gcm}
}

// Seal encrypts a secret for one outlet; the text cannot be copied to another outlet's row.
func (v *Vault) Seal(outletID, plain string) ([]byte, error) {
	nonce := make([]byte, v.gcm.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return nil, err
	}
	return v.gcm.Seal(nonce, nonce, []byte(plain), []byte(outletID)), nil
}

func (v *Vault) Open(outletID string, sealed []byte) (string, error) {
	n := v.gcm.NonceSize()
	if len(sealed) < n {
		return "", errors.New("bad gateway secret")
	}
	b, err := v.gcm.Open(nil, sealed[:n], sealed[n:], []byte(outletID))
	return string(b), err
}

// ---------------- API client ----------------

type Client struct {
	Base, KeyID, Secret string
}

var ErrKeys = errors.New("razorpay did not accept these keys")

var httpc = &http.Client{Timeout: 12 * time.Second}

func (c *Client) do(ctx context.Context, method, path string, in, out any) error {
	var body io.Reader
	if in != nil {
		b, err := json.Marshal(in)
		if err != nil {
			return err
		}
		body = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, strings.TrimRight(c.Base, "/")+path, body)
	if err != nil {
		return err
	}
	req.SetBasicAuth(c.KeyID, c.Secret)
	req.Header.Set("Content-Type", "application/json")
	res, err := httpc.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if err != nil {
		return err
	}
	if res.StatusCode == http.StatusUnauthorized {
		return ErrKeys
	}
	if res.StatusCode >= 300 {
		return fmt.Errorf("razorpay %s %s: %d %.200s", method, path, res.StatusCode, raw)
	}
	return json.Unmarshal(raw, out)
}

// Check makes a harmless read to see whether the keys work.
func (c *Client) Check(ctx context.Context) error {
	var out struct{}
	return c.do(ctx, http.MethodGet, "/v1/payments?count=1", nil, &out)
}

// CreateOrder opens a payment for a fixed amount (paise) and returns its id.
func (c *Client) CreateOrder(ctx context.Context, amount int64, receipt string) (string, error) {
	var out struct {
		ID string `json:"id"`
	}
	err := c.do(ctx, http.MethodPost, "/v1/orders", map[string]any{"amount": amount, "currency": "INR", "receipt": receipt}, &out)
	if err == nil && out.ID == "" {
		err = errors.New("razorpay returned no order id")
	}
	return out.ID, err
}

type Payment struct {
	ID       string `json:"id"`
	Status   string `json:"status"` // created | authorized | captured | refunded | failed
	Amount   int64  `json:"amount"`
	Currency string `json:"currency"`
	Method   string `json:"method"` // upi | card | netbanking | wallet ...
}

// PaidWith returns the captured payment of an order for the full amount, or nil while there is none.
// A payment that is only authorized is captured here, so the money really is taken before food is cooked.
func (c *Client) PaidWith(ctx context.Context, gatewayOrderID string, amount int64) (*Payment, error) {
	var out struct {
		Items []Payment `json:"items"`
	}
	if err := c.do(ctx, http.MethodGet, "/v1/orders/"+url.PathEscape(gatewayOrderID)+"/payments", nil, &out); err != nil {
		return nil, err
	}
	full := func(p Payment) bool { return p.Amount == amount && p.Currency == "INR" }
	for _, p := range out.Items {
		if p.Status == "captured" && full(p) {
			return &p, nil
		}
	}
	for _, p := range out.Items {
		if p.Status == "authorized" && full(p) {
			var got Payment
			if err := c.do(ctx, http.MethodPost, "/v1/payments/"+url.PathEscape(p.ID)+"/capture", map[string]any{"amount": amount, "currency": "INR"}, &got); err != nil {
				return nil, err
			}
			if got.Status == "captured" && full(got) {
				return &got, nil
			}
		}
	}
	return nil, nil
}

// PosMethod maps Razorpay's methods to ours (pos.payments.method).
func (p *Payment) PosMethod() string {
	if p.Method == "upi" || p.Method == "card" {
		return p.Method
	}
	return "other"
}
