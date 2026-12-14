// Package engine orquesta el ciclo de prueba de un programa: importar y analizar el fuente,
// generar casos, ejecutarlos, verificar, comparar con la línea base y registrar la aprobación.
package engine

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"

	"natural-testlab/internal/casegen"
	"natural-testlab/internal/codec"
	"natural-testlab/internal/compare"
	"natural-testlab/internal/ebcdic"
	"natural-testlab/internal/natural"
	"natural-testlab/internal/runner"
	"natural-testlab/internal/store"
)

// Estados de un caso en una corrida.
const (
	Passed  = "PASO"    // igual a la línea base y cumple lo esperado
	Failed  = "FALLO"   // distinto de la línea base o no cumple lo esperado
	New     = "NUEVO"   // sin línea base: hay que revisarlo y aprobarlo
	Error   = "ERROR"   // no se pudo ejecutar
	Skipped = "OMITIDO" // caso pendiente de completar
)

// Engine es el punto de entrada.
type Engine struct {
	Store  *store.Store
	Cfg    runner.Config
	Runner runner.Runner
	Now    func() time.Time
	masks  []*regexp.Regexp
	sys    systemCache
	sums   summaryCache
}

// Open arma el motor con la configuración de la raíz (ntl.json; si no existe, la crea).
func Open(root string) (*Engine, error) {
	st, err := store.Open(root)
	if err != nil {
		return nil, err
	}
	cfg, err := LoadConfig(root)
	if err != nil {
		return nil, err
	}
	r, err := runner.New(cfg, root)
	if err != nil {
		return nil, err
	}
	masks, err := compare.CompileMasks(cfg.Masks)
	if err != nil {
		return nil, err
	}
	return &Engine{Store: st, Cfg: cfg, Runner: r, Now: time.Now, masks: masks}, nil
}

// --- programas y casos ---

// Program es un programa cargado.
type Program struct {
	Name       string            `json:"programa"`
	Analysis   *natural.Analysis `json:"analisis"`
	Cases      []casegen.Case    `json:"casos"`
	SourceHash string            `json:"fuente_sha256"`
	Files      []string          `json:"archivos_fuente"`
	App        string            `json:"aplicacion,omitempty"`
}

var sourceExt = map[string]bool{".NSP": true, ".NSN": true, ".NSS": true, ".NSH": true, ".NAT": true, ".TXT": true}
var areaExt = []string{".NSL", ".NSA", ".NSG", ".NSM", ".NSC"} // data areas, mapas y copycodes

// Import guarda el fuente (y sus data areas), lo analiza y genera los casos.
// Si el programa ya existía, conserva los casos manuales o editados.
func (e *Engine) Import(files map[string][]byte) (*Program, error) {
	return e.ImportApp(files, "")
}

// ImportApp importa un programa de una aplicación: sus data areas, mapas y copycodes se buscan
// primero en la biblioteca de esa aplicación (como Natural con su biblioteca y sus STEPLIB).
func (e *Engine) ImportApp(files map[string][]byte, app string) (*Program, error) {
	var main string
	for name := range files { // preferir el programa o subprograma
		ext := strings.ToUpper(filepath.Ext(name))
		if (ext == ".NSP" || ext == ".NSN") && (main == "" || name < main) {
			main = name
		}
	}
	if main == "" {
		for name := range files {
			if sourceExt[strings.ToUpper(filepath.Ext(name))] && (main == "" || name < main) {
				main = name
			}
		}
	}
	if main == "" {
		return nil, errors.New("no hay un fuente de programa (.NSP, .NSN, .NSS): las data areas (.NSL, .NSA) van junto al programa")
	}
	prog := strings.ToUpper(strings.TrimSuffix(filepath.Base(main), filepath.Ext(main)))
	if !store.ValidName(prog) {
		return nil, fmt.Errorf("nombre de programa inválido: %s", prog)
	}
	defer e.Store.Lock(prog)()
	for name, data := range files {
		base := strings.ToUpper(filepath.Base(name))
		if !store.ValidName(strings.TrimSuffix(base, filepath.Ext(base))) {
			return nil, fmt.Errorf("nombre de archivo inválido: %s", name)
		}
		p, err := e.Store.Path(prog, "fuente", base)
		if err != nil {
			return nil, err
		}
		if err := store.WriteFile(p, data); err != nil {
			return nil, err
		}
	}
	return e.analyze(prog, strings.ToUpper(filepath.Base(main)), app)
}

func (e *Engine) analyze(prog, mainFile, app string) (*Program, error) {
	if app == "" { // se conserva la aplicación con la que se cargó
		var old programMeta
		_ = e.Store.ReadJSON(prog, &old, "programa.json")
		app = old.App
	}
	dir, err := e.Store.Path(prog, "fuente")
	if err != nil {
		return nil, err
	}
	src, err := os.ReadFile(filepath.Join(dir, mainFile))
	if err != nil {
		return nil, err
	}
	a := natural.Analyze(mainFile, string(src), e.loader(dir, app))
	a.Program = prog
	generated := casegen.Generate(a)

	// conservar los casos manuales o editados
	var old []casegen.Case
	_ = e.Store.ReadJSON(prog, &old, "casos.json")
	var oldA *natural.Analysis
	var oldMeta programMeta
	_ = e.Store.ReadJSON(prog, &oldA, "analisis.json")
	_ = e.Store.ReadJSON(prog, &oldMeta, "programa.json")
	var cases []casegen.Case
	for _, c := range old {
		if c.Origin != "generado" {
			cases = append(cases, c)
		}
	}
	cases = mergeGenerated(cases, generated)

	entries, _ := os.ReadDir(dir)
	var names []string
	for _, en := range entries {
		names = append(names, en.Name())
	}
	sum := sha256.Sum256(src)
	p := &Program{Name: prog, Analysis: a, Cases: cases, SourceHash: hex.EncodeToString(sum[:]), Files: names}
	p.App = app
	if err := e.Store.WriteJSON(prog, p.meta(mainFile), "programa.json"); err != nil {
		return nil, err
	}
	if err := e.Store.WriteJSON(prog, a, "analisis.json"); err != nil {
		return nil, err
	}
	if err := e.Store.WriteJSON(prog, cases, "casos.json"); err != nil {
		return nil, err
	}
	if err := e.Store.WriteJSON(prog, refsOf(a, string(src), app), "referencias.json"); err != nil {
		return nil, err
	}
	e.invalidateSystem()
	if oldA != nil && oldMeta.SourceHash != p.SourceHash {
		base, _ := e.Baseline(prog)
		im := computeImpact(oldA, a, old, cases, base)
		im.At, im.PrevHash, im.NewHash = e.Now(), oldMeta.SourceHash, p.SourceHash
		if err := e.Store.WriteJSON(prog, im, "impacto.json"); err != nil {
			return nil, err
		}
	}
	e.markDismissed(p)
	return p, nil
}

