// Package api expone natural-testlab por HTTP para el front.
package api

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"natural-testlab/internal/casegen"
	"natural-testlab/internal/engine"
	"natural-testlab/internal/report"
	"natural-testlab/internal/store"
)

// Server tiene las dependencias de la API.
type Server struct {
	Engine *engine.Engine
	// UserHeader: si está definido (p. ej. X-Goog-Authenticated-User-Email detrás de IAP), quien
	// aprueba se toma de ese header y no del formulario, para que la aprobación sea auditable.
	UserHeader string
}

// Handler arma las rutas.
func (s *Server) Handler(staticDir string) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) { w.Write([]byte("ok")) })
	mux.HandleFunc("GET /api/config", s.config)
	mux.HandleFunc("GET /api/programas", s.programs)
	mux.HandleFunc("POST /api/programas", s.importProgram)
	mux.HandleFunc("GET /api/programas/{p}", s.program)
	mux.HandleFunc("POST /api/programas/{p}/regenerar", s.regenerate)
	mux.HandleFunc("PUT /api/programas/{p}/casos/{id}", s.saveCase)
	mux.HandleFunc("POST /api/programas/{p}/casos", s.saveCase)
	mux.HandleFunc("DELETE /api/programas/{p}/casos/{id}", s.deleteCase)
	mux.HandleFunc("POST /api/programas/{p}/corridas", s.run)
	mux.HandleFunc("GET /api/estado", s.status)
	mux.HandleFunc("GET /api/programas/{p}/plan", s.plan)
	mux.HandleFunc("GET /api/programas/{p}/precondiciones", s.preconditions)
	mux.HandleFunc("POST /api/programas/{p}/precondiciones", s.verify)
	mux.HandleFunc("GET /api/programas/{p}/corridas/{r}", s.getRun)
	mux.HandleFunc("GET /api/programas/{p}/corridas/{r}/casos/{id}", s.caseFiles)
	mux.HandleFunc("POST /api/programas/{p}/corridas/{r}/aprobacion", s.approve)
	mux.HandleFunc("GET /api/programas/{p}/analisis.md", s.analysisMD)
	mux.HandleFunc("GET /api/programas/{p}/funcional.md", s.functionalMD)
	mux.HandleFunc("GET /api/programas/{p}/corridas/{r}/reporte.md", s.reportMD)
	mux.HandleFunc("GET /api/programas/{p}/corridas/{r}/paquete.zip", s.reportZip)
	mux.HandleFunc("/api/", func(w http.ResponseWriter, _ *http.Request) { fail(w, http.StatusNotFound, "ruta inexistente") })
	if staticDir != "" {
		mux.Handle("/", spa(staticDir))
	}
	return secure(mux)
}

func (s *Server) config(w http.ResponseWriter, _ *http.Request) {
	reply(w, map[string]any{
		"entorno": s.Engine.Runner.Name(), "formato": s.Engine.Runner.Mode(), "runner": s.Engine.Cfg.Runner,
		"usuario_por_header": s.UserHeader != "", "raiz": s.Engine.Store.Root, "adabas": s.Engine.Cfg.Adabas.Mode, "en_host": s.Engine.IsHost(), "mide_cobertura": s.Engine.Cfg.Coverage.On(),
	})
}

type programSummary struct {
	Name     string      `json:"programa"`
	Kind     string      `json:"tipo"`
	Cases    int         `json:"casos"`
	Pending  int         `json:"pendientes"`
	Baseline int         `json:"con_linea_base"`
	LastRun  *engine.Run `json:"ultima_corrida,omitempty"`
	Warnings int         `json:"advertencias"`
	Coverage int         `json:"cobertura"`
	// Measured: porcentaje de reglas ejecutadas en la última corrida que midió cobertura (-1 = nunca se midió)
	Measured int `json:"cobertura_medida"`
}

