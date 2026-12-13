package engine

import (
	"fmt"
	"os"
	"path/filepath"
	"sync"

	"natural-testlab/internal/casegen"
)

// ProgramSummary es una fila de la lista de programas.
type ProgramSummary struct {
	Name     string `json:"programa"`
	Kind     string `json:"tipo"`
	Comment  string `json:"comentario,omitempty"`
	Cases    int    `json:"casos"`
	Pending  int    `json:"pendientes"`
	Baseline int    `json:"con_linea_base"`
	LastRun  *Run   `json:"ultima_corrida,omitempty"`
	Warnings int    `json:"advertencias"`
	Coverage int    `json:"cobertura"`
	// Measured: porcentaje de reglas ejecutadas en la última corrida que midió cobertura (-1 = nunca se midió)
	Measured int            `json:"cobertura_medida"`
	Findings map[string]int `json:"hallazgos,omitempty"`
}

type summaryCache struct {
	mu   sync.Mutex
	rows map[string]cachedSummary
}

type cachedSummary struct {
	sig string
	row ProgramSummary
}

// LastMeasured devuelve la cobertura medida de la corrida más nueva que la midió.
func LastMeasured(runs []Run) (*MeasuredCoverage, string) {
	for _, r := range runs {
		if r.Coverage != nil && r.Coverage.Cases > 0 {
			return r.Coverage, r.ID
		}
	}
	return nil, ""
}

// signature cambia cuando cambia algo que muestra la lista: fuente analizado, casos, línea base,
// corridas o hallazgos descartados.
func (e *Engine) signature(prog string) string {
	dir, err := e.Store.ProgramDir(prog)
	if err != nil {
		return ""
	}
	sig := ""
	for _, f := range []string{"programa.json", "casos.json", "linea-base.json", "corridas", "descartes.json"} {
		if st, err := os.Stat(filepath.Join(dir, f)); err == nil {
			sig += fmt.Sprintf("%d.%d|", st.ModTime().UnixNano(), st.Size())
		} else {
			sig += "-|"
		}
	}
	return sig
}

// Summaries devuelve la fila de cada programa. Solo vuelve a leer los programas que cambiaron,
// así la lista anda con miles de programas cargados.
func (e *Engine) Summaries() ([]ProgramSummary, error) {
	names, err := e.Store.Programs()
	if err != nil {
		return nil, err
	}
	e.sums.mu.Lock()
	defer e.sums.mu.Unlock()
	if e.sums.rows == nil {
		e.sums.rows = map[string]cachedSummary{}
	}
	out := make([]ProgramSummary, 0, len(names))
	for _, n := range names {
		sig := e.signature(n)
		if c, ok := e.sums.rows[n]; ok && c.sig == sig {
			out = append(out, c.row)
			continue
		}
		p, err := e.Load(n)
		if err != nil {
			continue
		}
		row := ProgramSummary{Name: n, Kind: p.Analysis.Kind, Cases: len(p.Cases), Warnings: len(p.Analysis.Warnings), Coverage: casegen.Measure(p.Analysis, p.Cases, nil).Percent, Measured: -1}
		if r := p.Analysis.Review; r != nil {
			row.Findings = r.Counts
			if len(r.Comment) > 0 {
				row.Comment = r.Comment[0]
			}
		}
		for _, c := range p.Cases {
			if c.Pending != "" {
				row.Pending++
			}
		}
		if b, err := e.Baseline(n); err == nil {
			row.Baseline = len(b)
		}
		if runs, _ := e.Runs(n); len(runs) > 0 {
			r := runs[0]
			r.Results = nil // la lista no necesita el detalle de cada caso
			row.LastRun = &r
			if m, _ := LastMeasured(runs); m != nil {
				row.Measured = m.Percent
			}
		}
		e.sums.rows[n] = cachedSummary{sig: e.signature(n), row: row}
		out = append(out, row)
	}
	return out, nil
}
