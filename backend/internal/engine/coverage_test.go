package engine

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"natural-testlab/internal/runner"
)

// fakeHost hace de mainframe: verifica que el caso corra la copia instrumentada y devuelve, en el
// work file de cobertura, las reglas que le diga hit (por caso).
type fakeHost struct {
	t   *testing.T
	hit func(caseID string) []string
}

func (f fakeHost) Name() string     { return "prueba" }
func (f fakeHost) Mode() string     { return "texto" }
func (f fakeHost) CodePage() string { return "" }
func (f fakeHost) Run(_ context.Context, job runner.Job) (runner.Result, error) {
	if job.CoverageWF == 0 || job.Source == "" {
		f.t.Errorf("%s: el caso no corre la copia instrumentada (wf %d, fuente %q)", job.CaseID, job.CoverageWF, job.Source)
	}
	if src, err := os.ReadFile(job.Source); err != nil || !strings.Contains(string(src), fmt.Sprintf("WRITE WORK FILE %d #NTL-COB", job.CoverageWF)) {
		f.t.Errorf("%s: la copia no tiene sondas (err %v)", job.CaseID, err)
	}
	_ = os.WriteFile(filepath.Join(job.OutputDir, "CMPRINT.txt"), []byte("LISTADO\n"), 0o644)
	ids := f.hit(job.CaseID)
	if ids != nil {
		data := strings.Join(ids, "\n") + "\n"
		_ = os.WriteFile(filepath.Join(job.OutputDir, fmt.Sprintf("CMWKF%02d.txt", job.CoverageWF)), []byte(data), 0o644)
	}
	return runner.Result{}, nil
}

func TestCoberturaMedida(t *testing.T) {
	e := setup(t)
	p := importExample(t, e, "CTAS0020.NSP", "CTAS020L.NSL")
	rules := p.Analysis.Rules
	if len(rules) < 3 {
		t.Fatalf("pocas reglas: %d", len(rules))
	}
	first := p.Cases[0].ID
	e.Runner = fakeHost{t: t, hit: func(id string) []string {
		if id == first {
			return []string{rules[0].ID, rules[1].ID, rules[0].ID}
		}
		return []string{rules[1].ID}
	}}
	run, err := e.RunCases(context.Background(), "CTAS0020", nil)
	if err != nil {
		t.Fatal(err)
	}
	m := run.Coverage
	if m == nil {
		t.Fatal("la corrida no tiene cobertura medida")
	}
	if m.Rules != len(rules) || m.Probed == 0 || m.Probed+len(m.Unmeasurable) != m.Rules {
		t.Errorf("reglas %d, con sonda %d, sin sonda %d", m.Rules, m.Probed, len(m.Unmeasurable))
	}
	if !slices.Equal(m.Executed, []string{rules[0].ID, rules[1].ID}) || len(m.NotExecuted) != m.Probed-2 {
		t.Errorf("ejecutadas %v, no ejecutadas %v", m.Executed, m.NotExecuted)
	}
	if !slices.Equal(m.ByRule[rules[0].ID], []string{first}) {
		t.Errorf("casos de %s: %v", rules[0].ID, m.ByRule[rules[0].ID])
	}
	if m.Cases != run.Summary.Total-run.Summary.Skipped || m.Percent != 2*100/m.Probed {
		t.Errorf("casos medidos %d, porcentaje %d", m.Cases, m.Percent)
	}
	// las sondas no son una salida del programa: no cambian el estado ni entran en la línea base
	// (el runner de prueba no imprime los mensajes que esperan los casos de reglas: esos fallan)
	for _, r := range run.Results {
		if r.Status == Error {
			t.Errorf("%s: %s", r.CaseID, r.Error)
		}
		for _, c := range r.Checks {
			if strings.Contains(c.What, "work file 31") {
				t.Errorf("%s: se verificó el work file de cobertura: %+v", r.CaseID, c)
			}
		}
	}
	if _, err := e.Approve("CTAS0020", run.ID, "aprobado", "prueba", "", nil); err != nil {
		t.Fatal(err)
	}
	e.Runner = fakeHost{t: t, hit: func(string) []string { return []string{rules[2].ID} }}
	run2, err := e.RunCases(context.Background(), "CTAS0020", nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range run2.Results {
		for _, d := range r.Diffs {
			if d.DD == "CMWKF31" {
				t.Errorf("%s: se comparó el work file de cobertura con la línea base", r.CaseID)
			}
		}
	}
	if run2.Summary.Passed != run.Summary.New {
		t.Errorf("las otras reglas ejecutadas no tienen que hacer fallar la comparación: antes %+v, ahora %+v", run.Summary, run2.Summary)
	}

	// sin el work file de cobertura (p. ej. corrió el original): la corrida dice que no se midió
	e.Runner = fakeHost{t: t, hit: func(string) []string { return nil }}
	run3, err := e.RunCases(context.Background(), "CTAS0020", nil)
	if err != nil {
		t.Fatal(err)
	}
	if run3.Coverage == nil || run3.Coverage.Cases != 0 || len(run3.Coverage.Executed) != 0 {
		t.Errorf("sin sondas: %+v", run3.Coverage)
	}
}
