package ingest_test

import (
	"database/sql"
	"errors"
	"testing"
	"time"

	"github.com/sacortesro/a-que-voto/internal/database"
	"github.com/sacortesro/a-que-voto/internal/ingest"
)

func ns(s string) sql.NullString { return sql.NullString{String: s, Valid: s != ""} }

func TestMerge(t *testing.T) {
	d1 := time.Date(2026, 8, 1, 0, 0, 0, 0, time.UTC)
	d2 := time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC)
	stored := database.Bill{
		Title: "stored", ChamberNumber: ns("1/2026C"), Kind: "ley",
		Initiative: ns("legislativa"), OriginChamber: ns("camara"),
		FiledAt:      sql.NullTime{Time: d1, Valid: true},
		CurrentStage: "publicado", CurrentResult: "APROBADO", TermID: 3,
		LegislatureFilingID: sql.NullInt16{Int16: 7, Valid: true},
	}

	t.Run("empty source never overwrites stored", func(t *testing.T) {
		got, err := ingest.Merge(stored, database.CreateBillParams{Kind: "acto_legislativo"}, database.GetSourceRecordHashRow{})
		if err != nil {
			t.Fatal(err)
		}
		if got.Title != "stored" || got.Initiative != stored.Initiative || got.OriginChamber != stored.OriginChamber ||
			got.FiledAt != stored.FiledAt || got.LegislatureFilingID != stored.LegislatureFilingID {
			t.Errorf("stored values lost: %+v", got)
		}
		if got.CurrentStage != "publicado" || got.CurrentResult != "APROBADO" {
			t.Errorf("stage/result = %q/%q, want kept", got.CurrentStage, got.CurrentResult)
		}
		if got.Kind != "acto_legislativo" {
			t.Errorf("kind = %q, want the source's", got.Kind)
		}
	})

	t.Run("non-empty source updates", func(t *testing.T) {
		next := database.CreateBillParams{
			Title: "new", Kind: "ley", Initiative: ns("mixta"), OriginChamber: ns("senado"),
			FiledAt:             sql.NullTime{Time: d2, Valid: true},
			CurrentStage:        "radicado",
			LegislatureFilingID: sql.NullInt16{Int16: 8, Valid: true},
		}
		got, err := ingest.Merge(stored, next, database.GetSourceRecordHashRow{})
		if err != nil {
			t.Fatal(err)
		}
		if got.Title != "new" || got.Initiative != next.Initiative || got.OriginChamber != next.OriginChamber ||
			got.FiledAt != next.FiledAt || got.LegislatureFilingID != next.LegislatureFilingID {
			t.Errorf("not updated: %+v", got)
		}
		if got.CurrentStage != "publicado" || got.CurrentResult != "APROBADO" {
			t.Errorf("stage/result = %q/%q, want kept", got.CurrentStage, got.CurrentResult)
		}
	})

	t.Run("numbers", func(t *testing.T) {
		got, err := ingest.Merge(stored, database.CreateBillParams{Kind: "ley", ChamberNumber: ns("1/2026C"), SenateNumber: ns("9/2026S")}, database.GetSourceRecordHashRow{})
		if err != nil || got.SenateNumber != ns("9/2026S") || got.ChamberNumber != ns("1/2026C") {
			t.Errorf("fill null: %+v, %v", got, err)
		}
		_, err = ingest.Merge(stored, database.CreateBillParams{Kind: "ley", ChamberNumber: ns("2/2026C")}, database.GetSourceRecordHashRow{SenateNumber: "1/2026C"})
		if !errors.Is(err, ingest.ErrNumberConflict) {
			t.Errorf("err = %v, want ErrNumberConflict", err)
		}
		both := stored
		both.SenateNumber = ns("9/2026S")
		next := database.CreateBillParams{Kind: "ley", ChamberNumber: ns("2/2026C"), SenateNumber: ns("8/2026S")}
		got, err = ingest.Merge(both, next, database.GetSourceRecordHashRow{ChamberNumber: "1/2026C", SenateNumber: "9/2026S"})
		if err != nil || got.ChamberNumber != next.ChamberNumber || got.SenateNumber != next.SenateNumber {
			t.Errorf("corrected by the source that gave them: %+v, %v", got, err)
		}
	})
}
