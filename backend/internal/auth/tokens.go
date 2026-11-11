package auth

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"golang.org/x/crypto/bcrypt"
)

type Kind string

const (
	KindUser Kind = "user"     // restaurant staff
	KindCRM  Kind = "crm_user" // your company staff
)

// Claims is what we keep inside the access token.
type Claims struct {
	Kind      Kind     `json:"kind"`
	BrandID   string   `json:"brand_id,omitempty"`
	Role      string   `json:"role"`
	Perms     []string `json:"perms,omitempty"`
	OutletIDs []string `json:"outlets,omitempty"` // empty + role owner = all outlets of brand
	jwt.RegisteredClaims
}

func (c *Claims) Has(perm string) bool {
	for _, p := range c.Perms {
		if p == perm {
			return true
		}
	}
	return false
}

type Tokens struct {
	secret []byte
	access time.Duration
}

func NewTokens(secret string, access time.Duration) *Tokens {
	return &Tokens{secret: []byte(secret), access: access}
}

func (t *Tokens) Issue(subject string, c Claims) (string, time.Time, error) {
	exp := time.Now().Add(t.access)
	c.Subject = subject
	c.IssuedAt = jwt.NewNumericDate(time.Now())
	c.ExpiresAt = jwt.NewNumericDate(exp)
	s, err := jwt.NewWithClaims(jwt.SigningMethodHS256, c).SignedString(t.secret)
	return s, exp, err
}

func (t *Tokens) Parse(raw string) (*Claims, error) {
	c := &Claims{}
	tok, err := jwt.ParseWithClaims(raw, c, func(tk *jwt.Token) (any, error) {
		return t.secret, nil
	}, jwt.WithValidMethods([]string{"HS256"}))
	if err != nil || !tok.Valid {
		return nil, errors.New("invalid token")
	}
	return c, nil
}

// NewOpaqueToken returns a random token and its sha256 hash (only the hash is stored in DB).
func NewOpaqueToken() (token, hash string, err error) {
	b := make([]byte, 32)
	if _, err = rand.Read(b); err != nil {
		return
	}
	token = base64.RawURLEncoding.EncodeToString(b)
	return token, HashToken(token), nil
}

func HashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

func HashPassword(pw string) (string, error) {
	b, err := bcrypt.GenerateFromPassword([]byte(pw), 12)
	return string(b), err
}

func CheckPassword(hash, pw string) bool {
	return bcrypt.CompareHashAndPassword([]byte(hash), []byte(pw)) == nil
}
