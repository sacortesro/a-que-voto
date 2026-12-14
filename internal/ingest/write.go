package ingest

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/lib/pq"

	"github.com/sacortesro/a-que-voto/internal/database"
	"github.com/sacortesro/a-que-voto/internal/names"
	"github.com/sacortesro/a-que-voto/internal/store"
)

// ErrAmbiguousBill means the chamber and senate numbers belong to two different stored bills.
var ErrAmbiguousBill = errors.New("numbers match different bills")

// ErrBillTaken means the numbers match a bill that another record of the same source already describes.
var ErrBillTaken = errors.New("bill belongs to another record of this source")

// ErrNoTitle means a new bill has no title.
var ErrNoTitle = errors.New("bill has no title")

// IsBillError reports whether Write failed because of the bill itself, so other bills may still be
// written: a rule above, or a value Postgres rejects (SQLSTATE class 22 data, 23 integrity).
func IsBillError(err error) bool {
	for _, target := range []error{ErrAmbiguousBill, ErrBillTaken, ErrNoTitle, ErrNumberConflict} {
		if errors.Is(err, target) {
			return true
		}
	}
	var pqErr *pq.Error
	return errors.As(err, &pqErr) && (pqErr.Code.Class() == "22" || pqErr.Code.Class() == "23")
}

// Outcome says what Write did with a bill.
type Outcome string

const (
	Created Outcome = "created"
	Updated Outcome = "updated"
	Skipped Outcome = "skipped"
)

// Input is one fetched and mapped bill plus the provenance of the page it came from.
type Input struct {
	SourceID      int16
	TermID        int16
	Bill          Bill
	PageURL       string
	PageSHA256    []byte
	ContentType   string
	FetchedAt     time.Time
	FetchRunID    uuid.NullUUID
	MapperVersion string
}

// Writer persists bills, one transaction per bill. The context must carry the actor.
type Writer struct{ store *store.Store }

func NewWriter(s *store.Store) *Writer { return &Writer{store: s} }

func (w *Writer) Write(ctx context.Context, in Input) (Outcome, error) {
	payload, sum, err := Fingerprint(in.MapperVersion, in.Bill)
	if err != nil {
		return "", err
	}
	var out Outcome
	err = w.store.Write(ctx, func(q *database.Queries) error {
		prev, err := q.GetSourceRecordHash(ctx, database.GetSourceRecordHashParams{
			SourceID: in.SourceID, EntityType: "bill", ExternalID: strconv.Itoa(in.Bill.ExternalID),
		})
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("source record hash: %w", err)
		}
		linked, err := linkedBill(ctx, q, prev.EntityID)
		if err != nil {
			return err
		}
		if linked != nil && bytes.Equal(prev.PayloadSha256, sum) {
			out = Skipped
			return nil
		}
		raw, err := rawDocument(ctx, q, in)
		if err != nil {
			return err
		}
		next := database.CreateBillParams{
			Title: strings.TrimSpace(in.Bill.Title), ChamberNumber: nullStr(in.Bill.ChamberNumber), SenateNumber: nullStr(in.Bill.SenateNumber),
			Kind: in.Bill.Kind, CurrentResult: "PENDIENTE", TermID: in.TermID, RawDocumentID: raw,
			FiledAt: nullDate(in.Bill.FiledAt), Initiative: nullPtr(in.Bill.Initiative), OriginChamber: nullPtr(in.Bill.Origin),
		}
		if next.FiledAt.Valid {
			leg, err := q.GetLegislatureByDate(ctx, next.FiledAt.Time)
			if err != nil && !errors.Is(err, sql.ErrNoRows) {
				return fmt.Errorf("legislature: %w", err)
			}
			next.LegislatureFilingID = sql.NullInt16{Int16: leg.ID, Valid: err == nil}
		}
		if latest, ok := latestStage(in.Bill.Events); ok {
			next.CurrentStage = latest
		}
		stored, err := findBill(ctx, q, in, linked)
		if err != nil {
			return err
		}
		var bill database.Bill
		if stored == nil {
			if next.Title == "" {
				return ErrNoTitle
			}
			out = Created
			if next.CurrentStage == "" {
				next.CurrentStage = "radicado"
			}
			bill, err = q.CreateBill(ctx, next)
		} else {
			out = Updated
			var upd database.UpdateBillParams
			if upd, err = Merge(*stored, next, prev); err == nil {
				bill, err = q.UpdateBill(ctx, upd)
			}
		}
		if err != nil {
			return fmt.Errorf("write bill: %w", err)
		}
		if err := writeChildren(ctx, q, in, bill.ID, raw); err != nil {
			return err
		}
		_, err = q.UpsertSourceRecord(ctx, database.UpsertSourceRecordParams{
			SourceID: in.SourceID, EntityType: "bill", ExternalID: strconv.Itoa(in.Bill.ExternalID), Payload: payload,
			PayloadSha256: sum, RawDocumentID: raw, EntityID: uuid.NullUUID{UUID: bill.ID, Valid: true}, SeenAt: in.FetchedAt,
		})
		return err
	})
	if err != nil {
		return "", err
	}
	return out, nil
}

