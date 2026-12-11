package ingest_test

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"math/rand"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/sacortesro/a-que-voto/internal/auth"
	"github.com/sacortesro/a-que-voto/internal/database"
	"github.com/sacortesro/a-que-voto/internal/ingest"
	"github.com/sacortesro/a-que-voto/internal/store"
	"github.com/sacortesro/a-que-voto/test/dbtest"
)

type env struct {
	db     *sql.DB
	w      *ingest.Writer
	ctx    context.Context
	source int16
	term   int16
	run    uuid.UUID
}

// setup commits a test actor, source and run, and deletes everything it left behind when the test ends.
func setup(t *testing.T) *env {
	t.Helper()
	db := dbtest.Open(t)
	bg := context.Background()
	actor, err := database.New(db).UpsertActor(bg, database.UpsertActorParams{Kind: "system", Name: "test-writer-" + uuid.NewString()})
	if err != nil {
		t.Fatal(err)
	}
	e := &env{db: db, w: ingest.NewWriter(store.New(db))}
	e.ctx = auth.WithActor(bg, auth.Actor{ID: actor.ID, Kind: "system", Name: actor.Name})
	if err := db.QueryRow(`SELECT id FROM term WHERE label = '2026 - 2030'`).Scan(&e.term); err != nil {
		t.Fatal(err)
	}
	err = store.New(db).Write(e.ctx, func(q *database.Queries) error {
		src, err := q.CreateSource(e.ctx, database.CreateSourceParams{Code: "test-" + uuid.NewString(), BaseUrl: "https://example.test", Priority: 9})
		if err != nil {
			return err
		}
		e.source = src.ID
		run, err := q.CreateRun(e.ctx, database.CreateRunParams{Job: "test", SourceID: sql.NullInt16{Int16: src.ID, Valid: true}, StartedAt: time.Now(), Status: "running"})
		e.run = run.ID
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		for _, q := range []string{
			`DELETE FROM bill WHERE raw_document_id IN (SELECT id FROM raw_document WHERE source_id = $1)`,
			`DELETE FROM source_record WHERE source_id = $1`,
			`DELETE FROM raw_document WHERE source_id = $1`,
			`DELETE FROM fetch_run_error WHERE source_id = $1`,
			`DELETE FROM fetch_run WHERE source_id = $1`,
			`DELETE FROM source WHERE id = $1`,
		} {
			if _, err := db.Exec(q, e.source); err != nil {
				t.Error(err)
			}
		}
		if _, err := db.Exec(`DELETE FROM actor WHERE id = $1`, actor.ID); err != nil {
			t.Error(err)
		}
	})
	return e
}

