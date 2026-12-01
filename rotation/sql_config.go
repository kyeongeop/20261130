package rotation

import (
	"context"
	"database/sql"
	"fmt"
)

const defaultServiceConfigQuery = `
SELECT service_id, namespace, config_name, secret_name, key_name, version
FROM key_rotation_services
WHERE service_id = ?`

// SQLConfigRepository loads service configuration from an existing
// database/sql connection. It does not open a database or run migrations.
type SQLConfigRepository struct {
	DB    *sql.DB
	Query string
}

func (r *SQLConfigRepository) Load(ctx context.Context, serviceID string) (ServiceConfig, error) {
	if r == nil || r.DB == nil {
		return ServiceConfig{}, fmt.Errorf("load service config: database is not configured")
	}
	query := r.Query
	if query == "" {
		query = defaultServiceConfigQuery
	}
	var config ServiceConfig
	err := r.DB.QueryRowContext(ctx, query, serviceID).Scan(
		&config.ServiceID,
		&config.Namespace,
		&config.ConfigName,
		&config.SecretName,
		&config.KeyName,
		&config.Version,
	)
	if err != nil {
		return ServiceConfig{}, fmt.Errorf("load service config %q: %w", serviceID, err)
	}
	return config, nil
}
