package api

import (
	"bytes"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"natural-testlab/internal/doc"
	"natural-testlab/internal/engine"
	"natural-testlab/internal/report"
)

// ---------- documentos: análisis y funcional, en Markdown, Word o HTML imprimible ----------

// document arma el handler de un documento del programa en un formato (md, docx, html).
func (s *Server) document(kind, format string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		p, ok := s.load(w, r)
		if !ok {
			return
		}
		var md bytes.Buffer
		var err error
		switch kind {
		case "analisis":
			err = report.AnalysisMarkdown(&md, p.Analysis, s.Engine.Now())
		default:
			u, _ := s.Engine.Usages(p.Name)
			err = report.FunctionalMarkdown(&md, p, u, s.Engine.Now())
		}
		if err == nil {
			err = writeDocument(w, md.String(), p.Name+"-"+kind, format, s.Engine.Now())
		}
		if err != nil {
			slog.Error("documento", "tipo", kind, "err", err)
			fail(w, http.StatusInternalServerError, "no se pudo generar el documento")
		}
	}
}

func writeDocument(w http.ResponseWriter, md, name, format string, now time.Time) error {
	switch format {
	case "docx":
		var b bytes.Buffer
		if err := doc.DOCX(&b, md, now); err != nil {
			return err
		}
		w.Header().Set("Content-Type", "application/vnd.openxmlformats-officedocument.wordprocessingml.document")
		w.Header().Set("Content-Disposition", `attachment; filename="`+name+`.docx"`)
		_, err := w.Write(b.Bytes())
		return err
	case "html":
		var b bytes.Buffer
		if err := doc.HTML(&b, md); err != nil {
			return err
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		// la página no trae scripts propios salvo el botón de imprimir
		w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; script-src 'unsafe-inline'")
		_, err := w.Write(b.Bytes())
		return err
	default:
		w.Header().Set("Content-Type", "text/markdown; charset=utf-8")
		w.Header().Set("Content-Disposition", `attachment; filename="`+name+`.md"`)
		_, err := io.WriteString(w, md)
		return err
	}
}

// ---------- biblioteca: una aplicación entera ----------

// maxLibraryUpload: una tanda de la carga de una biblioteca (el front la parte en tandas).
const maxLibraryUpload = 64 << 20

func (s *Server) importLibrary(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxLibraryUpload)
	if err := r.ParseMultipartForm(maxLibraryUpload); err != nil {
		fail(w, http.StatusBadRequest, "subí los archivos como multipart (campo 'archivos'), hasta 64 MB por tanda")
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
		// el front manda la ruta relativa de la carpeta; solo importa el nombre
		files[fh.Filename] = b
	}
	if len(files) == 0 {
		fail(w, http.StatusBadRequest, "no llegó ningún archivo")
		return
	}
	res, err := s.Engine.ImportLibrary(files)
	if err != nil {
		fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	reply(w, res)
}

// ---------- vista del sistema ----------

func (s *Server) system(w http.ResponseWriter, _ *http.Request) {
	sum, err := s.Engine.System()
	if err != nil {
		fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	reply(w, sum)
}

func (s *Server) search(w http.ResponseWriter, r *http.Request) {
	hits, err := s.Engine.Search(r.URL.Query().Get("q"))
	if err != nil {
		fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	reply(w, hits)
}

func (s *Server) usages(w http.ResponseWriter, r *http.Request) {
	u, err := s.Engine.Usages(strings.ToUpper(r.PathValue("p")))
	if err != nil {
		fail(w, http.StatusInternalServerError, err.Error())
		return
	}
	reply(w, u)
}

// ---------- hallazgos descartados ----------

func (s *Server) dismiss(w http.ResponseWriter, r *http.Request) {
	var body struct {
		By     string `json:"por"`
		Reason string `json:"motivo"`
	}
	if r.Method == http.MethodPost {
		if err := json.NewDecoder(io.LimitReader(r.Body, 16<<10)).Decode(&body); err != nil {
			fail(w, http.StatusBadRequest, "JSON inválido")
			return
		}
		if s.UserHeader != "" {
			body.By = r.Header.Get(s.UserHeader)
		}
		if strings.TrimSpace(body.By) == "" {
			fail(w, http.StatusBadRequest, "falta quién lo descarta")
			return
		}
	}
	p, err := s.Engine.DismissFinding(strings.ToUpper(r.PathValue("p")), strings.ToLower(r.PathValue("clave")), strings.TrimSpace(body.By), strings.TrimSpace(body.Reason))
	if err != nil {
		fail(w, http.StatusBadRequest, err.Error())
		return
	}
	reply(w, s.programDetail(p))
}

// ---------- varios programas a la vez ----------

func (s *Server) runMany(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Programs []string `json:"programas"`
		All      bool     `json:"todos"`
		Parallel int      `json:"paralelo"`
		Adabas   string   `json:"adabas"`
		Host     bool     `json:"confirmar_host"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&body); err != nil {
		fail(w, http.StatusBadRequest, "JSON inválido")
		return
	}
	if body.Adabas != "" && body.Adabas != "simulado" && body.Adabas != "real" {
		fail(w, http.StatusBadRequest, "adabas tiene que ser simulado o real")
		return
	}
	progs := body.Programs
	if body.All {
		all, err := s.Engine.ProgramNames()
		if err != nil {
			fail(w, http.StatusInternalServerError, err.Error())
			return
		}
		progs = all
	}
	rs, err := s.Engine.RunMany(r.Context(), progs, engine.RunOptions{Adabas: body.Adabas, HostConfirmed: body.Host}, body.Parallel, nil)
	if err != nil {
		fail(w, http.StatusBadRequest, err.Error())
		return
	}
	tot, by := engine.BatchTotals(rs)
	reply(w, map[string]any{"programas": rs, "casos": tot, "por_estado": by, "codigo": engine.WorstStatus(rs)})
}
