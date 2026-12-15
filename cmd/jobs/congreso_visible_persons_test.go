package main

import (
	"reflect"
	"testing"

	"github.com/sacortesro/a-que-voto/internal/ingest"
)

func TestMapPersons(t *testing.T) {
	photo := "persona/7/ana.jpg"
	got, err := mapPersons([]congressPerson{{PersonID: 7, FirstNames: "Ana", LastNames: "Ruiz", Photo: &photo}, {PersonID: 8, FirstNames: "Luis", LastNames: "Paz"}})
	if err != nil || len(got) != 2 {
		t.Fatalf("got %+v, %v", got, err)
	}
	if got[0].Entry == nil || got[1].PhotoURL != "" {
		t.Fatalf("got %+v", got)
	}
	got[0].Entry = nil
	if want := (ingest.Person{ExternalID: "7", FullName: "Ana Ruiz", PhotoURL: photo, CongresoVisibleID: 7}); !reflect.DeepEqual(got[0], want) {
		t.Fatalf("got %+v, want %+v", got[0], want)
	}
}
