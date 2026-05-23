package api

import (
	"context"
	"net/http"
	"strings"

	"github.com/stitch-eng/stitch/internal/crypto"
)

type contextKey string

const tenantIDKey contextKey = "tenant_id"

func TenantIDFromContext(ctx context.Context) string {
	v, _ := ctx.Value(tenantIDKey).(string)
	return v
}

func (h *Handler) AuthMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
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

		hash := crypto.SHA256Hex(key)
		tenantID, err := h.Store.LookupTenantByKeyHash(r.Context(), hash)
		if err != nil {
			jsonError(w, "invalid api key", http.StatusUnauthorized)
			return
		}

		ctx := context.WithValue(r.Context(), tenantIDKey, tenantID)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}
