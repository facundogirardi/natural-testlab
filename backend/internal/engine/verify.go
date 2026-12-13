package engine

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"natural-testlab/internal/casegen"
	"natural-testlab/internal/ebcdic"
	"natural-testlab/internal/runner"
)

// VerifyProgram es el nombre con el que se cataloga el programa de verificación de precondiciones
// (en la librería de la copia simulada, zowe.libreria_simulada).
const VerifyProgram = "NTLVERIF"

// CheckResult es una precondición de Adabas verificada contra la base.
type CheckResult struct {
	N     int             `json:"nro"`
	Check casegen.DBCheck `json:"chequeo"`
	Cases []string        `json:"casos"`
	Count *int64          `json:"encontrados,omitempty"` // nil: no se pudo verificar
	OK    bool            `json:"ok"`
}

// Verification es el resultado de verificar las precondiciones de Adabas de un programa.
type Verification struct {
	At      time.Time     `json:"fecha"`
	Runner  string        `json:"entorno"`
	RC      int           `json:"rc"`
	Abend   string        `json:"abend,omitempty"`
	Results []CheckResult `json:"chequeos"`
	Error   string        `json:"error,omitempty"`
}

// VerifierPlan junta las precondiciones de Adabas de los casos (sin repetir) y genera el programa
// de verificación, de solo lectura.
func (e *Engine) VerifierPlan(prog string, ids []string) (string, []CheckResult, error) {
	p, err := e.Load(prog)
	if err != nil {
		return "", nil, err
	}
	var checks []CheckResult
	idx := map[string]int{}
	for _, c := range p.Cases {
		if len(ids) > 0 && !slices.Contains(ids, c.ID) {
			continue
		}
		for _, ch := range c.DBChecks {
			k := ch.String()
			i, ok := idx[k]
			if !ok {
				i = len(checks)
				idx[k] = i
				checks = append(checks, CheckResult{N: i + 1, Check: ch})
			}
			checks[i].Cases = append(checks[i].Cases, c.ID)
		}
	}
	list := make([]casegen.DBCheck, len(checks))
	for i, c := range checks {
		list[i] = c.Check
	}
	src, err := casegen.VerifierSource(VerifyProgram, list)
	return src, checks, err
}

// VerifyPreconditions corre el programa de verificación y compara lo encontrado con lo que cada
// caso necesita. En el mainframe pide la misma confirmación que una corrida.
func (e *Engine) VerifyPreconditions(ctx context.Context, prog string, ids []string, opt RunOptions) (*Verification, error) {
	if e.IsHost() && !opt.HostConfirmed {
		return nil, errors.New("la verificación se ejecuta en el mainframe: revisá antes el programa (ntl precondiciones PROGRAMA -fuente) y confirmá (-confirmar)")
	}
	src, checks, err := e.VerifierPlan(prog, ids)
	if err != nil {
		return nil, err
	}
	defer e.Store.Lock(prog)()
	stamp := e.Now().Format("20060102-150405")
	dir, err := e.Store.Path(prog, "verificaciones", stamp)
	if err != nil {
		return nil, err
	}
	inDir, outDir := filepath.Join(dir, "entrada"), filepath.Join(dir, "salida")
	for _, d := range []string{inDir, outDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			return nil, err
		}
	}
	srcPath := filepath.Join(inDir, VerifyProgram+".NSP")
	if err := os.WriteFile(srcPath, []byte(src), 0o644); err != nil {
		return nil, err
	}
	dd := fmt.Sprintf("CMWKF%02d", casegen.VerifyWorkFile)
	job := runner.Job{Program: VerifyProgram, CaseID: "VERIF", Kind: "batch", InputDir: inDir, OutputDir: outDir,
		Outputs: []runner.File{{DD: dd, LRECL: 14, What: "resultado de la verificación (nro N4 + cantidad N10)"}},
		// se cataloga junto a las copias simuladas: no es el programa real y no graba
		Adabas: "simulado", Source: srcPath}
	v := &Verification{At: e.Now(), Runner: e.Runner.Name(), Results: checks}
	res, err := e.Runner.Run(ctx, job)
	v.RC, v.Abend = res.RC, res.Abend
	_ = os.WriteFile(filepath.Join(dir, "log.txt"), []byte(res.Log), 0o644)
	switch {
	case err != nil:
		v.Error = err.Error()
	case res.RC != 0 || res.Abend != "":
		v.Error = fmt.Sprintf("el programa de verificación terminó con RC %d %s", res.RC, res.Abend)
	default:
		path := res.Outputs[dd]
		if path == "" {
			path = filepath.Join(outDir, dd+".txt")
		}
		if err := e.readVerification(path, v); err != nil {
			v.Error = err.Error()
		}
	}
	if err := e.Store.WriteJSON(prog, v, "verificacion.json"); err != nil {
		return nil, err
	}
	return v, nil
}

func (e *Engine) readVerification(path string, v *Verification) error {
	b, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("no está la salida de la verificación: %w", err)
	}
	out := string(b)
	if e.Runner.Mode() == "ebcdic" {
		if out, err = ebcdic.Decode(b, e.Runner.CodePage()); err != nil {
			return err
		}
	}
	if !strings.Contains(out, "\n") {
		// registros fijos de 14 bytes, sin fin de línea
		var lines []byte
		for i := 0; i+14 <= len(out); i += 14 {
			lines = append(lines, out[i:i+14]...)
			lines = append(lines, '\n')
		}
		out = string(lines)
	}
	counts, err := casegen.ParseVerifier(out)
	if err != nil {
		return err
	}
	for i := range v.Results {
		r := &v.Results[i]
		if n, ok := counts[r.N]; ok {
			r.Count = &n
			r.OK = (n > 0) == r.Check.Exists
		}
	}
	return nil
}

// LastVerification devuelve la última verificación de precondiciones (nil si no hubo).
func (e *Engine) LastVerification(prog string) (*Verification, error) {
	var v Verification
	if err := e.Store.ReadJSON(prog, &v, "verificacion.json"); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	return &v, nil
}
