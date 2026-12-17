package congresovisible

import (
	"cmp"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/sacortesro/a-que-voto/internal/ingest"
	"github.com/sacortesro/a-que-voto/internal/names"
)

var numberRe = regexp.MustCompile(`^([0-9]+)/([0-9]{2}|[0-9]{4})$`)

// CanonicalNumber turns CV's "N/YY" into "N/YYYYC" or "N/YYYYS" (chamber is 'C' or 'S').
// The century of a two-digit year comes from the filing year.
func CanonicalNumber(raw string, chamber byte, filedAt time.Time) (string, error) {
	m := numberRe.FindStringSubmatch(strings.TrimSpace(raw))
	if m == nil || (chamber != 'C' && chamber != 'S') || filedAt.IsZero() {
		return "", fmt.Errorf("invalid bill number %q (chamber %q, filed %v)", raw, chamber, filedAt)
	}
	n, _ := strconv.Atoi(m[1])
	if n == 0 {
		return "", fmt.Errorf("invalid bill number %q: zero", raw)
	}
	year := m[2]
	if len(year) == 2 {
		year = strconv.Itoa(filedAt.Year()/100) + year
	}
	return fmt.Sprintf("%d/%s%c", n, year, chamber), nil
}

var kinds = map[string]string{
	"proyecto de ley":              "ley",
	"proyecto de acto legislativo": "acto_legislativo",
	"proyecto acto legislativo":    "acto_legislativo", // as CV labels some, e.g. bill 16222
	"proyecto de ley estatutaria":  "ley_estatutaria",
	"proyecto de ley organica":     "ley_organica",
}

// MapKind maps tipo_proyecto to a bill.kind slug; unknown values are an error.
func MapKind(name string) (string, error) {
	if k, ok := kinds[names.Normalize(name)]; ok {
		return k, nil
	}
	return "", fmt.Errorf("unknown bill kind %q", name)
}

var initiatives = map[string]string{
	"legislativa": "legislativa", "gubernamental": "gubernamental", "popular": "popular",
	"mixta": "mixta", "otras entidades": "institucional",
}

// MapInitiative maps iniciativa to a bill.initiative slug; unknown or empty is nil.
func MapInitiative(name string) *string {
	if i, ok := initiatives[names.Normalize(name)]; ok {
		return &i
	}
	return nil
}

// stages is closed: only tipo_estado values with a seeded stage slug are mapped.
var stages = map[string]string{"radicado": "radicado", "publicacion": "publicado"}

// docKinds maps tipo_estado to the document_kind of its gazette.
var docKinds = map[string]string{
	"radicado":                         "texto_radicado",
	"publicacion":                      "texto_radicado",
	"publicada ponencia primer debate": "ponencia_primer_debate",
}

func origin(corporacionID int) *string {
	o := map[int]string{1: "camara", 2: "senado"}[corporacionID]
	if o == "" {
		return nil
	}
	return &o
}

// Map converts a parsed detail into the ingest model. Unmapped timeline states and
// dateless events are skipped and listed in Bill.Skipped; relative gazette URLs
// resolve against docBase.
func Map(d Detail, docBase string) (ingest.Bill, error) {
	kind, err := MapKind(d.Kind)
	if err != nil {
		return ingest.Bill{}, err
	}
	b := ingest.Bill{ExternalID: d.ID, Title: d.Title, Kind: kind, Initiative: MapInitiative(d.Initiative), Origin: origin(d.CorporacionID), FiledAt: d.FiledAt}
	if d.NumeroCamara == "" && d.NumeroSenado == "" {
		return b, fmt.Errorf("bill %d has no number", d.ID)
	}
	if d.NumeroCamara != "" {
		if b.ChamberNumber, err = CanonicalNumber(d.NumeroCamara, 'C', d.FiledAt); err != nil {
			return b, err
		}
	}
	if d.NumeroSenado != "" {
		if b.SenateNumber, err = CanonicalNumber(d.NumeroSenado, 'S', d.FiledAt); err != nil {
			return b, err
		}
	}
	for _, a := range d.Authors {
		b.Authors = append(b.Authors, ingest.Author{RawName: a})
	}
	for _, e := range d.Events {
		key := names.Normalize(e.State)
		if e.Date.IsZero() {
			b.Skipped = append(b.Skipped, e.State+" (no date)")
			b.PartialEvents = b.PartialEvents || stages[key] != ""
			b.PartialDocuments = b.PartialDocuments || docKinds[key] != ""
			continue
		}
		if stage, ok := stages[key]; ok {
			b.Events = append(b.Events, ingest.StageEvent{Stage: stage, OccurredAt: e.Date})
		} else {
			b.Skipped = append(b.Skipped, e.State)
		}
		if dk, ok := docKinds[key]; ok {
			if doc, ok := document(e, dk, docBase); ok {
				// "Radicado" and "Publicación" can link the same gazette. The latter has its date and
				// the number to prefer, but either can come without a number.
				i := slices.IndexFunc(b.Documents, func(o ingest.Document) bool { return o.Kind == doc.Kind && o.URL == doc.URL })
				if i < 0 {
					b.Documents = append(b.Documents, doc)
				} else if old := &b.Documents[i]; key == "publicacion" {
					doc.GazetteNumber = cmp.Or(doc.GazetteNumber, old.GazetteNumber)
					*old = doc
				} else {
					old.GazetteNumber = cmp.Or(old.GazetteNumber, doc.GazetteNumber)
				}
			} else if strings.TrimSpace(e.GazetteText) != "" {
				b.PartialDocuments = true // a number without its link; with neither there is no gazette
			}
		}
	}
	return b, nil
}

// document emits one document per URL, as bill_document is a URL reference
// (migration 24). CV can list several gazette numbers for one URL; they are kept
// together, cleaned, as "955/26, 1250/26". No URL means no document.
func document(e Event, kind, docBase string) (ingest.Document, bool) {
	url := strings.TrimSpace(e.GazetteURL)
	if url == "" {
		return ingest.Document{}, false
	}
	if !strings.Contains(url, "://") {
		url = strings.TrimRight(docBase, "/") + "/" + strings.TrimLeft(url, "/")
	}
	var nums []string
	for n := range strings.SplitSeq(e.GazetteText, ",") {
		if n = strings.TrimSpace(n); n != "" {
			nums = append(nums, n)
		}
	}
	return ingest.Document{Kind: kind, GazetteNumber: strings.Join(nums, ", "), URL: url, PublishedAt: e.Date}, true
}
