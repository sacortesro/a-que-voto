package schema_test

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/sacortesro/a-que-voto/internal/database"
	"github.com/sacortesro/a-que-voto/test/dbtest"
)

func billParams(p provenance, chamber, senate string) database.CreateBillParams {
	nullable := func(s string) sql.NullString { return sql.NullString{String: s, Valid: s != ""} }
	return database.CreateBillParams{
		Title:         "Proyecto de prueba",
		ChamberNumber: nullable(chamber),
		SenateNumber:  nullable(senate),
		Kind:          "ley",
		Initiative:    sql.NullString{String: "legislativa", Valid: true},
		OriginChamber: sql.NullString{String: "camara", Valid: true},
		CurrentStage:  "radicado",
		CurrentResult: "PENDIENTE",
		TermID:        p.term,
		RawDocumentID: uuid.MustParse(p.rawA),
	}
}

func TestBillQueries(t *testing.T) {
	db := dbtest.Open(t)
	ctx := context.Background()

	t.Run("create then get by id, chamber number and senate number", func(t *testing.T) {
		p := newProvenance(t, db)
		q := database.New(p.tx)

		created, err := q.CreateBill(ctx, billParams(p, "10/2026C", "20/2026S"))
		if err != nil {
			t.Fatalf("create: %v", err)
		}
		byID, err := q.GetBillByID(ctx, created.ID)
		if err != nil || byID.ID != created.ID {
			t.Fatalf("get by id = %v, %v", byID.ID, err)
		}
		byChamber, err := q.GetBillByChamberNumber(ctx, database.GetBillByChamberNumberParams{Number: "10/2026C", TermID: p.term, Kind: "ley"})
		if err != nil || byChamber.ID != created.ID {
			t.Fatalf("get by chamber number = %v, %v", byChamber.ID, err)
		}
		bySenate, err := q.GetBillBySenateNumber(ctx, database.GetBillBySenateNumberParams{Number: "20/2026S", TermID: p.term, Kind: "ley"})
		if err != nil || bySenate.ID != created.ID {
			t.Fatalf("get by senate number = %v, %v", bySenate.ID, err)
		}
	})

	t.Run("unknown number is sql.ErrNoRows", func(t *testing.T) {
		p := newProvenance(t, db)
		q := database.New(p.tx)

		_, err := q.GetBillByChamberNumber(ctx, database.GetBillByChamberNumberParams{Number: "999/2026C", TermID: p.term, Kind: "ley"})
		if !errors.Is(err, sql.ErrNoRows) {
			t.Fatalf("chamber: err = %v, want sql.ErrNoRows", err)
		}
		_, err = q.GetBillBySenateNumber(ctx, database.GetBillBySenateNumberParams{Number: "999/2026S", TermID: p.term, Kind: "ley"})
		if !errors.Is(err, sql.ErrNoRows) {
			t.Fatalf("senate: err = %v, want sql.ErrNoRows", err)
		}
	})

	t.Run("same number and term returns constraint error", func(t *testing.T) {
		p := newProvenance(t, db)
		q := database.New(p.tx)

		_, err := q.CreateBill(ctx, billParams(p, "1/2026C", ""))
		dbtest.AssertConstraint(t, err, "bill_chamber_number_uq")
	})

	t.Run("update persists values and moves provenance to the new raw_document", func(t *testing.T) {
		p := newProvenance(t, db)
		q := database.New(p.tx)

		created, err := q.CreateBill(ctx, billParams(p, "10/2026C", ""))
		if err != nil {
			t.Fatalf("create: %v", err)
		}
		upd := database.UpdateBillParams{
			ID:            created.ID,
			Title:         "Titulo nuevo",
			ChamberNumber: created.ChamberNumber,
			SenateNumber:  sql.NullString{String: "30/2026S", Valid: true},
			Kind:          "ley_organica",
			Initiative:    sql.NullString{},
			OriginChamber: created.OriginChamber,
			CurrentStage:  created.CurrentStage,
			CurrentResult: "APROBADO",
			RawDocumentID: uuid.MustParse(p.rawB),
		}
		got, err := q.UpdateBill(ctx, upd)
		if err != nil {
			t.Fatalf("update: %v", err)
		}
		if got.Title != "Titulo nuevo" || got.Kind != "ley_organica" || got.CurrentResult != "APROBADO" ||
			got.SenateNumber.String != "30/2026S" || got.Initiative.Valid {
			t.Fatalf("update not persisted: %+v", got)
		}
		if got.RawDocumentID != uuid.MustParse(p.rawB) {
			t.Fatalf("raw_document_id = %s, want the updating raw_document %s", got.RawDocumentID, p.rawB)
		}
		if got.TermID != created.TermID {
			t.Fatalf("update changed term_id: %+v", got)
		}
	})
}