type programMeta struct {
	Main       string `json:"fuente_principal"`
	SourceHash string `json:"fuente_sha256"`
	Analyzer   int    `json:"version_analizador,omitempty"`
	App        string `json:"aplicacion,omitempty"` // carpeta de la aplicación: sus data areas se buscan primero ahí
}

func (p *Program) meta(main string) programMeta {
	return programMeta{Main: main, SourceHash: p.SourceHash, Analyzer: natural.AnalyzerVersion, App: p.App}
}

// mergeGenerated agrega los generados con IDs que no choquen con los manuales.
func mergeGenerated(manual, generated []casegen.Case) []casegen.Case {
	used := map[string]bool{}
	for _, c := range manual {
		used[c.ID] = true
	}
	n := 1
	for _, c := range generated {
		for used[fmt.Sprintf("C%02d", n)] {
			n++
		}
		c.ID = fmt.Sprintf("C%02d", n)
		used[c.ID] = true
		manual = append(manual, c)
	}
	sort.SliceStable(manual, func(i, j int) bool { return manual[i].ID < manual[j].ID })
	return manual
}

// Reanalyze vuelve a analizar el fuente guardado (p. ej. después de subir una data area).
func (e *Engine) Reanalyze(prog string) (*Program, error) {
	defer e.Store.Lock(prog)()
	var m programMeta
	if err := e.Store.ReadJSON(prog, &m, "programa.json"); err != nil {
		return nil, err
	}
	return e.analyze(prog, m.Main, m.App)
}

// source devuelve el fuente principal guardado del programa.
func (e *Engine) source(prog string) (string, error) {
	var m programMeta
	if err := e.Store.ReadJSON(prog, &m, "programa.json"); err != nil {
		return "", err
	}
	p, err := e.Store.Path(prog, "fuente", m.Main)
	if err != nil {
		return "", err
	}
	b, err := os.ReadFile(p)
	return string(b), err
}

// Load lee un programa.
func (e *Engine) Load(prog string) (*Program, error) {
	if !e.Store.Exists(prog) {
		return nil, os.ErrNotExist
	}
	p := &Program{Name: prog}
	var m programMeta
	if err := e.Store.ReadJSON(prog, &m, "programa.json"); err != nil {
		return nil, err
	}
	// analizado con una versión anterior: se reanaliza el fuente guardado
	// (los casos manuales y editados se conservan)
	if m.Analyzer < natural.AnalyzerVersion && m.Main != "" {
		return e.analyze(prog, m.Main, m.App)
	}
	p.SourceHash, p.App = m.SourceHash, m.App
	if err := e.Store.ReadJSON(prog, &p.Analysis, "analisis.json"); err != nil {
		return nil, err
	}
	if err := e.Store.ReadJSON(prog, &p.Cases, "casos.json"); err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	dir, _ := e.Store.Path(prog, "fuente")
	entries, _ := os.ReadDir(dir)
	for _, en := range entries {
		p.Files = append(p.Files, en.Name())
	}
	e.markDismissed(p)
	return p, nil
}

// SaveCase crea o reemplaza un caso (queda como "editado" o "manual").
func (e *Engine) SaveCase(prog string, c casegen.Case) (*casegen.Case, error) {
	defer e.Store.Lock(prog)()
	var cases []casegen.Case
	if err := e.Store.ReadJSON(prog, &cases, "casos.json"); err != nil {
		return nil, err
	}
	if c.Title == "" {
		return nil, errors.New("el caso necesita un título")
	}
	if c.AdabasReal && strings.TrimSpace(c.AdabasReason) == "" {
		return nil, errors.New("para que el caso escriba en Adabas de verdad hay que poner el motivo (por defecto se simula)")
	}
	found := false
	for i := range cases {
		if cases[i].ID == c.ID && c.ID != "" {
			if cases[i].Origin == "generado" {
				c.Origin = "editado"
			} else {
				c.Origin = cases[i].Origin
			}
			cases[i] = c
			found = true
		}
	}
	if !found {
		n := len(cases) + 1
		ids := map[string]bool{}
		for _, x := range cases {
			ids[x.ID] = true
		}
		for ids[fmt.Sprintf("M%02d", n)] {
			n++
		}
		c.ID, c.Origin = fmt.Sprintf("M%02d", n), "manual"
		cases = append(cases, c)
	}
	if !store.ValidName(c.ID) {
		return nil, fmt.Errorf("ID de caso inválido: %q", c.ID)
	}
	return &c, e.Store.WriteJSON(prog, cases, "casos.json")
}