func (s *Server) programs(w http.ResponseWriter, _ *http.Request) {
	names, err := s.Engine.Store.Programs()
	if err != nil {
		fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	out := []programSummary{}
	for _, n := range names {
		p, err := s.Engine.Load(n)
		if err != nil {
			continue
		}
		sum := programSummary{Name: n, Kind: p.Analysis.Kind, Cases: len(p.Cases), Warnings: len(p.Analysis.Warnings), Coverage: casegen.Measure(p.Analysis, p.Cases, nil).Percent}
		for _, c := range p.Cases {
			if c.Pending != "" {
				sum.Pending++
			}
		}
		if b, err := s.Engine.Baseline(n); err == nil {
			sum.Baseline = len(b)
		}
		sum.Measured = -1
		if runs, _ := s.Engine.Runs(n); len(runs) > 0 {
			sum.LastRun = &runs[0]
			if m, _ := lastMeasured(runs); m != nil {
				sum.Measured = m.Percent
			}
		}
		out = append(out, sum)
	}
	reply(w, out)
}

const maxUpload = 10 << 20

func (s *Server) importProgram(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxUpload)
	if err := r.ParseMultipartForm(maxUpload); err != nil {
		fail(w, http.StatusBadRequest, "subí los fuentes como multipart (campo 'archivos'), hasta 10 MB")
		return
	}
	files := map[string][]byte{}
	for _, fh := range r.MultipartForm.File["archivos"] {
		f, err := fh.Open()
		if err != nil {
			fail(w, http.StatusBadRequest, "no se pudo leer "+fh.Filename)
			return
		}
		b, err := io.ReadAll(f)
		f.Close()
		if err != nil {
			fail(w, http.StatusBadRequest, "no se pudo leer "+fh.Filename)
			return
		}
		files[filepath.Base(fh.Filename)] = b
	}
	if len(files) == 0 {
		fail(w, http.StatusBadRequest, "no llegó ningún archivo")
		return
	}
	p, err := s.Engine.Import(files)
	if err != nil {
		fail(w, http.StatusBadRequest, err.Error())
		return
	}
	reply(w, s.programDetail(p))
}

type programDetail struct {
	*engine.Program
	Runs     []engine.Run                    `json:"corridas"`
	Baseline map[string]engine.BaselineEntry `json:"linea_base"`
	Driver   string                          `json:"conductor,omitempty"`
	Coverage casegen.Coverage                `json:"cobertura"`
	Impact   *engine.Impact                  `json:"impacto,omitempty"`
	// Measured es la cobertura medida de la última corrida que la midió (MeasuredRun).
	Measured    *engine.MeasuredCoverage `json:"cobertura_medida,omitempty"`
	MeasuredRun string                   `json:"cobertura_medida_corrida,omitempty"`
}

// lastMeasured devuelve la cobertura medida de la corrida más nueva que la midió.
func lastMeasured(runs []engine.Run) (*engine.MeasuredCoverage, string) {
	for _, r := range runs {
		if r.Coverage != nil && r.Coverage.Cases > 0 {
			return r.Coverage, r.ID
		}
	}
	return nil, ""
}

func (s *Server) programDetail(p *engine.Program) programDetail {
	d := programDetail{Program: p}
	d.Coverage = casegen.Measure(p.Analysis, p.Cases, nil)
	d.Impact, _ = s.Engine.Impact(p.Name)
	d.Runs, _ = s.Engine.Runs(p.Name)
	d.Baseline, _ = s.Engine.Baseline(p.Name)
	d.Measured, d.MeasuredRun = lastMeasured(d.Runs)
	if p.Analysis.Kind == "subprograma" {
		d.Driver = casegen.Driver(p.Analysis)
	}
	return d
}

func (s *Server) load(w http.ResponseWriter, r *http.Request) (*engine.Program, bool) {
	name := strings.ToUpper(r.PathValue("p"))
	p, err := s.Engine.Load(name)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			fail(w, http.StatusNotFound, "no existe el programa "+name)
		} else {
			fail(w, http.StatusInternalServerError, err.Error())
		}
		return nil, false
	}
	return p, true
}

func (s *Server) program(w http.ResponseWriter, r *http.Request) {
	if p, ok := s.load(w, r); ok {
		reply(w, s.programDetail(p))
	}
}

