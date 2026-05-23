package api

import (
	"context"
	"crypto/sha256"
	"fmt"
	"net/http"
	"strings"

	"github.com/stitch-eng/stitch/internal/db"
)

// contextKey is an unexported type for context keys in this package,
// preventing collisions with keys defined in other packages.
type contextKey string

const tenantIDKey contextKey = "tenant_id"

// TenantIDFromContext extracts the tenant ID injected by AuthMiddleware.
func TenantIDFromContext(ctx context.Context) string {
	v, _ := ctx.Value(tenantIDKey).(string)
	return v
}

// sha256Hex returns the lowercase hex-encoded SHA-256 hash of s.
func sha256Hex(s string) string {
	h := sha256.Sum256([]byte(s))
	return fmt.Sprintf("%x", h)
}

// AuthMiddleware validates the Authorization: Bearer <key> header against
// stored API key hashes and injects the resolved tenant_id into the request
// context.
//
// When h.AdminKey is empty (local dev mode), authentication is skipped
// entirely and tenant_id defaults to "".
func (h *Handler) AuthMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Local mode: no admin key configured → skip auth entirely.
		if h.AdminKey == "" {
			ctx := context.WithValue(r.Context(), tenantIDKey, "")
			next.ServeHTTP(w, r.WithContext(ctx))
			return
		}

		authHeader := r.Header.Get("Authorization")
		key := strings.TrimPrefix(authHeader, "Bearer ")
		if key == "" || key == authHeader {
			jsonError(w, "missing api key", http.StatusUnauthorized)
			return
		}

		hash := sha256Hex(key)
		tenantID, err := db.LookupTenantByKeyHash(h.DB, hash)
		if err != nil {
			jsonError(w, "invalid api key", http.StatusUnauthorized)
			return
		}

		ctx := context.WithValue(r.Context(), tenantIDKey, tenantID)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}
