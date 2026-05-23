package store

import (
	"context"
	"fmt"
	"time"
)

type APIKey struct {
	ID        string `json:"id"`
	KeyHash   string `json:"key_hash"`
	TenantID  string `json:"tenant_id"`
	Name      string `json:"name"`
	CreatedAt int64  `json:"created_at"`
}

func (s *Store) CreateAPIKey(ctx context.Context, key *APIKey) error {
	key.CreatedAt = time.Now().Unix()
	_, err := s.db.ExecContext(ctx,
		s.rebind(`INSERT INTO api_keys (id, key_hash, tenant_id, name, created_at)
		 VALUES (?, ?, ?, ?, ?)`),
		key.ID, key.KeyHash, key.TenantID, key.Name, key.CreatedAt,
	)
	if err != nil {
		return fmt.Errorf("create api key: %w", err)
	}
	return nil
}

func (s *Store) LookupTenantByKeyHash(ctx context.Context, keyHash string) (string, error) {
	var tenantID string
	err := s.db.QueryRowContext(ctx,
		s.rebind(`SELECT tenant_id FROM api_keys WHERE key_hash = ?`), keyHash,
	).Scan(&tenantID)
	if err != nil {
		return "", fmt.Errorf("lookup tenant: %w", err)
	}
	return tenantID, nil
}
