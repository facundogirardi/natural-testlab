package engine

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"natural-testlab/internal/casegen"
)

func TestAdabasSimulado(t *testing.T) {
	e := setup(t)
	importExample(t, e, "CLIM0100.NSP")
	baja := casegen.Case{Title: "Baja de cliente", Kind: "regla",
		Screens: []map[string]string{{"#NRO-CLIENTE": "12345", "#TIPO-DOC": "DNI", "#OPCION": "B"}, {casegen.KeyField: "PF3"}}}
	c, err := e.SaveCase("CLIM0100", baja)
	if err != nil {
		t.Fatal(err)
	}

	run, err := e.RunCases(context.Background(), "CLIM0100", []string{c.ID})
	if err != nil {
		t.Fatal(err)
	}
	r := run.Results[0]
	if r.Error != "" || r.Adabas != "simulado" {
		t.Fatalf("resultado: adabas=%q error=%q", r.Adabas, r.Error)
	}
	var capture *FileRef
	for i, o := range r.Outputs {
		if o.DD == "CMWKF32" {
			capture = &r.Outputs[i]
		}
	}
	if capture == nil || capture.Records != 6 || capture.What != CaptureWhat {
		t.Fatalf("captura: %+v (salidas %+v)", capture, r.Outputs)
	}
	files, err := e.Files("CLIM0100", run.ID, c.ID)
	if err != nil {
		t.Fatal(err)
	}
	var estado []string
	for _, o := range files.Outputs {
		if o.DD == "CMWKF32" {
			for _, row := range o.Rows {
				if row[3] == "ESTADO" {
					estado = row
				}
			}
		}
	}
	if strings.Join(estado, "|") != "UPDATE|1|CLIENTES|ESTADO|B" {
		t.Fatalf("fila de ESTADO capturada: %v", estado)
	}
	sim, err := os.ReadFile(filepath.Join(e.Store.Root, "programas", "CLIM0100", "corridas", run.ID, c.ID, "entradas", "CLIM0100-SIMULADO.NSP"))
	if err != nil || !strings.Contains(string(sim), "*NTL       UPDATE") {
		t.Fatalf("fuente simulado: %v", err)
	}

	// escribir de verdad exige motivo
	c.AdabasReal = true
	if _, err := e.SaveCase("CLIM0100", *c); err == nil {
		t.Fatal("debería exigir el motivo")
	}
	c.AdabasReason = "el caso siguiente consulta el cliente ya dado de baja"
	if _, err := e.SaveCase("CLIM0100", *c); err != nil {
		t.Fatal(err)
	}
	run, err = e.RunCases(context.Background(), "CLIM0100", []string{c.ID})
	if err != nil {
		t.Fatal(err)
	}
	r = run.Results[0]
	if r.Adabas != "real" {
		t.Fatalf("adabas=%q", r.Adabas)
	}
	for _, o := range r.Outputs {
		if o.DD == "CMWKF32" {
			t.Fatal("en modo real no hay captura")
		}
	}
}

func TestAdabasModoCorrida(t *testing.T) {
	e := setup(t)
	importExample(t, e, "CLIM0100.NSP")
	c, err := e.SaveCase("CLIM0100", casegen.Case{Title: "Baja", Kind: "regla",
		Screens: []map[string]string{{"#NRO-CLIENTE": "12345", "#TIPO-DOC": "DNI", "#OPCION": "B"}, {casegen.KeyField: "PF3"}}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.RunCasesWith(context.Background(), "CLIM0100", []string{c.ID}, RunOptions{Adabas: "a veces"}); err == nil {
		t.Fatal("debería rechazar un modo inválido")
	}
	sim, err := e.RunCases(context.Background(), "CLIM0100", []string{c.ID}) // ntl.json: simulado
	if err != nil || sim.Adabas != "simulado" || sim.Results[0].Adabas != "simulado" {
		t.Fatalf("por defecto simulado: %+v %v", sim, err)
	}
	if _, err := e.Approve("CLIM0100", sim.ID, "aprobado", "Ana", "", []string{c.ID}); err != nil {
		t.Fatal(err)
	}
	realRun, err := e.RunCasesWith(context.Background(), "CLIM0100", []string{c.ID}, RunOptions{Adabas: "real"})
	if err != nil || realRun.Adabas != "real" || realRun.Results[0].Adabas != "real" {
		t.Fatalf("modo real: %+v %v", realRun, err)
	}
	// la línea base simulada tiene la captura y la corrida real no: no es una diferencia
	if r := realRun.Results[0]; r.Status != Passed {
		t.Fatalf("con línea base simulada y corrida real debería pasar: %s %+v", r.Status, r.Diffs)
	}
}

func TestUltimoResultadoPorCaso(t *testing.T) {
	e := setup(t)
	importExample(t, e, "CTAS0020.NSP", "CTAS020L.NSL")
	for range 2 {
		if _, err := e.RunCases(context.Background(), "CTAS0020", nil); err != nil {
			t.Fatal(err)
		}
	}
	runs, err := e.Runs("CTAS0020")
	if err != nil || len(runs) != 2 {
		t.Fatalf("corridas: %d %v", len(runs), err)
	}
	if len(runs[0].Results) == 0 || runs[0].Results[0].Status == "" || len(runs[0].Results[0].Checks) != 0 {
		t.Fatalf("la última corrida tiene que traer el estado de cada caso, sin detalle: %+v", runs[0].Results)
	}
	if runs[1].Results != nil {
		t.Fatal("las anteriores van sin resultados")
	}
}
