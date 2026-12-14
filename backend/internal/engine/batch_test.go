package engine

import (
	"context"
	"testing"
)

func TestVariosProgramasEnParalelo(t *testing.T) {
	e := setup(t)
	importExample(t, e, "CTAS0020.NSP", "CTAS020L.NSL")
	importExample(t, e, "CLIM0100.NSP")

	var done []string
	rs, err := e.RunMany(context.Background(), []string{"ctas0020", "CLIM0100", "NOEXISTE", "CTAS0020"}, RunOptions{}, 3, func(r BatchResult) {
		done = append(done, r.Program)
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(rs) != 3 || len(done) != 3 {
		t.Fatalf("tres programas (sin el repetido): %+v", rs)
	}
	if rs[0].Program != "CTAS0020" || rs[1].Program != "CLIM0100" || rs[2].Program != "NOEXISTE" {
		t.Fatalf("el resultado vuelve en el orden pedido: %+v", rs)
	}
	for _, r := range rs[:2] {
		if r.Error != "" || r.RunID == "" || r.Summary.Total == 0 || r.Status() != "nuevo" {
			t.Fatalf("%s debería correr entero, con casos nuevos: %+v", r.Program, r)
		}
		if run, err := e.GetRun(r.Program, r.RunID); err != nil || run.Summary != r.Summary {
			t.Fatalf("la corrida de %s queda guardada: %v", r.Program, err)
		}
	}
	if rs[2].Status() != "error" || rs[2].Error == "" {
		t.Fatalf("un programa que no existe no corre: %+v", rs[2])
	}
	if WorstStatus(rs) != 2 || WorstStatus(rs[:2]) != 3 {
		t.Fatalf("códigos de salida: %d %d", WorstStatus(rs), WorstStatus(rs[:2]))
	}
	tot, by := BatchTotals(rs)
	if tot.Total != rs[0].Summary.Total+rs[1].Summary.Total || by["nuevo"] != 2 || by["error"] != 1 {
		t.Fatalf("totales: %+v %v", tot, by)
	}

	// Cancelado antes de empezar: ninguno corre.
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	rs, _ = e.RunMany(ctx, []string{"CTAS0020", "CLIM0100"}, RunOptions{}, 1, nil)
	for _, r := range rs {
		if r.Error != "cancelado" {
			t.Fatalf("cancelado: %+v", r)
		}
	}
	if _, err := e.RunMany(context.Background(), []string{"../X"}, RunOptions{}, 1, nil); err == nil {
		t.Fatal("un nombre inválido tiene que dar error")
	}
}