// DeleteCase borra un caso.
func (e *Engine) DeleteCase(prog, id string) error {
	defer e.Store.Lock(prog)()
	var cases []casegen.Case
	if err := e.Store.ReadJSON(prog, &cases, "casos.json"); err != nil {
		return err
	}
	out := cases[:0]
	for _, c := range cases {
		if c.ID != id {
			out = append(out, c)
		}
	}
	if len(out) == len(cases) {
		return os.ErrNotExist
	}
	return e.Store.WriteJSON(prog, out, "casos.json")
}

// --- corridas ---

// FileRef es un archivo de entrada o salida guardado en la corrida.
type FileRef struct {
	DD      string `json:"dd"`
	What    string `json:"que"`
	File    string `json:"archivo"` // relativo a la carpeta del caso
	Records int    `json:"registros"`
	SHA256  string `json:"sha256"`
}

// CaseResult es el resultado de un caso.
type CaseResult struct {
	CaseID     string             `json:"caso"`
	Title      string             `json:"titulo"`
	Status     string             `json:"estado"`
	RC         int                `json:"rc"`
	Abend      string             `json:"abend,omitempty"`
	JobID      string             `json:"jobid,omitempty"`
	DurationMs int64              `json:"duracion_ms"`
	Inputs     []FileRef          `json:"entradas"`
	Outputs    []FileRef          `json:"salidas"`
	Checks     []compare.Check    `json:"verificaciones"`
	Diffs      []compare.FileDiff `json:"diferencias"`
	Baseline   string             `json:"linea_base,omitempty"` // corrida de la que salió la línea base
	hostFailed bool               // falló la comunicación con el host: no se sigue con los demás casos
	Adabas     string             `json:"adabas,omitempty"` // simulado | real (si el programa graba)
	// RulesHit son las reglas que ejecutó el caso según las sondas (Measured: el caso devolvió el
	// work file de cobertura).
	RulesHit []string `json:"reglas_ejecutadas,omitempty"`
	Measured bool     `json:"cobertura_medida,omitempty"`
	Error    string   `json:"error,omitempty"`
}

// Summary cuenta los estados.
type Summary struct {
	Total   int `json:"total"`
	Passed  int `json:"paso"`
	Failed  int `json:"fallo"`
	New     int `json:"nuevo"`
	Errors  int `json:"error"`
	Skipped int `json:"omitido"`
}

// Approval es la decisión del usuario sobre una corrida.
type Approval struct {
	Decision string    `json:"decision"` // aprobado | rechazado
	By       string    `json:"por"`
	At       time.Time `json:"fecha"`
	Comment  string    `json:"comentario,omitempty"`
	Cases    []string  `json:"casos"`
	RunID    string    `json:"corrida"`
}

// Run es una corrida de los casos de un programa.
type Run struct {
	ID         string       `json:"id"`
	Program    string       `json:"programa"`
	Started    time.Time    `json:"inicio"`
	Finished   time.Time    `json:"fin"`
	Runner     string       `json:"entorno"`
	Mode       string       `json:"formato"`
	CodePage   string       `json:"code_page,omitempty"`
	SourceHash string       `json:"fuente_sha256"`
	Summary    Summary      `json:"resumen"`
	Adabas     string       `json:"adabas,omitempty"` // modo de la corrida si el programa graba: simulado | real
	Results    []CaseResult `json:"resultados"`
	Approvals  []Approval   `json:"aprobaciones,omitempty"`
	// Coverage es la cobertura medida con las sondas (nil si no se mide).
	Coverage *MeasuredCoverage `json:"cobertura_medida,omitempty"`
}

// BaselineEntry registra de dónde salió la línea base de un caso.
type BaselineEntry struct {
	RunID      string    `json:"corrida"`
	By         string    `json:"aprobado_por"`
	At         time.Time `json:"fecha"`
	Mode       string    `json:"formato"`
	SourceHash string    `json:"fuente_sha256"`
	RC         int       `json:"rc"`
	Abend      string    `json:"abend,omitempty"`
}

// Baseline devuelve la línea base vigente por caso.
func (e *Engine) Baseline(prog string) (map[string]BaselineEntry, error) {
	m := map[string]BaselineEntry{}
	err := e.Store.ReadJSON(prog, &m, "linea-base.json")
	if errors.Is(err, os.ErrNotExist) {
		return m, nil
	}
	return m, err
}

// RunOptions son las opciones de una corrida.
type RunOptions struct {
	// HostConfirmed: quien corre revisó el plan (ntl preparar) y confirma ejecutar en el mainframe.
	HostConfirmed bool
	// Adabas: "simulado" o "real" (si el programa graba); vacío = adabas.modo de ntl.json.
	Adabas string
}

// IsHost dice si los casos se ejecutan en el mainframe.
func (e *Engine) IsHost() bool {
	_, ok := e.Runner.(*runner.Zowe)
	return ok
}

// AdabasModes son los valores posibles del modo Adabas.
var AdabasModes = []string{"simulado", "real"}

// RunCases ejecuta los casos (todos si ids está vacío) con el modo Adabas de ntl.json.
func (e *Engine) RunCases(ctx context.Context, prog string, ids []string) (*Run, error) {
	return e.RunCasesWith(ctx, prog, ids, RunOptions{})
}

