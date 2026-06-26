package data

import (
	"context"
	"fmt"
	"log/slog"
	"sort"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// ---- Pool constructor -------------------------------------------------------

// NewPool creates a pgxpool from a Postgres URL. Ping uses a 10-second timeout
// so callers that retry with NewPoolWithRetry fail fast rather than waiting for
// the OS TCP timeout (~2 min) on each attempt.
func NewPool(ctx context.Context, url string) (*pgxpool.Pool, error) {
	cfg, err := pgxpool.ParseConfig(url)
	if err != nil {
		return nil, fmt.Errorf("parse db url: %w", err)
	}
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, fmt.Errorf("connect db: %w", err)
	}
	// 60s allows PostgreSQL to finish WAL recovery after unclean shutdown before
	// we give up on a single ping attempt.
	pingCtx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	if err := pool.Ping(pingCtx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("ping db: %w", err)
	}
	return pool, nil
}

// NewPoolWithRetry retries NewPool every 5 seconds until success or maxWait elapses.
func NewPoolWithRetry(ctx context.Context, url string, maxWait time.Duration) (*pgxpool.Pool, error) {
	deadline := time.Now().Add(maxWait)
	attempt := 0
	for {
		attempt++
		pool, err := NewPool(ctx, url)
		if err == nil {
			return pool, nil
		}
		if time.Now().After(deadline) {
			return nil, fmt.Errorf("db not available after %s: %w", maxWait, err)
		}
		slog.Warn("db not ready, retrying in 5s", "attempt", attempt, "err", err)
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(5 * time.Second):
		}
	}
}

// ---- ConversationRepo -------------------------------------------------------

type ConversationRepo struct{ pool *pgxpool.Pool }

func NewConversationRepo(pool *pgxpool.Pool) *ConversationRepo {
	return &ConversationRepo{pool: pool}
}

// Pool returns the underlying pool for direct queries in pipeline-worker.
func (r *ConversationRepo) Pool() *pgxpool.Pool { return r.pool }

func (r *ConversationRepo) Save(ctx context.Context, t Turn) (string, error) {
	var id string
	err := r.pool.QueryRow(ctx, `
		INSERT INTO conversations
			(session_id, presence_id, listener_id, mode, role, content_text)
		VALUES ($1, $2, NULLIF($3,''), $4, $5, $6)
		RETURNING id`,
		t.SessionID, t.PresenceID, t.ListenerID, t.Mode, t.Role, t.ContentText,
	).Scan(&id)
	if err != nil {
		return "", fmt.Errorf("save conversation: %w", err)
	}
	return id, nil
}

func (r *ConversationRepo) UpdateEmbedding(ctx context.Context, id string, vec []float32) error {
	_, err := r.pool.Exec(ctx,
		`UPDATE conversations SET embedding = $1 WHERE id = $2 AND embedding IS NULL`,
		pgvector(vec), id,
	)
	return err
}

func (r *ConversationRepo) RecallByListener(
	ctx context.Context, listenerID, presenceID string, queryVec []float32, k int,
) ([]Turn, error) {
	if len(queryVec) == 0 {
		return r.RecallByListenerFTS(ctx, listenerID, presenceID, "", k)
	}
	rows, err := r.pool.Query(ctx, `
		SELECT id, session_id, presence_id, COALESCE(listener_id,''), mode, role,
		       content_text, created_at
		FROM conversations
		WHERE listener_id = $1
		  AND presence_id = $2
		  AND embedding IS NOT NULL
		ORDER BY embedding <=> $3
		LIMIT $4`,
		listenerID, presenceID, pgvector(queryVec), k,
	)
	if err != nil {
		return nil, fmt.Errorf("recall listener: %w", err)
	}
	return scanTurns(rows)
}

func (r *ConversationRepo) RecallByListenerFTS(
	ctx context.Context, listenerID, presenceID, query string, k int,
) ([]Turn, error) {
	var rows pgx.Rows
	var err error
	if query == "" {
		rows, err = r.pool.Query(ctx, `
			SELECT id, session_id, presence_id, COALESCE(listener_id,''), mode, role,
			       content_text, created_at
			FROM conversations
			WHERE listener_id = $1 AND presence_id = $2
			ORDER BY created_at DESC
			LIMIT $3`,
			listenerID, presenceID, k,
		)
	} else {
		rows, err = r.pool.Query(ctx, `
			SELECT id, session_id, presence_id, COALESCE(listener_id,''), mode, role,
			       content_text, created_at
			FROM conversations
			WHERE listener_id = $1
			  AND presence_id = $2
			  AND search_body @@@ $3
			LIMIT $4`,
			listenerID, presenceID, query, k,
		)
	}
	if err != nil {
		return nil, fmt.Errorf("recall fts: %w", err)
	}
	return scanTurns(rows)
}

