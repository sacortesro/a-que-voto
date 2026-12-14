package congresovisible

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/sacortesro/a-que-voto/internal/scrape"
)

var (
	// ErrNoRecords means a list page holds no bills.
	ErrNoRecords = errors.New("congresovisible: no records")
	// ErrMissingKey means an expected key is absent from the page data.
	ErrMissingKey = errors.New("congresovisible: missing key")
)

func pageProps[T any](page []byte) (*T, error) {
	raw, err := scrape.ExtractNextData(page)
	if err != nil {
		return nil, err
	}
	var env struct {
		Props *struct {
			PageProps *T `json:"pageProps"`
		} `json:"props"`
	}
	if err := json.Unmarshal(raw, &env); err != nil {
		return nil, fmt.Errorf("congresovisible: decode next data: %w", err)
	}
	if env.Props == nil || env.Props.PageProps == nil {
		return nil, fmt.Errorf("%w: props.pageProps", ErrMissingKey)
	}
	return env.Props.PageProps, nil
}

// ParseBillList parses a bill list page into its bills and the total number of bills in the list.
// A page without bills returns ErrNoRecords together with the total; a missing total is ErrMissingKey.
func ParseBillList(page []byte) ([]ListItem, int, error) {
	p, err := pageProps[struct {
		Items *[]struct {
			ID           int `json:"id"`
			CuatrienioID int `json:"cuatrienio_id"`
			Cuatrienio   *struct {
				StartYear int `json:"fechaInicio"`
			} `json:"cuatrienio"`
		} `json:"ListProyectos"`
		Total *int `json:"TotalProyectos"`
	}](page)
	if err != nil {
		return nil, 0, err
	}
	if p.Items == nil {
		return nil, 0, fmt.Errorf("%w: ListProyectos", ErrMissingKey)
	}
	if p.Total == nil || *p.Total < 0 {
		return nil, 0, fmt.Errorf("%w: TotalProyectos", ErrMissingKey)
	}
	if len(*p.Items) == 0 {
		return nil, *p.Total, ErrNoRecords
	}
	items := make([]ListItem, len(*p.Items))
	for i, it := range *p.Items {
		if it.Cuatrienio == nil {
			return nil, 0, fmt.Errorf("%w: cuatrienio of bill %d", ErrMissingKey, it.ID)
		}
		items[i] = ListItem{ID: it.ID, CuatrienioID: it.CuatrienioID, CuatrienioStartYear: it.Cuatrienio.StartYear}
	}
	return items, *p.Total, nil
}

type named struct {
	Name string `json:"nombre"`
}

// ParseBillDetail parses a bill detail page.
func ParseBillDetail(page []byte) (Detail, error) {
	p, err := pageProps[struct {
		Data *struct {
			ID            *int   `json:"id"`
			CorporacionID int    `json:"corporacion_id"`
			Title         string `json:"titulo"`
			NumeroCamara  string `json:"numero_camara"`
			NumeroSenado  string `json:"numero_senado"`
			FiledAt       string `json:"fecha_radicacion"`
			Initiative    named  `json:"iniciativa"`
			Kind          named  `json:"tipo_proyecto_ley"`
			Authors       []struct {
				Congresista struct {
					Persona struct {
						Nombres   string `json:"nombres"`
						Apellidos string `json:"apellidos"`
					} `json:"persona_autor_legislativo"`
				} `json:"congresista_autor_legislativo"`
			} `json:"proyecto_ley_autor_legislativos_cliente"`
			Events []struct {
				Date        string `json:"fecha"`
				State       named  `json:"tipo_estado"`
				GazetteText string `json:"gaceta_texto"`
				GazetteURL  string `json:"gaceta_url"`
				Order       int    `json:"orden"`
			} `json:"proyecto_ley_estado"`
		} `json:"data"`
	}](page)
	if err != nil {
		return Detail{}, err
	}
	d := p.Data
	if d == nil || d.ID == nil {
		return Detail{}, fmt.Errorf("%w: data.id", ErrMissingKey)
	}
	out := Detail{ID: *d.ID, CorporacionID: d.CorporacionID, Title: d.Title, NumeroCamara: d.NumeroCamara,
		NumeroSenado: d.NumeroSenado, Initiative: d.Initiative.Name, Kind: d.Kind.Name}
	if out.FiledAt, err = parseDate(d.FiledAt); err != nil {
		return Detail{}, fmt.Errorf("congresovisible: fecha_radicacion: %w", err)
	}
	for _, a := range d.Authors {
		if n := strings.TrimSpace(a.Congresista.Persona.Nombres + " " + a.Congresista.Persona.Apellidos); n != "" {
			out.Authors = append(out.Authors, n)
		}
	}
	for _, e := range d.Events {
		date, err := parseDate(e.Date)
		if err != nil {
			return Detail{}, fmt.Errorf("congresovisible: estado fecha: %w", err)
		}
		out.Events = append(out.Events, Event{Date: date, State: e.State.Name, GazetteText: e.GazetteText, GazetteURL: e.GazetteURL, Order: e.Order})
	}
	return out, nil
}

func parseDate(s string) (time.Time, error) {
	if s == "" {
		return time.Time{}, nil
	}
	if len(s) > 10 && (s[10] == 'T' || s[10] == ' ') {
		s = s[:10]
	}
	return time.Parse(time.DateOnly, s)
}