// RunCasesWith ejecuta los casos con opciones.
func (e *Engine) RunCasesWith(ctx context.Context, prog string, ids []string, opt RunOptions) (*Run, error) {
	mode := opt.Adabas
	if mode == "" {
		mode = e.Cfg.Adabas.Mode
	}
	if mode == "" {
		mode = "simulado"
	}
	if !slices.Contains(AdabasModes, mode) {
		return nil, fmt.Errorf("modo Adabas %q inválido: usá simulado o real", mode)
	}
	if e.IsHost() && !opt.HostConfirmed {
		return nil, errors.New("la corrida se ejecuta en el mainframe: revisá antes qué se va a crear y someter (ntl preparar, o Ver plan en la web) y confirmá (-confirmar en la línea de comandos)")
	}
	defer e.Store.Lock(prog)()
	p, err := e.Load(prog)
	if err != nil {
		return nil, err
	}
	base, err := e.Baseline(prog)
	if err != nil {
		return nil, err
	}
	want := map[string]bool{}
	for _, id := range ids {
		want[id] = true
	}
	now := e.Now()
	run := &Run{
		ID: now.Format("20060102-150405"), Program: prog, Started: now, Runner: e.Runner.Name(),
		Mode: e.Runner.Mode(), CodePage: e.Runner.CodePage(), SourceHash: p.SourceHash,
	}
	if len(p.Analysis.Writes()) > 0 {
		run.Adabas = mode
	}
	if runs, _ := e.Store.Runs(prog); len(runs) > 0 && runs[0] >= run.ID {
		run.ID = runs[0] + "-2" // dos corridas en el mismo segundo
	}
	probes := e.probes(p)
	abort := ""
	for _, c := range p.Cases {
		if len(want) > 0 && !want[c.ID] {
			continue
		}
		var res CaseResult
		if abort != "" {
			res = CaseResult{CaseID: c.ID, Title: c.Title, Status: Skipped, Checks: []compare.Check{}, Diffs: []compare.FileDiff{},
				Error: "No se ejecutó: falló la comunicación con el mainframe en el caso " + abort + " (no se reintenta; revisá el error y volvé a correr)."}
		} else {
			res = e.runCase(ctx, p, run, c, base)
			if res.hostFailed {
				abort = c.ID
			}
		}
		run.Results = append(run.Results, res)
		switch res.Status {
		case Passed:
			run.Summary.Passed++
		case Failed:
			run.Summary.Failed++
		case New:
			run.Summary.New++
		case Error:
			run.Summary.Errors++
		case Skipped:
			run.Summary.Skipped++
		}
	}
	run.Summary.Total = len(run.Results)
	run.Coverage = measure(p.Analysis, probes, run.Results)
	run.Finished = e.Now()
	if err := e.Store.WriteJSON(prog, run, "corridas", run.ID, "corrida.json"); err != nil {
		return nil, err
	}
	return run, nil
}

func (e *Engine) runCase(ctx context.Context, p *Program, run *Run, c casegen.Case, base map[string]BaselineEntry) CaseResult {
	res := CaseResult{CaseID: c.ID, Title: c.Title, Checks: []compare.Check{}, Diffs: []compare.FileDiff{}}
	if c.Pending != "" {
		res.Status, res.Error = Skipped, "Pendiente: "+c.Pending
		return res
	}
	caseDir, err := e.Store.Path(p.Name, "corridas", run.ID, c.ID)
	if err != nil {
		res.Status, res.Error = Error, err.Error()
		return res
	}
	inDir, outDir := filepath.Join(caseDir, "entradas"), filepath.Join(caseDir, "salidas")
	for _, d := range []string{inDir, outDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			res.Status, res.Error = Error, err.Error()
			return res
		}
	}
	job, err := e.materializeFor(e.Runner, run.Adabas, p, c, inDir, outDir)
	if err != nil {
		res.Status, res.Error = Error, "No se pudieron armar las entradas: "+err.Error()
		return res
	}
	for _, f := range job.Inputs {
		res.Inputs = append(res.Inputs, fileRef(caseDir, f.DD, f.What, f.Path, e.countRecords(p, f.DD, f.Path)))
	}
	start := time.Now()
	r, err := e.Runner.Run(ctx, job)
	res.DurationMs = time.Since(start).Milliseconds()
	_ = os.WriteFile(filepath.Join(caseDir, "log.txt"), []byte(r.Log), 0o644)
	if err != nil {
		res.Status, res.Error = Error, err.Error()
		res.hostFailed = e.IsHost()
		return res
	}
	res.RC, res.Abend, res.JobID = r.RC, r.Abend, r.JobID
	res.Adabas = job.Adabas

	outs := e.decodeOutputs(p.Analysis, outDir, e.Runner.Mode(), e.Runner.CodePage())
	for _, o := range outs {
		if path := findFile(outDir, o.DD); path != "" {
			res.Outputs = append(res.Outputs, fileRef(caseDir, o.DD, o.What, path, o.Records()))
		}
	}
	// las sondas de cobertura no son una salida del programa: no se verifican ni se comparan
	if job.CoverageWF > 0 {
		covDD := fmt.Sprintf("CMWKF%02d", job.CoverageWF)
		if path := findFile(outDir, covDD); path != "" {
			if hit, err := readCoverage(path, e.Runner.Mode(), e.Runner.CodePage()); err == nil {
				res.RulesHit, res.Measured = hit, true
			}
		}
		outs = withoutDD(outs, covDD)
	}
	// Terminó con RC distinto de 0, no generó ninguna salida y ese RC no era el esperado: el
	// programa no llegó a correr (no está catalogado, falta un módulo, el runner no lo conoce).
	// Es un ERROR de ejecución, no un resultado del programa que se pueda aprobar o comparar.
	if r.RC != 0 && len(res.Outputs) == 0 && (c.Expect.RC == nil || *c.Expect.RC != r.RC) {
		res.Status = Error
		res.Error = fmt.Sprintf("El programa no llegó a ejecutarse: terminó con RC %d %s y no generó ninguna salida.", r.RC, r.Abend)
		if last := lastLine(r.Log); last != "" {
			res.Error += " Último mensaje: " + last
		}
		return res
	}
	res.Checks = compare.Verify(compare.Expectations{RC: c.Expect.RC, Texts: c.Expect.Texts, NotTexts: c.Expect.NotTexts, MinRecords: c.Expect.MinRecords, Records: c.Expect.Records},
		r.RC, r.Abend, outs)

	checksOK := true
	for _, ch := range res.Checks {
		checksOK = checksOK && ch.OK
	}
	b, hasBase := base[c.ID]
	switch {
	case !hasBase:
		res.Status = New
		if !checksOK {
			res.Status = Failed
		}
	case b.Mode != e.Runner.Mode():
		res.Status, res.Error = Error, fmt.Sprintf("la línea base es de otro entorno (%s) y esta corrida es %s: aprobá una línea base en este entorno", b.Mode, e.Runner.Mode())
	default:
		res.Baseline = b.RunID
		baseDir, _ := e.Store.Path(p.Name, "linea-base", c.ID)
		baseOuts := e.decodeOutputs(p.Analysis, baseDir, b.Mode, e.Runner.CodePage())
		// la captura del Adabas simulado se compara solo si las dos corridas la tienen (si una fue
		// en modo real, no hay captura: no es una diferencia del programa)
		capDD := fmt.Sprintf("CMWKF%02d", e.Cfg.Adabas.WorkFile)
		if hasDD(baseOuts, capDD) != hasDD(outs, capDD) {
			baseOuts, outs = withoutDD(baseOuts, capDD), withoutDD(outs, capDD)
		}
		if wf := e.coverageWF(p.Analysis, 0); wf > 0 {
			baseOuts = withoutDD(baseOuts, fmt.Sprintf("CMWKF%02d", wf))
		}
		res.Diffs = compare.Files(baseOuts, outs, e.masks)
		same := b.RC == r.RC && b.Abend == r.Abend
		if !same {
			res.Checks = append(res.Checks, compare.Check{What: "Mismo RC que la línea base", OK: false,
				Detail: fmt.Sprintf("línea base RC %d %s · ahora RC %d %s", b.RC, b.Abend, r.RC, r.Abend)})
		}
		for _, d := range res.Diffs {
			same = same && d.Equal
		}
		res.Status = Passed
		if !same || !checksOK {
			res.Status = Failed
		}
	}
	return res
}

