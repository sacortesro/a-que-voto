// Package ingest holds the source-agnostic bill model that source mappers produce
// and the writer persists.
package ingest

import "time"

// Bill is one legislative bill as a source reports it, already mapped to DB vocabulary.
// Empty strings and nil pointers mean "the source did not say".
type Bill struct {
	ExternalID    int
	Title         string
	ChamberNumber string // canonical N/YYYYC, empty when absent
	SenateNumber  string // canonical N/YYYYS, empty when absent
	Kind          string
	Initiative    *string
	Origin        *string
	FiledAt       time.Time
	Authors       []Author
	Events        []StageEvent
	Documents     []Document
	Skipped       []string // source values that could not be mapped, for reporting

	// PartialTimeline means Events and Documents miss something the source still lists (an event
	// without a date), so a stored one that is not in them may still be valid.
	PartialTimeline bool
}

// Author is an author as named by the source; linking to a person is out of scope.
type Author struct{ RawName string }

// StageEvent is a dated stage transition.
type StageEvent struct {
	Stage      string
	OccurredAt time.Time
}

// Document is gazette metadata; the URL may be empty when the source gave none for this number.
type Document struct {
	Kind          string
	GazetteNumber string
	URL           string
	PublishedAt   time.Time
}
