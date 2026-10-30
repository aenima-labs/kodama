package data

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"

	"github.com/aenimalabs/kodama/internal/data/catalog"
	"github.com/google/uuid"
)

// CatalogPresenceStore implements PresenceStore with the Postgres platform
// catalog as the source of truth. Every presence read also refreshes a mirror
// row in SQLite so sessions, onboarding, memorome_pages, and the media store
// keep their `REFERENCES presences(id)` and JOINs without change. Writes go
// to Postgres first, then the mirror.
type CatalogPresenceStore struct {
	cat    *catalog.Store
	sqlite *PresenceRepo
}

// NewCatalogPresenceStore composes the Postgres catalog with the SQLite mirror.
func NewCatalogPresenceStore(cat *catalog.Store, db *DB) *CatalogPresenceStore {
	return &CatalogPresenceStore{cat: cat, sqlite: NewPresenceRepo(db)}
}

// Catalog exposes the underlying Postgres store.
func (s *CatalogPresenceStore) Catalog() *catalog.Store { return s.cat }

// Sync seeds an empty catalog from SQLite (first boot after switching stores)
// and then mirrors every catalog row into SQLite so rows created by the
// platform exist locally before their first session.
func (s *CatalogPresenceStore) Sync(ctx context.Context) error {
	n, err := s.cat.CountPresences(ctx)
	if err != nil {
		return err
	}
	if n == 0 {
		local, err := s.sqlite.ListAll(ctx)
		if err != nil {
			return err
		}
		for _, p := range local {
			if err := s.cat.UpsertPresence(ctx, catalog.Presence{
				ID: p.ID, Slug: p.Slug, DisplayName: p.DisplayName, Kind: p.Kind,
				Status: catalog.StatusActive, CreatedAt: p.CreatedAt,
			}); err != nil {
				return err
			}
			rows, err := s.sqlite.ListPresenceSettings(ctx, p.ID)
			if err != nil {
				return err
			}
			for _, row := range rows {
				if err := s.cat.UpsertPresenceSettings(ctx, row); err != nil {
					return err
				}
				if row.Active {
					if err := s.cat.DeployPresenceSettings(ctx, p.ID, row.ID); err != nil {
						return err
					}
				}
			}
		}
		if len(local) > 0 {
			slog.Info("catalog seeded from sqlite presences", "count", len(local))
		}
	}
	all, err := s.cat.ListPresences(ctx, "")
	if err != nil {
		return err
	}
	for _, p := range all {
		if err := s.mirror(ctx, p); err != nil {
			return err
		}
	}
	return nil
}

func (s *CatalogPresenceStore) mirror(ctx context.Context, p catalog.Presence) error {
	if err := s.sqlite.UpsertMirror(ctx, p.ID, p.DisplayName, p.Slug, p.Kind); err != nil {
		return err
	}
	rows, err := s.cat.ListPresenceSettings(ctx, p.ID)
	if err != nil {
		return err
	}
	for _, row := range rows {
		if err := s.sqlite.UpsertSettingsMirror(ctx, row); err != nil {
			return err
		}
	}
	if p.ActiveSettingsID != "" {
		if err := s.sqlite.SetActiveSettingsID(ctx, p.ID, p.ActiveSettingsID); err != nil {
			return err
		}
	}
	if p.SourcePresenceID != "" {
		return s.sqlite.SetSourcePresence(ctx, p.ID, p.SourcePresenceID)
	}
	return nil
}

func toPresence(p catalog.Presence) Presence {
	return Presence{
		ID: p.ID, Slug: p.Slug, DisplayName: p.DisplayName, Kind: p.Kind,
		Status: p.Status, Notes: p.Notes, CreatedAt: p.CreatedAt,
	}
}

func (s *CatalogPresenceStore) ResolveSlug(ctx context.Context, slug string) (string, error) {
	p, err := s.GetBySlug(ctx, slug)
	if err != nil {
		return "", err
	}
	return p.ID, nil
}

func (s *CatalogPresenceStore) GetBySlug(ctx context.Context, slug string) (Presence, error) {
	p, err := s.cat.GetPresenceBySlug(ctx, slug)
	if errors.Is(err, catalog.ErrNotFound) {
		return Presence{}, fmt.Errorf("presence slug not found: %s", slug)
	}
	if err != nil {
		return Presence{}, err
	}
	if err := s.mirror(ctx, p); err != nil {
		return Presence{}, err
	}
	return toPresence(p), nil
}