// materialize escribe los archivos de entrada del caso.
func (e *Engine) materializeFor(rn runner.Runner, mode string, p *Program, c casegen.Case, inDir, outDir string) (runner.Job, error) {
	a := p.Analysis
	job := runner.Job{Program: p.Name, CaseID: c.ID, Kind: a.Kind, InputDir: inDir, OutputDir: outDir}
	ext := ".txt"
	if rn.Mode() == codec.EBCDIC {
		ext = ".bin"
	}
	for _, wf := range a.WorkFilesIn {
		cd, err := e.codecFor(a, wf, rn.Mode(), rn.CodePage())
		if err != nil {
			return job, err
		}
		data, err := cd.EncodeFile(c.WorkFiles[wf.Number])
		if err != nil {
			return job, fmt.Errorf("work file %d: %w", wf.Number, err)
		}
		dd := fmt.Sprintf("CMWKF%02d", wf.Number)
		path := filepath.Join(inDir, dd+ext)
		if err := os.WriteFile(path, data, 0o644); err != nil {
			return job, err
		}
		job.Inputs = append(job.Inputs, runner.File{DD: dd, Path: path, LRECL: cd.RecordLen(), What: wfLabel("work file de entrada", wf)})
	}
	if len(c.Screens) > 0 && len(a.Screens) > 0 {
		lines := ScreenLines(c.Screens, a.Screens[0].Fields, e.Cfg.Online)
		path := filepath.Join(inDir, "CMOBJIN.txt")
		if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
			return job, err
		}
		job.Inputs = append(job.Inputs, runner.File{DD: "CMOBJIN", Path: path, What: "datos de pantalla (INPUT)"})
	}
	if len(c.Params) > 0 {
		var b strings.Builder
		for _, name := range a.Parameters {
			fmt.Fprintf(&b, "%s=%s\n", name, c.Params[name])
		}
		path := filepath.Join(inDir, "PARAMETROS.txt")
		if err := os.WriteFile(path, []byte(b.String()), 0o644); err != nil {
			return job, err
		}
		job.Inputs = append(job.Inputs, runner.File{DD: "PARAMETROS", Path: path, What: "parámetros del CALLNAT"})
	}
	seen := map[int]bool{}
	for _, wf := range a.WorkFilesOut {
		if seen[wf.Number] {
			continue
		}
		seen[wf.Number] = true
		cd, err := e.codecFor(a, wf, rn.Mode(), rn.CodePage())
		if err != nil {
			return job, err
		}
		job.Outputs = append(job.Outputs, runner.File{DD: fmt.Sprintf("CMWKF%02d", wf.Number), LRECL: cd.RecordLen(), What: wfLabel("work file de salida", wf)})
	}
	for _, r := range a.Reports {
		job.Reports = append(job.Reports, r.Number)
	}
	return job, e.testCopy(&job, mode, p, c, inDir)
}

func hasDD(outs []compare.Output, dd string) bool {
	return slices.ContainsFunc(outs, func(o compare.Output) bool { return o.DD == dd })
}

func withoutDD(outs []compare.Output, dd string) []compare.Output {
	return slices.DeleteFunc(slices.Clone(outs), func(o compare.Output) bool { return o.DD == dd })
}

// CaptureWhat describe el work file de captura del Adabas simulado.
const CaptureWhat = "Adabas SIMULADO: lo que el programa habría grabado (no se grabó)"

