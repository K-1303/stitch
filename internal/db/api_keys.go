package db

import (
	"database/sql"
	"fmt"
	"time"
)

// APIKey represents a stored API key (only the hash is persisted).
type APIKey struct {
	ID        string `json:"id"`
	KeyHash   string `json:"key_hash"`
	TenantID  string `json:"tenant_id"`
	Name      string `json:"name"`
	CreatedAt int64  `json:"created_at"`
}

// CreateAPIKey inserts a new API key record.
func CreateAPIKey(database *sql.DB, key *APIKey) error {
	key.CreatedAt = time.Now().Unix()
	_, err := database.Exec(
		`INSERT INTO api_keys (id, key_hash, tenant_id, name, created_at)
		 VALUES (?, ?, ?, ?, ?)`,
		key.ID, key.KeyHash, key.TenantID, key.Name, key.CreatedAt,
	)
	if err != nil {
		return fmt.Errorf("create api key: %w", err)
	}
	return nil
}

// LookupTenantByKeyHash returns the tenant_id associated with the given
// SHA-256 key hash, or an error if not found.
func LookupTenantByKeyHash(database *sql.DB, keyHash string) (string, error) {
	var tenantID string
	err := database.QueryRow(
		`SELECT tenant_id FROM api_keys WHERE key_hash = ?`, keyHash,
	).Scan(&tenantID)
	if err != nil {
		return "", fmt.Errorf("lookup tenant: %w", err)
	}
	return tenantID, nil
}
