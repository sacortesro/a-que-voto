package congresovisible_test

import (
	"testing"

	cv "github.com/sacortesro/a-que-voto/internal/sources/congresovisible"
)

func TestURLs(t *testing.T) {
	for _, base := range []string{"https://cv.example", "https://cv.example/"} {
		if got, want := cv.ListURL(base, 3, 15, 10), "https://cv.example/proyectos-de-ley/?page=3&rows=15&cuatrienio=10"; got != want {
			t.Errorf("list: %s", got)
		}
		if got, want := cv.DetailURL(base, 15375), "https://cv.example/proyectos-de-ley/proyecto/15375/"; got != want {
			t.Errorf("detail: %s", got)
		}
	}
}

func TestCVCuatrienioID(t *testing.T) {
	if id, err := cv.CVCuatrienioID(2026); err != nil || id != 10 {
		t.Errorf("2026: %d, %v", id, err)
	}
	if _, err := cv.CVCuatrienioID(2030); err == nil {
		t.Error("unknown year must error")
	}
}