// rawDocument stores the fetched page once. A concurrent writer can make the insert conflict
// before its row is visible, so the lookup is retried once.
func rawDocument(ctx context.Context, q *database.Queries, in Input) (uuid.UUID, error) {
	arg := database.GetOrCreateRawDocumentParams{
		SourceID: in.SourceID, Url: in.PageURL, ContentSha256: in.PageSHA256,
		ContentType: nullStr(in.ContentType), FetchedAt: in.FetchedAt, FetchRunID: in.FetchRunID,
	}
	row, err := q.GetOrCreateRawDocument(ctx, arg)
	// The retry is not unit-testable without real concurrency.
	if errors.Is(err, sql.ErrNoRows) {
		row, err = q.GetOrCreateRawDocument(ctx, arg)
	}
	if err != nil {
		return uuid.Nil, fmt.Errorf("raw document: %w", err)
	}
	return row.ID, nil
}

func nullStr(s string) sql.NullString { return sql.NullString{String: s, Valid: s != ""} }

// linkedBill is the bill the source record points to; nil when there is none or it was deleted.
func linkedBill(ctx context.Context, q *database.Queries, id uuid.NullUUID) (*database.Bill, error) {
	if !id.Valid {
		return nil, nil
	}
	b, err := q.GetBillByID(ctx, id.UUID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("linked bill: %w", err)
	}
	return &b, nil
}

// findBill returns the stored bill to update, nil when there is none: the linked bill, else the one
// with the same chamber or senate number within the term and the number series of its kind (actos
// legislativos are numbered apart). The numbers must not point to any other bill.
func findBill(ctx context.Context, q *database.Queries, in Input, linked *database.Bill) (*database.Bill, error) {
	match := linked
	lookup := func(number string, get func(string) (database.Bill, error)) error {
		if number == "" {
			return nil
		}
		b, err := get(number)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("find bill: %w", err)
		}
		if match != nil && match.ID != b.ID {
			return ErrAmbiguousBill
		}
		match = &b
		return nil
	}
	err := lookup(in.Bill.ChamberNumber, func(n string) (database.Bill, error) {
		return q.GetBillByChamberNumber(ctx, database.GetBillByChamberNumberParams{Number: n, TermID: in.TermID, Kind: in.Bill.Kind})
	})
	if err != nil {
		return nil, err
	}
	err = lookup(in.Bill.SenateNumber, func(n string) (database.Bill, error) {
		return q.GetBillBySenateNumber(ctx, database.GetBillBySenateNumberParams{Number: n, TermID: in.TermID, Kind: in.Bill.Kind})
	})
	if err != nil || match == nil || linked != nil {
		return match, err
	}
	taken, err := q.EntityHasOtherRecord(ctx, database.EntityHasOtherRecordParams{
		SourceID: in.SourceID, EntityType: "bill", EntityID: match.ID, ExternalID: strconv.Itoa(in.Bill.ExternalID),
	})
	if err != nil {
		return nil, fmt.Errorf("other source record: %w", err)
	}
	if taken {
		return nil, ErrBillTaken
	}
	return match, nil
}

