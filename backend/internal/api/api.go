// Package api expone natural-testlab por HTTP para el front.
package api

import (
	"bytes"
	"encoding/json"
	"errors"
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
	mux.HandleFunc("GET /api/programas/{p}/corridas/{r}", s.getRun)
	mux.HandleFunc("GET /api/programas/{p}/corridas/{r}/casos/{id}", s.caseFiles)
	mux.HandleFunc("POST /api/programas/{p}/corridas/{r}/aprobacion", s.approve)
	mux.HandleFunc("GET /api/programas/{p}/corridas/{r}/reporte.html", s.reportHTML)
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
		"usuario_por_header": s.UserHeader != "", "raiz": s.Engine.Store.Root, "adabas": s.Engine.Cfg.Adabas.Mode,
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
		sum := programSummary{Name: n, Kind: p.Analysis.Kind, Cases: len(p.Cases), Warnings: len(p.Analysis.Warnings)}
		for _, c := range p.Cases {
			if c.Pending != "" {
				sum.Pending++
			}
		}
		if b, err := s.Engine.Baseline(n); err == nil {
			sum.Baseline = len(b)
		}
		if runs, _ := s.Engine.Runs(n); len(runs) > 0 {
			sum.LastRun = &runs[0]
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
}

func (s *Server) programDetail(p *engine.Program) programDetail {
	d := programDetail{Program: p}
	d.Runs, _ = s.Engine.Runs(p.Name)
	d.Baseline, _ = s.Engine.Baseline(p.Name)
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
	}
	_ = json.NewDecoder(io.LimitReader(r.Body, 64<<10)).Decode(&body)
	if body.Adabas != "" && !slices.Contains(engine.AdabasModes, body.Adabas) {
		fail(w, http.StatusBadRequest, "adabas tiene que ser simulado o real")
		return
	}
	run, err := s.Engine.RunCasesWith(r.Context(), p.Name, body.Cases, engine.RunOptions{Adabas: body.Adabas})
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

func (s *Server) reportHTML(w http.ResponseWriter, r *http.Request) {
	prog, id := strings.ToUpper(r.PathValue("p")), r.PathValue("r")
	if !store.ValidName(id) {
		fail(w, http.StatusBadRequest, "corrida inválida")
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if r.URL.Query().Get("descargar") != "" {
		w.Header().Set("Content-Disposition", `attachment; filename="`+prog+"-"+id+`.html"`)
	}
	if err := report.HTML(w, s.Engine, prog, id); err != nil {
		slog.Error("reporte", "err", err)
		fail(w, http.StatusNotFound, "no se pudo generar el reporte")
	}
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
		if !strings.HasSuffix(r.URL.Path, "reporte.html") {
			w.Header().Set("X-Frame-Options", "SAMEORIGIN")
		}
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
