package congresovisible

import (
	"cmp"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"log"
	"maps"
	"slices"
	"strconv"
	"time"

	"github.com/google/uuid"

	"github.com/sacortesro/a-que-voto/internal/ingest"
	"github.com/sacortesro/a-que-voto/internal/jobs"
	"github.com/sacortesro/a-que-voto/internal/scrape"
	"github.com/sacortesro/a-que-voto/internal/store"
)

// ErrCuatrienio means a listed bill belongs to another cuatrienio than the current term's.
var ErrCuatrienio = errors.New("congresovisible: bill of another cuatrienio")

// ErrPaging means a negative Page or Rows.
var ErrPaging = errors.New("congresovisible: page and rows must not be negative")

const (
	DefaultPage = 1
	DefaultRows = 15

	mapperVersion    = "cv-bills/1"
	maxFetchFailures = 5 // consecutive detail fetch failures that end the run
	maxWriteFailures = 5 // consecutive infrastructure write failures that end the run
)

// errInfra marks a write failure that is not about the bill's data (database down, ...).
var errInfra = errors.New("write failed")

// BillsJob scrapes one window of the bills of the current term from Congreso Visible.
// Fetcher must be a robots-checking fetcher; nil means no contact URL was configured.
type BillsJob struct {
	Store      *store.Store
	Fetcher    scrape.Fetcher
	Now        func() time.Time
	SourceCode string
	Page, Rows int // the window to scrape, counted from the newest bill: page 1 is the newest Rows bills; zero means DefaultPage / DefaultRows
}

func (j *BillsJob) Name() string { return "congreso_visible_bills" }

func (j *BillsJob) Run(ctx context.Context) (jobs.Result, error) {
	var res jobs.Result
	if j.Page < 0 || j.Rows < 0 {
		return res, ErrPaging
	}
	page, rows := cmp.Or(j.Page, DefaultPage), cmp.Or(j.Rows, DefaultRows)
	if j.Fetcher == nil {
		return res, scrape.ErrNoContact
	}
	runID, ok := jobs.RunID(ctx)
	if !ok {
		return res, jobs.ErrNoRunID
	}
	q := j.Store.Queries()
	source, err := q.GetSourceByCode(ctx, j.SourceCode)
	if err != nil {
		return res, fmt.Errorf("source %q: %w", j.SourceCode, err)
	}
	term, err := q.GetTermByDate(ctx, j.Now())
	if err != nil {
		return res, fmt.Errorf("term for %s: %w", j.Now().Format(time.DateOnly), err)
	}
	startYear := term.StartDate.Year()
	cvID, err := CVCuatrienioID(startYear)
	if err != nil {
		return res, err
	}

	writer := ingest.NewWriter(j.Store)
	in := ingest.Input{SourceID: source.ID, TermID: term.ID, FetchRunID: uuid.NullUUID{UUID: runID, Valid: true}, MapperVersion: mapperVersion}
	unmapped := map[string]bool{}
	defer func() {
		if len(unmapped) > 0 {
			log.Printf("congreso visible: %d timeline states not mapped: %v", len(unmapped), slices.Sorted(maps.Keys(unmapped)))
		}
	}()
	fetchFailures, writeFailures := 0, 0
	items, err := j.window(ctx, source.BaseUrl, cvID, page, rows)
	if err != nil {
		return res, err
	}
	for _, it := range items {
		if it.CuatrienioID != cvID || it.CuatrienioStartYear != startYear {
			return res, fmt.Errorf("%w: bill %d is of cuatrienio %d (%d), want %d (%d)", ErrCuatrienio, it.ID, it.CuatrienioID, it.CuatrienioStartYear, cvID, startYear)
		}
	}
	for _, it := range items {
		res.ItemsSeen++
		ref := strconv.Itoa(it.ID)
		detail, err := j.Fetcher.Fetch(ctx, DetailURL(source.BaseUrl, it.ID))
		if err != nil {
			if ctx.Err() != nil {
				return res, fmt.Errorf("bill %s: %w", ref, err)
			}
			res.Fail(source.ID, ref, err)
			if fetchFailures++; fetchFailures >= maxFetchFailures {
				return res, fmt.Errorf("%d consecutive detail fetch failures, last: %w", fetchFailures, err)
			}
			continue
		}
		fetchFailures = 0
		bill, out, err := j.write(ctx, writer, in, detail)
		for _, label := range bill.Skipped {
			unmapped[label] = true
		}
		if err != nil {
			if ctx.Err() != nil {
				return res, ctx.Err()
			}
			res.Fail(source.ID, ref, err)
			if errors.Is(err, errInfra) {
				if writeFailures++; writeFailures >= maxWriteFailures {
					return res, fmt.Errorf("%d consecutive write failures, last: %w", writeFailures, err)
				}
			} else {
				writeFailures = 0
			}
			continue
		}
		writeFailures = 0
		switch out {
		case ingest.Created:
			res.ItemsCreated++
		case ingest.Updated:
			res.ItemsUpdated++
		}
	}
	return res, nil
}