func TestBillAuthorQueries(t *testing.T) {
	db := dbtest.Open(t)
	ctx := context.Background()

	author := func(p provenance, name, norm string, person string) database.CreateBillAuthorParams {
		params := database.CreateBillAuthorParams{
			BillID:        uuid.MustParse(p.bill),
			Role:          "autor",
			RawName:       name,
			RawNameNorm:   norm,
			RawDocumentID: uuid.MustParse(p.rawA),
		}
		if person != "" {
			params.PersonID = uuid.NullUUID{UUID: uuid.MustParse(person), Valid: true}
		}
		return params
	}

	t.Run("create unlinked and linked authors", func(t *testing.T) {
		p := newProvenance(t, db)
		q := database.New(p.tx)

		for _, a := range []database.CreateBillAuthorParams{
			author(p, "Sin Vinculo", "sin vinculo", ""),
			author(p, "Ana Prueba", "ana prueba", p.person),
		} {
			n, err := q.CreateBillAuthor(ctx, a)
			if err != nil || n != 1 {
				t.Fatalf("create %q: rows = %d, err = %v, want 1", a.RawName, n, err)
			}
		}
		got, err := q.ListBillAuthors(ctx, uuid.MustParse(p.bill))
		if err != nil || len(got) != 2 {
			t.Fatalf("list = %d authors, err = %v, want 2", len(got), err)
		}
	})

	t.Run("duplicates return 0 rows and no error", func(t *testing.T) {
		p := newProvenance(t, db)
		q := database.New(p.tx)

		for _, a := range []database.CreateBillAuthorParams{
			author(p, "Ana Prueba", "ana prueba", p.person),
			author(p, "ANA  PRUEBA", "ana prueba", ""),
			author(p, "Otro Nombre", "otro nombre", p.person),
		} {
			n, err := q.CreateBillAuthor(ctx, a)
			if err != nil {
				t.Fatalf("create %q: %v", a.RawName, err)
			}
			if a.RawName == "Ana Prueba" && n != 1 {
				t.Fatalf("first insert rows = %d, want 1", n)
			}
			if a.RawName != "Ana Prueba" && n != 0 {
				t.Fatalf("duplicate %q rows = %d, want 0", a.RawName, n)
			}
		}
		got, err := q.ListBillAuthors(ctx, uuid.MustParse(p.bill))
		if err != nil || len(got) != 1 {
			t.Fatalf("list = %d authors, err = %v, want 1", len(got), err)
		}
	})

	t.Run("list of a bill without authors is empty", func(t *testing.T) {
		p := newProvenance(t, db)
		got, err := database.New(p.tx).ListBillAuthors(ctx, uuid.MustParse(p.otherBil))
		if err != nil || len(got) != 0 {
			t.Fatalf("list = %d authors, err = %v, want 0", len(got), err)
		}
	})
}

