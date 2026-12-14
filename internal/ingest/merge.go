package ingest

import (
	"database/sql"
	"errors"

	"github.com/sacortesro/a-que-voto/internal/database"
)

// ErrNumberConflict means the source reports a different number than the one stored, which it did not give.
var ErrNumberConflict = errors.New("bill number conflicts with the stored one")

// Merge builds the full-state update from the stored bill and what the source reports.
// A source that says nothing never erases stored data. An empty next.CurrentStage means
// the source mapped no stage event, so the stored stage stays; the result is never touched.
// A source may replace a number only if its previous record, prev, gave the stored one.
func Merge(stored database.Bill, next database.CreateBillParams, prev database.GetSourceRecordHashRow) (database.UpdateBillParams, error) {
	chamber, err := mergeNumber(stored.ChamberNumber, next.ChamberNumber, prev.ChamberNumber)
	if err != nil {
		return database.UpdateBillParams{}, err
	}
	senate, err := mergeNumber(stored.SenateNumber, next.SenateNumber, prev.SenateNumber)
	if err != nil {
		return database.UpdateBillParams{}, err
	}
	out := database.UpdateBillParams{
		ID:                  stored.ID,
		Title:               stored.Title,
		ChamberNumber:       chamber,
		SenateNumber:        senate,
		Kind:                next.Kind,
		Initiative:          keepStr(stored.Initiative, next.Initiative),
		OriginChamber:       keepStr(stored.OriginChamber, next.OriginChamber),
		FiledAt:             stored.FiledAt,
		CurrentStage:        stored.CurrentStage,
		CurrentResult:       stored.CurrentResult,
		LegislatureFilingID: stored.LegislatureFilingID,
		RawDocumentID:       next.RawDocumentID,
	}
	if next.Title != "" {
		out.Title = next.Title
	}
	if next.FiledAt.Valid {
		out.FiledAt = next.FiledAt
	}
	if next.CurrentStage != "" {
		out.CurrentStage = next.CurrentStage
	}
	if next.LegislatureFilingID.Valid {
		out.LegislatureFilingID = next.LegislatureFilingID
	}
	return out, nil
}

func keepStr(stored, next sql.NullString) sql.NullString {
	if next.Valid {
		return next
	}
	return stored
}

func mergeNumber(stored, next sql.NullString, prev string) (sql.NullString, error) {
	if stored.Valid && next.Valid && stored.String != next.String && stored.String != prev {
		return stored, ErrNumberConflict
	}
	return keepStr(stored, next), nil
}
