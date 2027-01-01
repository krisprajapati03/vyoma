// Package push sends notifications to phones that are locked or have the page closed (Web Push).
// It implements RFC 8291 (message encryption) and RFC 8292 (VAPID) with the standard library, so it needs no
// push provider account: the phone's own browser vendor delivers the message.
package push

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/crew/online-pos/backend/internal/auth"
	"github.com/crew/online-pos/backend/internal/httpx"
	"github.com/golang-jwt/jwt/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

var b64 = base64.RawURLEncoding

type Service struct {
	DB        *pgxpool.Pool
	contact   string // "mailto:..." or "https://..." told to the push services, as the standard asks
	key       *ecdsa.PrivateKey
	PublicKey string // the browser needs it to subscribe
	sending   chan struct{}
}

// New loads the server's push identity, creating it on the very first start.
func New(ctx context.Context, db *pgxpool.Pool, contact string) (*Service, error) {
	k, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, err
	}
	der, err := x509.MarshalPKCS8PrivateKey(k)
	if err != nil {
		return nil, err
	}
	if _, err := db.Exec(ctx, `INSERT INTO notify.push_identity (private_key) VALUES ($1) ON CONFLICT DO NOTHING`, b64.EncodeToString(der)); err != nil {
		return nil, err
	}
	var saved string
	if err := db.QueryRow(ctx, `SELECT private_key FROM notify.push_identity`).Scan(&saved); err != nil {
		return nil, err
	}
	if der, err = b64.DecodeString(saved); err != nil {
		return nil, err
	}
	parsed, err := x509.ParsePKCS8PrivateKey(der)
	if err != nil {
		return nil, err
	}
	key, ok := parsed.(*ecdsa.PrivateKey)
	if !ok {
		return nil, errors.New("push identity is not an EC key")
	}
	pub, err := key.PublicKey.ECDH()
	if err != nil {
		return nil, err
	}
	return &Service{DB: db, contact: contact, key: key, PublicKey: b64.EncodeToString(pub.Bytes()), sending: make(chan struct{}, 8)}, nil
}

// ---------------- subscriptions ----------------

// Subscription is what the browser gives us (PushSubscription.toJSON()).
type Subscription struct {
	Endpoint string `json:"endpoint"`
	Keys     struct {
		P256dh string `json:"p256dh"`
		Auth   string `json:"auth"`
	} `json:"keys"`
}

// The server POSTs to the endpoint a phone gives us, so only the real browser push services are allowed
// (otherwise anyone could make our server call an address of their choice).
var pushHosts = []string{"fcm.googleapis.com", "push.services.mozilla.com", "push.apple.com", "notify.windows.com"}

func allowedEndpoint(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.User != nil || u.Port() != "" || len(raw) > 1000 {
		return false
	}
	for _, h := range pushHosts {
		if u.Hostname() == h || strings.HasSuffix(u.Hostname(), "."+h) {
			return true
		}
	}
	return false
}

func (s *Subscription) Valid() bool {
	p, err := decode(s.Keys.P256dh)
	if err != nil {
		return false
	}
	if _, err := ecdh.P256().NewPublicKey(p); err != nil {
		return false
	}
	a, err := decode(s.Keys.Auth)
	return err == nil && len(a) == 16 && allowedEndpoint(s.Endpoint)
}

func decode(s string) ([]byte, error) { return b64.DecodeString(strings.TrimRight(s, "=")) }

// SaveGuest links a guest's phone to its QR device session.
func (s *Service) SaveGuest(ctx context.Context, deviceID string, sub Subscription) error {
	_, err := s.DB.Exec(ctx, `
		INSERT INTO notify.push_subscriptions (device_session_id, endpoint, p256dh, auth) VALUES ($1::bigint,$2,$3,$4)
		ON CONFLICT (endpoint) DO UPDATE SET device_session_id=EXCLUDED.device_session_id, user_id=NULL, outlet_id=NULL, p256dh=EXCLUDED.p256dh, auth=EXCLUDED.auth`,
		deviceID, sub.Endpoint, sub.Keys.P256dh, sub.Keys.Auth)
	return err
}

// ---------------- HTTP (staff; the guest side is in the qr package) ----------------

func (s *Service) Key(w http.ResponseWriter, _ *http.Request) {
	httpx.JSON(w, http.StatusOK, map[string]string{"key": s.PublicKey})
}