func TestBillStageEventQueries(t *testing.T) {
	db := dbtest.Open(t)
	ctx := context.Background()

	event := func(p provenance, stage string, day int, source int16, raw string) database.CreateBillStageEventParams {
		return database.CreateBillStageEventParams{
			BillID:        uuid.MustParse(p.bill),
			Stage:         stage,
			Result:        "PENDIENTE",
			OccurredAt:    time.Date(2026, 3, day, 0, 0, 0, 0, time.UTC),
			SourceID:      source,
			RawDocumentID: uuid.MustParse(raw),
		}
	}

	t.Run("same source twice is 0 rows, other source is accepted", func(t *testing.T) {
		p := newProvenance(t, db)
		q := database.New(p.tx)

		steps := []struct {
			params database.CreateBillStageEventParams
			want   int64
		}{
			{event(p, "radicado", 1, p.sourceA, p.rawA), 1},
			{event(p, "radicado", 1, p.sourceA, p.rawA), 0},
			{event(p, "radicado", 1, p.sourceB, p.rawB), 1},
		}
		for i, s := range steps {
			n, err := q.CreateBillStageEvent(ctx, s.params)
			if err != nil || n != s.want {
				t.Fatalf("step %d: rows = %d, err = %v, want %d", i, n, err, s.want)
			}
		}
	})

	t.Run("list is ordered by date", func(t *testing.T) {
		p := newProvenance(t, db)
		q := database.New(p.tx)

		for _, day := range []int{5, 2, 9} {
			if _, err := q.CreateBillStageEvent(ctx, event(p, "radicado", day, p.sourceA, p.rawA)); err != nil {
				t.Fatalf("create day %d: %v", day, err)
			}
		}
		got, err := q.ListBillStageEvents(ctx, uuid.MustParse(p.bill))
		if err != nil || len(got) != 3 {
			t.Fatalf("list = %d events, err = %v, want 3", len(got), err)
		}
		if !(got[0].OccurredAt.Day() == 2 && got[1].OccurredAt.Day() == 5 && got[2].OccurredAt.Day() == 9) {
			t.Fatalf("not ordered by occurred_at: %v %v %v", got[0].OccurredAt, got[1].OccurredAt, got[2].OccurredAt)
		}
	})
}

func TestBillDocumentQueries(t *testing.T) {
	db := dbtest.Open(t)
	ctx := context.Background()

	doc := func(p provenance, kind, url string) database.UpsertBillDocumentParams {
		return database.UpsertBillDocumentParams{
			BillID:        uuid.MustParse(p.bill),
			Kind:          kind,
			Url:           url,
			RawDocumentID: uuid.MustParse(p.rawA),
		}
	}

	t.Run("upsert twice keeps one row and refreshes the capture", func(t *testing.T) {
		p := newProvenance(t, db)
		q := database.New(p.tx)

		var kind string
		if err := p.tx.QueryRow(`SELECT slug FROM document_kind LIMIT 1`).Scan(&kind); err != nil {
			t.Fatalf("pick document kind: %v", err)
		}
		first, err := q.UpsertBillDocument(ctx, doc(p, kind, "https://example.test/gaceta/1"))
		if err != nil {
			t.Fatalf("first upsert: %v", err)
		}
		again := doc(p, kind, "https://example.test/gaceta/1")
		again.GazetteNumber = sql.NullString{String: "G-77", Valid: true}
		again.RawDocumentID = uuid.MustParse(p.rawB)
		second, err := q.UpsertBillDocument(ctx, again)
		if err != nil {
			t.Fatalf("second upsert: %v", err)
		}
		if second.ID != first.ID || second.GazetteNumber.String != "G-77" || second.RawDocumentID != uuid.MustParse(p.rawB) {
			t.Fatalf("second = %+v, want same id %v, gazette G-77, raw %v", second, first.ID, p.rawB)
		}
		got, err := q.ListBillDocuments(ctx, uuid.MustParse(p.bill))
		if err != nil || len(got) != 1 {
			t.Fatalf("list = %d documents, err = %v, want 1", len(got), err)
		}
	})

	t.Run("a re-run without gazette number keeps the stored one", func(t *testing.T) {
		p := newProvenance(t, db)
		q := database.New(p.tx)

		var kind string
		if err := p.tx.QueryRow(`SELECT slug FROM document_kind LIMIT 1`).Scan(&kind); err != nil {
			t.Fatalf("pick document kind: %v", err)
		}
		withNumber := doc(p, kind, "https://example.test/gaceta/2")
		withNumber.GazetteNumber = sql.NullString{String: "G-1", Valid: true}
		if _, err := q.UpsertBillDocument(ctx, withNumber); err != nil {
			t.Fatalf("first upsert: %v", err)
		}
		got, err := q.UpsertBillDocument(ctx, doc(p, kind, "https://example.test/gaceta/2"))
		if err != nil || got.GazetteNumber.String != "G-1" {
			t.Fatalf("gazette after re-run = %q, err = %v, want G-1", got.GazetteNumber.String, err)
		}
	})
}

