package service

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"

	"webhook-gateway/internal/model"
	"webhook-gateway/internal/store"
	"webhook-gateway/internal/verify"
)

// Source service errors exposed to the HTTP layer.
var (
	ErrSourceAlreadyExists  = errors.New("source with this name already exists")
	ErrSourceUpdateNotFound = errors.New("source to update not found")
)

// SourceService implements source configuration management: create, read,
// update, enable/disable and key rotation, with audit retention.
type SourceService struct {
	sources *store.SourceRepository
	audit   *AuditService
}

// NewSourceService constructs a SourceService.
func NewSourceService(db *store.Store, audit *AuditService) *SourceService {
	return &SourceService{
		sources: store.NewSourceRepository(db.DB),
		audit:   audit,
	}
}

// SourceInput carries the configurable fields for creating a source.
type SourceInput struct {
	Name                      string
	Secret                    string
	SignatureAlgorithm        string
	TimestampToleranceSeconds int
	RequiredFields            []string
	Enabled                   bool
}

// Create validates and persists a new source, recording an audit entry.
func (s *SourceService) Create(in SourceInput) (*model.Source, error) {
	if in.Name == "" {
		return nil, fmt.Errorf("source name is required")
	}
	if in.Secret == "" {
		return nil, fmt.Errorf("source secret is required")
	}
	if _, err := s.sources.GetByName(in.Name); err == nil {
		return nil, ErrSourceAlreadyExists
	} else if err != sql.ErrNoRows {
		return nil, err
	}

	algorithm := verify.CanonicalAlgorithm(in.SignatureAlgorithm)
	tolerance := in.TimestampToleranceSeconds
	if tolerance <= 0 {
		tolerance = model.DefaultTimestampTolerance
	}
	required := "[]"
	if in.RequiredFields != nil {
		required = mustMarshalStrings(in.RequiredFields)
	}

	src := &model.Source{
		Name:                      in.Name,
		Secret:                    in.Secret,
		SignatureAlgorithm:        algorithm,
		TimestampToleranceSeconds: tolerance,
		RequiredFields:            required,
		Enabled:                   in.Enabled,
	}
	id, err := s.sources.Create(src)
	if err != nil {
		return nil, err
	}
	src.ID = id
	if err := s.audit.Record(model.AuditActionSourceCreate, "source", id, "api", nil, src); err != nil {
		return nil, err
	}
	return src, nil
}

// Get returns a single source by ID, with the secret redacted in responses
// handled by the caller.
func (s *SourceService) Get(id int64) (*model.Source, error) {
	return s.sources.GetByID(id)
}

// List returns all sources ordered by name.
func (s *SourceService) List() ([]*model.Source, error) {
	return s.sources.List()
}

// Enable toggles a source on/off and records the change.
func (s *SourceService) Enable(id int64, enabled bool) (*model.Source, error) {
	before, err := s.sources.GetByID(id)
	if err == sql.ErrNoRows {
		return nil, ErrSourceUpdateNotFound
	}
	if err != nil {
		return nil, err
	}
	if before.Enabled == enabled {
		return before, nil
	}
	if err := s.sources.SetEnabled(id, enabled); err != nil {
		return nil, err
	}
	after, _ := s.sources.GetByID(id)
	action := model.AuditActionSourceEnable
	if !enabled {
		action = model.AuditActionSourceDisable
	}
	if err := s.audit.Record(action, "source", id, "api", before, after); err != nil {
		return nil, err
	}
	return after, nil
}

// RotateKey replaces the secret of a source, recording the rotation.
func (s *SourceService) RotateKey(id int64, newSecret string) (*model.Source, error) {
	if newSecret == "" {
		return nil, fmt.Errorf("new secret is required")
	}
	before, err := s.sources.GetByID(id)
	if err == sql.ErrNoRows {
		return nil, ErrSourceUpdateNotFound
	}
	if err != nil {
		return nil, err
	}
	masked := &model.Source{ID: id, Name: before.Name}
	if err := s.sources.RotateKey(id, newSecret); err != nil {
		return nil, err
	}
	after, _ := s.sources.GetByID(id)
	after.Secret = ""
	_ = s.audit.Record(model.AuditActionSourceKeyRotate, "source", id, "api", masked, after)
	return after, nil
}

// Update applies a partial configuration change to a source.
func (s *SourceService) Update(id int64, in SourceInput) (*model.Source, error) {
	before, err := s.sources.GetByID(id)
	if err == sql.ErrNoRows {
		return nil, ErrSourceUpdateNotFound
	}
	if err != nil {
		return nil, err
	}
	if in.Name != "" {
		before.Name = in.Name
	}
	if in.Secret != "" {
		before.Secret = in.Secret
	}
	if in.SignatureAlgorithm != "" {
		before.SignatureAlgorithm = verify.CanonicalAlgorithm(in.SignatureAlgorithm)
	}
	if in.TimestampToleranceSeconds > 0 {
		before.TimestampToleranceSeconds = in.TimestampToleranceSeconds
	}
	if in.RequiredFields != nil {
		before.RequiredFields = mustMarshalStrings(in.RequiredFields)
	}
	if err := s.sources.Update(before); err != nil {
		return nil, err
	}
	after, _ := s.sources.GetByID(id)
	if err := s.audit.Record(model.AuditActionSourceUpdate, "source", id, "api", nil, after); err != nil {
		return nil, err
	}
	return after, nil
}

func mustMarshalStrings(items []string) string {
	b, _ := json.Marshal(items)
	return string(b)
}
