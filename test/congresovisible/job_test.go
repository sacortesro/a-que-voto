package congresovisible_test

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/sacortesro/a-que-voto/internal/jobs"
	"github.com/sacortesro/a-que-voto/internal/scrape"
	cv "github.com/sacortesro/a-que-voto/internal/sources/congresovisible"
	"github.com/sacortesro/a-que-voto/internal/store"
	"github.com/sacortesro/a-que-voto/test/dbtest"
)

const base = "https://cv.test"

var now = time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)

// fakeFetcher serves canned pages by URL and records every request.
type fakeFetcher struct {
	pages map[string]any // string body or error
	calls []string
	onGet func(url string)
}

func (f *fakeFetcher) Fetch(_ context.Context, url string) (*scrape.Page, error) {
	f.calls = append(f.calls, url)
	if f.onGet != nil {
		f.onGet(url)
	}
	switch v := f.pages[url].(type) {
	case string:
		return &scrape.Page{URL: url, Status: 200, Body: []byte(v)}, nil
	case error:
		return nil, v
	}
	return nil, &scrape.StatusError{Code: 404}
}

func listURL(page int) string { return cv.ListURL(base, page, cv.DefaultRows, 10) }

func listURLRows(page, rows int) string { return cv.ListURL(base, page, rows, 10) }

func listPage(startYear int, ids ...int) string { return listPageOf(len(ids), startYear, ids...) }

// listPageOf is a list page of a list with the given total.
func listPageOf(total, startYear int, ids ...int) string {
	items := make([]string, len(ids))
	for i, id := range ids {
		items[i] = fmt.Sprintf(`{"id":%d,"cuatrienio_id":10,"cuatrienio":{"fechaInicio":%d}}`, id, startYear)
	}
	return string(wrap(fmt.Sprintf(`{"props":{"pageProps":{"ListProyectos":[%s],"TotalProyectos":%d}}}`, strings.Join(items, ","), total)))
}

func detailPage(id int, kind string) string {
	return string(wrap(fmt.Sprintf(`{"props":{"pageProps":{"data":{"id":%d,"corporacion_id":2,"titulo":"T%d","numero_senado":"%d/26",
		"fecha_radicacion":"2026-08-01","iniciativa":{"nombre":"Legislativa"},"tipo_proyecto_ley":{"nombre":%q}}}}}`, id, id, 100000+id, kind)))
}

type jobEnv struct {
	db     *sql.DB
	runner *jobs.Runner
	job    *cv.BillsJob
	name   string
	source int16
}

type named struct {
	*cv.BillsJob
	name string
}

func (n named) Name() string { return n.name }

// newJobEnv commits a test source and a runner for a job named like it, so dbtest deletes its runs too.
func newJobEnv(t *testing.T, f scrape.Fetcher, at time.Time) *jobEnv {
	t.Helper()
	db, _, src := dbtest.CommitSource(t, base)
	s := store.New(db)
	job := &cv.BillsJob{Store: s, Fetcher: f, Now: func() time.Time { return at }, SourceCode: src.Code}
	registry, err := jobs.NewRegistry(named{job, src.Code})
	if err != nil {
		t.Fatal(err)
	}
	return &jobEnv{db: db, runner: jobs.NewRunner(s, registry), job: job, name: src.Code, source: src.ID}
}

func (e *jobEnv) run(t *testing.T) error {
	t.Helper()
	return e.runner.Run(context.Background(), e.name)
}

// lastRun returns the status and counters of the newest run of the job.
func (e *jobEnv) lastRun(t *testing.T) (status string, created, updated, failed int) {
	t.Helper()
	err := e.db.QueryRow(`SELECT status, items_created, items_updated, items_failed FROM fetch_run WHERE job = $1 ORDER BY started_at DESC LIMIT 1`,
		e.name).Scan(&status, &created, &updated, &failed)
	if err != nil {
		t.Fatal(err)
	}
	return
}

func (e *jobEnv) bills(t *testing.T) int {
	t.Helper()
	var n int
	err := e.db.QueryRow(`SELECT count(*) FROM bill WHERE raw_document_id IN (SELECT id FROM raw_document WHERE source_id = $1)`, e.source).Scan(&n)
	if err != nil {
		t.Fatal(err)
	}
	return n
}

