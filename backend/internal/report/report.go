// Package report genera el reporte de una corrida (Markdown por defecto, o HTML autocontenido e imprimible) y el paquete
// ZIP con el reporte, las entradas, las salidas y los registros de la corrida.
package report

import (
	"archive/zip"
	"bytes"
	"embed"
	"fmt"
	"html/template"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"natural-testlab/internal/casegen"
	"natural-testlab/internal/compare"
	"natural-testlab/internal/engine"
)

//go:embed report.html.tmpl
var tmplFS embed.FS

var tmpl = template.Must(template.New("report.html.tmpl").Funcs(template.FuncMap{
	"date": func(t time.Time) string { return t.Format("02/01/2006 15:04:05") },
	"statusClass": func(s string) string {
		return map[string]string{engine.Passed: "ok", engine.Failed: "fail", engine.New: "new", engine.Error: "fail", engine.Skipped: "skip"}[s]
	},
	"statusIcon": func(s string) string {
		return map[string]string{engine.Passed: "✔", engine.Failed: "✖", engine.New: "●", engine.Error: "✖", engine.Skipped: "–"}[s]
	},
	"limit": func(rows [][]string, n int) [][]string {
		if len(rows) > n {
			return rows[:n]
		}
		return rows
	},
	"more": func(rows [][]string, n int) int { return max(0, len(rows)-n) },
	"join": strings.Join,
	"short": func(s string) string {
		if len(s) > 12 {
			return s[:12]
		}
		return s
	},
	"show": func(s string) string {
		if s == "" {
			return "(blanco)"
		}
		return s
	},
	"inc": func(i int) int { return i + 1 },
}).ParseFS(tmplFS, "report.html.tmpl"))

type caseView struct {
	Result engine.CaseResult
	Case   casegen.Case
	Files  *engine.CaseFiles
	Inputs []compare.Output
}

type view struct {
	Program   *engine.Program
	Run       *engine.Run
	Cases     []caseView
	Generated time.Time
	Pending   bool
}

// HTML escribe el reporte de una corrida.
func HTML(w io.Writer, e *engine.Engine, prog, runID string) error {
	v, err := build(e, prog, runID)
	if err != nil {
		return err
	}
	return tmpl.Execute(w, v)
}

func build(e *engine.Engine, prog, runID string) (view, error) {
	p, err := e.Load(prog)
	if err != nil {
		return view{}, err
	}
	run, err := e.GetRun(prog, runID)
	if err != nil {
		return view{}, err
	}
	byID := map[string]casegen.Case{}
	for _, c := range p.Cases {
		byID[c.ID] = c
	}
	v := view{Program: p, Run: run, Generated: e.Now(), Pending: len(run.Approvals) == 0}
	for _, r := range run.Results {
		cv := caseView{Result: r, Case: byID[r.CaseID]}
		if r.Status != engine.Skipped {
			cv.Files, _ = e.Files(prog, runID, r.CaseID)
		}
		v.Cases = append(v.Cases, cv)
	}
	return v, nil
}

// Zip escribe el paquete de la corrida: reporte.md, reporte.html, corrida.json, analisis.json, casos.json y
// las carpetas de entradas y salidas de cada caso.
func Zip(w io.Writer, e *engine.Engine, prog, runID string) error {
	var html bytes.Buffer
	if err := HTML(&html, e, prog, runID); err != nil {
		return err
	}
	zw := zip.NewWriter(w)
	add := func(name string, data []byte) error {
		f, err := zw.Create(name)
		if err != nil {
			return err
		}
		_, err = f.Write(data)
		return err
	}
	prefix := fmt.Sprintf("%s-%s/", prog, runID)
	ev, err := Evidence(e, prog, runID)
	if err != nil {
		return err
	}
	var md bytes.Buffer
	if err := MarkdownWithEvidence(&md, e, prog, runID, "", ev); err != nil {
		return err
	}
	for _, f := range ev { // los CSV legibles; los originales van abajo con la carpeta de la corrida
		if strings.HasSuffix(f.Path, ".csv") {
			if err := add(prefix+f.Path, f.Data); err != nil {
				return err
			}
		}
	}
	if err := add(prefix+"reporte.md", md.Bytes()); err != nil {
		return err
	}
	if err := add(prefix+"reporte.html", html.Bytes()); err != nil {
		return err
	}
	for _, name := range []string{"analisis.json", "casos.json", "linea-base.json", "aprobaciones.json"} {
		if p, err := e.Store.Path(prog, name); err == nil {
			if b, err := os.ReadFile(p); err == nil {
				if err := add(prefix+name, b); err != nil {
					return err
				}
			}
		}
	}
	runDir, err := e.Store.Path(prog, "corridas", runID)
	if err != nil {
		return err
	}
	err = filepath.WalkDir(runDir, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, _ := filepath.Rel(runDir, path)
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		return add(prefix+filepath.ToSlash(rel), b)
	})
	if err != nil {
		return err
	}
	return zw.Close()
}
