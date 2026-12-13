package engine

import (
	"fmt"
	"os"
	"slices"
	"strings"

	"natural-testlab/internal/codec"
	"natural-testlab/internal/ebcdic"
	"natural-testlab/internal/natural"
)

// CoverageWhat describe el work file de las sondas de cobertura.
const CoverageWhat = "Cobertura medida: reglas que ejecutó el programa"

// MeasuredCoverage es la cobertura real de una corrida: qué reglas ejecutó el programa, según
// las sondas de la copia instrumentada.
type MeasuredCoverage struct {
	WorkFile    int      `json:"work_file"`
	Rules       int      `json:"reglas"`           // reglas del programa
	Probed      int      `json:"con_sonda"`        // reglas con sonda (se pueden medir)
	Executed    []string `json:"ejecutadas"`       // con sonda y ejecutadas por al menos un caso
	NotExecuted []string `json:"no_ejecutadas"`    // con sonda y no ejecutadas por ningún caso
	Cases       int      `json:"casos_medidos"`    // casos que devolvieron el work file de cobertura
	Percent     int      `json:"porcentaje"`       // ejecutadas / con sonda
	PercentAll  int      `json:"porcentaje_total"` // ejecutadas / todas las reglas
	// Unmeasurable son las reglas sin sonda, con el motivo.
	Unmeasurable map[string]string `json:"sin_sonda,omitempty"`
	// ByRule dice qué casos ejecutaron cada regla.
	ByRule map[string][]string `json:"casos_por_regla,omitempty"`
}

// coverageWF elige el work file de las sondas: el de cobertura.work_file o, si el programa ya lo
// usa (o es el de la simulación), el primero libre bajando desde 31. 0 = no se mide.
func (e *Engine) coverageWF(a *natural.Analysis, simWF int) int {
	if !e.Cfg.Coverage.On() {
		return 0
	}
	free := func(n int) bool {
		if n <= 0 || n > 32 || n == simWF || n == e.Cfg.Adabas.WorkFile {
			return false
		}
		for _, w := range append(append([]natural.WorkFile{}, a.WorkFilesIn...), a.WorkFilesOut...) {
			if w.Number == n {
				return false
			}
		}
		return true
	}
	if n := e.Cfg.Coverage.WorkFile; free(n) {
		return n
	}
	for n := 31; n > 0; n-- {
		if free(n) {
			return n
		}
	}
	return 0
}

// probes devuelve las sondas que tiene la copia instrumentada del programa (nil si no se mide).
func (e *Engine) probes(p *Program) *natural.Probes {
	wf := e.coverageWF(p.Analysis, 0)
	if wf == 0 {
		return nil
	}
	src, err := e.mainSource(p.Name)
	if err != nil {
		return nil
	}
	_, pr, err := natural.Instrument(src, p.Analysis, wf)
	if err != nil || len(pr.Rules) == 0 {
		return nil
	}
	return pr
}

// readCoverage lee las reglas ejecutadas del work file de cobertura de un caso.
func readCoverage(path, mode, cp string) ([]string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	if mode != codec.EBCDIC {
		return natural.ParseCoverage(string(data)), nil
	}
	n := natural.CoverageLRECL
	if len(data)%n != 0 {
		return nil, fmt.Errorf("el work file de cobertura tiene %d bytes, que no es múltiplo del LRECL %d", len(data), n)
	}
	var b strings.Builder
	for i := 0; i < len(data); i += n {
		s, err := ebcdic.Decode(data[i:i+n], cp)
		if err != nil {
			return nil, err
		}
		b.WriteString(s + "\n")
	}
	return natural.ParseCoverage(b.String()), nil
}

// measure arma la cobertura medida de la corrida con lo que devolvió cada caso.
func measure(a *natural.Analysis, pr *natural.Probes, results []CaseResult) *MeasuredCoverage {
	if pr == nil {
		return nil
	}
	m := &MeasuredCoverage{WorkFile: pr.WorkFile, Rules: len(a.Rules), Probed: len(pr.Rules),
		Unmeasurable: pr.Unmeasurable, ByRule: map[string][]string{}, Executed: []string{}, NotExecuted: []string{}}
	for _, r := range results {
		if r.RulesHit == nil {
			continue
		}
		m.Cases++
		for _, id := range r.RulesHit {
			if !slices.Contains(m.ByRule[id], r.CaseID) {
				m.ByRule[id] = append(m.ByRule[id], r.CaseID)
			}
		}
	}
	for _, id := range pr.Rules {
		if len(m.ByRule[id]) > 0 {
			m.Executed = append(m.Executed, id)
		} else {
			m.NotExecuted = append(m.NotExecuted, id)
		}
	}
	if m.Probed > 0 {
		m.Percent = len(m.Executed) * 100 / m.Probed
	}
	if m.Rules > 0 {
		m.PercentAll = len(m.Executed) * 100 / m.Rules
	}
	return m
}
