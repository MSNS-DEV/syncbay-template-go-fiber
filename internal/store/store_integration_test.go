//go:build integration

package store_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/MSNS-DEV/syncbay-template-go-fiber/internal/shortener"
	"github.com/MSNS-DEV/syncbay-template-go-fiber/internal/store"
	"github.com/MSNS-DEV/syncbay-template-go-fiber/internal/testdb"
)

var ctx = context.Background()

func hash(t *testing.T) []byte {
	_, h, err := shortener.NewEditToken()
	if err != nil {
		t.Fatal(err)
	}
	return h
}

func TestMigrateIsIdempotent(t *testing.T) {
	s := testdb.Fresh(t, "it_store_migrate")
	for i := 0; i < 2; i++ {
		if err := store.Migrate(ctx, s.Pool, testdb.Quiet); err != nil {
			t.Fatalf("run %d: %v", i, err)
		}
	}
	var n int
	if err := s.Pool.QueryRow(ctx, `SELECT count(*) FROM schema_migrations`).Scan(&n); err != nil || n != 1 {
		t.Fatalf("schema_migrations rows = %d, err %v", n, err)
	}
}

func TestCreateGetAndCaseInsensitiveUniqueness(t *testing.T) {
	s := testdb.Fresh(t, "it_store_links")
	l, err := s.CreateLink(ctx, "Promo", "https://example.com", hash(t))
	if err != nil {
		t.Fatal(err)
	}
	if l.ID == 0 || l.CreatedAt.IsZero() {
		t.Fatalf("link not populated: %+v", l)
	}
	if _, err := s.CreateLink(ctx, "promo", "https://example.org", hash(t)); !errors.Is(err, store.ErrCodeTaken) {
		t.Fatalf("want ErrCodeTaken, got %v", err)
	}
	got, err := s.GetLink(ctx, "Promo")
	if err != nil || got.TargetURL != "https://example.com" || got.Disabled {
		t.Fatalf("get: %+v %v", got, err)
	}
	if _, err := s.GetLink(ctx, "promo"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("lookup is exact-case; want ErrNotFound, got %v", err)
	}
	if err := s.SetDisabled(ctx, l.ID, true); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.GetLink(ctx, "Promo"); !got.Disabled {
		t.Fatal("link should be disabled")
	}
	if err := s.DeleteLink(ctx, l.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteLink(ctx, l.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("second delete: %v", err)
	}
}

func TestStatsAggregation(t *testing.T) {
	s := testdb.Fresh(t, "it_store_stats")
	l, err := s.CreateLink(ctx, "stats1", "https://example.com", hash(t))
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 3, 14, 12, 0, 0, 0, time.UTC)
	batch := []store.Click{
		{LinkID: l.ID, At: now, ReferrerHost: "github.com", UAFamily: "Chrome", Country: "DE"},
		{LinkID: l.ID, At: now.Add(-time.Hour), ReferrerHost: "github.com", UAFamily: "Firefox", Country: "DE"},
		{LinkID: l.ID, At: time.Date(2026, 3, 13, 23, 59, 0, 0, time.UTC), ReferrerHost: "direct", UAFamily: "Chrome"},
		{LinkID: l.ID, At: time.Date(2026, 3, 1, 0, 0, 1, 0, time.UTC), ReferrerHost: "x.com", UAFamily: "Safari", Country: "US"},
		{LinkID: l.ID, At: time.Date(2026, 2, 28, 23, 0, 0, 0, time.UTC), ReferrerHost: "x.com", UAFamily: "Chrome"}, // outside 14 days
		{LinkID: 999999, At: now, ReferrerHost: "direct", UAFamily: "Bot"},                                           // unknown link: skipped
	}
	n, err := s.InsertClicks(ctx, batch)
	if err != nil {
		t.Fatal(err)
	}
	if n != 5 {
		t.Fatalf("inserted %d, want 5 (unknown link skipped)", n)
	}
	st, err := s.LinkStats(ctx, l.ID, now)
	if err != nil {
		t.Fatal(err)
	}
	if st.Total != 5 || len(st.Daily) != 14 {
		t.Fatalf("total %d, days %d", st.Total, len(st.Daily))
	}
	if st.Daily[13].Count != 2 || st.Daily[12].Count != 1 || st.Daily[0].Count != 1 {
		t.Fatalf("daily %+v", st.Daily)
	}
	if st.Referrers[0] != (store.Count{Key: "github.com", Count: 2}) || st.Referrers[1] != (store.Count{Key: "x.com", Count: 2}) {
		t.Fatalf("referrers %+v", st.Referrers)
	}
	if st.Browsers[0] != (store.Count{Key: "Chrome", Count: 3}) {
		t.Fatalf("browsers %+v", st.Browsers)
	}
	if len(st.Countries) != 2 || st.Countries[0] != (store.Count{Key: "DE", Count: 2}) {
		t.Fatalf("countries %+v (NULL countries must be excluded)", st.Countries)
	}
	links, clicks, err := s.Totals(ctx)
	if err != nil || links != 1 || clicks != 5 {
		t.Fatalf("totals %d/%d %v", links, clicks, err)
	}
	// Deleting the link cascades to its clicks.
	if err := s.DeleteLink(ctx, l.ID); err != nil {
		t.Fatal(err)
	}
	if _, clicks, _ := s.Totals(ctx); clicks != 0 {
		t.Fatalf("clicks after delete: %d", clicks)
	}
}

func TestSeedOnlyIntoEmptyDatabase(t *testing.T) {
	s := testdb.Fresh(t, "it_store_seed")
	now := time.Now()
	if err := store.SeedDemoData(ctx, s, now, testdb.Quiet); err != nil {
		t.Fatal(err)
	}
	links, clicks, _ := s.Totals(ctx)
	if links != 2 || clicks < 100 {
		t.Fatalf("seeded %d links / %d clicks", links, clicks)
	}
	if err := store.SeedDemoData(ctx, s, now, testdb.Quiet); err != nil {
		t.Fatal(err)
	}
	if again, _, _ := s.Totals(ctx); again != links {
		t.Fatalf("second seed added links: %d -> %d", links, again)
	}
	st, err := s.LinkStats(ctx, mustGet(t, s, store.DemoCode).ID, now)
	if err != nil || st.Daily[13].Count == 0 || len(st.Referrers) == 0 {
		t.Fatalf("demo stats look empty: %+v %v", st, err)
	}
}

func mustGet(t *testing.T, s *store.Store, code string) store.Link {
	l, err := s.GetLink(ctx, code)
	if err != nil {
		t.Fatal(err)
	}
	return l
}