func (s *Service) Subscribe(w http.ResponseWriter, r *http.Request) {
	var in Subscription
	if !httpx.Decode(w, r, &in) {
		return
	}
	if !in.Valid() {
		httpx.Error(w, http.StatusBadRequest, "this browser's notifications are not supported")
		return
	}
	_, err := s.DB.Exec(r.Context(), `
		INSERT INTO notify.push_subscriptions (user_id, outlet_id, endpoint, p256dh, auth) VALUES ($1::bigint,$2::bigint,$3,$4,$5)
		ON CONFLICT (endpoint) DO UPDATE SET user_id=EXCLUDED.user_id, outlet_id=EXCLUDED.outlet_id, device_session_id=NULL, p256dh=EXCLUDED.p256dh, auth=EXCLUDED.auth`,
		auth.FromContext(r.Context()).Subject, auth.OutletID(r.Context()), in.Endpoint, in.Keys.P256dh, in.Keys.Auth)
	if err != nil {
		httpx.Fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Service) Unsubscribe(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Endpoint string `json:"endpoint"`
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	if _, err := s.DB.Exec(r.Context(), `DELETE FROM notify.push_subscriptions WHERE endpoint=$1 AND user_id=$2::bigint`,
		in.Endpoint, auth.FromContext(r.Context()).Subject); err != nil {
		httpx.Fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ---------------- sending ----------------

// Message is what the service worker (public/push-sw.js) shows.
type Message struct {
	Title string `json:"title"`
	Body  string `json:"body"`
	URL   string `json:"url"` // opened when the notification is tapped
	Tag   string `json:"tag"` // a newer message with the same tag replaces the older one
}

// ToRoles notifies the staff phones of an outlet whose CURRENT role is in the audience. Returns at once.
func (s *Service) ToRoles(outletID string, roles []string, m Message) {
	s.send(m, `
		SELECT p.id, p.endpoint, p.p256dh, p.auth FROM notify.push_subscriptions p
		JOIN core.users u ON u.id=p.user_id AND u.is_active
		JOIN core.roles r ON r.id=u.role_id AND r.code = ANY($2)
		JOIN core.user_outlets uo ON uo.user_id=u.id AND uo.outlet_id=p.outlet_id
		WHERE p.outlet_id=$1::bigint`, outletID, roles)
}

// ToGuest notifies the phone that placed the order. Returns at once.
func (s *Service) ToGuest(deviceID string, m Message) {
	s.send(m, `SELECT id, endpoint, p256dh, auth FROM notify.push_subscriptions WHERE device_session_id=$1::bigint`, deviceID)
}

func (s *Service) send(m Message, query string, args ...any) {
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
		defer cancel()
		rows, err := s.DB.Query(ctx, query, args...)
		if err != nil {
			log.Printf("push: %v", err)
			return
		}
		type target struct {
			id  int64
			sub Subscription
		}
		var list []target
		for rows.Next() {
			var t target
			if err := rows.Scan(&t.id, &t.sub.Endpoint, &t.sub.Keys.P256dh, &t.sub.Keys.Auth); err == nil {
				list = append(list, t)
			}
		}
		rows.Close()
		payload, _ := json.Marshal(m)
		done := make(chan struct{})
		for _, t := range list {
			go func() {
				defer func() { done <- struct{}{} }()
				s.sending <- struct{}{} // at most 8 at a time
				defer func() { <-s.sending }()
				code, err := s.post(ctx, t.sub, payload)
				switch {
				case err != nil:
					log.Printf("push: subscription %d: %v", t.id, err)
				case code == http.StatusNotFound || code == http.StatusGone: // the phone turned it off
					_, _ = s.DB.Exec(ctx, `DELETE FROM notify.push_subscriptions WHERE id=$1`, t.id)
				case code >= 300:
					log.Printf("push: subscription %d refused with %d", t.id, code)
				}
			}()
		}
		for range list {
			<-done
		}
	}()
}

var httpc = &http.Client{
	Timeout:       15 * time.Second,
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

func (s *Service) post(ctx context.Context, sub Subscription, payload []byte) (int, error) {
	if !sub.Valid() {
		return http.StatusGone, nil
	}
	ua, _ := decode(sub.Keys.P256dh)
	authSecret, _ := decode(sub.Keys.Auth)
	eph, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		return 0, err
	}
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return 0, err
	}
	body, err := encrypt(payload, ua, authSecret, eph, salt)
	if err != nil {
		return 0, err
	}
	u, err := url.Parse(sub.Endpoint)
	if err != nil {
		return 0, err
	}
	token, err := jwt.NewWithClaims(jwt.SigningMethodES256, jwt.MapClaims{
		"aud": u.Scheme + "://" + u.Host, "exp": time.Now().Add(12 * time.Hour).Unix(), "sub": s.contact,
	}).SignedString(s.key)
	if err != nil {
		return 0, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, sub.Endpoint, bytes.NewReader(body))
	if err != nil {
		return 0, err
	}
	req.Header.Set("Authorization", fmt.Sprintf("vapid t=%s, k=%s", token, s.PublicKey))
	req.Header.Set("Content-Encoding", "aes128gcm")
	req.Header.Set("Content-Type", "application/octet-stream")
	req.Header.Set("TTL", "1800") // "your food is ready" is useless half an hour later
	req.Header.Set("Urgency", "high")
	res, err := httpc.Do(req)
	if err != nil {
		return 0, err
	}
	defer res.Body.Close()
	return res.StatusCode, nil
}

// encrypt builds the aes128gcm body of RFC 8291 (one record).
func encrypt(plain, uaPublic, authSecret []byte, eph *ecdh.PrivateKey, salt []byte) ([]byte, error) {
	ua, err := ecdh.P256().NewPublicKey(uaPublic)
	if err != nil {
		return nil, err
	}
	shared, err := eph.ECDH(ua)
	if err != nil {
		return nil, err
	}
	asPublic := eph.PublicKey().Bytes()
	ikm, err := hkdf.Key(sha256.New, shared, authSecret, "WebPush: info\x00"+string(uaPublic)+string(asPublic), 32)
	if err != nil {
		return nil, err
	}
	cek, err := hkdf.Key(sha256.New, ikm, salt, "Content-Encoding: aes128gcm\x00", 16)
	if err != nil {
		return nil, err
	}
	nonce, err := hkdf.Key(sha256.New, ikm, salt, "Content-Encoding: nonce\x00", 12)
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(cek)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	out := append([]byte{}, salt...)
	out = binary.BigEndian.AppendUint32(out, 4096)
	out = append(out, byte(len(asPublic)))
	out = append(out, asPublic...)
	return gcm.Seal(out, nonce, append(append([]byte{}, plain...), 2), nil), nil // 2 = last record
}