func (s *Server) regenerate(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.load(w, r); !ok {
		return
	}
	p, err := s.Engine.Reanalyze(strings.ToUpper(r.PathValue("p")))
	if err != nil {
		fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	reply(w, s.programDetail(p))
}

func (s *Server) saveCase(w http.ResponseWriter, r *http.Request) {
	p, ok := s.load(w, r)
	if !ok {
		return
	}
	var c casegen.Case
	if err := json.NewDecoder(io.LimitReader(r.Body, 5<<20)).Decode(&c); err != nil {
		fail(w, http.StatusBadRequest, "JSON inválido")
		return
	}
	c.ID = r.PathValue("id") // vacío en POST: caso nuevo
	saved, err := s.Engine.SaveCase(p.Name, c)
	if err != nil {
		fail(w, http.StatusBadRequest, err.Error())
		return
	}
	reply(w, saved)
}

func (s *Server) deleteCase(w http.ResponseWriter, r *http.Request) {
	p, ok := s.load(w, r)
	if !ok {
		return
	}
	if err := s.Engine.DeleteCase(p.Name, r.PathValue("id")); err != nil {
		fail(w, http.StatusNotFound, "no existe el caso")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) run(w http.ResponseWriter, r *http.Request) {
	p, ok := s.load(w, r)
	if !ok {
		return
	}
	var body struct {
		Cases  []string `json:"casos"`
		Adabas string   `json:"adabas"`
		Host   bool     `json:"confirmar_host"`
	}
	_ = json.NewDecoder(io.LimitReader(r.Body, 64<<10)).Decode(&body)
	if body.Adabas != "" && !slices.Contains(engine.AdabasModes, body.Adabas) {
		fail(w, http.StatusBadRequest, "adabas tiene que ser simulado o real")
		return
	}
	run, err := s.Engine.RunCasesWith(r.Context(), p.Name, body.Cases, engine.RunOptions{Adabas: body.Adabas, HostConfirmed: body.Host})
	if err != nil {
		fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	reply(w, run)
}

func (s *Server) getRun(w http.ResponseWriter, r *http.Request) {
	run, err := s.Engine.GetRun(strings.ToUpper(r.PathValue("p")), r.PathValue("r"))
	if err != nil {
		fail(w, http.StatusNotFound, "no existe la corrida")
		return
	}
	reply(w, run)
}

func (s *Server) caseFiles(w http.ResponseWriter, r *http.Request) {
	f, err := s.Engine.Files(strings.ToUpper(r.PathValue("p")), r.PathValue("r"), r.PathValue("id"))
	if err != nil {
		fail(w, http.StatusNotFound, "no existe el caso en esa corrida")
		return
	}
	reply(w, f)
}

func (s *Server) approve(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Decision string   `json:"decision"`
		By       string   `json:"por"`
		Comment  string   `json:"comentario"`
		Cases    []string `json:"casos"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 64<<10)).Decode(&body); err != nil {
		fail(w, http.StatusBadRequest, "JSON inválido")
		return
	}
	if s.UserHeader != "" {
		body.By = r.Header.Get(s.UserHeader)
		if body.By == "" {
			fail(w, http.StatusUnauthorized, "no llegó la identidad del usuario ("+s.UserHeader+")")
			return
		}
	}
	run, err := s.Engine.Approve(strings.ToUpper(r.PathValue("p")), r.PathValue("r"), body.Decision, body.By, body.Comment, body.Cases)
	if err != nil {
		fail(w, http.StatusBadRequest, err.Error())
		return
	}
	reply(w, run)
}

// plan devuelve lo que se crearía y sometería en el mainframe (JCL y datasets por caso), sin
// conectarse: para revisarlo antes de confirmar la corrida.
func (s *Server) plan(w http.ResponseWriter, r *http.Request) {
	p, ok := s.load(w, r)
	if !ok {
		return
	}
	dir, err := os.MkdirTemp("", "ntl-plan-")
	if err != nil {
		fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	defer os.RemoveAll(dir)
	var ids []string
	if c := r.URL.Query().Get("casos"); c != "" {
		ids = strings.Split(c, ",")
	}
	prep, err := s.Engine.Prepare(p.Name, dir, ids, "HLQ.NTL")
	if err != nil {
		fail(w, http.StatusBadRequest, err.Error())
		return
	}
	for i := range prep {
		prep[i].Dir, prep[i].Source = "", filepath.Base(prep[i].Source)
		for j := range prep[i].Inputs {
			prep[i].Inputs[j].Path = ""
		}
	}
	reply(w, map[string]any{"en_host": s.Engine.IsHost(), "entorno": s.Engine.Runner.Name(), "casos": prep})
}

// analysisMD devuelve el análisis completo del programa (qué hace, relaciones, revisión del
// código), sin corridas.
func (s *Server) analysisMD(w http.ResponseWriter, r *http.Request) {
	p, ok := s.load(w, r)
	if !ok {
		return
	}
	var b bytes.Buffer
	if err := report.AnalysisMarkdown(&b, p.Analysis, s.Engine.Now()); err != nil {
		slog.Error("analisis", "err", err)
		fail(w, http.StatusInternalServerError, "no se pudo generar el análisis")
		return
	}
	w.Header().Set("Content-Type", "text/markdown; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="`+p.Name+`-analisis.md"`)
	_, _ = w.Write(b.Bytes())
}

// functionalMD devuelve el documento funcional del programa: objetivo, entradas y salidas, reglas de
// negocio, casos de uso, escenarios de aceptación, mensajes y una plantilla para pedir un cambio.
func (s *Server) functionalMD(w http.ResponseWriter, r *http.Request) {
	p, ok := s.load(w, r)
	if !ok {
		return
	}
	var b bytes.Buffer
	if err := report.FunctionalMarkdown(&b, p, s.Engine.Now()); err != nil {
		slog.Error("funcional", "err", err)
		fail(w, http.StatusInternalServerError, "no se pudo generar el documento funcional")
		return
	}
	w.Header().Set("Content-Type", "text/markdown; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="`+p.Name+`-funcional.md"`)
	_, _ = w.Write(b.Bytes())
}

func (s *Server) reportMD(w http.ResponseWriter, r *http.Request) {
	prog, id := strings.ToUpper(r.PathValue("p")), r.PathValue("r")
	if !store.ValidName(id) {
		fail(w, http.StatusBadRequest, "corrida inválida")
		return
	}
	var b bytes.Buffer
	if err := report.Markdown(&b, s.Engine, prog, id); err != nil {
		slog.Error("reporte", "err", err)
		fail(w, http.StatusNotFound, "no se pudo generar el reporte")
		return
	}
	w.Header().Set("Content-Type", "text/markdown; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="`+prog+"-"+id+`.md"`)
	_, _ = w.Write(b.Bytes())
}

func (s *Server) reportZip(w http.ResponseWriter, r *http.Request) {
	prog, id := strings.ToUpper(r.PathValue("p")), r.PathValue("r")
	if _, err := s.Engine.GetRun(prog, id); err != nil {
		fail(w, http.StatusNotFound, "no existe la corrida")
		return
	}
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", `attachment; filename="`+prog+"-"+id+`.zip"`)
	if err := report.Zip(w, s.Engine, prog, id); err != nil {
		slog.Error("zip", "err", err)
	}
}

func reply(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(v)
}

func fail(w http.ResponseWriter, code int, msg string) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": msg})
}

func secure(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "same-origin")
		w.Header().Set("X-Frame-Options", "SAMEORIGIN")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; frame-ancestors 'self'")
		h.ServeHTTP(w, r)
	})
}

