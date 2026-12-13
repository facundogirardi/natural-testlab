package engine

import (
	"context"
	"testing"

	"natural-testlab/internal/natural"
)

// Un programa importado con un analizador viejo (FILLER sin formato) se
// reanaliza solo al cargarlo, y la corrida ya no falla al armar las entradas.
func TestReanalizaVersionVieja(t *testing.T) {
	e := setup(t)
	src := "DEFINE DATA LOCAL\n1 #REG (A10)\n1 REDEFINE #REG\n  2 #COD (A2)\n  2 FILLER 5X\n  2 #TIPO (A3)\nEND-DEFINE\nREAD WORK FILE 1 #REG\n  IF #COD = 'XX'\n    WRITE WORK FILE 2 #REG\n  END-IF\nEND-WORK\nEND\n"
	if _, err := e.Import(map[string][]byte{"FILREL.NSP": []byte(src)}); err != nil {
		t.Fatal(err)
	}
	// simular lo que dejó una versión anterior
	var a natural.Analysis
	if err := e.Store.ReadJSON("FILREL", &a, "analisis.json"); err != nil {
		t.Fatal(err)
	}
	f := a.Data.Lookup("FILLER")
	f.Format, f.Length = "", 0
	if err := e.Store.WriteJSON("FILREL", &a, "analisis.json"); err != nil {
		t.Fatal(err)
	}
	if err := e.Store.WriteJSON("FILREL", programMeta{Main: "FILREL.NSP"}, "programa.json"); err != nil {
		t.Fatal(err)
	}

	p, err := e.Load("FILREL")
	if err != nil {
		t.Fatal(err)
	}
	if f := p.Analysis.Data.Lookup("FILLER"); f == nil || f.Format != "A" || f.Length != 5 {
		t.Fatalf("no se reanalizó: %+v", f)
	}
	run, err := e.RunCases(context.Background(), "FILREL", nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range run.Results {
		if r.Status == Error {
			t.Errorf("%s: %s", r.CaseID, r.Error)
		}
	}
}
