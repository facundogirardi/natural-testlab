package report

import (
	"bytes"
	"encoding/csv"
	"os"
	"path"
	"path/filepath"
	"strings"

	"natural-testlab/internal/compare"
	"natural-testlab/internal/engine"
)

// EvidenceFile es un archivo de evidencia, con ruta relativa CASO/entradas/... o CASO/salidas/...
type EvidenceFile struct {
	Path string
	Data []byte
}

// Evidence devuelve la evidencia de una corrida: por caso, los archivos tal como entraron al
// programa y como los grabó (work files, reportes, captura del Adabas simulado, JCL, log), y un
// CSV legible de cada work file (separado por ";", con los nombres de los campos; sirve también
// cuando el archivo original está en EBCDIC).
func Evidence(e *engine.Engine, prog, runID string) ([]EvidenceFile, error) {
	run, err := e.GetRun(prog, runID)
	if err != nil {
		return nil, err
	}
	var out []EvidenceFile
	for _, r := range run.Results {
		if r.Status == engine.Skipped {
			continue
		}
		dir, err := e.Store.Path(prog, "corridas", runID, r.CaseID)
		if err != nil {
			return nil, err
		}
		for _, sub := range []string{"entradas", "salidas"} {
			entries, _ := os.ReadDir(filepath.Join(dir, sub))
			for _, en := range entries {
				if en.IsDir() {
					continue
				}
				b, err := os.ReadFile(filepath.Join(dir, sub, en.Name()))
				if err != nil {
					return nil, err
				}
				out = append(out, EvidenceFile{Path: path.Join(r.CaseID, sub, en.Name()), Data: b})
			}
		}
		if b, err := os.ReadFile(filepath.Join(dir, "log.txt")); err == nil && len(bytes.TrimSpace(b)) > 0 {
			out = append(out, EvidenceFile{Path: path.Join(r.CaseID, "log.txt"), Data: b})
		}
		files, err := e.Files(prog, runID, r.CaseID)
		if err != nil {
			continue
		}
		for sub, outs := range map[string][]compare.Output{"entradas": files.Inputs, "salidas": files.Outputs} {
			for _, o := range outs {
				if o.Kind != "workfile" {
					continue
				}
				out = append(out, EvidenceFile{Path: path.Join(r.CaseID, sub, o.DD+".csv"), Data: toCSV(o)})
			}
		}
	}
	return out, nil
}

func toCSV(o compare.Output) []byte {
	var b bytes.Buffer
	b.WriteString("\ufeff") // BOM: Excel lo abre con acentos
	w := csv.NewWriter(&b)
	w.Comma = ';'
	_ = w.Write(o.Columns)
	for _, r := range o.Rows {
		_ = w.Write(r)
	}
	w.Flush()
	return b.Bytes()
}

// WriteEvidence escribe la evidencia en dir.
func WriteEvidence(dir string, files []EvidenceFile) error {
	for _, f := range files {
		p := filepath.Join(dir, filepath.FromSlash(f.Path))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(p, f.Data, 0o644); err != nil {
			return err
		}
	}
	return nil
}

// evidenceLinks indexa la evidencia por CASO/sección/DD: archivo original y CSV.
func evidenceLinks(files []EvidenceFile) map[string][2]string {
	m := map[string][2]string{}
	for _, f := range files {
		parts := strings.Split(f.Path, "/")
		if len(parts) != 3 {
			continue
		}
		name := parts[2]
		dd := strings.ToUpper(strings.TrimSuffix(name, path.Ext(name)))
		key := parts[0] + "/" + parts[1] + "/" + dd
		l := m[key]
		if strings.HasSuffix(name, ".csv") {
			l[1] = f.Path
		} else {
			l[0] = f.Path
		}
		m[key] = l
	}
	return m
}
