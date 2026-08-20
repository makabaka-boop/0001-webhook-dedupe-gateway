package service

import (
	"testing"
	"time"

	"webhook-gateway/internal/store"
)

func newSourceSvc(t *testing.T) (*SourceService, *AuditService) {
	t.Helper()
	db, err := store.Open(":memory:")
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { db.Close() })
	audit := NewAuditService(db)
	return NewSourceService(db, audit), audit
}

func TestSourceServiceCreateAndList(t *testing.T) {
	s, _ := newSourceSvc(t)
	src, err := s.Create(SourceInput{
		Name:                      "github",
		Secret:                    "s3cret",
		TimestampToleranceSeconds: 120,
		RequiredFields:            []string{"event_id"},
		Enabled:                   true,
	})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if src.ID == 0 {
		t.Fatal("expected non-zero id")
	}
	if src.SignatureAlgorithm != "HMAC-SHA256" {
		t.Fatalf("unexpected algorithm: %s", src.SignatureAlgorithm)
	}

	list, err := s.List()
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(list) != 1 {
		t.Fatalf("expected 1 source, got %d", len(list))
	}
}

func TestSourceServiceDuplicateName(t *testing.T) {
	s, _ := newSourceSvc(t)
	if _, err := s.Create(SourceInput{Name: "dup", Secret: "a"}); err != nil {
		t.Fatalf("first create: %v", err)
	}
	if _, err := s.Create(SourceInput{Name: "dup", Secret: "b"}); err != ErrSourceAlreadyExists {
		t.Fatalf("expected ErrSourceAlreadyExists, got %v", err)
	}
}

func TestSourceServiceEnableAndAudit(t *testing.T) {
	s, audit := newSourceSvc(t)
	src, _ := s.Create(SourceInput{Name: "en", Secret: "x", Enabled: true})

	after, err := s.Enable(src.ID, false)
	if err != nil {
		t.Fatalf("disable: %v", err)
	}
	if after.Enabled {
		t.Fatal("expected disabled")
	}

	items, total, err := audit.List("source", 1, 20)
	if err != nil {
		t.Fatalf("audit list: %v", err)
	}
	if total != 2 { // create + disable
		t.Fatalf("expected 2 audit entries, got %d", total)
	}
	found := false
	for _, it := range items {
		if it.Action == "source.disable" {
			found = true
		}
	}
	if !found {
		t.Fatal("expected source.disable audit entry")
	}
}

func TestSourceServiceRotateKey(t *testing.T) {
	s, _ := newSourceSvc(t)
	src, _ := s.Create(SourceInput{Name: "rot", Secret: "old", Enabled: true})

	after, err := s.RotateKey(src.ID, "new-secret")
	if err != nil {
		t.Fatalf("rotate: %v", err)
	}
	if after.Secret != "" {
		t.Fatal("secret should be redacted in response")
	}
	got, err := s.Get(src.ID)
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if got.Secret != "new-secret" {
		t.Fatalf("expected rotated secret, got %q", got.Secret)
	}
}

func TestSourceServiceUpdate(t *testing.T) {
	s, _ := newSourceSvc(t)
	src, _ := s.Create(SourceInput{Name: "up", Secret: "x", Enabled: true})

	after, err := s.Update(src.ID, SourceInput{
		Name:                      "up-renamed",
		SignatureAlgorithm:        "sha512",
		TimestampToleranceSeconds: 400,
	})
	if err != nil {
		t.Fatalf("update: %v", err)
	}
	if after.Name != "up-renamed" {
		t.Fatalf("expected renamed, got %s", after.Name)
	}
	if after.SignatureAlgorithm != "HMAC-SHA512" {
		t.Fatalf("expected HMAC-SHA512, got %s", after.SignatureAlgorithm)
	}
	if after.TimestampToleranceSeconds != 400 {
		t.Fatalf("expected tolerance 400, got %d", after.TimestampToleranceSeconds)
	}
}

func TestStatsServiceOverview(t *testing.T) {
	db, err := store.Open(":memory:")
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { db.Close() })
	svc := NewStatsService(db)
	overview, err := svc.Overview(time.Now())
	if err != nil {
		t.Fatalf("overview: %v", err)
	}
	if overview.TotalEvents != 0 {
		t.Fatalf("expected 0 events on empty db, got %d", overview.TotalEvents)
	}
}
