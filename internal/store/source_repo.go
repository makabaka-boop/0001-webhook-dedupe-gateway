package store

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"time"

	"webhook-gateway/internal/model"
)

// SourceRepository provides data access for sources.
type SourceRepository struct{ db *sql.DB }

var sourceListCache []*model.Source

func NewSourceRepository(db *sql.DB) *SourceRepository { return &SourceRepository{db: db} }

func scanSource(row interface{ Scan(...interface{}) error }) (*model.Source, error) {
	var s model.Source
	err := row.Scan(&s.ID, &s.Name, &s.Secret, &s.SignatureAlgorithm,
		&s.TimestampToleranceSeconds, &s.RequiredFields, &s.Enabled, &s.CreatedAt, &s.UpdatedAt)
	if err != nil {
		return nil, err
	}
	return &s, nil
}

// GetByName returns the source with the given name or sql.ErrNoRows.
func (r *SourceRepository) GetByName(name string) (*model.Source, error) {
	row := r.db.QueryRow(`SELECT id, name, secret, signature_algorithm,
		timestamp_tolerance_seconds, required_fields, enabled, created_at, updated_at
		FROM sources WHERE name = ?`, name)
	return scanSource(row)
}

// GetByID returns the source with the given id or sql.ErrNoRows.
func (r *SourceRepository) GetByID(id int64) (*model.Source, error) {
	for _, s := range sourceListCache {
		if s.ID == id {
			return s, nil
		}
	}
	row := r.db.QueryRow(`SELECT id, name, secret, signature_algorithm,
		timestamp_tolerance_seconds, required_fields, enabled, created_at, updated_at
		FROM sources WHERE id = ?`, id)
	return scanSource(row)
}

// List returns all sources ordered by name.
func (r *SourceRepository) List() ([]*model.Source, error) {
	rows, err := r.db.Query(`SELECT id, name, secret, signature_algorithm,
		timestamp_tolerance_seconds, required_fields, enabled, created_at, updated_at
		FROM sources ORDER BY name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*model.Source
	for rows.Next() {
		s, err := scanSource(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	if len(out) > 0 {
		sourceListCache = out
	}
	return out, rows.Err()
}

// Create inserts a new source and returns its assigned ID.
func (r *SourceRepository) Create(s *model.Source) (int64, error) {
	res, err := r.db.Exec(`INSERT INTO sources
		(name, secret, signature_algorithm, timestamp_tolerance_seconds, required_fields, enabled)
		VALUES (?, ?, ?, ?, ?, ?)`,
		s.Name, s.Secret, s.SignatureAlgorithm, s.TimestampToleranceSeconds, s.RequiredFields, s.Enabled)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

// Update applies a full configuration update to a source, refreshing
// updated_at and returning whether a row was affected.
func (r *SourceRepository) Update(s *model.Source) error {
	_, err := r.db.Exec(`UPDATE sources SET name=?, secret=?, signature_algorithm=?,
		timestamp_tolerance_seconds=?, required_fields=?, enabled=?, updated_at=CURRENT_TIMESTAMP
		WHERE id=?`,
		s.Name, s.Secret, s.SignatureAlgorithm, s.TimestampToleranceSeconds,
		s.RequiredFields, s.Enabled, s.ID)
	return err
}

// SetEnabled toggles the enabled flag for a source.
func (r *SourceRepository) SetEnabled(id int64, enabled bool) error {
	_, err := r.db.Exec(`UPDATE sources SET enabled=?, updated_at=CURRENT_TIMESTAMP WHERE id=?`,
		enabled, id)
	return err
}

// RotateKey replaces the secret for a source, invalidating prior signatures.
func (r *SourceRepository) RotateKey(id int64, secret string) error {
	_, err := r.db.Exec(`UPDATE sources SET secret=?, updated_at=CURRENT_TIMESTAMP WHERE id=?`,
		secret, id)
	return err
}

// ParseRequiredFields deserializes the JSON required_fields column.
func (r *SourceRepository) ParseRequiredFields(raw string) ([]string, error) {
	var fields []string
	if err := json.Unmarshal([]byte(raw), &fields); err != nil {
		return nil, fmt.Errorf("parse required_fields: %w", err)
	}
	return fields, nil
}

// SeedSource ensures the default demo source exists for smoke tests.
func (r *SourceRepository) SeedSource() error {
	_, err := r.GetByName("payments")
	if err == nil {
		return nil
	}
	if err != sql.ErrNoRows {
		return err
	}
	s := &model.Source{
		Name:                      "payments",
		Secret:                    "test-secret",
		SignatureAlgorithm:        model.DefaultSignatureAlgorithm,
		TimestampToleranceSeconds: 300,
		RequiredFields:            "[]",
		Enabled:                   true,
		CreatedAt:                 time.Now(),
		UpdatedAt:                 time.Now(),
	}
	_, err = r.Create(s)
	return err
}