// window returns the bills of the requested window, newest first. The site lists oldest first and
// has no sort option, so it fetches site page 1 as a probe to read the total, works out which one
// or two site pages hold the window and fetches only those (the probe is reused, never refetched).
// New bills are appended at the end of the list, so a total that grows after the probe leaves the
// window as the probe saw it; a page that is short or empty where the probe promised bills is an error.
func (j *BillsJob) window(ctx context.Context, baseURL string, cvID, page, rows int) ([]ListItem, error) {
	fetch := func(p int) ([]ListItem, int, error) {
		list, err := j.Fetcher.Fetch(ctx, ListURL(baseURL, p, rows, cvID))
		if err != nil {
			return nil, 0, fmt.Errorf("list page %d: %w", p, err)
		}
		items, total, err := ParseBillList(list.Body)
		if err != nil && !errors.Is(err, ErrNoRecords) {
			return nil, 0, fmt.Errorf("list page %d: %w", p, err)
		}
		return items, total, nil
	}
	probe, total, err := fetch(1)
	if err != nil {
		return nil, err
	}
	start, end := windowBounds(total, page, rows)
	var out []ListItem
	for p := (end-1)/rows + 1; end > 0 && p >= start/rows+1; p-- {
		items := probe
		if p != 1 {
			if items, _, err = fetch(p); err != nil {
				return nil, err
			}
		}
		first := (p - 1) * rows // position before the page's first bill
		if min(end, first+rows)-first > len(items) {
			return nil, fmt.Errorf("list page %d holds %d bills, the total of %d needs more", p, len(items), total)
		}
		for i := min(end, first+rows) - 1; i >= max(start, first); i-- {
			out = append(out, items[i-first])
		}
	}
	return out, nil
}

// windowBounds is the window of positions [start, end) in the oldest-first list of total bills
// that page (1 = the newest rows bills, 2 = the rows before those, ...) of rows bills covers.
func windowBounds(total, page, rows int) (start, end int) {
	end = total - (page-1)*rows
	return max(0, end-rows), end
}

// write parses and maps one detail page and writes the bill; the page hash is of the fetched bytes.
func (j *BillsJob) write(ctx context.Context, w *ingest.Writer, in ingest.Input, page *scrape.Page) (ingest.Bill, ingest.Outcome, error) {
	d, err := ParseBillDetail(page.Body)
	if err != nil {
		return ingest.Bill{}, "", err
	}
	in.Bill, err = Map(d, DocumentBaseURL)
	if err != nil {
		return in.Bill, "", err
	}
	sum := sha256.Sum256(page.Body)
	in.PageURL, in.PageSHA256, in.ContentType, in.FetchedAt = page.URL, sum[:], page.Header.Get("Content-Type"), j.Now()
	out, err := w.Write(ctx, in)
	if err != nil && !errors.Is(err, ingest.ErrAmbiguousBill) && !errors.Is(err, ingest.ErrNumberConflict) && !errors.Is(err, ingest.ErrBillTaken) {
		err = fmt.Errorf("%w: %w", errInfra, err)
	}
	return in.Bill, out, err
}
