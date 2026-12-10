package names_test

import (
	"sync"
	"testing"

	"github.com/sacortesro/a-que-voto/internal/names"
)

func TestNormalize(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want string
	}{
		{"lowercases", "JUAN PEREZ", "juan perez"},
		{"strips accents", "Juan Pérez Gómez", "juan perez gomez"},
		{"strips enye like unaccent", "Peña Muñoz", "pena munoz"},
		{"strips diaeresis", "Argüello", "arguello"},
		{"strips other latin marks", "Çelik Ålvarez São", "celik alvarez sao"},
		{"handles decomposed input", "Pe\u0301rez", "perez"},
		{"collapses inner whitespace", "Juan   Pérez", "juan perez"},
		{"collapses tabs and newlines", "Juan\t\nPérez", "juan perez"},
		{"trims edges", "  Juan Pérez \n", "juan perez"},
		{"collapses non-breaking space", "Juan\u00a0Pérez", "juan perez"},
		{"keeps punctuation", "María-José O'Neill J.", "maria-jose o'neill j."},
		{"blank becomes empty", " \t\n ", ""},
		{"empty stays empty", "", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := names.Normalize(tt.in); got != tt.want {
				t.Fatalf("Normalize(%q) = %q, want %q", tt.in, got, tt.want)
			}
		})
	}
}

func TestNormalizeMakesVariantsEqual(t *testing.T) {
	variants := []string{"Juan Pérez", "JUAN  PEREZ", " juan perez ", "Juan\u00a0Pe\u0301rez"}
	want := names.Normalize(variants[0])
	for _, v := range variants[1:] {
		if got := names.Normalize(v); got != want {
			t.Fatalf("Normalize(%q) = %q, want %q (same as %q)", v, got, want, variants[0])
		}
	}
}

func TestNormalizeIsSafeForConcurrentUse(t *testing.T) {
	var wg sync.WaitGroup
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 200; j++ {
				if got := names.Normalize("  Juan Pérez Peña "); got != "juan perez pena" {
					t.Errorf("got %q", got)
					return
				}
			}
		}()
	}
	wg.Wait()
}
