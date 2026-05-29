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

func (s *Store) ListAPIKeysByTenant(ctx context.Context, tenantID string) ([]APIKey, error) {
	rows, err := s.db.QueryContext(ctx,
		s.rebind(`SELECT id, tenant_id, name, created_at FROM api_keys WHERE tenant_id = ? ORDER BY created_at DESC`),
		tenantID,
	)
	if err != nil {
		return nil, fmt.Errorf("list api keys: %w", err)
	}
	defer rows.Close()

	var keys []APIKey
	for rows.Next() {
		var k APIKey
		if err := rows.Scan(&k.ID, &k.TenantID, &k.Name, &k.CreatedAt); err != nil {
			return nil, fmt.Errorf("scan api key: %w", err)
		}
		keys = append(keys, k)
	}
	return keys, rows.Err()
}

func (s *Store) DeleteAPIKeyByID(ctx context.Context, keyID, tenantID string) error {
	res, err := s.db.ExecContext(ctx,
		s.rebind(`DELETE FROM api_keys WHERE id = ? AND tenant_id = ?`),
		keyID, tenantID,
	)
	if err != nil {
		return fmt.Errorf("delete api key: %w", err)
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return fmt.Errorf("api key not found")
	}
	return nil
}