func TestBillsJobFailsBeforeWriting(t *testing.T) {
	for _, c := range []struct {
		name       string
		fetcher    *fakeFetcher // nil: the job has no fetcher
		at         time.Time
		page, rows int
		want       error
		calls      int
	}{
		{"no contact url", nil, now, 0, 0, scrape.ErrNoContact, 0},
		{"negative page", &fakeFetcher{}, now, -1, 0, cv.ErrPaging, 0},
		{"negative rows", &fakeFetcher{}, now, 0, -1, cv.ErrPaging, 0},
		{"no term for today", &fakeFetcher{}, time.Date(2019, 1, 1, 0, 0, 0, 0, time.UTC), 0, 0, sql.ErrNoRows, 0},
		{"robots present", &fakeFetcher{pages: map[string]any{listURL(1): scrape.ErrRobotsPresent}}, now, 0, 0, scrape.ErrRobotsPresent, 1},
		{"page without list", &fakeFetcher{pages: map[string]any{listURL(1): string(wrap(`{"props":{"pageProps":{}}}`))}}, now, 0, 0, cv.ErrMissingKey, 1},
		{"other cuatrienio", &fakeFetcher{pages: map[string]any{listURL(1): listPage(2022, 1)}}, now, 0, 0, cv.ErrCuatrienio, 1},
	} {
		t.Run(c.name, func(t *testing.T) {
			var f scrape.Fetcher
			if c.fetcher != nil {
				f = c.fetcher
			}
			e := newJobEnv(t, f, c.at)
			e.job.Page, e.job.Rows = c.page, c.rows
			if err := e.run(t); !errors.Is(err, c.want) {
				t.Fatalf("Run error = %v, want %v", err, c.want)
			}
			if c.fetcher != nil && len(c.fetcher.calls) != c.calls {
				t.Errorf("fetched %v, want %d requests", c.fetcher.calls, c.calls)
			}
			if status, _, _, _ := e.lastRun(t); status != jobs.StatusFailed || e.bills(t) != 0 {
				t.Errorf("run = %s with %d bills, want failed with none", status, e.bills(t))
			}
		})
	}
}

// fakeSite serves a list of total bills (ids 1..total, oldest first) in site pages of rows bills,
// and the detail page of every bill.
func fakeSite(total, rows int) *fakeFetcher {
	f := &fakeFetcher{pages: map[string]any{}}
	for p := 1; p == 1 || (p-1)*rows < total; p++ {
		var ids []int
		for id := (p-1)*rows + 1; id <= min(p*rows, total); id++ {
			ids = append(ids, id)
		}
		f.pages[listURLRows(p, rows)] = listPageOf(total, 2026, ids...)
	}
	for id := 1; id <= total; id++ {
		f.pages[cv.DetailURL(base, id)] = detailPage(id, "Proyecto de Ley")
	}
	return f
}

// wantCalls is the probe, the given further site pages, then the details of bills hi down to lo.
func wantCalls(rows int, pages []int, hi, lo int) []string {
	calls := []string{listURLRows(1, rows)}
	for _, p := range pages {
		calls = append(calls, listURLRows(p, rows))
	}
	for id := hi; id >= lo && id > 0; id-- {
		calls = append(calls, cv.DetailURL(base, id))
	}
	return calls
}

// Page and Rows count from the newest end of the list, which the site serves oldest first.
func TestBillsJobWindowFromTheNewestEnd(t *testing.T) {
	for _, c := range []struct {
		name              string
		total, page, rows int // zeros page and rows: the defaults, 1 and 15
		pages             []int
		hi, lo            int // bills processed, newest first; 0 0: none
	}{
		{"window spanning two site pages, the last one short", 841, 1, 15, []int{57, 56}, 841, 827},
		{"exact multiple, one site page", 30, 1, 15, []int{2}, 30, 16},
		{"newest of a partial list", 20, 1, 15, []int{2}, 20, 6},
		{"oldest partial window", 20, 2, 15, nil, 5, 1},
		{"past the end", 20, 3, 15, nil, 0, 0},
		{"empty list", 0, 1, 15, nil, 0, 0},
		{"custom rows", 10, 1, 4, []int{3, 2}, 10, 7},
		{"defaults", 3, 0, 0, nil, 3, 1},
	} {
		t.Run(c.name, func(t *testing.T) {
			rows := cmp.Or(c.rows, cv.DefaultRows)
			f := fakeSite(c.total, rows)
			e := newJobEnv(t, f, now)
			e.job.Page, e.job.Rows = c.page, c.rows
			if err := e.run(t); err != nil {
				t.Fatal(err)
			}
			if want := wantCalls(rows, c.pages, c.hi, c.lo); fmt.Sprint(f.calls) != fmt.Sprint(want) {
				t.Errorf("requests = %v\nwant       %v", f.calls, want)
			}
			n := 0
			if c.hi > 0 {
				n = c.hi - c.lo + 1
			}
			if status, created, _, failed := e.lastRun(t); status != jobs.StatusOK || created != n || failed != 0 {
				t.Errorf("run = %s created %d failed %d, want ok %d 0", status, created, failed, n)
			}
		})
	}
}

