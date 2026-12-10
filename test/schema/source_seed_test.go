package schema_test

import (
	"database/sql"
	"os"
	"strings"
	"testing"

	"github.com/sacortesro/a-que-voto/test/dbtest"
)

const sourcePriorityCheck = "source_priority_check"

var seededSources = []struct {
	code     string
	baseURL  string
	priority int
}{
	{"gaceta", "https://svrpubindc.imprenta.gov.co/senado", 1},
	{"senado", "https://www.senado.gov.co", 2},
	{"camara", "https://www.camara.gov.co", 3},
	{"congresovisible", "https://congresovisible.uniandes.edu.co", 4},
}

func sourceSeedUp(t *testing.T) string {
	t.Helper()
	raw, err := os.ReadFile("../../sql/schema/28_source_seed.sql")
	if err != nil {
		t.Fatalf("read migration: %v", err)
	}
	up, _, _ := strings.Cut(string(raw), "-- +goose Down")
	return up
}

func TestSourceSeed(t *testing.T) {
	db := dbtest.Open(t)

	t.Run("four sources seeded with ordered distinct priorities", func(t *testing.T) {
		for _, want := range seededSources {
			var baseURL string
			var priority int
			err := db.QueryRow(`SELECT base_url, priority FROM source WHERE code = $1`, want.code).Scan(&baseURL, &priority)
			if err != nil {
				t.Fatalf("%s: %v", want.code, err)
			}
			if baseURL != want.baseURL || priority != want.priority {
				t.Fatalf("%s = (%s, %d), want (%s, %d)", want.code, baseURL, priority, want.baseURL, want.priority)
			}
		}
	})

	t.Run("priority must be positive", func(t *testing.T) {
		for _, p := range []int{0, -1} {
			tx := dbtest.Begin(t, db)
			_, err := tx.Exec(`INSERT INTO source (code, base_url, priority) VALUES ('nonpos', 'https://x.test', $1)`, p)
			dbtest.AssertConstraint(t, err, sourcePriorityCheck)
		}
	})

	rerun := func(t *testing.T, tx *sql.Tx) {
		t.Helper()
		if _, err := tx.Exec(`ALTER TABLE source DROP CONSTRAINT ` + sourcePriorityCheck); err != nil {
			t.Fatalf("drop check: %v", err)
		}
		if _, err := tx.Exec(sourceSeedUp(t)); err != nil {
			t.Fatalf("rerun up: %v", err)
		}
	}

	t.Run("existing source keeps id and base_url, only priority changes", func(t *testing.T) {
		tx := dbtest.Begin(t, db)
		var id int
		if err := tx.QueryRow(`UPDATE source SET base_url = 'https://custom.test', priority = 9
			WHERE code = 'congresovisible' RETURNING id`).Scan(&id); err != nil {
			t.Fatalf("customise: %v", err)
		}
		rerun(t, tx)

		var gotID, priority int
		var baseURL string
		if err := tx.QueryRow(`SELECT id, base_url, priority FROM source WHERE code = 'congresovisible'`).
			Scan(&gotID, &baseURL, &priority); err != nil {
			t.Fatal(err)
		}
		if gotID != id || baseURL != "https://custom.test" || priority != 4 {
			t.Fatalf("got (%d, %s, %d), want (%d, https://custom.test, 4)", gotID, baseURL, priority, id)
		}
	})

	t.Run("rerun creates no duplicates", func(t *testing.T) {
		tx := dbtest.Begin(t, db)
		rerun(t, tx)
		var n int
		if err := tx.QueryRow(`SELECT count(*) FROM source WHERE code IN ('gaceta','senado','camara','congresovisible')`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		if n != 4 {
			t.Fatalf("rows = %d, want 4", n)
		}
	})
}
