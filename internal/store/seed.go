package store

import (
	"context"
	"log/slog"
	"math/rand/v2"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/MSNS-DEV/syncbay-template-go-fiber/internal/shortener"
)

// DemoCode is the code of the main seeded link, linked from the home page.
const DemoCode = "syncbay"

type demoLink struct {
	code, url string
	perDay    int
}

var demoLinks = []demoLink{
	{DemoCode, "https://syncbay.app", 9},
	{"gofiber", "https://gofiber.io", 4},
}

var (
	demoReferrers = []string{"direct", "news.ycombinator.com", "github.com", "x.com", "reddit.com", "linkedin.com"}
	demoBrowsers  = []string{"Chrome", "Chrome", "Safari", "Firefox", "Edge", "Bot"}
	demoCountries = []string{"US", "DE", "GB", "IN", "BR", "JP", ""}
)

// SeedDemoData inserts the demo links with 14 days of clicks, but only into an empty database.
// The demo links get random edit tokens that are never shown, so they cannot be modified.
func SeedDemoData(ctx context.Context, s *Store, now time.Time, log *slog.Logger) error {
	return pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock($1)`, migrationLockID+1); err != nil {
			return err
		}
		var n int64
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM links`).Scan(&n); err != nil {
			return err
		}
		if n > 0 {
			return nil
		}
		rng := rand.New(rand.NewPCG(42, 2026)) // deterministic demo data
		total := 0
		for _, d := range demoLinks {
			_, hash, err := shortener.NewEditToken()
			if err != nil {
				return err
			}
			var id int64
			if err := tx.QueryRow(ctx, `INSERT INTO links (code, target_url, edit_token_hash, created_at)
				VALUES ($1, $2, $3, $4) RETURNING id`, d.code, d.url, hash, now.AddDate(0, 0, -20)).Scan(&id); err != nil {
				return err
			}
			rows := [][]any{}
			for day := shortener.StatsDays - 1; day >= 0; day-- {
				clicks := d.perDay/2 + rng.IntN(d.perDay+1) + (shortener.StatsDays-day)/3
				for i := 0; i < clicks; i++ {
					at := now.AddDate(0, 0, -day).Add(-time.Duration(rng.IntN(20*60)) * time.Minute)
					var country any
					if c := demoCountries[rng.IntN(len(demoCountries))]; c != "" {
						country = c
					}
					rows = append(rows, []any{id, at, demoReferrers[rng.IntN(len(demoReferrers))],
						demoBrowsers[rng.IntN(len(demoBrowsers))], country})
				}
			}
			if _, err := tx.CopyFrom(ctx, pgx.Identifier{"clicks"},
				[]string{"link_id", "clicked_at", "referrer_host", "ua_family", "country"}, pgx.CopyFromRows(rows)); err != nil {
				return err
			}
			total += len(rows)
		}
		log.Info("demo data seeded", "links", len(demoLinks), "clicks", total)
		return nil
	})
}
