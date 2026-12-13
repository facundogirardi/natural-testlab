package engine

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"natural-testlab/internal/runner"
)

// Prepared es un caso armado para correr en el mainframe sin haberlo enviado.
type Prepared struct {
	CaseID  string        `json:"caso"`
	Dir     string        `json:"carpeta"`
	JCL     string        `json:"jcl"`
	Inputs  []runner.File `json:"entradas"`
	Outputs []runner.File `json:"salidas"`
	Skipped string        `json:"omitido,omitempty"`
	Adabas  string        `json:"adabas,omitempty"` // simulado | real
	Source  string        `json:"fuente_simulado,omitempty"`
}

// noHost es el Exec del modo preparar: no se habla con el host.
func noHost(context.Context, string, ...string) ([]byte, error) {
	return nil, errors.New("modo preparar: no se ejecutan comandos contra el host")
}

// Prepare arma, para cada caso, las entradas en EBCDIC y el JCL del job en dir/<caso>/, con la
// configuración zowe de ntl.json, sin subir ni ejecutar nada. Sirve para revisar (y pedir el OK
// de) lo que se mandaría al host antes de hacerlo. Si zowe.hlq no está configurado usa hlqDefault.
func (e *Engine) Prepare(prog, dir string, ids []string, hlqDefault string) ([]Prepared, error) {
	p, err := e.Load(prog)
	if err != nil {
		return nil, err
	}
	zc := e.Cfg.Zowe
	if zc.HLQ == "" || zc.HLQ == "USUARIO.NTL" {
		zc.HLQ = hlqDefault
	}
	if zc.SimLibrary == "" {
		zc.SimLibrary = "NTLSIM"
	}
	z, err := runner.NewZowe(zc, e.Cfg.Online, noHost)
	if err != nil {
		return nil, err
	}
	var out []Prepared
	for _, c := range p.Cases {
		if len(ids) > 0 && !slices.Contains(ids, c.ID) {
			continue
		}
		pr := Prepared{CaseID: c.ID, Dir: filepath.Join(dir, c.ID)}
		if c.Pending != "" {
			pr.Skipped = "Pendiente: " + c.Pending
			out = append(out, pr)
			continue
		}
		inDir := filepath.Join(pr.Dir, "entradas")
		if err := os.MkdirAll(inDir, 0o755); err != nil {
			return nil, err
		}
		job, err := e.materializeFor(z, e.Cfg.Adabas.Mode, p, c, inDir, filepath.Join(pr.Dir, "salidas"))
		if err != nil {
			return nil, fmt.Errorf("%s: %w", c.ID, err)
		}
		var screen []string
		for _, f := range job.Inputs {
			if f.DD == "CMOBJIN" {
				b, err := os.ReadFile(f.Path)
				if err != nil {
					return nil, err
				}
				screen = strings.Split(strings.TrimRight(string(b), "\n"), "\n")
			}
		}
		jcl, err := z.JCL(job, screen)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", c.ID, err)
		}
		if err := os.WriteFile(filepath.Join(inDir, "JOB.jcl"), []byte(jcl), 0o644); err != nil {
			return nil, err
		}
		pr.JCL = jcl
		pr.Adabas, pr.Source = job.Adabas, job.Source
		for _, f := range job.Inputs {
			if f.DD != "CMOBJIN" {
				f.What += " → " + z.DSN(job, f.DD)
			}
			pr.Inputs = append(pr.Inputs, f)
		}
		for _, f := range job.Outputs {
			f.What += " → " + z.DSN(job, f.DD)
			pr.Outputs = append(pr.Outputs, f)
		}
		out = append(out, pr)
	}
	return out, nil
}
