package ingest

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/google/uuid"

	"github.com/sacortesro/a-que-voto/internal/database"
	"github.com/sacortesro/a-que-voto/internal/names"
	"github.com/sacortesro/a-que-voto/internal/store"
)

// ErrAmbiguousBill means the chamber and senate numbers belong to two different stored bills.
var ErrAmbiguousBill = errors.New("numbers match different bills")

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
		if err == nil && bytes.Equal(prev.PayloadSha256, sum) {
			out = Skipped
			return nil
		}
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("source record hash: %w", err)
		}
		raw, err := rawDocument(ctx, q, in)
		if err != nil {
			return err
		}
		next := database.CreateBillParams{
			Title: in.Bill.Title, ChamberNumber: nullStr(in.Bill.ChamberNumber), SenateNumber: nullStr(in.Bill.SenateNumber),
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
		stored, found, err := findBill(ctx, q, in)
		if err != nil {
			return err
		}
		var bill database.Bill
		if !found {
			out = Created
			if next.CurrentStage == "" {
				next.CurrentStage = "radicado"
			}
			bill, err = q.CreateBill(ctx, next)
		} else {
			out = Updated
			var upd database.UpdateBillParams
			if upd, err = Merge(stored, next); err == nil {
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

// findBill looks the bill up by chamber number, then senate number, within the term and the
// number series of its kind (actos legislativos are numbered apart).
func findBill(ctx context.Context, q *database.Queries, in Input) (database.Bill, bool, error) {
	var found []database.Bill
	lookup := func(number string, get func(string) (database.Bill, error)) error {
		if number == "" {
			return nil
		}
		b, err := get(number)
		if err == nil {
			found = append(found, b)
		} else if !errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("find bill: %w", err)
		}
		return nil
	}
	err := lookup(in.Bill.ChamberNumber, func(n string) (database.Bill, error) {
		return q.GetBillByChamberNumber(ctx, database.GetBillByChamberNumberParams{Number: n, TermID: in.TermID, Kind: in.Bill.Kind})
	})
	if err == nil {
		err = lookup(in.Bill.SenateNumber, func(n string) (database.Bill, error) {
			return q.GetBillBySenateNumber(ctx, database.GetBillBySenateNumberParams{Number: n, TermID: in.TermID, Kind: in.Bill.Kind})
		})
	}
	if err != nil {
		return database.Bill{}, false, err
	}
	if len(found) == 2 && found[0].ID != found[1].ID {
		return database.Bill{}, false, ErrAmbiguousBill
	}
	if len(found) == 0 {
		return database.Bill{}, false, nil
	}
	return found[0], true, nil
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

func writeChildren(ctx context.Context, q *database.Queries, in Input, billID, raw uuid.UUID) error {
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
	}
	for _, e := range in.Bill.Events {
		_, err := q.CreateBillStageEvent(ctx, database.CreateBillStageEventParams{
			BillID: billID, Stage: e.Stage, Result: "PENDIENTE", OccurredAt: e.OccurredAt, SourceID: in.SourceID, RawDocumentID: raw,
		})
		if err != nil {
			return err
		}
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