func (e *env) count(t *testing.T, query string, args ...any) int {
	t.Helper()
	var n int
	if err := e.db.QueryRow(query, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func (e *env) input(b ingest.Bill) ingest.Input {
	sum := uuid.New()
	return ingest.Input{
		SourceID: e.source, TermID: e.term, Bill: b, PageURL: "https://example.test/p/" + fmt.Sprint(b.ExternalID),
		PageSHA256: append(sum[:], sum[:]...), ContentType: "text/html", FetchedAt: time.Now(),
		FetchRunID: uuid.NullUUID{UUID: e.run, Valid: true}, MapperVersion: "v1",
	}
}

func newBill() ingest.Bill {
	return ingest.Bill{
		ExternalID: rand.Intn(1_000_000), Title: "Proyecto de prueba", Kind: "ley",
		ChamberNumber: fmt.Sprintf("%d/2026C", 100000+rand.Intn(900000)),
		FiledAt:       time.Date(2026, 8, 1, 0, 0, 0, 0, time.UTC),
	}
}

func TestWriteChildren(t *testing.T) {
	e := setup(t)
	b := newBill()
	// A calendar date late in the day in a zone behind UTC must keep its day.
	bogota := time.FixedZone("COT", -5*3600)
	b.FiledAt = time.Date(2026, 8, 1, 23, 30, 0, 0, bogota)
	b.Authors = []ingest.Author{{RawName: "Juan Pérez"}, {RawName: " JUAN  PEREZ "}, {RawName: "  "}, {RawName: "Ana Gómez"}}
	b.Events = []ingest.StageEvent{ // newest first, as the source orders them
		{Stage: "publicado", OccurredAt: time.Date(2026, 8, 5, 22, 0, 0, 0, bogota)},
		{Stage: "radicado", OccurredAt: time.Date(2026, 8, 1, 0, 0, 0, 0, time.UTC)},
	}
	pub := time.Date(2026, 8, 5, 21, 0, 0, 0, bogota)
	b.Documents = []ingest.Document{
		{Kind: "texto_radicado", GazetteNumber: "955/26, 1250/26", URL: "https://example.test/a.pdf", PublishedAt: pub},
		{Kind: "texto_radicado", GazetteNumber: "955/26, 1250/26", URL: "https://example.test/b.pdf", PublishedAt: pub},
		{Kind: "texto_radicado", GazetteNumber: "1/26", URL: ""},
	}
	in := e.input(b)
	if got, err := e.w.Write(e.ctx, in); err != nil || got != ingest.Created {
		t.Fatalf("Write = %v, %v; want created", got, err)
	}
	bill := "(SELECT id FROM bill WHERE chamber_number = '" + b.ChamberNumber + "')"
	for name, c := range map[string]struct {
		query string
		want  int
	}{
		"authors":   {`SELECT count(*) FROM bill_author WHERE bill_id = ` + bill, 2},
		"events":    {`SELECT count(*) FROM bill_stage_event WHERE bill_id = ` + bill, 2},
		"documents": {`SELECT count(*) FROM bill_document WHERE bill_id = ` + bill + ` AND gazette_number = '955/26, 1250/26'`, 2},
		"all docs":  {`SELECT count(*) FROM bill_document WHERE bill_id = ` + bill, 2},
		"records":   {`SELECT count(*) FROM source_record WHERE source_id = ` + fmt.Sprint(e.source) + ` AND external_id = '` + fmt.Sprint(b.ExternalID) + `'`, 1},
	} {
		if got := e.count(t, c.query); got != c.want {
			t.Errorf("%s = %d, want %d", name, got, c.want)
		}
	}
	var stage, result, filed, occurred, published string
	var legislature sql.NullInt16
	err := e.db.QueryRow(`SELECT current_stage, current_result, filed_at::text, legislature_filing_id,
		(SELECT occurred_at::text FROM bill_stage_event WHERE bill_id = bill.id AND stage = 'publicado'),
		(SELECT min(published_at)::text FROM bill_document WHERE bill_id = bill.id)
		FROM bill WHERE chamber_number = $1`, b.ChamberNumber).Scan(&stage, &result, &filed, &legislature, &occurred, &published)
	if err != nil {
		t.Fatal(err)
	}
	if stage != "publicado" || result != "PENDIENTE" {
		t.Errorf("stage/result = %q/%q, want publicado/PENDIENTE", stage, result)
	}
	if filed != "2026-08-01" || occurred != "2026-08-05" || published != "2026-08-05" {
		t.Errorf("dates = %s %s %s, want the input calendar days", filed, occurred, published)
	}
	if !legislature.Valid {
		t.Error("legislature_filing_id is NULL for a date inside 2026-2027")
	}
}

func TestWriteUpdate(t *testing.T) {
	e := setup(t)
	b := newBill()
	b.Documents = []ingest.Document{{Kind: "texto_radicado", URL: "https://example.test/a.pdf", GazetteNumber: "1/26"}}
	if got, err := e.w.Write(e.ctx, e.input(b)); err != nil || got != ingest.Created {
		t.Fatalf("first Write = %v, %v; want created", got, err)
	}
	var id, raw1 uuid.UUID
	var stage string
	if err := e.db.QueryRow(`SELECT id, raw_document_id, current_stage FROM bill WHERE chamber_number = $1`, b.ChamberNumber).Scan(&id, &raw1, &stage); err != nil {
		t.Fatal(err)
	}
	if stage != "radicado" {
		t.Errorf("stage = %q on a bill without events, want radicado", stage)
	}

	b.Title = "Otro titulo"
	b.SenateNumber = fmt.Sprintf("%d/2026S", 100000+rand.Intn(900000))
	if got, err := e.w.Write(e.ctx, e.input(b)); err != nil || got != ingest.Updated {
		t.Fatalf("second Write = %v, %v; want updated", got, err)
	}
	var title, senate string
	var raw2 uuid.UUID
	var term int16
	err := e.db.QueryRow(`SELECT title, senate_number, raw_document_id, term_id FROM bill WHERE id = $1`, id).Scan(&title, &senate, &raw2, &term)
	if err != nil {
		t.Fatal(err)
	}
	if title != b.Title || senate != b.SenateNumber || term != e.term || raw2 == raw1 {
		t.Errorf("bill = %q %q term %d raw moved %v", title, senate, term, raw2 != raw1)
	}
	if n := e.count(t, `SELECT count(*) FROM bill_document WHERE bill_id = $1`, id); n != 1 {
		t.Errorf("documents = %d after rerun, want 1", n)
	}
	if n := e.count(t, `SELECT count(*) FROM bill WHERE raw_document_id = $1`, raw2); n != 1 {
		t.Errorf("bills on the new raw document = %d, want 1", n)
	}
}

func (e *env) stage(t *testing.T, b ingest.Bill) string {
	t.Helper()
	var stage string
	if err := e.db.QueryRow(`SELECT current_stage FROM bill WHERE chamber_number = $1`, b.ChamberNumber).Scan(&stage); err != nil {
		t.Fatal(err)
	}
	return stage
}

func TestWriteKeepsStageWithoutEvents(t *testing.T) {
	e := setup(t)
	b := newBill()
	b.Events = []ingest.StageEvent{{Stage: "publicado", OccurredAt: b.FiledAt}}
	if _, err := e.w.Write(e.ctx, e.input(b)); err != nil {
		t.Fatal(err)
	}
	b.Events, b.Title = nil, "Otro titulo"
	if got, err := e.w.Write(e.ctx, e.input(b)); err != nil || got != ingest.Updated {
		t.Fatalf("second Write = %v, %v; want updated", got, err)
	}
	if stage := e.stage(t, b); stage != "publicado" {
		t.Errorf("stage = %q after an update without events, want publicado", stage)
	}
}

func TestWriteLatestStageWhenOldestFirst(t *testing.T) {
	e := setup(t)
	b := newBill()
	b.Events = []ingest.StageEvent{
		{Stage: "radicado", OccurredAt: b.FiledAt},
		{Stage: "publicado", OccurredAt: b.FiledAt.AddDate(0, 0, 4)},
	}
	if _, err := e.w.Write(e.ctx, e.input(b)); err != nil {
		t.Fatal(err)
	}
	if stage := e.stage(t, b); stage != "publicado" {
		t.Errorf("stage = %q with events oldest first, want publicado", stage)
	}
}

func TestWriteBothNumbersSameBill(t *testing.T) {
	e := setup(t)
	b := newBill()
	b.SenateNumber = fmt.Sprintf("%d/2026S", 100000+rand.Intn(900000))
	if _, err := e.w.Write(e.ctx, e.input(b)); err != nil {
		t.Fatal(err)
	}
	b.Title = "Otro titulo"
	if got, err := e.w.Write(e.ctx, e.input(b)); err != nil || got != ingest.Updated {
		t.Fatalf("second Write = %v, %v; want updated, not ambiguous", got, err)
	}
}

func TestWriteAmbiguousNumbers(t *testing.T) {
	e := setup(t)
	a, b := newBill(), newBill()
	a.ExternalID, b.ExternalID = 1, 2
	b.ChamberNumber, b.SenateNumber = "", fmt.Sprintf("%d/2026S", 100000+rand.Intn(900000))
	for _, x := range []ingest.Bill{a, b} {
		if _, err := e.w.Write(e.ctx, e.input(x)); err != nil {
			t.Fatal(err)
		}
	}
	both := newBill()
	both.ExternalID, both.ChamberNumber, both.SenateNumber = 3, a.ChamberNumber, b.SenateNumber
	if got, err := e.w.Write(e.ctx, e.input(both)); !errors.Is(err, ingest.ErrAmbiguousBill) || got != "" {
		t.Fatalf("Write = %q, %v; want empty outcome and ErrAmbiguousBill", got, err)
	}
}

func TestWriteSkipsUnchanged(t *testing.T) {
	e := setup(t)
	b := newBill()
	b.Authors = []ingest.Author{{RawName: "Ana Gómez"}}
	b.Events = []ingest.StageEvent{{Stage: "radicado", OccurredAt: b.FiledAt}}
	b.Documents = []ingest.Document{{Kind: "texto_radicado", URL: "https://example.test/a.pdf"}}
	in := e.input(b)
	if _, err := e.w.Write(e.ctx, in); err != nil {
		t.Fatal(err)
	}
	snapshot := func() string {
		var s string
		err := e.db.QueryRow(`WITH rd AS (SELECT id FROM raw_document WHERE source_id = $1) SELECT concat_ws(',',
			(SELECT count(*) FROM bill WHERE id IN (SELECT entity_id FROM source_record WHERE source_id = $1)),
			(SELECT count(*) FROM bill_author WHERE raw_document_id IN (SELECT id FROM rd)),
			(SELECT count(*) FROM bill_stage_event WHERE source_id = $1),
			(SELECT count(*) FROM bill_document WHERE raw_document_id IN (SELECT id FROM rd)),
			(SELECT count(*) FROM rd), (SELECT count(*) FROM source_record WHERE source_id = $1),
			(SELECT max(updated_at)::text FROM bill WHERE raw_document_id IN (SELECT id FROM rd)),
			(SELECT max(last_seen_at)::text FROM source_record WHERE source_id = $1))`, e.source).Scan(&s)
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	before := snapshot()
	in.FetchedAt = in.FetchedAt.Add(time.Hour)
	if got, err := e.w.Write(e.ctx, in); err != nil || got != ingest.Skipped {
		t.Fatalf("identical rerun = %v, %v; want skipped", got, err)
	}
	if after := snapshot(); after != before {
		t.Errorf("rows changed on skip:\n before %s\n after  %s", before, after)
	}

	in.MapperVersion = "v2"
	if got, err := e.w.Write(e.ctx, in); err != nil || got != ingest.Updated {
		t.Errorf("after a mapper version bump = %v, %v; want updated", got, err)
	}
}

func TestWriteRollsBackOnFailure(t *testing.T) {
	e := setup(t)
	b := newBill()
	b.Authors = []ingest.Author{{RawName: "Ana Gómez"}}
	b.Events = []ingest.StageEvent{{Stage: "radicado", OccurredAt: b.FiledAt}}
	b.Documents = []ingest.Document{{Kind: "no_such_kind", URL: "https://example.test/a.pdf"}}
	if got, err := e.w.Write(e.ctx, e.input(b)); err == nil || got != "" {
		t.Fatalf("Write = %q, %v; want empty outcome and an error for an unknown document kind", got, err)
	}
	// Detects a writer split into two transactions; one outside any tx fails anyway (app_actor() needs the tx actor).
	for name, q := range map[string]string{
		"bill":          `SELECT count(*) FROM bill WHERE chamber_number = '` + b.ChamberNumber + `' AND (SELECT id FROM source WHERE id = $1) IS NOT NULL`,
		"authors":       `SELECT count(*) FROM bill_author WHERE raw_name = 'Ana Gómez' AND raw_document_id IN (SELECT id FROM raw_document WHERE source_id = $1)`,
		"events":        `SELECT count(*) FROM bill_stage_event WHERE source_id = $1`,
		"raw documents": `SELECT count(*) FROM raw_document WHERE source_id = $1`,
		"source record": `SELECT count(*) FROM source_record WHERE source_id = $1`,
	} {
		if n := e.count(t, q, e.source); n != 0 {
			t.Errorf("%s rows = %d after a failed write, want 0", name, n)
		}
	}
}