// A site page that comes back empty although the probe counted its bills is an error, not a success.
func TestBillsJobEmptySitePageInsideTheWindowFails(t *testing.T) {
	f := fakeSite(20, 15)
	f.pages[listURL(2)] = listPageOf(20, 2026)
	e := newJobEnv(t, f, now)
	if err := e.run(t); err == nil || !strings.Contains(err.Error(), "holds 0 bills") || len(f.calls) != 2 {
		t.Fatalf("Run error = %v with requests %v, want an error after the probe and page 2", err, f.calls)
	}
	if status, _, _, _ := e.lastRun(t); status != jobs.StatusFailed || e.bills(t) != 0 {
		t.Errorf("run = %s with %d bills, want failed with none", status, e.bills(t))
	}
}

// New bills are appended at the end of the list: a total that grows after the probe leaves the
// window as the probe saw it (no new bill, no duplicate).
func TestBillsJobTotalGrowingAfterTheProbe(t *testing.T) {
	f := fakeSite(20, 15)
	f.onGet = func(url string) {
		if url == listURL(1) {
			f.pages[listURL(2)] = listPageOf(21, 2026, 16, 17, 18, 19, 20, 21)
		}
	}
	e := newJobEnv(t, f, now)
	if err := e.run(t); err != nil {
		t.Fatal(err)
	}
	if want := wantCalls(15, []int{2}, 20, 6); fmt.Sprint(f.calls) != fmt.Sprint(want) {
		t.Errorf("requests = %v\nwant       %v", f.calls, want)
	}
	if e.bills(t) != 15 {
		t.Errorf("%d bills, want 15", e.bills(t))
	}
}

func threeBills(kinds ...string) *fakeFetcher {
	f := &fakeFetcher{pages: map[string]any{listURL(1): listPage(2026, 1, 2, 3)}}
	for i, k := range kinds {
		f.pages[cv.DetailURL(base, i+1)] = detailPage(i+1, k)
	}
	return f
}

func TestBillsJobPartialRun(t *testing.T) {
	f := threeBills("Proyecto de Ley", "Decreto raro", "Proyecto de Ley")
	e := newJobEnv(t, f, now)
	if err := e.run(t); err != nil {
		t.Fatal(err)
	}
	if status, created, _, failed := e.lastRun(t); status != jobs.StatusPartial || created != 2 || failed != 1 || e.bills(t) != 2 {
		t.Errorf("run = %s created %d failed %d bills %d, want partial 2 1 2", status, created, failed, e.bills(t))
	}
	var ref string
	err := e.db.QueryRow(`SELECT e.item_ref FROM fetch_run_error e JOIN fetch_run r ON r.id = e.fetch_run_id WHERE r.job = $1 AND e.source_id = $2`, e.name, e.source).Scan(&ref)
	if err != nil || ref != "2" {
		t.Errorf("recorded failure for item %q (%v), want 2", ref, err)
	}
	// A rerun skips the unchanged bill by hash, updates the changed one and fails the bad one again.
	f.pages[cv.DetailURL(base, 3)] = strings.Replace(detailPage(3, "Proyecto de Ley"), `"titulo":"T3"`, `"titulo":"T3 corregido"`, 1)
	if err := e.run(t); err != nil {
		t.Fatal(err)
	}
	if status, created, updated, failed := e.lastRun(t); status != jobs.StatusPartial || created != 0 || updated != 1 || failed != 1 {
		t.Errorf("rerun = %s created %d updated %d failed %d, want partial 0 1 1", status, created, updated, failed)
	}
}

func TestBillsJobStopsAfterFiveFetchFailures(t *testing.T) {
	f := &fakeFetcher{pages: map[string]any{listURL(1): listPage(2026, 1, 2, 3, 4, 5, 6)}}
	f.pages[cv.DetailURL(base, 1)] = detailPage(1, "Proyecto de Ley")
	e := newJobEnv(t, f, now) // details 6 down to 2 answer 404
	err := e.run(t)
	var se *scrape.StatusError
	if !errors.As(err, &se) {
		t.Fatalf("Run error = %v, want the fetch error", err)
	}
	if len(f.calls) != 6 { // list + five details; bill 1 is never fetched
		t.Errorf("requests = %v, want 6", f.calls)
	}
	if status, _, _, failed := e.lastRun(t); status != jobs.StatusFailed || failed != 5 {
		t.Errorf("run = %s failed %d, want failed 5", status, failed)
	}
}

