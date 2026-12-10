package schema_test

import (
	"database/sql"
	"os"
	"strings"
	"testing"

	"github.com/sacortesro/a-que-voto/test/dbtest"
)

var seededLegislatures = []struct{ label, start, end string }{
	{"2026 - 2027", "2026-07-20", "2027-07-19"},
	{"2027 - 2028", "2027-07-20", "2028-07-19"},
	{"2028 - 2029", "2028-07-20", "2029-07-19"},
	{"2029 - 2030", "2029-07-20", "2030-07-19"},
}

func termSeedUp(t *testing.T) string {
	t.Helper()
	raw, err := os.ReadFile("../../sql/schema/29_term_seed.sql")
	if err != nil {
		t.Fatalf("read migration: %v", err)
	}
	up, _, _ := strings.Cut(string(raw), "-- +goose Down")
	return up
}

func seedCounts(t *testing.T, tx *sql.Tx) (terms, legislatures int) {
	t.Helper()
	err := tx.QueryRow(`SELECT
		(SELECT count(*) FROM term WHERE label = '2026 - 2030'),
		(SELECT count(*) FROM legislature WHERE term_id = (SELECT id FROM term WHERE label = '2026 - 2030'))`).
		Scan(&terms, &legislatures)
	if err != nil {
		t.Fatalf("count seed: %v", err)
	}
	return terms, legislatures
}

func TestTermSeed(t *testing.T) {
	db := dbtest.Open(t)

	t.Run("term and four legislatures seeded", func(t *testing.T) {
		var start, end string
		err := db.QueryRow(`SELECT start_date::text, end_date::text FROM term WHERE label = '2026 - 2030'`).Scan(&start, &end)
		if err != nil {
			t.Fatalf("term: %v", err)
		}
		if start != "2026-07-20" || end != "2030-07-19" {
			t.Fatalf("term = %s..%s, want 2026-07-20..2030-07-19", start, end)
		}
		for _, want := range seededLegislatures {
			var s, e string
			var inTerm bool
			err := db.QueryRow(`SELECT l.start_date::text, l.end_date::text, l.term_id = t.id
				FROM legislature l, term t WHERE l.label = $1 AND t.label = '2026 - 2030'`, want.label).Scan(&s, &e, &inTerm)
			if err != nil {
				t.Fatalf("%s: %v", want.label, err)
			}
			if s != want.start || e != want.end || !inTerm {
				t.Fatalf("%s = %s..%s inTerm=%v, want %s..%s in term", want.label, s, e, inTerm, want.start, want.end)
			}
		}
	})

	t.Run("rerun creates no rows and keeps ids", func(t *testing.T) {
		tx := dbtest.Begin(t, db)
		var termID int
		var legIDs string
		const idsQuery = `SELECT (SELECT id FROM term WHERE label = '2026 - 2030'),
			(SELECT string_agg(id::text, ',' ORDER BY id) FROM legislature WHERE term_id = (SELECT id FROM term WHERE label = '2026 - 2030'))`
		if err := tx.QueryRow(idsQuery).Scan(&termID, &legIDs); err != nil {
			t.Fatal(err)
		}
		if _, err := tx.Exec(termSeedUp(t)); err != nil {
			t.Fatalf("rerun up: %v", err)
		}
		terms, legs := seedCounts(t, tx)
		if terms != 1 || legs != 4 {
			t.Fatalf("after rerun terms=%d legislatures=%d, want 1 and 4", terms, legs)
		}
		var termID2 int
		var legIDs2 string
		if err := tx.QueryRow(idsQuery).Scan(&termID2, &legIDs2); err != nil {
			t.Fatal(err)
		}
		if termID2 != termID || legIDs2 != legIDs {
			t.Fatalf("ids changed: term %d->%d legislatures %s->%s", termID, termID2, legIDs, legIDs2)
		}
	})

	t.Run("seeds an empty database", func(t *testing.T) {
		tx := dbtest.Begin(t, db)
		if _, err := tx.Exec(`DELETE FROM legislature WHERE term_id = (SELECT id FROM term WHERE label = '2026 - 2030')`); err != nil {
			t.Fatal(err)
		}
		if _, err := tx.Exec(`DELETE FROM term WHERE label = '2026 - 2030'`); err != nil {
			t.Fatal(err)
		}
		if _, err := tx.Exec(termSeedUp(t)); err != nil {
			t.Fatalf("up on empty: %v", err)
		}
		terms, legs := seedCounts(t, tx)
		if terms != 1 || legs != 4 {
			t.Fatalf("terms=%d legislatures=%d, want 1 and 4", terms, legs)
		}
	})

	t.Run("fails loudly when a conflicting term blocks the seed", func(t *testing.T) {
		tx := dbtest.Begin(t, db)
		if _, err := tx.Exec(`DELETE FROM legislature WHERE term_id = (SELECT id FROM term WHERE label = '2026 - 2030')`); err != nil {
			t.Fatal(err)
		}
		if _, err := tx.Exec(`DELETE FROM term WHERE label = '2026 - 2030'`); err != nil {
			t.Fatal(err)
		}
		if _, err := tx.Exec(`INSERT INTO term (label, start_date, end_date) VALUES ('other', '2026-08-01', '2027-01-01')`); err != nil {
			t.Fatal(err)
		}
		if _, err := tx.Exec(termSeedUp(t)); err == nil {
			t.Fatal("seed over a conflicting term succeeded, want error")
		}
	})
}
