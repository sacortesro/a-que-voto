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

// setup commits a test source and run; dbtest deletes everything the test leaves behind.
func setup(t *testing.T) *env {
	t.Helper()
	db, ctx, src := dbtest.CommitSource(t, "https://example.test")
	e := &env{db: db, w: ingest.NewWriter(store.New(db)), ctx: ctx, source: src.ID}
	if err := db.QueryRow(`SELECT id FROM term WHERE label = '2026 - 2030'`).Scan(&e.term); err != nil {
		t.Fatal(err)
	}
	err := store.New(db).Write(ctx, func(q *database.Queries) error {
		run, err := q.CreateRun(ctx, database.CreateRunParams{Job: "test", SourceID: sql.NullInt16{Int16: src.ID, Valid: true}, StartedAt: time.Now(), Status: "running"})
		e.run = run.ID
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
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
	b.Events = []ingest.StageEvent{ // the newest is neither first nor last: order is not trusted
		{Stage: "radicado", OccurredAt: time.Date(2026, 8, 2, 0, 0, 0, 0, time.UTC)},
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
		"events":    {`SELECT count(*) FROM bill_stage_event WHERE bill_id = ` + bill, 3},
		"documents": {`SELECT count(*) FROM bill_document WHERE bill_id = ` + bill + ` AND gazette_number = '955/26, 1250/26'`, 2},
		"all docs":  {`SELECT count(*) FROM bill_document WHERE bill_id = ` + bill, 2},
		"records":   {`SELECT count(*) FROM source_record WHERE source_id = ` + fmt.Sprint(e.source) + ` AND external_id = '` + fmt.Sprint(b.ExternalID) + `' AND payload->>'Title' = '` + b.Title + `'`, 1},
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

	// Now both numbers find the same stored bill, which is not ambiguous.
	b.Title = "Tercer titulo"
	if got, err := e.w.Write(e.ctx, e.input(b)); err != nil || got != ingest.Updated {
		t.Fatalf("third Write = %v, %v; want updated", got, err)
	}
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
	if e.count(t, `SELECT count(*) FROM bill WHERE chamber_number = $1 AND current_stage = 'publicado'`, b.ChamberNumber) != 1 {
		t.Error("an update without events lost the stored stage")
	}
}

// The current stage is that of the newest stored event of any source, not of the page just fetched.
func TestWriteStageFollowsTheTimeline(t *testing.T) {
	other := setup(t)
	e := setup(t) // cleaned up first: the bill ends on its raw document
	b := newBill()
	event := func(stage string, d int) ingest.StageEvent {
		return ingest.StageEvent{Stage: stage, OccurredAt: time.Date(2026, 8, d, 0, 0, 0, 0, time.UTC)}
	}
	neighbour := newBill() // its newer event must not move b
	neighbour.Events = []ingest.StageEvent{event("archivado", 28)}
	if _, err := e.w.Write(e.ctx, e.input(neighbour)); err != nil {
		t.Fatal(err)
	}
	for _, step := range []struct {
		name    string
		env     *env
		partial bool
		events  []ingest.StageEvent
		want    string
	}{
		{"one day, two stages: the later in the process", e, false, []ingest.StageEvent{event("radicado", 5), event("publicado", 5)}, "publicado"},
		{"the newest event lost its date", e, true, []ingest.StageEvent{event("radicado", 1)}, "publicado"},
		{"another source is behind", other, false, []ingest.StageEvent{event("radicado", 2)}, "publicado"},
		{"another source is ahead", other, false, []ingest.StageEvent{event("primer_debate", 9)}, "primer_debate"},
		{"the first source is behind now", e, false, []ingest.StageEvent{event("publicado", 6)}, "primer_debate"},
		{"a source withdraws the newest event", other, false, []ingest.StageEvent{event("radicado", 2)}, "publicado"},
		{"a newer event of an earlier stage", e, false, []ingest.StageEvent{event("publicado", 6), event("radicado", 7)}, "radicado"},
	} {
		b.Events, b.PartialEvents = step.events, step.partial
		if _, err := step.env.w.Write(step.env.ctx, step.env.input(b)); err != nil {
			t.Fatalf("%s: %v", step.name, err)
		}
		var got string
		if err := e.db.QueryRow(`SELECT current_stage FROM bill WHERE chamber_number = $1`, b.ChamberNumber).Scan(&got); err != nil {
			t.Fatal(err)
		}
		if got != step.want {
			t.Errorf("%s: stage = %q, want %q", step.name, got, step.want)
		}
	}
}

// Congress numbers actos legislativos apart from the other kinds, so one number can name two bills.
func TestWriteSameNumberInBothSeries(t *testing.T) {
	e := setup(t)
	for _, number := range []struct{ chamber, senate string }{
		{fmt.Sprintf("%d/2026C", 100000+rand.Intn(900000)), ""},
		{"", fmt.Sprintf("%d/2026S", 100000+rand.Intn(900000))},
	} {
		ley, acto := newBill(), newBill()
		ley.ChamberNumber, ley.SenateNumber = number.chamber, number.senate
		acto.ChamberNumber, acto.SenateNumber, acto.Kind = number.chamber, number.senate, "acto_legislativo"
		for _, b := range []ingest.Bill{ley, acto} {
			if got, err := e.w.Write(e.ctx, e.input(b)); err != nil || got != ingest.Created {
				t.Fatalf("%s %v: Write = %v, %v; want created", b.Kind, number, got, err)
			}
		}
		ley.Kind = "ley_estatutaria" // same series: a corrected kind is still the same bill
		if got, err := e.w.Write(e.ctx, e.input(ley)); err != nil || got != ingest.Updated {
			t.Fatalf("corrected kind %v: Write = %v, %v; want updated", number, got, err)
		}
	}
}

// What the source corrects or drops goes away on an update; other sources' rows stay.
func TestWriteRemovesWhatTheSourceCorrected(t *testing.T) {
	other := setup(t)
	e := setup(t) // cleaned up first: the bill ends on its raw document
	b := newBill()
	day := func(d int) time.Time { return time.Date(2026, 8, d, 0, 0, 0, 0, time.UTC) }
	fill := func(author string, d int, url string) ingest.Bill {
		b.Authors = []ingest.Author{{RawName: "Ana Gómez"}, {RawName: author}}
		b.Events = []ingest.StageEvent{{Stage: "radicado", OccurredAt: day(d)}}
		b.Documents = []ingest.Document{{Kind: "texto_radicado", URL: url}}
		return b
	}
	write := func(e *env, b ingest.Bill) {
		t.Helper()
		if _, err := e.w.Write(e.ctx, e.input(b)); err != nil {
			t.Fatal(err)
		}
	}
	children := func() string {
		t.Helper()
		var got string
		err := e.db.QueryRow(`WITH b AS (SELECT id FROM bill WHERE chamber_number = $1) SELECT concat_ws(' | ',
			(SELECT string_agg(raw_name, ',' ORDER BY raw_name) FROM bill_author WHERE bill_id = (SELECT id FROM b)),
			(SELECT string_agg(extract(day FROM occurred_at)::text, ',' ORDER BY occurred_at) FROM bill_stage_event WHERE bill_id = (SELECT id FROM b)),
			(SELECT string_agg(url, ',' ORDER BY url) FROM bill_document WHERE bill_id = (SELECT id FROM b)))`, b.ChamberNumber).Scan(&got)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	write(other, fill("Otra Fuente", 9, "https://other.test/x.pdf"))
	write(e, fill("Juan Pérez", 1, "https://example.test/a.pdf"))
	write(e, fill("Luis Díaz", 2, "https://example.test/b.pdf"))
	want := "Ana Gómez,Luis Díaz,Otra Fuente | 2,9 | https://example.test/b.pdf,https://other.test/x.pdf"
	if got := children(); got != want {
		t.Errorf("after a correction:\n got  %s\n want %s", got, want)
	}

	// What is missing from a partial list may still be at the source; the other list is still cleaned.
	partial := fill("Luis Díaz", 3, "https://example.test/c.pdf")
	partial.PartialDocuments = true
	write(e, partial)
	want = "Ana Gómez,Luis Díaz,Otra Fuente | 3,9 | https://example.test/b.pdf,https://example.test/c.pdf,https://other.test/x.pdf"
	if got := children(); got != want {
		t.Errorf("after partial documents:\n got  %s\n want %s", got, want)
	}
	partial = fill("Luis Díaz", 4, "https://example.test/c.pdf")
	partial.PartialEvents = true
	write(e, partial)
	want = "Ana Gómez,Luis Díaz,Otra Fuente | 3,4,9 | https://example.test/c.pdf,https://other.test/x.pdf"
	if got := children(); got != want {
		t.Errorf("after partial events:\n got  %s\n want %s", got, want)
	}

	b.Authors, b.Events, b.Documents = nil, nil, nil // an empty list says nothing: it never erases
	write(e, b)
	if got := children(); got != want {
		t.Errorf("after empty lists:\n got  %s\n want %s", got, want)
	}
}

// The source record, not the number, says which stored bill a source's bill is.
func TestWriteFollowsTheSourceRecord(t *testing.T) {
	e := setup(t)
	write := func(b ingest.Bill, want ingest.Outcome, wantErr error) {
		t.Helper()
		if got, err := e.w.Write(e.ctx, e.input(b)); got != want || !errors.Is(err, wantErr) || ingest.IsBillError(err) != (wantErr != nil) {
			t.Fatalf("Write = %q, %v; want %q, %v", got, err, want, wantErr)
		}
		if n := e.count(t, `SELECT count(*) FROM bill WHERE raw_document_id IN (SELECT id FROM raw_document WHERE source_id = $1)`, e.source); n != 1 {
			t.Fatalf("%d bills stored, want 1", n)
		}
	}
	b := newBill()
	write(b, ingest.Created, nil)

	b.Kind = "acto_legislativo" // the other number series: only the record finds the bill
	write(b, ingest.Updated, nil)

	b.ChamberNumber = newBill().ChamberNumber // the source corrects the number it gave
	write(b, ingest.Updated, nil)
	if n := e.count(t, `SELECT count(*) FROM bill WHERE chamber_number = $1`, b.ChamberNumber); n != 1 {
		t.Fatalf("%d bills with the corrected number, want 1", n)
	}

	other := b
	other.ExternalID, other.Title = b.ExternalID+1, "Otro titulo"
	write(other, "", ingest.ErrBillTaken)

	if _, err := e.db.Exec(`DELETE FROM bill WHERE chamber_number = $1`, b.ChamberNumber); err != nil {
		t.Fatal(err)
	}
	write(b, ingest.Created, nil) // unchanged at the source, but gone here
}

// A source may correct only the number it gave: one that another source gave is a conflict.
func TestWriteNumberOfAnotherSource(t *testing.T) {
	other := setup(t)
	e := setup(t) // cleaned up first: the bill ends on its raw document
	b := newBill()
	if _, err := other.w.Write(other.ctx, other.input(b)); err != nil {
		t.Fatal(err)
	}
	b.SenateNumber = fmt.Sprintf("%d/2026S", 100000+rand.Intn(900000))
	if got, err := e.w.Write(e.ctx, e.input(b)); err != nil || got != ingest.Updated {
		t.Fatalf("Write = %q, %v; want updated", got, err)
	}
	b.ChamberNumber = "" // known only from the other source
	if got, err := e.w.Write(e.ctx, e.input(b)); err != nil || got != ingest.Updated {
		t.Fatalf("Write = %q, %v; want updated", got, err)
	}
	b.ChamberNumber = newBill().ChamberNumber
	if got, err := e.w.Write(e.ctx, e.input(b)); !errors.Is(err, ingest.ErrNumberConflict) || !ingest.IsBillError(err) || got != "" {
		t.Fatalf("Write = %q, %v; want ErrNumberConflict", got, err)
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
	if got, err := e.w.Write(e.ctx, e.input(both)); !errors.Is(err, ingest.ErrAmbiguousBill) || !ingest.IsBillError(err) || got != "" {
		t.Fatalf("Write = %q, %v; want empty outcome and ErrAmbiguousBill", got, err)
	}

	a.ChamberNumber, a.SenateNumber = "", b.SenateNumber // renumbered to the number of another bill
	if _, err := e.w.Write(e.ctx, e.input(a)); !errors.Is(err, ingest.ErrAmbiguousBill) {
		t.Fatalf("Write = %v; want ErrAmbiguousBill", err)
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
	if got, err := e.w.Write(e.ctx, e.input(b)); !ingest.IsBillError(err) || got != "" {
		t.Fatalf("Write = %q, %v; want empty outcome and a bill error for an unknown document kind", got, err)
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