func spa(dir string) http.Handler {
	fs := http.FileServer(http.Dir(dir))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := filepath.Join(dir, filepath.Clean("/"+r.URL.Path))
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			fs.ServeHTTP(w, r)
			return
		}
		http.ServeFile(w, r, filepath.Join(dir, "index.html"))
	})
}

// preconditions devuelve el programa de verificación de precondiciones de Adabas (solo lectura)
// y la última verificación, para revisarlo antes de correrlo.
func (s *Server) preconditions(w http.ResponseWriter, r *http.Request) {
	p, ok := s.load(w, r)
	if !ok {
		return
	}
	out := map[string]any{"programa": engine.VerifyProgram}
	src, checks, err := s.Engine.VerifierPlan(p.Name, nil)
	if err != nil {
		out["error"] = err.Error()
	} else {
		out["fuente"], out["chequeos"] = src, checks
	}
	out["ultima"], _ = s.Engine.LastVerification(p.Name)
	reply(w, out)
}

func (s *Server) verify(w http.ResponseWriter, r *http.Request) {
	p, ok := s.load(w, r)
	if !ok {
		return
	}
	var body struct {
		Cases []string `json:"casos"`
		Host  bool     `json:"confirmar_host"`
	}
	_ = json.NewDecoder(io.LimitReader(r.Body, 64<<10)).Decode(&body)
	v, err := s.Engine.VerifyPreconditions(r.Context(), p.Name, body.Cases, engine.RunOptions{HostConfirmed: body.Host})
	if err != nil {
		fail(w, http.StatusBadRequest, err.Error())
		return
	}
	reply(w, v)
}

