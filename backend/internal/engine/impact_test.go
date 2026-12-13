package engine

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestImpactoAlReimportar(t *testing.T) {
	e := setup(t)
	importExample(t, e, "CTAS0020.NSP")
	run, err := e.RunCases(context.Background(), "CTAS0020", nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.Approve("CTAS0020", run.ID, "aprobado", "Ana", "", nil); err != nil {
		t.Fatal(err)
	}
	if im, _ := e.Impact("CTAS0020"); im != nil {
		t.Fatalf("primera importación sin impacto: %+v", im)
	}

	// mismo fuente: no hay impacto
	importExample(t, e, "CTAS0020.NSP")
	if im, _ := e.Impact("CTAS0020"); im != nil {
		t.Fatalf("mismo fuente sin impacto: %+v", im)
	}

	src, err := os.ReadFile(filepath.Join("../../../ejemplos/fuentes", "CTAS0020.NSP"))
	if err != nil {
		t.Fatal(err)
	}
	changed := strings.Replace(string(src), "IF #IMPORTE > 1000000", "IF #IMPORTE > 2000000", 1)
	if _, err := e.Import(map[string][]byte{"CTAS0020.NSP": []byte(changed)}); err != nil {
		t.Fatal(err)
	}
	im, err := e.Impact("CTAS0020")
	if err != nil || im == nil {
		t.Fatalf("impacto: %v %v", im, err)
	}
	if len(im.RulesChanged) != 1 || !strings.Contains(im.RulesChanged[0].After, "2000000") {
		t.Errorf("regla modificada: %+v", im.RulesChanged)
	}
	if len(im.RulesAdded)+len(im.RulesRemoved) != 0 {
		t.Errorf("no hay reglas nuevas ni quitadas: %+v %+v", im.RulesAdded, im.RulesRemoved)
	}
	if len(im.CasesAdded) == 0 || len(im.CasesRemoved) == 0 {
		t.Errorf("los límites de la regla cambian: %+v %+v", im.CasesAdded, im.CasesRemoved)
	}
	if len(im.BaselineStale) == 0 {
		t.Errorf("las líneas base de los casos del límite quedaron viejas")
	}
	for _, s := range im.BaselineStale {
		t.Log("línea base vieja:", s)
	}
}
