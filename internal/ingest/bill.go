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

	// These mean the list misses something the source still shows but that cannot be stored (an event
	// without a date, a gazette number without its link), so a stored one not in it may still be valid.
	PartialEvents, PartialDocuments bool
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