func (r *ConversationRepo) Recent(
	ctx context.Context, listenerID, presenceID string, k int,
) ([]Turn, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT id, session_id, presence_id, COALESCE(listener_id,''), mode, role,
		       content_text, created_at
		FROM conversations
		WHERE listener_id = $1 AND presence_id = $2
		ORDER BY created_at DESC
		LIMIT $3`,
		listenerID, presenceID, k,
	)
	if err != nil {
		return nil, fmt.Errorf("recent turns: %w", err)
	}
	return scanTurns(rows)
}

func (r *ConversationRepo) BySession(ctx context.Context, sessionID string) ([]Turn, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT id, session_id, presence_id, COALESCE(listener_id,''), mode, role,
		       content_text, created_at
		FROM conversations
		WHERE session_id = $1
		ORDER BY created_at ASC`,
		sessionID,
	)
	if err != nil {
		return nil, fmt.Errorf("by session: %w", err)
	}
	return scanTurns(rows)
}

func scanTurns(rows pgx.Rows) ([]Turn, error) {
	defer rows.Close()
	var out []Turn
	for rows.Next() {
		var t Turn
		if err := rows.Scan(
			&t.ID, &t.SessionID, &t.PresenceID, &t.ListenerID,
			&t.Mode, &t.Role, &t.ContentText, &t.CreatedAt,
		); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// ---- WikiPageRepo -----------------------------------------------------------

type WikiPageRepo struct{ pool *pgxpool.Pool }

func NewWikiPageRepo(pool *pgxpool.Pool) *WikiPageRepo {
	return &WikiPageRepo{pool: pool}
}

// Pool returns the underlying pool for direct queries in pipeline-worker.
func (r *WikiPageRepo) Pool() *pgxpool.Pool { return r.pool }

func (r *WikiPageRepo) Upsert(
	ctx context.Context,
	presenceID, path, title, content string,
	mtime time.Time,
) (string, error) {
	var id string
	err := r.pool.QueryRow(ctx, `
		INSERT INTO wiki_pages (presence_id, path, title, content, file_mtime)
		VALUES ($1, $2, $3, $4, $5)
		ON CONFLICT (presence_id, path) DO UPDATE
		  SET title = EXCLUDED.title,
		      content = EXCLUDED.content,
		      file_mtime = EXCLUDED.file_mtime,
		      indexed_at = now(),
		      embedding = NULL
		RETURNING id`,
		presenceID, path, title, content, mtime,
	).Scan(&id)
	if err != nil {
		return "", fmt.Errorf("upsert wiki page: %w", err)
	}
	return id, nil
}

func (r *WikiPageRepo) UpdateEmbedding(ctx context.Context, id string, vec []float32) error {
	_, err := r.pool.Exec(ctx,
		`UPDATE wiki_pages SET embedding = $1 WHERE id = $2 AND embedding IS NULL`,
		pgvector(vec), id,
	)
	return err
}

func (r *WikiPageRepo) DeleteByPath(ctx context.Context, presenceID, path string) error {
	_, err := r.pool.Exec(ctx,
		`DELETE FROM wiki_pages WHERE presence_id = $1 AND path = $2`,
		presenceID, path,
	)
	return err
}

func (r *WikiPageRepo) GetMtime(ctx context.Context, presenceID, path string) (time.Time, error) {
	var t time.Time
	err := r.pool.QueryRow(ctx,
		`SELECT file_mtime FROM wiki_pages WHERE presence_id = $1 AND path = $2`,
		presenceID, path,
	).Scan(&t)
	if err == pgx.ErrNoRows {
		return time.Time{}, nil
	}
	return t, err
}

// Search performs hybrid BM25 + ANN with Reciprocal Rank Fusion.
func (r *WikiPageRepo) Search(
	ctx context.Context, presenceID, query string, queryVec []float32, k int,
) ([]WikiHit, error) {
	rrfScores := make(map[string]float64)
	excerpts := make(map[string]string)
	titles := make(map[string]string)
	paths := make(map[string]string)

	const rrfK = 60

	// BM25 leg
	if query != "" {
		rows, err := r.pool.Query(ctx, `
			SELECT id, path, title,
			       LEFT(content, 300) AS excerpt,
			       ROW_NUMBER() OVER () AS rank
			FROM wiki_pages
			WHERE presence_id = $1 AND search_body @@@ $2
			LIMIT $3`,
			presenceID, query, k*2,
		)
		if err == nil {
			defer rows.Close()
			for rows.Next() {
				var id, p, t, exc string
				var rank int64
				if err := rows.Scan(&id, &p, &t, &exc, &rank); err == nil {
					rrfScores[id] += 1.0 / float64(rank+rrfK)
					paths[id] = p
					titles[id] = t
					excerpts[id] = exc
				}
			}
		}
	}

	// ANN leg
	if len(queryVec) > 0 {
		rows, err := r.pool.Query(ctx, `
			SELECT id, path, title,
			       LEFT(content, 300) AS excerpt,
			       ROW_NUMBER() OVER (ORDER BY embedding <=> $3) AS rank
			FROM wiki_pages
			WHERE presence_id = $1 AND embedding IS NOT NULL
			ORDER BY embedding <=> $3
			LIMIT $2`,
			presenceID, k*2, pgvector(queryVec),
		)
		if err == nil {
			defer rows.Close()
			for rows.Next() {
				var id, p, t, exc string
				var rank int64
				if err := rows.Scan(&id, &p, &t, &exc, &rank); err == nil {
					rrfScores[id] += 1.0 / float64(rank+rrfK)
					if _, ok := paths[id]; !ok {
						paths[id] = p
						titles[id] = t
						excerpts[id] = exc
					}
				}
			}
		}
	}

	type scored struct {
		id    string
		score float64
	}
	var merged []scored
	for id, s := range rrfScores {
		merged = append(merged, scored{id, s})
	}
	sort.Slice(merged, func(i, j int) bool { return merged[i].score > merged[j].score })
	if len(merged) > k {
		merged = merged[:k]
	}

	hits := make([]WikiHit, 0, len(merged))
	for _, m := range merged {
		hits = append(hits, WikiHit{
			ID:         m.id,
			PresenceID: presenceID,
			Path:       paths[m.id],
			Title:      titles[m.id],
			Excerpt:    excerpts[m.id],
			RRFScore:   m.score,
		})
	}
	return hits, nil
}

func (r *WikiPageRepo) Get(ctx context.Context, presenceID, path string) (*WikiPage, error) {
	var p WikiPage
	err := r.pool.QueryRow(ctx, `
		SELECT id, presence_id, path, COALESCE(title,''), content, file_mtime, indexed_at
		FROM wiki_pages
		WHERE presence_id = $1 AND path = $2`,
		presenceID, path,
	).Scan(&p.ID, &p.PresenceID, &p.Path, &p.Title, &p.Content, &p.FileMtime, &p.IndexedAt)
	if err == pgx.ErrNoRows {
		return nil, fmt.Errorf("wiki page not found: %s", path)
	}
	if err != nil {
		return nil, fmt.Errorf("get wiki page: %w", err)
	}
	return &p, nil
}

func (r *WikiPageRepo) List(ctx context.Context, presenceID, folderPrefix string) ([]string, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT path FROM wiki_pages
		WHERE presence_id = $1 AND path LIKE $2
		ORDER BY path`,
		presenceID, folderPrefix+"%",
	)
	if err != nil {
		return nil, fmt.Errorf("list wiki pages: %w", err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var p string
		if err := rows.Scan(&p); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// ---- WikiLogRepo ------------------------------------------------------------

type WikiLogRepo struct{ pool *pgxpool.Pool }

func NewWikiLogRepo(pool *pgxpool.Pool) *WikiLogRepo {
	return &WikiLogRepo{pool: pool}
}

func (r *WikiLogRepo) Append(
	ctx context.Context,
	presenceID, sessionID, op, path, summary string,
) error {
	var sessArg *string
	if sessionID != "" {
		sessArg = &sessionID
	}
	_, err := r.pool.Exec(ctx, `
		INSERT INTO wiki_log (presence_id, session_id, op, path, summary)
		VALUES ($1, $2, $3, $4, $5)`,
		presenceID, sessArg, op, path, summary,
	)
	return err
}

func (r *WikiLogRepo) Recent(ctx context.Context, presenceID string, k int) ([]WikiLogEntry, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT id, presence_id, COALESCE(session_id::text,''), op, path, COALESCE(summary,''), occurred_at
		FROM wiki_log
		WHERE presence_id = $1
		ORDER BY occurred_at DESC
		LIMIT $2`,
		presenceID, k,
	)
	if err != nil {
		return nil, fmt.Errorf("recent wiki log: %w", err)
	}
	defer rows.Close()
	var out []WikiLogEntry
	for rows.Next() {
		var e WikiLogEntry
		if err := rows.Scan(
			&e.ID, &e.PresenceID, &e.SessionID, &e.Op, &e.Path, &e.Summary, &e.OccurredAt,
		); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// ---- PresenceRepo ----------------------------------------------------------

type PresenceRepo struct{ pool *pgxpool.Pool }

func NewPresenceRepo(pool *pgxpool.Pool) *PresenceRepo {
	return &PresenceRepo{pool: pool}
}

// Pool returns the underlying pool for direct queries in pipeline-worker.
func (r *PresenceRepo) Pool() *pgxpool.Pool { return r.pool }

func (r *PresenceRepo) ResolveSlug(ctx context.Context, slug string) (string, error) {
	var id string
	err := r.pool.QueryRow(ctx,
		`SELECT id FROM presences WHERE slug = $1`, slug,
	).Scan(&id)
	if err == pgx.ErrNoRows {
		return "", fmt.Errorf("presence slug not found: %s", slug)
	}
	if err != nil {
		return "", fmt.Errorf("resolve slug: %w", err)
	}
	return id, nil
}

func (r *PresenceRepo) List(ctx context.Context) ([]Presence, error) {
	rows, err := r.pool.Query(ctx,
		`SELECT id, COALESCE(slug,''), display_name, created_at
		   FROM presences ORDER BY display_name`,
	)
	if err != nil {
		return nil, fmt.Errorf("list presences: %w", err)
	}
	defer rows.Close()
	var out []Presence
	for rows.Next() {
		var p Presence
		if err := rows.Scan(&p.ID, &p.Slug, &p.DisplayName, &p.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func (r *PresenceRepo) Create(ctx context.Context, displayName, slug string) (string, error) {
	// presences requires a donor_id FK. For the prototype we create a system user+donor
	// if one does not exist, keyed by a fixed sentinel UUID so repeated calls are idempotent.
	const systemUserID = "00000000-0000-0000-0000-000000000001"
	_, err := r.pool.Exec(ctx,
		`INSERT INTO users (id, display_name) VALUES ($1, 'system') ON CONFLICT (id) DO NOTHING`,
		systemUserID,
	)
	if err != nil {
		return "", fmt.Errorf("ensure system user: %w", err)
	}
	_, err = r.pool.Exec(ctx,
		`INSERT INTO donors (id, user_id) VALUES ($1, $2) ON CONFLICT (id) DO NOTHING`,
		systemUserID, systemUserID,
	)
	if err != nil {
		return "", fmt.Errorf("ensure system donor: %w", err)
	}
	var id string
	err = r.pool.QueryRow(ctx,
		`INSERT INTO presences (donor_id, display_name, slug) VALUES ($1, $2, $3)
		   RETURNING id`,
		systemUserID, displayName, slug,
	).Scan(&id)
	if err != nil {
		return "", fmt.Errorf("create presence: %w", err)
	}
	return id, nil
}

// ---- pgvector helper -------------------------------------------------------

// pgvector converts a []float32 to a Postgres-compatible pgvector string representation.
// pgx sends it as a text parameter; Postgres casts it to vector automatically.
func pgvector(v []float32) string {
	if len(v) == 0 {
		return ""
	}
	b := make([]byte, 0, 2+len(v)*8)
	b = append(b, '[')
	for i, f := range v {
		if i > 0 {
			b = append(b, ',')
		}
		b = fmt.Appendf(b, "%.6f", f)
	}
	b = append(b, ']')
	return string(b)
}