func (s *CatalogPresenceStore) getByID(ctx context.Context, id string) (catalog.Presence, bool, error) {
	p, err := s.cat.GetPresence(ctx, id)
	if errors.Is(err, catalog.ErrNotFound) {
		return catalog.Presence{}, false, nil
	}
	if err != nil {
		return catalog.Presence{}, false, err
	}
	if err := s.mirror(ctx, p); err != nil {
		return catalog.Presence{}, false, err
	}
	return p, true, nil
}

func (s *CatalogPresenceStore) GetKind(ctx context.Context, presenceID string) (string, error) {
	p, ok, err := s.getByID(ctx, presenceID)
	if err != nil || !ok {
		return "", err
	}
	return p.Kind, nil
}

func (s *CatalogPresenceStore) List(ctx context.Context) ([]Presence, error) {
	rows, err := s.cat.ListPresences(ctx, catalog.KindReal)
	if err != nil {
		return nil, err
	}
	out := make([]Presence, 0, len(rows))
	for _, p := range rows {
		if err := s.mirror(ctx, p); err != nil {
			return nil, err
		}
		out = append(out, toPresence(p))
	}
	return out, nil
}

func (s *CatalogPresenceStore) create(ctx context.Context, displayName, slug, kind string) (string, error) {
	p := catalog.Presence{ID: uuid.NewString(), Slug: slug, DisplayName: displayName, Kind: kind}
	if kind == catalog.KindEval {
		p.Status = catalog.StatusActive
	}
	if err := s.cat.InsertPresence(ctx, p); err != nil {
		if catalog.IsUniqueViolation(err) {
			return "", fmt.Errorf("create presence: UNIQUE constraint failed: presences.slug: %w", err)
		}
		return "", err
	}
	if err := s.mirror(ctx, p); err != nil {
		return "", err
	}
	return p.ID, nil
}

func (s *CatalogPresenceStore) Create(ctx context.Context, displayName, slug string) (string, error) {
	return s.create(ctx, displayName, slug, catalog.KindReal)
}

func (s *CatalogPresenceStore) CreateEval(ctx context.Context, displayName, slug string) (string, error) {
	return s.create(ctx, displayName, slug, catalog.KindEval)
}

// SetSourcePresence records the real presence an eval clone was copied from,
// in both the catalog and the SQLite mirror.
func (s *CatalogPresenceStore) SetSourcePresence(ctx context.Context, id, sourceID string) error {
	if err := s.cat.SetSourcePresence(ctx, id, sourceID); err != nil {
		return err
	}
	return s.sqlite.SetSourcePresence(ctx, id, sourceID)
}

// SetCreatedBy records who registered a presence.
func (s *CatalogPresenceStore) SetCreatedBy(ctx context.Context, id, createdBy string) error {
	return s.cat.SetPresenceCreatedBy(ctx, id, createdBy)
}

func (s *CatalogPresenceStore) DeleteSlug(ctx context.Context, slug string) error {
	p, err := s.cat.GetPresenceBySlug(ctx, slug)
	if errors.Is(err, catalog.ErrNotFound) {
		return fmt.Errorf("presence slug not found: %s: %w", slug, sql.ErrNoRows)
	}
	if err != nil {
		return err
	}
	// SQLite first: its foreign keys are what can refuse the delete.
	if err := s.sqlite.DeleteSlug(ctx, slug); err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	return s.cat.DeletePresence(ctx, p.ID)
}

func (s *CatalogPresenceStore) PurgeEval(ctx context.Context, slug string) error {
	p, err := s.cat.GetPresenceBySlug(ctx, slug)
	if errors.Is(err, catalog.ErrNotFound) {
		return fmt.Errorf("presence slug not found: %s", slug)
	}
	if err != nil {
		return err
	}
	if p.Kind != catalog.KindEval {
		return fmt.Errorf("refuse to purge non-eval presence %q (kind=%s)", slug, p.Kind)
	}
	if err := s.mirror(ctx, p); err != nil {
		return err
	}
	if err := s.sqlite.PurgeEval(ctx, slug); err != nil {
		return err
	}
	return s.cat.DeletePresence(ctx, p.ID)
}

func (s *CatalogPresenceStore) GetDisplayName(ctx context.Context, presenceID string) (string, error) {
	p, ok, err := s.getByID(ctx, presenceID)
	if err != nil || !ok {
		return "", err
	}
	return p.DisplayName, nil
}

