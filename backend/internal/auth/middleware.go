package auth

import (
	"context"
	"net/http"
	"strings"

	"github.com/crew/online-pos/backend/internal/httpx"
)

type ctxKey struct{}

func FromContext(ctx context.Context) *Claims {
	c, _ := ctx.Value(ctxKey{}).(*Claims)
	return c
}

// Require checks the Bearer token. kind restricts who may enter (POS staff vs CRM staff).
func (t *Tokens) Require(kind Kind) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			h := r.Header.Get("Authorization")
			raw, ok := strings.CutPrefix(h, "Bearer ")
			if !ok || raw == "" {
				httpx.Error(w, http.StatusUnauthorized, "missing token")
				return
			}
			c, err := t.Parse(raw)
			if err != nil || c.Kind != kind {
				httpx.Error(w, http.StatusUnauthorized, "invalid token")
				return
			}
			next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), ctxKey{}, c)))
		})
	}
}

// Perm allows only users that hold the permission (CRM super_admin always passes).
func Perm(code string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			c := FromContext(r.Context())
			if c == nil || !(c.Has(code) || (c.Kind == KindCRM && c.Role == "super_admin")) {
				httpx.Error(w, http.StatusForbidden, "you do not have permission")
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}
