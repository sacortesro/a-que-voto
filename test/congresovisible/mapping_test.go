package congresovisible_test

import (
	"reflect"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/sacortesro/a-que-voto/internal/ingest"
	cv "github.com/sacortesro/a-que-voto/internal/sources/congresovisible"
)

var canonicalRe = regexp.MustCompile(`^[1-9][0-9]*/[0-9]{4}[CS]$`)

func TestCanonicalNumber(t *testing.T) {
	filed := day(2026, 7, 20)
	cases := []struct {
		raw     string
		chamber byte
		want    string // "" means error
	}{
		{"356/26", 'S', "356/2026S"},
		{"0356/26", 'C', "356/2026C"},
		{" 356/2026 ", 'S', "356/2026S"},
		{"abc", 'S', ""}, {"0/26", 'S', ""}, {"356", 'S', ""}, {"", 'S', ""},
		{"1/202", 'S', ""}, {"1/26", 'X', ""}, {"-1/26", 'C', ""},
	}
	for _, c := range cases {
		got, err := cv.CanonicalNumber(c.raw, c.chamber, filed)
		if c.want == "" {
			if err == nil {
				t.Errorf("%q: want error, got %q", c.raw, got)
			}
			continue
		}
		if err != nil || got != c.want || !canonicalRe.MatchString(got) {
			t.Errorf("%q: got %q, %v", c.raw, got, err)
		}
	}
	if got, _ := cv.CanonicalNumber("5/99", 'C', day(1999, 1, 1)); got != "5/1999C" {
		t.Errorf("century from filing year: %q", got)
	}
	if _, err := cv.CanonicalNumber("5/26", 'C', time.Time{}); err == nil {
		t.Error("zero filing date must error")
	}
}

func TestMapKind(t *testing.T) {
	ok := map[string]string{
		"Proyecto de Ley": "ley", "proyecto de ley": "ley", "  Proyecto de ley ": "ley",
		"Proyecto de Acto Legislativo": "acto_legislativo",
		"Proyecto Acto Legislativo":    "acto_legislativo", // CV's label for bill 16222
		"Proyecto de ley Estatutaria":  "ley_estatutaria",
		"Proyecto de ley Orgánica":     "ley_organica",
	}
	for in, want := range ok {
		if got, err := cv.MapKind(in); err != nil || got != want {
			t.Errorf("%q: %q, %v", in, got, err)
		}
	}
	if _, err := cv.MapKind("Proyecto de ley Foo"); err == nil || !strings.Contains(err.Error(), "Proyecto de ley Foo") {
		t.Errorf("unknown kind error: %v", err)
	}
}

func TestMapInitiative(t *testing.T) {
	ok := map[string]string{
		"Legislativa": "legislativa", "Gubernamental": "gubernamental", "Popular": "popular",
		"Mixta": "mixta", " otras entidades ": "institucional",
	}
	for in, want := range ok {
		if got := cv.MapInitiative(in); got == nil || *got != want {
			t.Errorf("%q: %v", in, got)
		}
	}
	for _, in := range []string{"", "Zzz"} {
		if got := cv.MapInitiative(in); got != nil {
			t.Errorf("%q: want nil, got %q", in, *got)
		}
	}
}

