package config

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
)

type Config struct {
	Env         string
	HTTPAddr    string
	DatabaseURL string
	// MigrateURL is used only to run migrations. With a pooled host (Neon "-pooler") migrations need the DIRECT
	// connection, so set DATABASE_URL_UNPOOLED. Empty = migrate with DatabaseURL (local Docker).
	MigrateURL  string
	JWTSecret   string
	AccessTTL   time.Duration
	RefreshTTL  time.Duration
	CORSOrigins []string
	// ClientIPHeader: the header your hosting proxy fills with the caller's IP ("X-Forwarded-For" on Vercel/Render/Fly).
	// Empty = the API is reached directly, so only the socket address is trusted. Used by the per-outlet IP lock.
	ClientIPHeader string
	// ClientIPSkip: how many proxy hops to skip from the right of that header (Vercel -> Render needs 1).
	ClientIPSkip int
	// MarketingToken: secret for POST /api/marketing/leads/capture (website / WhatsApp bot / ad forms). Min 16 chars; empty = route off.
	MarketingToken string
	// PushContact is told to the phone push services (Apple / Google ask for one): a mailto: or https: address.
	PushContact string
	// RazorpayURL is only changed by the tests.
	RazorpayURL string

	// CRM "forgot password" email (see internal/auth/crm_reset.go)
	BrevoAPIKey        string
	MailFrom           string
	CRMURL             string
	CRMAdminResetEmail string
}

func get(key, def string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return def
}

func getInt(key string, def int) int {
	if v, err := strconv.Atoi(get(key, "")); err == nil {
		return v
	}
	return def
}

func Load() (*Config, error) {
	c := &Config{
		Env:            get("APP_ENV", "local"),
		HTTPAddr:       get("HTTP_ADDR", ":"+get("PORT", "8080")), // hosts like Render give the port in PORT
		DatabaseURL:    get("DATABASE_URL", ""),
		MigrateURL:     get("DATABASE_URL_UNPOOLED", ""),
		JWTSecret:      get("JWT_SECRET", ""),
		AccessTTL:      time.Duration(getInt("ACCESS_TOKEN_MINUTES", 30)) * time.Minute,
		RefreshTTL:     time.Duration(getInt("REFRESH_TOKEN_DAYS", 14)) * 24 * time.Hour,
		ClientIPHeader: get("CLIENT_IP_HEADER", ""),
		ClientIPSkip:   getInt("CLIENT_IP_SKIP", 0),
		MarketingToken: get("MARKETING_SERVICE_TOKEN", ""),
		PushContact:    get("PUSH_CONTACT", ""),
		RazorpayURL:    get("RAZORPAY_API_URL", "https://api.razorpay.com"),

		BrevoAPIKey:        get("BREVO_API_KEY", ""),
		MailFrom:           get("MAIL_FROM", ""),
		CRMURL:             get("CRM_URL", ""),
		CRMAdminResetEmail: get("CRM_ADMIN_RESET_EMAIL", ""),
	}
	// Online (Render / Vercel) the API always sits behind proxies, so the caller's address is in X-Forwarded-For.
	// Without this the lock would see the proxy's own address and let everybody in (or nobody).
	if c.ClientIPHeader == "" && c.Env != "local" {
		c.ClientIPHeader = "X-Forwarded-For"
	}
	for _, o := range strings.Split(get("CORS_ORIGINS", "http://localhost:5173,http://localhost:5174,http://localhost:5175,http://localhost:5176"), ",") {
		if o = strings.TrimSpace(o); o != "" {
			c.CORSOrigins = append(c.CORSOrigins, o)
		}
	}
	if c.PushContact == "" { // our own site is a valid contact; the placeholder is only used on a developer's PC
		c.PushContact = "mailto:push@example.com"
		for _, o := range c.CORSOrigins {
			if strings.HasPrefix(o, "https://") {
				c.PushContact = o
				break
			}
		}
	}
	if c.DatabaseURL == "" {
		return nil, fmt.Errorf("DATABASE_URL is required")
	}
	if c.MigrateURL == "" {
		c.MigrateURL = c.DatabaseURL
	}
	if len(c.JWTSecret) < 16 {
		return nil, fmt.Errorf("JWT_SECRET must be at least 16 characters")
	}
	return c, nil
}
