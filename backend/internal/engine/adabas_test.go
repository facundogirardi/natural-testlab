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
