package congresovisible

import "time"

// ListItem is the part of a list entry the job needs to fetch and cross-check a bill.
type ListItem struct {
	ID                  int
	CuatrienioID        int
	CuatrienioStartYear int
}

// Detail is the part of a bill detail page the mapper needs.
type Detail struct {
	ID            int
	CorporacionID int
	Title         string
	NumeroCamara  string
	NumeroSenado  string
	FiledAt       time.Time
	Initiative    string
	Kind          string
	Authors       []string
	Events        []Event
}

// Event is one entry of a bill's timeline.
type Event struct {
	Date        time.Time
	State       string
	GazetteText string
	GazetteURL  string
	Order       int
}