func TestBillsJobFetchFailuresMustBeConsecutive(t *testing.T) {
	// Twelve failures in total, never more than four in a row: the run goes on.
	f := &fakeFetcher{pages: map[string]any{listURL(1): listPage(2026, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15)}}
	for _, id := range []int{5, 10, 15} {
		f.pages[cv.DetailURL(base, id)] = detailPage(id, "Proyecto de Ley")
	}
	e := newJobEnv(t, f, now)
	if err := e.run(t); err != nil {
		t.Fatal(err)
	}
	if status, created, _, failed := e.lastRun(t); status != jobs.StatusPartial || created != 3 || failed != 12 {
		t.Errorf("run = %s created %d failed %d, want partial 3 12", status, created, failed)
	}
}

func TestBillsJobDataErrorsDoNotAbort(t *testing.T) {
	for _, c := range []struct {
		name     string
		old, new string // what to change in every good detail page; %d is the bill id
		failed   int    // of six bills
	}{
		{"unknown kind", `"Proyecto de Ley"`, `"Raro"`, 6},
		{"title Postgres rejects", `"titulo":"T%d"`, `"titulo":"T\u0000"`, 6},
		{"blank title", `"titulo":"T%d"`, `"titulo":" "`, 6},
		{"one number for all", `"numero_senado":"10000%d/26"`, `"numero_senado":"100001/26"`, 5},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := fakeSite(6, cv.DefaultRows)
			for id := 1; id <= 6; id++ {
				url, old := cv.DetailURL(base, id), strings.ReplaceAll(c.old, "%d", fmt.Sprint(id))
				f.pages[url] = strings.Replace(f.pages[url].(string), old, c.new, 1)
			}
			e := newJobEnv(t, f, now)
			if err := e.run(t); err != nil {
				t.Fatal(err)
			}
			if _, created, _, failed := e.lastRun(t); failed != c.failed || created != 6-c.failed || len(f.calls) != 7 {
				t.Errorf("failed %d created %d with %d requests, want %d, %d and all 7", failed, created, len(f.calls), c.failed, 6-c.failed)
			}
		})
	}
}

func TestBillsJobStopsAfterFiveWriteFailures(t *testing.T) {
	f := &fakeFetcher{pages: map[string]any{listURL(1): listPage(2026, 1, 2, 3, 4, 5, 6)}}
	for id := 1; id <= 6; id++ {
		f.pages[cv.DetailURL(base, id)] = detailPage(id, "Proyecto de Ley")
	}
	e := newJobEnv(t, f, now)
	// The job writes through its own pool, closed once the run has started: a database outage.
	down := dbtest.Open(t)
	e.job.Store = store.New(down)
	f.onGet = func(url string) {
		if url == cv.DetailURL(base, 6) {
			down.Close()
		}
	}
	if err := e.run(t); err == nil || !strings.Contains(err.Error(), "consecutive write failures") {
		t.Fatalf("Run error = %v, want the write failures", err)
	}
	if len(f.calls) != 6 { // list + five details; bill 1 is never fetched
		t.Errorf("requests = %v, want 6", f.calls)
	}
	if status, _, _, failed := e.lastRun(t); status != jobs.StatusFailed || failed != 5 {
		t.Errorf("run = %s failed %d, want failed 5", status, failed)
	}
}

func TestBillsJobCancelKeepsCommittedBills(t *testing.T) {
	f := threeBills("Proyecto de Ley", "Proyecto de Ley", "Proyecto de Ley")
	e := newJobEnv(t, f, now)
	ctx, cancel := context.WithCancel(context.Background())
	f.onGet = func(url string) {
		if url == cv.DetailURL(base, 2) {
			cancel()
		}
	}
	if err := e.runner.Run(ctx, e.name); !errors.Is(err, context.Canceled) {
		t.Fatalf("Run error = %v, want context canceled", err)
	}
	if e.bills(t) != 1 {
		t.Errorf("%d bills committed, want 1", e.bills(t))
	}
	f.onGet = nil
	if err := e.run(t); err != nil {
		t.Fatal(err)
	}
	if status, created, _, _ := e.lastRun(t); status != jobs.StatusOK || created != 2 || e.bills(t) != 3 {
		t.Errorf("rerun = %s created %d bills %d, want ok 2 3", status, created, e.bills(t))
	}
}
