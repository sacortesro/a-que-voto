package congresovisible

import (
	"fmt"
	"strings"
)

// DocumentBaseURL is where relative gazette paths live.
const DocumentBaseURL = "https://apicongresovisible.uniandes.edu.co/uploads/"

// cvCuatrienioByTermStartYear maps a term's start year to Congreso Visible's cuatrienio id.
// A new term needs one more entry.
var cvCuatrienioByTermStartYear = map[int]int{2026: 10}

// CVCuatrienioID returns the CV cuatrienio id for a term start year.
func CVCuatrienioID(termStartYear int) (int, error) {
	id, ok := cvCuatrienioByTermStartYear[termStartYear]
	if !ok {
		return 0, fmt.Errorf("no congreso visible cuatrienio id for term starting %d", termStartYear)
	}
	return id, nil
}

// ListURL is page n of the bill list of one cuatrienio, with the given rows per page.
func ListURL(base string, page, rows, cuatrienioID int) string {
	return fmt.Sprintf("%s/proyectos-de-ley/?page=%d&rows=%d&cuatrienio=%d", strings.TrimRight(base, "/"), page, rows, cuatrienioID)
}

// DetailURL is the detail page of one bill.
func DetailURL(base string, id int) string {
	return fmt.Sprintf("%s/proyectos-de-ley/proyecto/%d/", strings.TrimRight(base, "/"), id)
}
