package congresovisible_test

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

var emailRe = regexp.MustCompile(`[^\s"@]+@[^\s"@]+`)

// personalKeys are keys the parsers never read that carry staff or personal profile data.
var personalKeys = []string{
	"usercreated", "usermodifed", "correo", "telefono", "fechaNacimiento", "lugar_nacimiento",
	"municipio_id_nacimiento", "fecha_fallecimiento", "perfil_educativo", "sinopsis", "urlHojaVida",
	"imagen", "imagenes", "genero", "genero_id", "grado_estudio", "grado_estudio_id", "profesion",
	"profesion_id", "persona_trayectoria_privada", "persona_trayectoria_publica", "datos_contacto",
	"contactos", "cuenta",
}

func TestFixturesHaveNoPersonalData(t *testing.T) {
	files, err := filepath.Glob("testdata/*.json")
	if err != nil || len(files) == 0 {
		t.Fatalf("no fixtures: %v", err)
	}
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		if m := emailRe.Find(b); m != nil {
			t.Errorf("%s contains an email address", f)
		}
		for _, k := range personalKeys {
			if strings.Contains(string(b), `"`+k+`":`) {
				t.Errorf("%s contains key %s", f, k)
			}
		}
	}
}
