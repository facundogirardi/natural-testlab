// Package report genera el reporte Markdown de una corrida y el paquete ZIP con el reporte y las
// entradas y salidas de cada caso.
package report

import (
	"archive/zip"
	"bytes"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"natural-testlab/internal/casegen"
	"natural-testlab/internal/compare"
	"natural-testlab/internal/engine"
)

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
	Coverage  casegen.Coverage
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
	v := view{Program: p, Run: run, Generated: e.Now()}
	for _, r := range run.Results {
		cv := caseView{Result: r, Case: byID[r.CaseID]}
		if r.Status != engine.Skipped {
			cv.Files, _ = e.Files(prog, runID, r.CaseID)
		}
		v.Cases = append(v.Cases, cv)
	}
	ran := map[string]bool{}
	for _, r := range run.Results {
		if r.Status != engine.Skipped {
			ran[r.CaseID] = true
		}
	}
	v.Coverage = casegen.Measure(p.Analysis, p.Cases, ran)
	return v, nil
}

// Zip escribe el paquete de la corrida: reporte.md, los CSV legibles de cada work file y las
// carpetas de entradas y salidas de cada caso (con su log).
func Zip(w io.Writer, e *engine.Engine, prog, runID string) error {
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
	runDir, err := e.Store.Path(prog, "corridas", runID)
	if err != nil {
		return err
	}
	err = filepath.WalkDir(runDir, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		if d.Name() == "corrida.json" {
			return nil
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