// programStatus es el estado de las pruebas de un programa, para quien lo consulta de afuera
// (por ejemplo control-pases, antes de enviar o aprobar un pase).
type programStatus struct {
	Name       string      `json:"programa"`
	Exists     bool        `json:"existe"`
	OK         bool        `json:"ok"`
	Reason     string      `json:"motivo,omitempty"`
	SourceHash string      `json:"fuente_sha256,omitempty"`
	LastRun    *engine.Run `json:"ultima_corrida,omitempty"`
	Coverage   int         `json:"cobertura"`
	Unchecked  []string    `json:"campos_sin_validar,omitempty"`
}

// status: GET /api/estado?programas=A,B. Un programa está OK si tiene una corrida sobre el fuente
// vigente, sin casos fallidos, con error ni sin línea base.
func (s *Server) status(w http.ResponseWriter, r *http.Request) {
	var out []programStatus
	for _, n := range strings.Split(r.URL.Query().Get("programas"), ",") {
		n = strings.ToUpper(strings.TrimSpace(n))
		if n == "" {
			continue
		}
		if len(out) >= 200 {
			fail(w, http.StatusBadRequest, "demasiados programas")
			return
		}
		st := programStatus{Name: n}
		if !store.ValidName(n) {
			st.Reason = "nombre inválido"
			out = append(out, st)
			continue
		}
		p, err := s.Engine.Load(n)
		if err != nil {
			st.Reason = "no está cargado en natural-testlab"
			out = append(out, st)
			continue
		}
		st.Exists, st.SourceHash = true, p.SourceHash
		cv := casegen.Measure(p.Analysis, p.Cases, nil)
		st.Coverage, st.Unchecked = cv.Percent, cv.FieldsRisk
		runs, _ := s.Engine.Runs(n)
		if len(runs) > 0 {
			last := runs[0]
			last.Results = nil
			st.LastRun = &last
		}
		switch run := st.LastRun; {
		case run == nil:
			st.Reason = "no tiene corridas"
		case run.SourceHash != p.SourceHash:
			st.Reason = "la última corrida es de otra versión del fuente: volvé a ejecutar"
		case run.Summary.Failed+run.Summary.Errors > 0:
			st.Reason = fmt.Sprintf("la última corrida tiene %d caso(s) fallidos o con error", run.Summary.Failed+run.Summary.Errors)
		case run.Summary.New > 0:
			st.Reason = fmt.Sprintf("la última corrida tiene %d caso(s) sin línea base", run.Summary.New)
		case run.Summary.Passed == 0:
			st.Reason = "la última corrida no ejecutó casos"
		default:
			st.OK = true
		}
		out = append(out, st)
	}
	if out == nil {
		out = []programStatus{}
	}
	reply(w, map[string]any{"programas": out})
}
