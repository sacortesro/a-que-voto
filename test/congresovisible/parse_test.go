package congresovisible_test

import (
	"errors"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	cv "github.com/sacortesro/a-que-voto/internal/sources/congresovisible"
)

func page(t *testing.T, fixture string) []byte {
	t.Helper()
	b, err := os.ReadFile("testdata/" + fixture)
	if err != nil {
		t.Fatal(err)
	}
	return wrap(string(b))
}

func wrap(json string) []byte {
	return []byte(`<html><script id="__NEXT_DATA__" type="application/json">` + json + `</script></html>`)
}

func day(y int, m time.Month, d int) time.Time { return time.Date(y, m, d, 0, 0, 0, 0, time.UTC) }

func TestParseBillList(t *testing.T) {
	got, total, err := cv.ParseBillList(page(t, "list.json"))
	if err != nil {
		t.Fatal(err)
	}
	if total != 841 {
		t.Errorf("total = %d, want 841", total)
	}
	want := []cv.ListItem{{ID: 15371, CuatrienioID: 10, CuatrienioStartYear: 2026}, {ID: 15372, CuatrienioID: 10, CuatrienioStartYear: 2026}, {ID: 15373, CuatrienioID: 10, CuatrienioStartYear: 2026}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v", got)
	}
}

func TestParseBillListErrors(t *testing.T) {
	cases := []struct {
		name string
		page []byte
		want error
	}{
		{"empty page", wrap(`{"props":{"pageProps":{"ListProyectos":[],"TotalProyectos":0}}}`), cv.ErrNoRecords},
		{"no total", wrap(`{"props":{"pageProps":{"ListProyectos":[{"id":1,"cuatrienio_id":10,"cuatrienio":{"fechaInicio":2026}}]}}}`), cv.ErrMissingKey},
		{"empty page without total", wrap(`{"props":{"pageProps":{"ListProyectos":[]}}}`), cv.ErrMissingKey},
		{"negative total", wrap(`{"props":{"pageProps":{"ListProyectos":[],"TotalProyectos":-1}}}`), cv.ErrMissingKey},
		{"no list key", wrap(`{"props":{"pageProps":{}}}`), cv.ErrMissingKey},
		{"no pageProps", wrap(`{"props":{}}`), cv.ErrMissingKey},
		{"null list", wrap(`{"props":{"pageProps":{"ListProyectos":null,"TotalProyectos":1}}}`), cv.ErrMissingKey},
		{"item without cuatrienio", wrap(`{"props":{"pageProps":{"ListProyectos":[{"id":1,"cuatrienio_id":10}],"TotalProyectos":1}}}`), cv.ErrMissingKey},
		{"no next data", []byte(`<html></html>`), nil},
		{"invalid json", wrap(`{"props":`), nil},
	}
	for _, c := range cases {
		_, _, err := cv.ParseBillList(c.page)
		if err == nil || (c.want != nil && !errors.Is(err, c.want)) {
			t.Errorf("%s: err = %v", c.name, err)
		}
	}
}

func TestParseBillDetail(t *testing.T) {
	got, err := cv.ParseBillDetail(page(t, "detail_comision.json"))
	if err != nil {
		t.Fatal(err)
	}
	if got.ID != 15375 || got.CorporacionID != 2 || got.NumeroSenado != "05/26" || got.NumeroCamara != "" ||
		got.Initiative != "Legislativa" || got.Kind != "Proyecto de Ley" || !got.FiledAt.Equal(day(2026, 7, 20)) ||
		!strings.HasPrefix(got.Title, "Por la cual se reconoce") {
		t.Fatalf("scalars: %+v", got)
	}
	if !reflect.DeepEqual(got.Authors, []string{"Andrea Padilla Villarraga"}) {
		t.Fatalf("authors: %v", got.Authors)
	}
	want := []cv.Event{
		{Date: day(2026, 11, 20), State: "Publicada Ponencia Primer Debate", GazetteText: "1879/26", GazetteURL: "proyecto-ley/15375/1879/26.pdf"},
		{Date: day(2026, 8, 11), State: "Publicación", GazetteText: "955/26, 1250/26", GazetteURL: "proyecto-ley/15375/955/26.pdf"},
		{Date: day(2026, 7, 20), State: "Radicado"},
	}
	if !reflect.DeepEqual(got.Events, want) {
		t.Fatalf("events: %+v", got.Events)
	}
}

func TestParseBillDetailTwoAuthors(t *testing.T) {
	got, err := cv.ParseBillDetail(page(t, "detail_gaceta.json"))
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got.Authors, []string{"Andrea Padilla Villarraga", "Nelson Javier López Rodríguez"}) || got.NumeroSenado != "03/26" {
		t.Fatalf("got %+v", got)
	}
}

func TestParseBillDetailSparse(t *testing.T) {
	got, err := cv.ParseBillDetail(wrap(`{"props":{"pageProps":{"data":{"id":7,"corporacion_id":null,"numero_camara":"0356/26","fecha_radicacion":null}}}}`))
	if err != nil {
		t.Fatal(err)
	}
	if got.ID != 7 || got.CorporacionID != 0 || got.NumeroCamara != "0356/26" || !got.FiledAt.IsZero() || len(got.Authors) != 0 || len(got.Events) != 0 {
		t.Fatalf("got %+v", got)
	}
}

// An event without a date keeps a zero Date so the mapper can skip it.
func TestParseBillDetailEventWithoutDate(t *testing.T) {
	for _, fecha := range []string{`null`, `""`} {
		got, err := cv.ParseBillDetail(wrap(`{"props":{"pageProps":{"data":{"id":1,"proyecto_ley_estado":[{"fecha":` + fecha + `,"tipo_estado":{"nombre":"Radicado"}}]}}}}`))
		if err != nil {
			t.Fatalf("fecha %s: %v", fecha, err)
		}
		if len(got.Events) != 1 || !got.Events[0].Date.IsZero() || got.Events[0].State != "Radicado" {
			t.Fatalf("fecha %s: %+v", fecha, got.Events)
		}
	}
}

func TestParseBillDetailErrors(t *testing.T) {
	cases := []struct {
		name string
		json string
		want error
	}{
		{"no data", `{"props":{"pageProps":{}}}`, cv.ErrMissingKey},
		{"no id", `{"props":{"pageProps":{"data":{"titulo":"x"}}}}`, cv.ErrMissingKey},
		{"bad filing date", `{"props":{"pageProps":{"data":{"id":1,"fecha_radicacion":"20/07/2026"}}}}`, nil},
		{"bad event date", `{"props":{"pageProps":{"data":{"id":1,"proyecto_ley_estado":[{"fecha":"x"}]}}}}`, nil},
	}
	for _, c := range cases {
		_, err := cv.ParseBillDetail(wrap(c.json))
		if err == nil || (c.want != nil && !errors.Is(err, c.want)) {
			t.Errorf("%s: err = %v", c.name, err)
		}
	}
}

func TestParseDates(t *testing.T) {
	for _, in := range []string{"2026-07-20", "2026-07-20T05:00:00.000000Z", "2026-07-20 05:00:00"} {
		got, err := cv.ParseBillDetail(wrap(`{"props":{"pageProps":{"data":{"id":1,"fecha_radicacion":"` + in + `"}}}}`))
		if err != nil || !got.FiledAt.Equal(day(2026, 7, 20)) {
			t.Errorf("%q: %v, %v", in, got.FiledAt, err)
		}
	}
}