func TestGetOrCreateRawDocument(t *testing.T) {
	db := dbtest.Open(t)
	ctx := context.Background()

	capture := func(p provenance, url, content string) database.GetOrCreateRawDocumentParams {
		sum := sha256.Sum256([]byte(content))
		return database.GetOrCreateRawDocumentParams{
			SourceID:      p.sourceA,
			Url:           url,
			ContentSha256: sum[:],
			FetchedAt:     time.Now(),
		}
	}

	t.Run("same content twice returns the same row", func(t *testing.T) {
		p := newProvenance(t, db)
		q := database.New(p.tx)

		first, err := q.GetOrCreateRawDocument(ctx, capture(p, "https://example.test/x", "v1"))
		if err != nil {
			t.Fatalf("first: %v", err)
		}
		second, err := q.GetOrCreateRawDocument(ctx, capture(p, "https://example.test/x", "v1"))
		if err != nil {
			t.Fatalf("second: %v", err)
		}
		if first.ID != second.ID {
			t.Fatalf("ids differ: %v vs %v", first.ID, second.ID)
		}
		var n int
		err = p.tx.QueryRow(`SELECT count(*) FROM raw_document WHERE source_id = $1 AND url = $2`,
			p.sourceA, "https://example.test/x").Scan(&n)
		if err != nil || n != 1 {
			t.Fatalf("rows = %d, err = %v, want 1", n, err)
		}
	})

	t.Run("new content for the same url is a new row", func(t *testing.T) {
		p := newProvenance(t, db)
		q := database.New(p.tx)

		first, err := q.GetOrCreateRawDocument(ctx, capture(p, "https://example.test/x", "v1"))
		if err != nil {
			t.Fatalf("first: %v", err)
		}
		second, err := q.GetOrCreateRawDocument(ctx, capture(p, "https://example.test/x", "v2"))
		if err != nil {
			t.Fatalf("second: %v", err)
		}
		if first.ID == second.ID {
			t.Fatalf("new content reused id %v", first.ID)
		}
	})
}

func TestUpsertSourceRecord(t *testing.T) {
	db := dbtest.Open(t)
	ctx := context.Background()

	record := func(p provenance, payload string, seen time.Time) database.UpsertSourceRecordParams {
		sum := sha256.Sum256([]byte(payload))
		return database.UpsertSourceRecordParams{
			SourceID:      p.sourceA,
			EntityType:    "bill",
			ExternalID:    "ext-1",
			Payload:       json.RawMessage(payload),
			PayloadSha256: sum[:],
			RawDocumentID: uuid.MustParse(p.rawA),
			SeenAt:        seen,
		}
	}

	t.Run("second upsert updates in place and keeps first_seen_at", func(t *testing.T) {
		p := newProvenance(t, db)
		q := database.New(p.tx)
		t0 := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

		first, err := q.UpsertSourceRecord(ctx, record(p, `{"v":1}`, t0))
		if err != nil {
			t.Fatalf("first: %v", err)
		}
		second, err := q.UpsertSourceRecord(ctx, record(p, `{"v":2}`, t0.Add(48*time.Hour)))
		if err != nil {
			t.Fatalf("second: %v", err)
		}
		if second.ID != first.ID {
			t.Fatalf("ids differ: %v vs %v", first.ID, second.ID)
		}
		if !second.FirstSeenAt.Equal(t0) || !second.LastSeenAt.Equal(t0.Add(48*time.Hour)) {
			t.Fatalf("first_seen_at = %v, last_seen_at = %v", second.FirstSeenAt, second.LastSeenAt)
		}
		if string(second.Payload) != `{"v": 2}` {
			t.Fatalf("payload = %s, want updated", second.Payload)
		}
		var n int
		if err := p.tx.QueryRow(`SELECT count(*) FROM source_record WHERE external_id = 'ext-1'`).Scan(&n); err != nil || n != 1 {
			t.Fatalf("rows = %d, err = %v, want 1", n, err)
		}
	})

	t.Run("entity_id is kept when a later upsert has none", func(t *testing.T) {
		p := newProvenance(t, db)
		q := database.New(p.tx)
		t0 := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)

		linked := record(p, `{"v":1}`, t0)
		linked.EntityID = uuid.NullUUID{UUID: uuid.MustParse(p.bill), Valid: true}
		if _, err := q.UpsertSourceRecord(ctx, linked); err != nil {
			t.Fatalf("first: %v", err)
		}
		got, err := q.UpsertSourceRecord(ctx, record(p, `{"v":2}`, t0.Add(time.Hour)))
		if err != nil {
			t.Fatalf("second: %v", err)
		}
		if got.EntityID.UUID.String() != p.bill {
			t.Fatalf("entity_id = %v, want %s", got.EntityID, p.bill)
		}
	})
}