// testCopy decide qué programa corre el caso: el original o una copia de prueba con Adabas
// simulado (si graba: con modo "real" graban todos; con "simulado", solo los casos marcados
// "escribir en Adabas", con motivo) y con las sondas de cobertura (cobertura.medir).
func (e *Engine) testCopy(job *runner.Job, mode string, p *Program, c casegen.Case, inDir string) error {
	opt := natural.CopyOptions{}
	if len(p.Analysis.Writes()) > 0 {
		switch {
		case mode == "real":
			job.Adabas = "real"
		case c.AdabasReal:
			if strings.TrimSpace(c.AdabasReason) == "" {
				return errors.New("el caso está marcado para escribir en Adabas y falta el motivo")
			}
			job.Adabas = "real"
		default:
			job.Adabas = "simulado"
			opt.SimulateWF = e.Cfg.Adabas.WorkFile
		}
	}
	opt.CoverageWF = e.coverageWF(p.Analysis, opt.SimulateWF)
	if opt.SimulateWF == 0 && opt.CoverageWF == 0 {
		return nil
	}
	src, err := e.mainSource(p.Name)
	if err != nil {
		return err
	}
	out, probes, err := natural.TestCopy(src, p.Analysis, opt)
	if err != nil && opt.SimulateWF > 0 {
		return fmt.Errorf("no se pudo simular Adabas: %w (si este caso necesita grabar de verdad, marcalo \"escribir en Adabas\" con el motivo)", err)
	}
	if err != nil { // no se pudo instrumentar (p. ej. modo reporte sin DEFINE DATA): corre el original
		return nil
	}
	if opt.SimulateWF == 0 && (probes == nil || len(probes.Rules) == 0) {
		return nil
	}
	name := p.Name + "-COBERTURA.NSP"
	if opt.SimulateWF > 0 {
		name = p.Name + "-SIMULADO.NSP"
	}
	path := filepath.Join(inDir, name)
	if err := os.WriteFile(path, []byte(out), 0o644); err != nil {
		return err
	}
	job.Source = path
	if opt.SimulateWF > 0 {
		job.CaptureWF = opt.SimulateWF
		job.Outputs = append(job.Outputs, runner.File{DD: fmt.Sprintf("CMWKF%02d", opt.SimulateWF), LRECL: natural.CaptureLRECL, What: CaptureWhat})
	}
	if probes != nil && len(probes.Rules) > 0 {
		job.CoverageWF = opt.CoverageWF
		job.Outputs = append(job.Outputs, runner.File{DD: fmt.Sprintf("CMWKF%02d", opt.CoverageWF), LRECL: natural.CoverageLRECL, What: CoverageWhat})
	}
	return nil
}

func (e *Engine) mainSource(prog string) (string, error) {
	var m programMeta
	if err := e.Store.ReadJSON(prog, &m, "programa.json"); err != nil {
		return "", err
	}
	path, err := e.Store.Path(prog, "fuente", m.Main)
	if err != nil {
		return "", err
	}
	b, err := os.ReadFile(path)
	return string(b), err
}

// decodeCapture lee el work file de captura: registros "OPERACION;NRO;VISTA;CAMPO;VALOR".
func decodeCapture(data []byte, mode, cp string) ([][]string, error) {
	var recs []string
	if mode == codec.EBCDIC {
		n := natural.CaptureLRECL
		if len(data)%n != 0 {
			return nil, fmt.Errorf("el archivo tiene %d bytes, que no es múltiplo del LRECL %d", len(data), n)
		}
		for i := 0; i < len(data); i += n {
			s, err := ebcdic.Decode(data[i:i+n], cp)
			if err != nil {
				return nil, err
			}
			recs = append(recs, s)
		}
	} else {
		recs = strings.Split(strings.ReplaceAll(string(data), "\r\n", "\n"), "\n")
	}
	rows := [][]string{}
	for _, r := range recs {
		if r = strings.TrimRight(r, " "); r == "" {
			continue
		}
		row := strings.SplitN(r, ";", len(natural.CaptureColumns))
		for len(row) < len(natural.CaptureColumns) {
			row = append(row, "")
		}
		for i := range row {
			row[i] = strings.TrimSpace(row[i])
		}
		rows = append(rows, row)
	}
	return rows, nil
}

// ScreenLines arma la entrada de pantalla en el formato de CMOBJIN: una línea por pantalla con
// los valores separados por el delimitador, y una línea con el comando de tecla (p. ej. %KPF3)
// cuando no es ENTER.
func ScreenLines(screens []map[string]string, fields []string, cfg runner.OnlineConfig) []string {
	delim, prefix := cfg.Delimiter, cfg.KeyPrefix
	if delim == "" {
		delim = ","
	}
	if prefix == "" {
		prefix = "%K"
	}
	var lines []string
	for _, s := range screens {
		key := strings.ToUpper(s[casegen.KeyField])
		hasData := false
		vals := make([]string, len(fields))
		for i, f := range fields {
			v, ok := s[f]
			if ok {
				hasData = true
			}
			vals[i] = strings.TrimPrefix(v, codec.RawPrefix) // en pantalla se tipea tal cual
		}
		if hasData {
			lines = append(lines, strings.Join(vals, delim))
		}
		if key != "" && key != "ENTER" {
			lines = append(lines, prefix+key)
		}
	}
	return lines
}

func wfLabel(prefix string, wf natural.WorkFile) string {
	return fmt.Sprintf("%s %d (%s)", prefix, wf.Number, strings.Join(wf.Fields, ", "))
}

func (e *Engine) codecFor(a *natural.Analysis, wf natural.WorkFile, mode, cp string) (codec.Codec, error) {
	var fields []*natural.Field
	for _, name := range wf.Fields {
		f := a.Data.Lookup(name)
		if f == nil {
			return codec.Codec{}, fmt.Errorf("campo %s desconocido", name)
		}
		fields = append(fields, f)
	}
	return codec.Codec{Fields: fields, Refs: wf.Fields, Mode: mode, CodePage: cp}, nil
}

