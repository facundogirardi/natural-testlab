package engine

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"natural-testlab/internal/runner"
)

// setup arma una raíz de trabajo con el simulador compilado como runner.
func setup(t *testing.T) *Engine {
	t.Helper()
	root := t.TempDir()
	sim := filepath.Join(t.TempDir(), "ntl-sim")
	if runtime.GOOS == "windows" {
		sim += ".exe"
	}
	if out, err := exec.Command("go", "build", "-o", sim, "../../cmd/ntl-sim").CombinedOutput(); err != nil {
		t.Fatalf("no se pudo compilar el simulador: %v\n%s", err, out)
	}
	cfg := runner.DefaultConfig()
	cfg.Command = runner.CommandConfig{Args: []string{sim, "{programa}"}, TimeoutSec: 30}
	b, _ := json.Marshal(cfg)
	if err := os.WriteFile(filepath.Join(root, "ntl.json"), b, 0o644); err != nil {
		t.Fatal(err)
	}
	e, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	return e
}

func importExample(t *testing.T, e *Engine, names ...string) *Program {
	t.Helper()
	files := map[string][]byte{}
	for _, n := range names {
		b, err := os.ReadFile(filepath.Join("../../../ejemplos/fuentes", n))
		if err != nil {
			t.Fatal(err)
		}
		files[n] = b
	}
	p, err := e.Import(files)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func status(r *Run) map[string]string {
	m := map[string]string{}
	for _, c := range r.Results {
		m[c.CaseID] = c.Status
	}
	return m
}

func TestCicloBatch(t *testing.T) {
	e := setup(t)
	p := importExample(t, e, "CTAS0020.NSP", "CTAS020L.NSL")
	if len(p.Analysis.Warnings) != 0 {
		t.Fatalf("advertencias: %v", p.Analysis.Warnings)
	}

	// 1) primera corrida: todo NUEVO (sin línea base) y las verificaciones derivadas pasan
	run, err := e.RunCases(context.Background(), "CTAS0020", nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range run.Results {
		if r.Status != New {
			t.Errorf("%s %s: %s %s %+v", r.CaseID, r.Title, r.Status, r.Error, r.Checks)
		}
	}
	if run.Summary.New != len(p.Cases) {
		t.Fatalf("resumen: %+v", run.Summary)
	}
	// el lote con todos rechazados termina con RC 8 (TERMINATE 8)
	for _, r := range run.Results {
		if strings.Contains(r.Title, "todos los registros rechazados") && r.RC != 8 {
			t.Fatalf("lote rechazado: RC %d", r.RC)
		}
	}

	// 2) aprobar: pasa a ser la línea base
	if _, err := e.Approve("CTAS0020", run.ID, "aprobado", "", "", nil); err == nil {
		t.Fatal("sin nombre no se puede aprobar")
	}
	if _, err := e.Approve("CTAS0020", run.ID, "aprobado", "Usuario Prueba", "revisado", nil); err != nil {
		t.Fatal(err)
	}
	base, _ := e.Baseline("CTAS0020")
	if len(base) != len(p.Cases) || base["C02"].By != "Usuario Prueba" {
		t.Fatalf("línea base: %+v", base)
	}

	// 3) otra corrida sin cambios: todo PASO (las fechas y horas del reporte se enmascaran)
	run2, err := e.RunCases(context.Background(), "CTAS0020", nil)
	if err != nil {
		t.Fatal(err)
	}
	if run2.Summary.Passed != len(p.Cases) {
		for _, r := range run2.Results {
			if r.Status != Passed {
				t.Errorf("%s: %s %+v %+v", r.CaseID, r.Status, r.Diffs, r.Checks)
			}
		}
		t.FailNow()
	}

	// 4) "cambio" con un bug: el límite de autorización pasa a >=. Lo detecta el caso límite.
	t.Setenv("NTL_SIM_BUG", "1")
	run3, err := e.RunCases(context.Background(), "CTAS0020", nil)
	if err != nil {
		t.Fatal(err)
	}
	var failed []string
	for _, r := range run3.Results {
		if r.Status == Failed {
			failed = append(failed, r.Title)
			if len(r.Diffs) == 0 {
				t.Errorf("%s falló sin diferencias", r.Title)
			}
		}
	}
	if len(failed) == 0 || !strings.Contains(strings.Join(failed, "|"), "Límite de #IMPORTE > 1000000: #IMPORTE = 1000000") {
		t.Fatalf("el bug no se detectó en el caso límite: %v", failed)
	}
	files, err := e.Files("CTAS0020", run3.ID, "C08")
	if err != nil || len(files.Inputs) == 0 || len(files.Outputs) == 0 || len(files.Baseline) == 0 {
		t.Fatalf("archivos del caso: %+v %v", files, err)
	}
}

func TestCicloOnline(t *testing.T) {
	e := setup(t)
	p := importExample(t, e, "CLIM0100.NSP")
	run, err := e.RunCases(context.Background(), "CLIM0100", nil)
	if err != nil {
		t.Fatal(err)
	}
	st := status(run)
	pending := 0
	for _, c := range p.Cases {
		if c.Pending != "" {
			pending++
			if st[c.ID] != Skipped {
				t.Errorf("%s pendiente debería quedar OMITIDO: %s", c.ID, st[c.ID])
			}
			continue
		}
		if st[c.ID] != New {
			for _, r := range run.Results {
				if r.CaseID == c.ID {
					t.Errorf("%s %s: %s %s %+v", c.ID, c.Title, r.Status, r.Error, r.Checks)
				}
			}
		}
	}
	if pending != 1 {
		t.Fatalf("pendientes: %d", pending)
	}

	// completar el caso pendiente con un cliente dado de baja de la base de prueba
	for _, c := range p.Cases {
		if c.Pending != "" {
			c.Screens[0]["#NRO-CLIENTE"] = "77777"
			c.Pending = ""
			saved, err := e.SaveCase("CLIM0100", c)
			if err != nil || saved.Origin != "editado" {
				t.Fatalf("guardar: %v %+v", err, saved)
			}
			run, err := e.RunCases(context.Background(), "CLIM0100", []string{c.ID})
			if err != nil {
				t.Fatal(err)
			}
			if run.Results[0].Status != New {
				t.Fatalf("caso completado: %+v", run.Results[0])
			}
		}
	}
	// regenerar conserva el caso editado
	p2, err := e.Reanalyze("CLIM0100")
	if err != nil {
		t.Fatal(err)
	}
	edited := 0
	for _, c := range p2.Cases {
		if c.Origin == "editado" {
			edited++
		}
	}
	if edited != 1 {
		t.Fatalf("editados después de regenerar: %d", edited)
	}
}