func (s *CatalogPresenceStore) GetSlug(ctx context.Context, presenceID string) (string, error) {
	p, ok, err := s.getByID(ctx, presenceID)
	if err != nil || !ok {
		return "", err
	}
	return p.Slug, nil
}

func (s *CatalogPresenceStore) UpdateDisplayName(ctx context.Context, presenceID, displayName string) error {
	if err := s.cat.SetPresenceDisplayName(ctx, presenceID, displayName); err != nil {
		if errors.Is(err, catalog.ErrNotFound) {
			return fmt.Errorf("update display name: presence not found: %s", presenceID)
		}
		return err
	}
	_, _, err := s.getByID(ctx, presenceID)
	return err
}

func (s *CatalogPresenceStore) ListPresenceSettings(ctx context.Context, presenceID string) ([]catalog.PresenceSettings, error) {
	return s.cat.ListPresenceSettings(ctx, presenceID)
}

func (s *CatalogPresenceStore) GetPresenceSettings(ctx context.Context, settingsID string) (catalog.PresenceSettings, error) {
	row, err := s.cat.GetPresenceSettings(ctx, settingsID)
	if err != nil {
		return catalog.PresenceSettings{}, err
	}
	return row, nil
}

func (s *CatalogPresenceStore) GetActiveSettings(ctx context.Context, presenceID string) (catalog.PresenceSettings, error) {
	row, err := s.cat.GetActiveSettings(ctx, presenceID)
	if err != nil {
		return catalog.PresenceSettings{}, err
	}
	return row, nil
}

func (s *CatalogPresenceStore) OpenDraft(ctx context.Context, presenceID string) (catalog.PresenceSettings, error) {
	return s.cat.OpenDraft(ctx, presenceID)
}

func (s *CatalogPresenceStore) InsertPresenceSettings(ctx context.Context, presenceID, documentJSON, createdBy string) (catalog.PresenceSettings, error) {
	row, err := s.cat.InsertPresenceSettings(ctx, presenceID, documentJSON, createdBy)
	if err != nil {
		return catalog.PresenceSettings{}, err
	}
	if err := s.sqlite.UpsertSettingsMirror(ctx, row); err != nil {
		return catalog.PresenceSettings{}, err
	}
	return row, nil
}

func (s *CatalogPresenceStore) UpdatePresenceSettingsDocument(ctx context.Context, settingsID, documentJSON string) error {
	if err := s.cat.UpdatePresenceSettingsDocument(ctx, settingsID, documentJSON); err != nil {
		return err
	}
	row, err := s.cat.GetPresenceSettings(ctx, settingsID)
	if err != nil {
		return err
	}
	return s.sqlite.UpsertSettingsMirror(ctx, row)
}

func (s *CatalogPresenceStore) DeletePresenceSettings(ctx context.Context, settingsID string) error {
	if err := s.cat.DeletePresenceSettings(ctx, settingsID); err != nil {
		return err
	}
	return s.sqlite.DeleteSettingsByID(ctx, settingsID)
}

func (s *CatalogPresenceStore) DeployPresenceSettings(ctx context.Context, presenceID, settingsID string) error {
	if err := s.cat.DeployPresenceSettings(ctx, presenceID, settingsID); err != nil {
		return err
	}
	p, err := s.cat.GetPresence(ctx, presenceID)
	if err != nil {
		return err
	}
	return s.mirror(ctx, p)
}

func (s *CatalogPresenceStore) FreezePresenceSettings(ctx context.Context, settingsID string) error {
	if err := s.cat.FreezePresenceSettings(ctx, settingsID); err != nil {
		return err
	}
	row, err := s.cat.GetPresenceSettings(ctx, settingsID)
	if err != nil {
		return err
	}
	return s.sqlite.UpsertSettingsMirror(ctx, row)
}

// OpenPresenceStore returns the catalog-backed store when a Postgres URL is
// configured, or the plain SQLite repo otherwise. The returned closer is nil
// for SQLite.
func OpenPresenceStore(ctx context.Context, postgresURL string, db *DB) (PresenceStore, *catalog.Store, error) {
	if postgresURL == "" {
		return NewPresenceRepo(db), nil, nil
	}
	cat, err := catalog.Open(ctx, postgresURL)
	if err != nil {
		return nil, nil, err
	}
	store := NewCatalogPresenceStore(cat, db)
	if err := store.Sync(ctx); err != nil {
		cat.Close()
		return nil, nil, fmt.Errorf("catalog sync: %w", err)
	}
	slog.Info("presence store: postgres catalog with sqlite mirror")
	return store, cat, nil
}
