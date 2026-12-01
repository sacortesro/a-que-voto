package schema_test

import (
	"database/sql"
	"testing"

	"github.com/sacortesro/a-que-voto/test/dbtest"
)

// Expected constraint names for migration 22 (bill kind and initiative).
const (
	kindCheck       = "bill_kind_check"
	initiativeCheck = "bill_initiative_check"
)

// insertBillKind inserts a valid bill varying only kind and initiative.
func insertBillKind(tx *sql.Tx, termID int16, kind string, initiative sql.NullString) error {
	raw, err := anyRawDocument(tx)
	if err != nil {
		return err
	}
	_, err = tx.Exec(`INSERT INTO bill (title, chamber_number, kind, initiative,
			current_stage, current_result, term_id, raw_document_id)
		VALUES ('t', '1/2026C', $1, $2, 'radicado', 'PENDIENTE', $3, $4)`,
		kind, initiative, termID, raw)
	return err
}

func TestBillKindInitiative(t *testing.T) {
	db := dbtest.Open(t)

	cases := []struct {
		name       string
		kind       string
		initiative sql.NullString
		want       string // constraint expected to reject; "" means accepted
	}{
		{"kind ley_organica accepted", "ley_organica", ns("legislativa"), ""},
		{"kind presupuesto rejected", "presupuesto", ns("legislativa"), kindCheck},
		{"initiative NULL accepted", "ley", sql.NullString{}, ""},
		{"initiative institucional accepted", "ley", ns("institucional"), ""},
		{"initiative mixta accepted", "ley", ns("mixta"), ""},
		{"initiative otra rejected", "ley", ns("otra"), initiativeCheck},
	}
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			tx := dbtest.Begin(t, db)
			term := insertTerm(t, tx, "t-a", "2100-01-01", "2103-12-31")
			err := insertBillKind(tx, term, tt.kind, tt.initiative)
			if tt.want == "" {
				if err != nil {
					t.Fatalf("want accepted, got %v", err)
				}
				return
			}
			dbtest.AssertConstraint(t, err, tt.want)
		})
	}

	t.Run("bill has no topic column", func(t *testing.T) {
		var n int
		err := db.QueryRow(`SELECT count(*) FROM information_schema.columns
			WHERE table_schema = current_schema() AND table_name = 'bill' AND column_name = 'topic'`).Scan(&n)
		if err != nil {
			t.Fatalf("query columns: %v", err)
		}
		if n != 0 {
			t.Fatal("bill.topic still exists")
		}
	})
}
