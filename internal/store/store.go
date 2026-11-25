// Package store is the PostgreSQL persistence layer (pgx v5 pool, parameterised queries only).
package store

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/MSNS-DEV/syncbay-template-go-fiber/internal/shortener"
)

var (
	// ErrNotFound means no link has that code.
	ErrNotFound = errors.New("link not found")
	// ErrCodeTaken means the code (case-insensitively) already exists.
	ErrCodeTaken = errors.New("code already taken")
)

// Store wraps the connection pool.
type Store struct{ Pool *pgxpool.Pool }

// Connect opens a pool with maxConns connections and verifies it with a ping.
func Connect(ctx context.Context, databaseURL string, maxConns int32) (*pgxpool.Pool, error) {
	cfg, err := pgxpool.ParseConfig(databaseURL)
	if err != nil {
		return nil, fmt.Errorf("parse DATABASE_URL: %w", err)
	}
	cfg.MaxConns = maxConns
	cfg.MinConns = 0
	cfg.MaxConnIdleTime = 5 * time.Minute
	cfg.HealthCheckPeriod = time.Minute
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, fmt.Errorf("open pool: %w", err)
	}
	return pool, nil
}

// Link is a stored short link.
type Link struct {
	ID            int64
	Code          string
	TargetURL     string
	EditTokenHash []byte
	Disabled      bool
	CreatedAt     time.Time
}

// Ping runs the cheap health query.
func (s *Store) Ping(ctx context.Context) error {
	_, err := s.Pool.Exec(ctx, `SELECT 1`)
	return err
}

// CreateLink inserts a link. It returns ErrCodeTaken when the code exists case-insensitively.
func (s *Store) CreateLink(ctx context.Context, code, targetURL string, tokenHash []byte) (Link, error) {
	l := Link{Code: code, TargetURL: targetURL, EditTokenHash: tokenHash}
	err := s.Pool.QueryRow(ctx,
		`INSERT INTO links (code, target_url, edit_token_hash) VALUES ($1, $2, $3) RETURNING id, created_at`,
		code, targetURL, tokenHash).Scan(&l.ID, &l.CreatedAt)
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return Link{}, ErrCodeTaken
		}
		return Link{}, err
	}
	return l, nil
}

// GetLink loads a link by its exact code.
func (s *Store) GetLink(ctx context.Context, code string) (Link, error) {
	var l Link
	err := s.Pool.QueryRow(ctx,
		`SELECT id, code, target_url, edit_token_hash, disabled, created_at FROM links WHERE code = $1`, code).
		Scan(&l.ID, &l.Code, &l.TargetURL, &l.EditTokenHash, &l.Disabled, &l.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return Link{}, ErrNotFound
	}
	return l, err
}

// SetDisabled enables or disables a link.
func (s *Store) SetDisabled(ctx context.Context, id int64, disabled bool) error {
	tag, err := s.Pool.Exec(ctx, `UPDATE links SET disabled = $2 WHERE id = $1`, id, disabled)
	if err == nil && tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return err
}

// DeleteLink removes a link and (by cascade) its clicks.
func (s *Store) DeleteLink(ctx context.Context, id int64) error {
	tag, err := s.Pool.Exec(ctx, `DELETE FROM links WHERE id = $1`, id)
	if err == nil && tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return err
}

// Click is one recorded redirect.
type Click struct {
	LinkID       int64
	At           time.Time
	ReferrerHost string
	UAFamily     string
	Country      string // "" = unknown
}

// InsertClicks stores a batch of clicks in one statement. Clicks of links deleted in the meantime
// are skipped instead of failing the batch.
func (s *Store) InsertClicks(ctx context.Context, batch []Click) (int64, error) {
	if len(batch) == 0 {
		return 0, nil
	}
	ids := make([]int64, len(batch))
	ats := make([]time.Time, len(batch))
	refs := make([]string, len(batch))
	uas := make([]string, len(batch))
	countries := make([]*string, len(batch))
	for i, c := range batch {
		ids[i], ats[i], refs[i], uas[i] = c.LinkID, c.At, c.ReferrerHost, c.UAFamily
		if c.Country != "" {
			country := c.Country
			countries[i] = &country
		}
	}
	tag, err := s.Pool.Exec(ctx, `
		INSERT INTO clicks (link_id, clicked_at, referrer_host, ua_family, country)
		SELECT u.link_id, u.clicked_at, u.referrer_host, u.ua_family, u.country
		FROM unnest($1::bigint[], $2::timestamptz[], $3::text[], $4::text[], $5::text[])
		     AS u(link_id, clicked_at, referrer_host, ua_family, country)
		WHERE EXISTS (SELECT 1 FROM links l WHERE l.id = u.link_id)`,
		ids, ats, refs, uas, countries)
	if err != nil {
		return 0, err
	}
	return tag.RowsAffected(), nil
}

// Count is a labelled count, e.g. a referrer host and its clicks.
type Count struct {
	Key   string
	Count int64
}

// Stats is everything the stats page shows.
type Stats struct {
	Total     int64
	Daily     []shortener.DayCount
	Referrers []Count
	Browsers  []Count
	Countries []Count
}

// LinkStats aggregates the clicks of one link. Daily counts cover the last StatsDays UTC days
// ending with now; the breakdowns cover all time (top 5 each).
func (s *Store) LinkStats(ctx context.Context, linkID int64, now time.Time) (Stats, error) {
	var st Stats
	if err := s.Pool.QueryRow(ctx, `SELECT count(*) FROM clicks WHERE link_id = $1`, linkID).Scan(&st.Total); err != nil {
		return st, err
	}
	start := shortener.FillDays(nil, now, shortener.StatsDays)[0].Day
	rows, err := s.Pool.Query(ctx, `
		SELECT date_trunc('day', clicked_at AT TIME ZONE 'UTC') AS day, count(*)
		FROM clicks WHERE link_id = $1 AND clicked_at >= $2
		GROUP BY day`, linkID, start)
	if err != nil {
		return st, err
	}
	perDay := map[time.Time]int64{}
	for rows.Next() {
		var d time.Time
		var n int64
		if err := rows.Scan(&d, &n); err != nil {
			rows.Close()
			return st, err
		}
		perDay[time.Date(d.Year(), d.Month(), d.Day(), 0, 0, 0, 0, time.UTC)] = n
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return st, err
	}
	st.Daily = shortener.FillDays(perDay, now, shortener.StatsDays)

	breakdown := func(column string) ([]Count, error) {
		// column is one of three constants below, never user input.
		rows, err := s.Pool.Query(ctx, `SELECT `+column+`, count(*) AS n FROM clicks
			WHERE link_id = $1 AND `+column+` IS NOT NULL GROUP BY 1 ORDER BY n DESC, 1 LIMIT 5`, linkID)
		if err != nil {
			return nil, err
		}
		return pgx.CollectRows(rows, func(r pgx.CollectableRow) (Count, error) {
			var c Count
			err := r.Scan(&c.Key, &c.Count)
			return c, err
		})
	}
	if st.Referrers, err = breakdown("referrer_host"); err != nil {
		return st, err
	}
	if st.Browsers, err = breakdown("ua_family"); err != nil {
		return st, err
	}
	if st.Countries, err = breakdown("country"); err != nil {
		return st, err
	}
	return st, nil
}

// Totals returns the number of links and clicks, for the home page.
func (s *Store) Totals(ctx context.Context) (links, clicks int64, err error) {
	err = s.Pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM links), (SELECT count(*) FROM clicks)`).Scan(&links, &clicks)
	return
}