func (e *Engine) countRecords(p *Program, dd, path string) int {
	b, err := os.ReadFile(path)
	if err != nil {
		return 0
	}
	if strings.HasPrefix(dd, "CMWKF") {
		for _, wf := range p.Analysis.WorkFilesIn {
			if fmt.Sprintf("CMWKF%02d", wf.Number) == dd {
				cd, err := e.codecFor(p.Analysis, wf, e.Runner.Mode(), e.Runner.CodePage())
				if err == nil {
					rows, _ := cd.DecodeFile(b)
					return len(rows)
				}
			}
		}
	}
	return strings.Count(strings.TrimRight(string(b), "\n"), "\n") + min(1, len(strings.TrimSpace(string(b))))
}

// DecodeOutputs lee las salidas de una carpeta (de una corrida o de la línea base).
func (e *Engine) decodeOutputs(a *natural.Analysis, dir, mode, cp string) []compare.Output {
	var outs []compare.Output
	entries, _ := os.ReadDir(dir)
	wfByDD := map[string]natural.WorkFile{}
	for _, wf := range a.WorkFilesOut {
		dd := fmt.Sprintf("CMWKF%02d", wf.Number)
		if _, ok := wfByDD[dd]; !ok {
			wfByDD[dd] = wf
		}
	}
	for _, en := range entries {
		if en.IsDir() || en.Name() == "rc.json" {
			continue
		}
		dd := strings.ToUpper(strings.TrimSuffix(en.Name(), filepath.Ext(en.Name())))
		data, err := os.ReadFile(filepath.Join(dir, en.Name()))
		if err != nil {
			continue
		}
		o := compare.Output{DD: dd}
		if wf := e.coverageWF(a, 0); wf > 0 && dd == fmt.Sprintf("CMWKF%02d", wf) {
			o.Kind, o.What, o.Columns = "workfile", CoverageWhat, []string{"regla"}
			if hit, err := readCoverage(filepath.Join(dir, en.Name()), mode, cp); err != nil {
				o.Error = err.Error()
			} else {
				for _, id := range hit {
					o.Rows = append(o.Rows, []string{id})
				}
			}
		} else if len(a.Writes()) > 0 && dd == fmt.Sprintf("CMWKF%02d", e.Cfg.Adabas.WorkFile) {
			o.Kind, o.What, o.Columns = "workfile", CaptureWhat, natural.CaptureColumns
			var err error
			if o.Rows, err = decodeCapture(data, mode, cp); err != nil {
				o.Error = err.Error()
			}
		} else if wf, ok := wfByDD[dd]; ok {
			o.Kind, o.What = "workfile", wfLabel("work file de salida", wf)
			cd, err := e.codecFor(a, wf, mode, cp)
			if err == nil {
				o.Columns = cd.Names()
				o.Rows, err = cd.DecodeFile(data)
			}
			if err != nil {
				o.Error = err.Error()
			}
		} else {
			o.Kind, o.Text = "reporte", string(data)
			switch {
			case dd == "CMPRINT":
				o.What = "reporte 0 / pantallas (CMPRINT)"
			case strings.HasPrefix(dd, "CMPRT"):
				o.What = "reporte " + strings.TrimLeft(strings.TrimPrefix(dd, "CMPRT"), "0") + " (" + dd + ")"
			case strings.HasPrefix(dd, "JES"):
				o.Kind, o.What = "log", "log del job ("+dd+")"
			default:
				o.What = dd
			}
		}
		outs = append(outs, o)
	}
	sort.Slice(outs, func(i, j int) bool { return outs[i].DD < outs[j].DD })
	return outs
}