func detail(t *testing.T, fixture string) cv.Detail {
	t.Helper()
	d, err := cv.ParseBillDetail(page(t, fixture))
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func TestMapFixture(t *testing.T) {
	got, err := cv.Map(detail(t, "detail_comision.json"), cv.DocumentBaseURL)
	if err != nil {
		t.Fatal(err)
	}
	if got.ExternalID != 15375 || got.SenateNumber != "5/2026S" || got.ChamberNumber != "" ||
		got.Kind != "ley" || got.Initiative == nil || *got.Initiative != "legislativa" ||
		got.Origin == nil || *got.Origin != "senado" || !got.FiledAt.Equal(day(2026, 7, 20)) {
		t.Fatalf("scalars: %+v", got)
	}
	if !reflect.DeepEqual(got.Authors, []ingest.Author{{RawName: "Andrea Padilla Villarraga"}}) {
		t.Fatalf("authors: %+v", got.Authors)
	}
	wantEvents := []ingest.StageEvent{{Stage: "publicado", OccurredAt: day(2026, 8, 11)}, {Stage: "radicado", OccurredAt: day(2026, 7, 20)}}
	if !reflect.DeepEqual(got.Events, wantEvents) {
		t.Fatalf("events: %+v", got.Events)
	}
	if !reflect.DeepEqual(got.Skipped, []string{"Publicada Ponencia Primer Debate"}) {
		t.Fatalf("skipped: %v", got.Skipped)
	}
	up := cv.DocumentBaseURL
	wantDocs := []ingest.Document{
		{Kind: "ponencia_primer_debate", GazetteNumber: "1879/26", URL: up + "proyecto-ley/15375/1879/26.pdf", PublishedAt: day(2026, 11, 20)},
		{Kind: "texto_radicado", GazetteNumber: "955/26, 1250/26", URL: up + "proyecto-ley/15375/955/26.pdf", PublishedAt: day(2026, 8, 11)},
	}
	if !reflect.DeepEqual(got.Documents, wantDocs) {
		t.Fatalf("docs: %+v", got.Documents)
	}
}

func TestMapEdgeCases(t *testing.T) {
	base := cv.Detail{ID: 1, CorporacionID: 1, NumeroCamara: "0356/26", NumeroSenado: "12/26", Kind: "Proyecto de Ley", FiledAt: day(2026, 7, 20)}

	d := base
	got, err := cv.Map(d, "https://api.example/")
	if err != nil || got.ChamberNumber != "356/2026C" || got.SenateNumber != "12/2026S" || *got.Origin != "camara" || got.Initiative != nil {
		t.Fatalf("both numbers: %+v, %v", got, err)
	}

	d = base
	d.CorporacionID = 9
	if got, _ := cv.Map(d, ""); got.Origin != nil {
		t.Errorf("origin: %v", *got.Origin)
	}

	d = base
	d.Events = []cv.Event{
		{State: "Radicado"}, // zero date: skipped
		{Date: day(2026, 7, 21), State: "Publicación", GazetteText: "7/26", GazetteURL: "a/b.pdf"},
		{Date: day(2026, 7, 22), State: "Radicado", GazetteText: "8/26", GazetteURL: "https://x.org/c.pdf"},
		{Date: day(2026, 7, 23), State: "Radicado", GazetteText: " ", GazetteURL: ""},
		{Date: day(2026, 7, 24), State: "Radicado", GazetteText: "", GazetteURL: "/d.pdf"},
		{Date: day(2026, 7, 25), State: "Radicado", GazetteText: " 9/26, ,10/26,", GazetteURL: "e.pdf"},
		{Date: day(2026, 7, 26), State: "Radicado", GazetteText: "11/26", GazetteURL: ""}, // no URL: no document
	}
	got, err = cv.Map(d, "https://api.example/")
	if err != nil || len(got.Events) != 6 || !reflect.DeepEqual(got.Skipped, []string{"Radicado (no date)"}) {
		t.Fatalf("events: %+v, %v", got, err)
	}
	wantDocs := []ingest.Document{
		{Kind: "texto_radicado", GazetteNumber: "7/26", URL: "https://api.example/a/b.pdf", PublishedAt: day(2026, 7, 21)},
		{Kind: "texto_radicado", GazetteNumber: "8/26", URL: "https://x.org/c.pdf", PublishedAt: day(2026, 7, 22)},
		{Kind: "texto_radicado", GazetteNumber: "", URL: "https://api.example/d.pdf", PublishedAt: day(2026, 7, 24)},
		{Kind: "texto_radicado", GazetteNumber: "9/26, 10/26", URL: "https://api.example/e.pdf", PublishedAt: day(2026, 7, 25)},
	}
	if !reflect.DeepEqual(got.Documents, wantDocs) {
		t.Fatalf("docs: %+v", got.Documents)
	}

	// One gazette linked from two events is one document: "Publicación" gives its date, and its
	// number is kept whichever event has it.
	for _, number := range []struct{ filed, published, want string }{{"7/26", "", "7/26"}, {"", "7/26", "7/26"}, {"7/26", "7/26, 8/26", "7/26, 8/26"}} {
		filed := cv.Event{Date: day(2026, 7, 20), State: "Radicado", GazetteText: number.filed, GazetteURL: "a.pdf"}
		published := cv.Event{Date: day(2026, 8, 11), State: "Publicación", GazetteText: number.published, GazetteURL: "a.pdf"}
		want := []ingest.Document{{Kind: "texto_radicado", GazetteNumber: number.want, URL: "https://api.example/a.pdf", PublishedAt: published.Date}}
		for _, events := range [][]cv.Event{{filed, published}, {published, filed}} {
			d = base
			d.Events = events
			if got, err := cv.Map(d, "https://api.example/"); err != nil || !reflect.DeepEqual(got.Documents, want) {
				t.Errorf("shared gazette %v: %+v, %v", number, got.Documents, err)
			}
		}
	}

	// What the site lists but cannot be stored makes its list partial; routine gaps do not.
	dated := day(2026, 7, 20)
	for _, c := range []struct {
		name              string
		event             cv.Event
		events, documents bool
	}{
		{"stage without a date", cv.Event{State: "Radicado"}, true, true},
		{"ponencia without a date", cv.Event{State: "Publicada Ponencia Primer Debate"}, false, true},
		{"unknown state without a date", cv.Event{State: "Estado desconocido"}, false, false},
		{"number without a link", cv.Event{Date: dated, State: "Radicado", GazetteText: "7/26", GazetteURL: " "}, false, true},
		{"no gazette", cv.Event{Date: dated, State: "Radicado", GazetteText: " "}, false, false},
		{"link", cv.Event{Date: dated, State: "Radicado", GazetteText: "7/26", GazetteURL: "a.pdf"}, false, false},
		{"unknown state with a number", cv.Event{Date: dated, State: "Estado desconocido", GazetteText: "7/26"}, false, false},
	} {
		d = base
		d.Events = []cv.Event{c.event, {State: "Estado desconocido"}} // a later event never clears it
		if got, err := cv.Map(d, ""); err != nil || got.PartialEvents != c.events || got.PartialDocuments != c.documents {
			t.Errorf("%s: partial events %v, documents %v, %v; want %v, %v", c.name, got.PartialEvents, got.PartialDocuments, err, c.events, c.documents)
		}
	}

	bad := []func(*cv.Detail){
		func(d *cv.Detail) { d.Kind = "Foo" },
		func(d *cv.Detail) { d.NumeroCamara, d.NumeroSenado = "", "" },
		func(d *cv.Detail) { d.NumeroSenado = "abc" },
		func(d *cv.Detail) { d.FiledAt = time.Time{} },
	}
	for i, mutate := range bad {
		d = base
		mutate(&d)
		if _, err := cv.Map(d, ""); err == nil {
			t.Errorf("bad case %d: want error", i)
		}
	}
}