// latestStage picks the stage of the newest event. Sources list events newest first, so order is not trusted.
func latestStage(events []StageEvent) (string, bool) {
	var best StageEvent
	for i, e := range events {
		if i == 0 || e.OccurredAt.After(best.OccurredAt) {
			best = e
		}
	}
	return best.Stage, len(events) > 0
}

// writeChildren stores the bill's authors, events and documents and deletes those this source gave
// before and no longer lists. An empty list says nothing, so it deletes nothing;
// neither does a partial timeline for events and documents.
func writeChildren(ctx context.Context, q *database.Queries, in Input, billID, raw uuid.UUID) error {
	var authors, events, documents []string // what to keep, as the DeleteStale queries key it
	for _, a := range in.Bill.Authors {
		norm := names.Normalize(a.RawName)
		if norm == "" {
			continue
		}
		_, err := q.CreateBillAuthor(ctx, database.CreateBillAuthorParams{
			BillID: billID, Role: "autor", RawName: a.RawName, RawNameNorm: norm, RawDocumentID: raw,
		})
		if err != nil {
			return err
		}
		authors = append(authors, norm)
	}
	for _, e := range in.Bill.Events {
		_, err := q.CreateBillStageEvent(ctx, database.CreateBillStageEventParams{
			BillID: billID, Stage: e.Stage, Result: "PENDIENTE", OccurredAt: e.OccurredAt, SourceID: in.SourceID, RawDocumentID: raw,
		})
		if err != nil {
			return err
		}
		events = append(events, e.Stage+"|"+e.OccurredAt.Format(time.DateOnly))
	}
	for _, d := range in.Bill.Documents {
		if d.URL == "" {
			continue
		}
		_, err := q.UpsertBillDocument(ctx, database.UpsertBillDocumentParams{
			BillID: billID, Kind: d.Kind, Url: d.URL, GazetteNumber: nullStr(d.GazetteNumber),
			PublishedAt: nullDate(d.PublishedAt), RawDocumentID: raw,
		})
		if err != nil {
			return err
		}
		documents = append(documents, d.Kind+"|"+d.URL)
	}
	if len(authors) > 0 {
		err := q.DeleteStaleBillAuthors(ctx, database.DeleteStaleBillAuthorsParams{SourceID: in.SourceID, BillID: billID, Keep: authors})
		if err != nil {
			return fmt.Errorf("stale authors: %w", err)
		}
	}
	if len(events) > 0 && !in.Bill.PartialTimeline {
		err := q.DeleteStaleBillStageEvents(ctx, database.DeleteStaleBillStageEventsParams{SourceID: in.SourceID, BillID: billID, Keep: events})
		if err != nil {
			return fmt.Errorf("stale events: %w", err)
		}
	}
	if len(documents) > 0 && !in.Bill.PartialTimeline {
		err := q.DeleteStaleBillDocuments(ctx, database.DeleteStaleBillDocumentsParams{SourceID: in.SourceID, BillID: billID, Keep: documents})
		if err != nil {
			return fmt.Errorf("stale documents: %w", err)
		}
	}
	return nil
}

// Date columns take the calendar day of the time as the source wrote it: Postgres parses the
// day from the text and ignores the zone, so no conversion is needed (see the date test).
func nullDate(t time.Time) sql.NullTime { return sql.NullTime{Time: t, Valid: !t.IsZero()} }

func nullPtr(s *string) sql.NullString {
	if s == nil {
		return sql.NullString{}
	}
	return nullStr(*s)
}