func findFile(dir, dd string) string {
	for _, ext := range []string{".txt", ".bin", ""} {
		p := filepath.Join(dir, dd+ext)
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	return ""
}

func fileRef(caseDir, dd, what, path string, records int) FileRef {
	rel, _ := filepath.Rel(caseDir, path)
	b, _ := os.ReadFile(path)
	sum := sha256.Sum256(b)
	return FileRef{DD: dd, What: what, File: filepath.ToSlash(rel), Records: records, SHA256: hex.EncodeToString(sum[:])}
}

// GetRun lee una corrida.
func (e *Engine) GetRun(prog, id string) (*Run, error) {
	var r Run
	if err := e.Store.ReadJSON(prog, &r, "corridas", id, "corrida.json"); err != nil {
		return nil, err
	}
	return &r, nil
}

// Runs lista las corridas (resumen), la más nueva primero. De la más nueva queda el estado de
// cada caso (sin el detalle), para mostrar el último resultado de cada uno.
func (e *Engine) Runs(prog string) ([]Run, error) {
	ids, err := e.Store.Runs(prog)
	if err != nil {
		return nil, err
	}
	out := []Run{}
	for _, id := range ids {
		r, err := e.GetRun(prog, id)
		if err != nil {
			continue
		}
		if len(out) == 0 {
			light := make([]CaseResult, len(r.Results))
			for i, x := range r.Results {
				light[i] = CaseResult{CaseID: x.CaseID, Title: x.Title, Status: x.Status, RC: x.RC, Abend: x.Abend, Adabas: x.Adabas}
			}
			r.Results = light
		} else {
			r.Results = nil
		}
		out = append(out, *r)
	}
	return out, nil
}

// CaseFiles devuelve las entradas y salidas decodificadas de un caso de una corrida, y las de
// su línea base, para mostrarlas.
type CaseFiles struct {
	Inputs   []compare.Output `json:"entradas"`
	Outputs  []compare.Output `json:"salidas"`
	Baseline []compare.Output `json:"linea_base"`
	Log      string           `json:"log,omitempty"`
}

// Files decodifica los archivos de un caso.
func (e *Engine) Files(prog, runID, caseID string) (*CaseFiles, error) {
	p, err := e.Load(prog)
	if err != nil {
		return nil, err
	}
	run, err := e.GetRun(prog, runID)
	if err != nil {
		return nil, err
	}
	caseDir, err := e.Store.Path(prog, "corridas", runID, caseID)
	if err != nil {
		return nil, err
	}
	cf := &CaseFiles{Outputs: e.decodeOutputs(p.Analysis, filepath.Join(caseDir, "salidas"), run.Mode, run.CodePage)}
	cf.Inputs = e.decodeInputs(p.Analysis, filepath.Join(caseDir, "entradas"), run.Mode, run.CodePage)
	if base, _ := e.Baseline(prog); base != nil {
		if b, ok := base[caseID]; ok {
			dir, _ := e.Store.Path(prog, "linea-base", caseID)
			cf.Baseline = e.decodeOutputs(p.Analysis, dir, b.Mode, run.CodePage)
		}
	}
	if b, err := os.ReadFile(filepath.Join(caseDir, "log.txt")); err == nil {
		cf.Log = string(b)
	}
	return cf, nil
}

func (e *Engine) decodeInputs(a *natural.Analysis, dir, mode, cp string) []compare.Output {
	var outs []compare.Output
	entries, _ := os.ReadDir(dir)
	for _, en := range entries {
		dd := strings.ToUpper(strings.TrimSuffix(en.Name(), filepath.Ext(en.Name())))
		data, err := os.ReadFile(filepath.Join(dir, en.Name()))
		if err != nil || dd == "JOB" {
			continue
		}
		o := compare.Output{DD: dd, Kind: "reporte", Text: string(data), What: dd}
		for _, wf := range a.WorkFilesIn {
			if fmt.Sprintf("CMWKF%02d", wf.Number) == dd {
				o = compare.Output{DD: dd, Kind: "workfile", What: wfLabel("work file de entrada", wf)}
				cd, err := e.codecFor(a, wf, mode, cp)
				if err == nil {
					o.Columns = cd.Names()
					o.Rows, _ = cd.DecodeFile(data)
				}
			}
		}
		if dd == "CMOBJIN" {
			o.What = "datos de pantalla (INPUT)"
		}
		outs = append(outs, o)
	}
	return outs
}

// Approve registra la decisión del usuario. Si aprueba, las salidas de esos casos pasan a ser la
// línea base (con quién y cuándo). Solo se pueden aprobar casos que se ejecutaron (no ERROR ni OMITIDO).
func (e *Engine) Approve(prog, runID, decision, by, comment string, cases []string) (*Run, error) {
	defer e.Store.Lock(prog)()
	by = strings.TrimSpace(by)
	if by == "" {
		return nil, errors.New("falta quién aprueba")
	}
	if decision != "aprobado" && decision != "rechazado" {
		return nil, errors.New("la decisión es aprobado o rechazado")
	}
	if decision == "rechazado" && strings.TrimSpace(comment) == "" {
		return nil, errors.New("para rechazar, explicá el motivo en el comentario")
	}
	run, err := e.GetRun(prog, runID)
	if err != nil {
		return nil, err
	}
	want := map[string]bool{}
	for _, c := range cases {
		want[c] = true
	}
	base, err := e.Baseline(prog)
	if err != nil {
		return nil, err
	}
	now := e.Now()
	var done []string
	for _, r := range run.Results {
		if len(want) > 0 && !want[r.CaseID] {
			continue
		}
		if r.Status == Error || r.Status == Skipped {
			continue
		}
		done = append(done, r.CaseID)
		if decision != "aprobado" {
			continue
		}
		src, _ := e.Store.Path(prog, "corridas", runID, r.CaseID, "salidas")
		dst, _ := e.Store.Path(prog, "linea-base", r.CaseID)
		if err := os.RemoveAll(dst); err != nil {
			return nil, err
		}
		if err := store.CopyDir(src, dst); err != nil {
			return nil, err
		}
		base[r.CaseID] = BaselineEntry{RunID: runID, By: by, At: now, Mode: run.Mode, SourceHash: run.SourceHash, RC: r.RC, Abend: r.Abend}
	}
	if len(done) == 0 {
		return nil, errors.New("no hay casos ejecutados para aprobar o rechazar en esa selección")
	}
	ap := Approval{Decision: decision, By: by, At: now, Comment: strings.TrimSpace(comment), Cases: done, RunID: runID}
	run.Approvals = append(run.Approvals, ap)
	if err := e.Store.WriteJSON(prog, run, "corridas", runID, "corrida.json"); err != nil {
		return nil, err
	}
	if decision == "aprobado" {
		if err := e.Store.WriteJSON(prog, base, "linea-base.json"); err != nil {
			return nil, err
		}
	}
	var hist []Approval
	_ = e.Store.ReadJSON(prog, &hist, "aprobaciones.json")
	hist = append(hist, ap)
	if err := e.Store.WriteJSON(prog, hist, "aprobaciones.json"); err != nil {
		return nil, err
	}
	return run, nil
}

// LoadConfig lee ntl.json (lo crea con valores por defecto si no existe).
func LoadConfig(root string) (runner.Config, error) {
	path := filepath.Join(root, "ntl.json")
	cfg := runner.DefaultConfig()
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		cfg.Command = demoCommand(cfg.Command, root)
		data, _ := jsonIndent(cfg)
		return cfg, store.WriteFile(path, data)
	}
	if err != nil {
		return cfg, err
	}
	var file runner.Config
	if err := jsonUnmarshal(b, &file); err != nil {
		return cfg, fmt.Errorf("ntl.json: %w", err)
	}
	return withDefaults(file, cfg), nil
}

// lastLine devuelve la última línea no vacía de un log (recortada), para explicar un error.
func lastLine(log string) string {
	lines := strings.Split(strings.TrimSpace(log), "\n")
	l := strings.TrimSpace(lines[len(lines)-1])
	if len(l) > 300 {
		l = l[:300] + "…"
	}
	return l
}
