package api

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"natural-testlab/internal/engine"
	"natural-testlab/internal/runner"
)

func newServer(t *testing.T, userHeader string) http.Handler {
	t.Helper()
	root := t.TempDir()
	sim := filepath.Join(t.TempDir(), "ntl-sim")
	if runtime.GOOS == "windows" {
		sim += ".exe"
	}
	if out, err := exec.Command("go", "build", "-o", sim, "../../cmd/ntl-sim").CombinedOutput(); err != nil {
		t.Fatalf("no se pudo compilar el simulador: %v\n%s", err, out)
	}
	cfg := runner.DefaultConfig()
	cfg.Command = runner.CommandConfig{Args: []string{sim, "{programa}"}, TimeoutSec: 30}
	b, _ := json.Marshal(cfg)
	if err := os.WriteFile(filepath.Join(root, "ntl.json"), b, 0o644); err != nil {
		t.Fatal(err)
	}
	e, err := engine.Open(root)
	if err != nil {
		t.Fatal(err)
	}
	return (&Server{Engine: e, UserHeader: userHeader}).Handler("")
}

func do(t *testing.T, h http.Handler, method, url string, body any, hdr map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	var r *http.Request
	switch b := body.(type) {
	case nil:
		r = httptest.NewRequest(method, url, nil)
	default:
		j, _ := json.Marshal(b)
		r = httptest.NewRequest(method, url, bytes.NewReader(j))
		r.Header.Set("Content-Type", "application/json")
	}
	for k, v := range hdr {
		r.Header.Set(k, v)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func upload(t *testing.T, h http.Handler, names ...string) *httptest.ResponseRecorder {
	t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	for _, n := range names {
		b, err := os.ReadFile(filepath.Join("../../../ejemplos/fuentes", n))
		if err != nil {
			t.Fatal(err)
		}
		fw, _ := mw.CreateFormFile("archivos", n)
		fw.Write(b)
	}
	mw.Close()
	r := httptest.NewRequest("POST", "/api/programas", &buf)
	r.Header.Set("Content-Type", mw.FormDataContentType())
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func TestCycle(t *testing.T) {
	h := newServer(t, "")
	if w := upload(t, h, "CTAS0020.NSP", "CTAS020L.NSL"); w.Code != 200 {
		t.Fatalf("importar: %d %s", w.Code, w.Body)
	}

	w := do(t, h, "POST", "/api/programas/CTAS0020/corridas", map[string]any{}, nil)
	if w.Code != 200 {
		t.Fatalf("corrida: %d %s", w.Code, w.Body)
	}
	var run engine.Run
	json.Unmarshal(w.Body.Bytes(), &run)
	if run.Summary.New == 0 || run.Summary.New != run.Summary.Total {
		t.Fatalf("la primera corrida debería tener todos los casos nuevos: %+v", run.Summary)
	}
	url := "/api/programas/CTAS0020/corridas/" + run.ID

	if w := do(t, h, "POST", url+"/aprobacion", map[string]any{"decision": "rechazado", "por": "Ana"}, nil); w.Code != 400 {
		t.Fatalf("rechazar sin comentario debería fallar: %d", w.Code)
	}
	if w := do(t, h, "POST", url+"/aprobacion", map[string]any{"decision": "aprobado", "por": "Ana"}, nil); w.Code != 200 {
		t.Fatalf("aprobar: %d %s", w.Code, w.Body)
	}
	if w := do(t, h, "GET", url+"/casos/C02", nil, nil); w.Code != 200 || !strings.Contains(w.Body.String(), "#IMPORTE") {
		t.Fatalf("archivos del caso: %d %s", w.Code, w.Body)
	}
	if w := do(t, h, "GET", url+"/reporte.html", nil, nil); w.Code == 200 {
		t.Fatalf("ya no hay reporte HTML")
	}
	if w := do(t, h, "GET", url+"/reporte.md", nil, nil); w.Code != 200 || !strings.Contains(w.Body.String(), "## Cobertura") || strings.Contains(w.Body.String(), "Conformidad") {
		t.Fatalf("reporte: %d %s", w.Code, w.Body)
	}
	// el reporte de la corrida trae el análisis del programa
	if w := do(t, h, "GET", url+"/reporte.md", nil, nil); !strings.Contains(w.Body.String(), "Qué hace el programa:") ||
		!strings.Contains(w.Body.String(), "### Revisión del código") || !strings.Contains(w.Body.String(), "la rama NONE") {
		t.Fatalf("reporte sin el análisis del programa:\n%s", w.Body)
	}
	// y el análisis solo, sin corridas
	if w := do(t, h, "GET", "/api/programas/CTAS0020/analisis.md", nil, nil); w.Code != 200 ||
		!strings.Contains(w.Body.String(), "# Análisis de CTAS0020") || !strings.Contains(w.Body.String(), "## Relaciones") || !strings.Contains(w.Body.String(), "RECHAZAR") {
		t.Fatalf("análisis: %d %s", w.Code, w.Body)
	}
	if w := do(t, h, "GET", "/api/programas/NOEXISTE/analisis.md", nil, nil); w.Code != 404 {
		t.Fatalf("análisis de un programa que no existe: %d", w.Code)
	}
	// el documento funcional: reglas en lenguaje funcional, casos de uso, escenarios y plantilla
	if w := do(t, h, "GET", "/api/programas/CTAS0020/funcional.md", nil, nil); w.Code != 200 {
		t.Fatalf("funcional: %d %s", w.Code, w.Body)
	} else {
		body := w.Body.String()
		for _, want := range []string{
			"# Documento funcional — CTAS0020",
			"Si `#CUENTA` está en blanco → carga «CUENTA EN BLANCO» en `#R-MOTIVO`; ejecuta la rutina `RECHAZAR` (que graba un registro en el work file 3); deja este registro y sigue con el próximo.",
			"`#TIPO` no es «D» ni «C»",
			"**termina el programa con código de retorno 8**",
			"### CU-01",
			"**FA-1** (R1",
			"## 9. Escenarios de aceptación",
			"| «IMPORTE NO POSITIVO» | campo `#R-MOTIVO` | R3 |",
			"## 12. Pedido de cambio",
		} {
			if !strings.Contains(body, want) {
				t.Fatalf("al documento funcional le falta %q:\n%s", want, body)
			}
		}
	}
	if w := do(t, h, "GET", "/api/programas/NOEXISTE/funcional.md", nil, nil); w.Code != 404 {
		t.Fatalf("funcional de un programa que no existe: %d", w.Code)
	}
	if w := do(t, h, "GET", url+"/paquete.zip", nil, nil); w.Code != 200 {
		t.Fatalf("zip: %d", w.Code)
	} else {
		zr, err := zip.NewReader(bytes.NewReader(w.Body.Bytes()), int64(w.Body.Len()))
		if err != nil {
			t.Fatal(err)
		}
		var csvs, md int
		for _, f := range zr.File {
			if strings.HasSuffix(f.Name, ".html") || strings.HasSuffix(f.Name, ".json") {
				t.Errorf("el zip solo lleva el .md y las entradas y salidas: %s", f.Name)
			}
			if strings.HasSuffix(f.Name, ".csv") {
				csvs++
			}
			if strings.HasSuffix(f.Name, "/reporte.md") {
				rc, _ := f.Open()
				b, _ := io.ReadAll(rc)
				rc.Close()
				if strings.Contains(string(b), "[CSV](") {
					md++
				}
			}
		}
		if csvs == 0 || md != 1 {
			t.Fatalf("el paquete debería tener los CSV de evidencia (%d) y el reporte.md con links (%d)", csvs, md)
		}
	}
	if w := do(t, h, "GET", url+"/reporte.md", nil, nil); w.Code != 200 || !strings.Contains(w.Body.String(), "## Resumen de casos") {
		t.Fatalf("reporte md: %d\n%s", w.Code, w.Body.String())
	}
	if w := do(t, h, "GET", url+"/paquete.zip", nil, nil); w.Code != 200 || w.Body.Len() == 0 {
		t.Fatalf("zip: %d", w.Code)
	}

	// Segunda corrida: todo igual a la línea base.
	w = do(t, h, "POST", "/api/programas/CTAS0020/corridas", map[string]any{}, nil)
	json.Unmarshal(w.Body.Bytes(), &run)
	if run.Summary.Passed != run.Summary.Total {
		t.Fatalf("la segunda corrida debería pasar entera: %+v", run.Summary)
	}

	// Caso manual nuevo: queda como M.., sin línea base.
	c := map[string]any{"titulo": "Dos débitos", "que_prueba": "x", "tipo": "lote", "esperado": map[string]any{},
		"work_files": map[string]any{"1": []map[string]string{{"#CUENTA": "1", "#TIPO": "D", "#IMPORTE": "5", "#FECHA": "20261201"}}}}
	w = do(t, h, "POST", "/api/programas/CTAS0020/casos", c, nil)
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"id":"M`) {
		t.Fatalf("caso manual: %d %s", w.Code, w.Body)
	}
}

func TestUserHeader(t *testing.T) {
	h := newServer(t, "X-Usuario")
	upload(t, h, "CTAS0020.NSP", "CTAS020L.NSL")
	w := do(t, h, "POST", "/api/programas/CTAS0020/corridas", map[string]any{"casos": []string{"C01"}}, nil)
	var run engine.Run
	json.Unmarshal(w.Body.Bytes(), &run)
	url := "/api/programas/CTAS0020/corridas/" + run.ID + "/aprobacion"
	if w := do(t, h, "POST", url, map[string]any{"decision": "aprobado", "por": "Otro"}, nil); w.Code != 401 {
		t.Fatalf("sin header debería rechazar: %d", w.Code)
	}
	w = do(t, h, "POST", url, map[string]any{"decision": "aprobado", "por": "Otro"}, map[string]string{"X-Usuario": "ana@empresa"})
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"por":"ana@empresa"`) {
		t.Fatalf("la identidad tiene que salir del header: %d %s", w.Code, w.Body)
	}
}

func TestBadNames(t *testing.T) {
	h := newServer(t, "")
	if w := do(t, h, "GET", "/api/programas/..%2F..%2Fetc", nil, nil); w.Code == 200 {
		t.Fatalf("nombre inválido aceptado")
	}
	if w := do(t, h, "GET", "/api/programas/NOEXISTE/corridas/..%2Fx/reporte.md", nil, nil); w.Code == 200 {
		t.Fatalf("corrida inválida aceptada")
	}
}

func TestEstadoParaPases(t *testing.T) {
	h := newServer(t, "")
	if w := upload(t, h, "CTAS0020.NSP", "CTAS020L.NSL"); w.Code != 200 {
		t.Fatalf("importar: %d %s", w.Code, w.Body)
	}
	estado := func() map[string]map[string]any {
		w := do(t, h, "GET", "/api/estado?programas=ctas0020,NOEXISTE", nil, nil)
		if w.Code != 200 {
			t.Fatalf("estado: %d %s", w.Code, w.Body)
		}
		var body struct{ Programas []map[string]any }
		json.Unmarshal(w.Body.Bytes(), &body)
		out := map[string]map[string]any{}
		for _, p := range body.Programas {
			out[p["programa"].(string)] = p
		}
		return out
	}
	st := estado()
	if st["CTAS0020"]["ok"] != false || st["NOEXISTE"]["existe"] != false {
		t.Fatalf("sin corridas no está OK: %v", st)
	}
	w := do(t, h, "POST", "/api/programas/CTAS0020/corridas", map[string]any{}, nil)
	var run engine.Run
	json.Unmarshal(w.Body.Bytes(), &run)
	if st := estado(); st["CTAS0020"]["ok"] != false || !strings.Contains(st["CTAS0020"]["motivo"].(string), "sin línea base") {
		t.Fatalf("casos nuevos: %v", st["CTAS0020"])
	}
	do(t, h, "POST", "/api/programas/CTAS0020/corridas/"+run.ID+"/aprobacion", map[string]any{"decision": "aprobado", "por": "Ana"}, nil)
	do(t, h, "POST", "/api/programas/CTAS0020/corridas", map[string]any{}, nil)
	if st := estado(); st["CTAS0020"]["ok"] != true {
		t.Fatalf("con línea base y sin fallas está OK: %v", st["CTAS0020"])
	}
}

func TestBibliotecaYSistema(t *testing.T) {
	h := newServer(t, "")
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	add := func(name string, b []byte) {
		fw, _ := mw.CreateFormFile("archivos", name)
		fw.Write(b)
	}
	for _, n := range []string{"CTAS0020.NSP", "CTAS020L.NSL", "CLIM0100.NSP"} {
		b, err := os.ReadFile(filepath.Join("../../../ejemplos/fuentes", n))
		if err != nil {
			t.Fatal(err)
		}
		add("app/"+n, b)
	}
	add("app/jcl/CTASJOB.JCL", []byte("//CTASJOB  JOB CLASS=A\n//PASO10   EXEC PGM=NATBATCH\n//CMWKF01  DD DSN=CTAS.MOVIM.DIA,DISP=SHR\n//CMSYNIN  DD *\nLOGON CTAS\nCTAS0020\nFIN\n/*\n"))
	add("app/LEEME.TXT", []byte("x"))
	mw.Close()
	r := httptest.NewRequest("POST", "/api/biblioteca", &buf)
	r.Header.Set("Content-Type", mw.FormDataContentType())
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	var res engine.LibraryResult
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &res) != nil {
		t.Fatalf("biblioteca: %d %s", w.Code, w.Body)
	}
	if len(res.Programs) != 2 || res.Objects != 1 || res.JCL != 1 || res.Ignored != 1 {
		t.Fatalf("resultado de la carga: %+v", res)
	}

	w = do(t, h, "GET", "/api/sistema", nil, nil)
	var sum engine.SystemSummary
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &sum) != nil || sum.Programs != 2 || sum.WithJobs != 1 {
		t.Fatalf("sistema: %d %s", w.Code, w.Body)
	}
	if w := do(t, h, "GET", "/api/sistema/buscar?q=CTAS020L", nil, nil); w.Code != 200 || !strings.Contains(w.Body.String(), `"programa":"CTAS0020"`) {
		t.Fatalf("buscar: %d %s", w.Code, w.Body)
	}
	if w := do(t, h, "GET", "/api/programas/CTAS0020/usos", nil, nil); w.Code != 200 || !strings.Contains(w.Body.String(), `"CTASJOB"`) {
		t.Fatalf("usos: %d %s", w.Code, w.Body)
	}

	for _, kind := range []string{"analisis", "funcional"} {
		w := do(t, h, "GET", "/api/programas/CTAS0020/"+kind+".docx", nil, nil)
		if w.Code != 200 || !strings.Contains(w.Header().Get("Content-Disposition"), "CTAS0020-"+kind+".docx") {
			t.Fatalf("%s.docx: %d", kind, w.Code)
		}
		if _, err := zip.NewReader(bytes.NewReader(w.Body.Bytes()), int64(w.Body.Len())); err != nil {
			t.Fatalf("%s.docx no es un zip: %v", kind, err)
		}
		w = do(t, h, "GET", "/api/programas/CTAS0020/"+kind+".html", nil, nil)
		if w.Code != 200 || !strings.Contains(w.Body.String(), "<h1") {
			t.Fatalf("%s.html: %d", kind, w.Code)
		}
	}
	if w := do(t, h, "GET", "/api/programas/CTAS0020/funcional.md", nil, nil); !strings.Contains(w.Body.String(), "CTASJOB") {
		t.Fatalf("el funcional debería decir en qué job corre:\n%s", w.Body)
	}

	// Descartar un hallazgo y restaurarlo.
	var det struct {
		Analysis struct {
			Review struct {
				Findings []struct {
					Key       string          `json:"clave"`
					Dismissed json.RawMessage `json:"descartado"`
				} `json:"hallazgos"`
			} `json:"revision"`
		} `json:"analisis"`
	}
	json.Unmarshal(do(t, h, "GET", "/api/programas/CTAS0020", nil, nil).Body.Bytes(), &det)
	fs := det.Analysis.Review.Findings
	if len(fs) == 0 || fs[0].Key == "" {
		t.Skipf("CTAS0020 no tiene hallazgos para descartar")
	}
	url := "/api/programas/CTAS0020/hallazgos/" + fs[0].Key + "/descarte"
	if w := do(t, h, "POST", url, map[string]string{"motivo": "x"}, nil); w.Code != 400 {
		t.Fatalf("descartar sin quién: %d", w.Code)
	}
	if w := do(t, h, "POST", url, map[string]string{"por": "Ana", "motivo": "es a propósito"}, nil); w.Code != 200 || !strings.Contains(w.Body.String(), `"motivo":"es a propósito"`) {
		t.Fatalf("descartar: %d %s", w.Code, w.Body)
	}
	if w := do(t, h, "DELETE", url, nil, nil); w.Code != 200 || strings.Contains(w.Body.String(), `"descartado"`) {
		t.Fatalf("restaurar: %d", w.Code)
	}
	if w := do(t, h, "POST", "/api/programas/CTAS0020/hallazgos/no..valida/descarte", map[string]string{"por": "Ana"}, nil); w.Code != 400 {
		t.Fatalf("clave inválida: %d", w.Code)
	}
}

func TestCorrerVarios(t *testing.T) {
	h := newServer(t, "")
	if w := upload(t, h, "CTAS0020.NSP", "CTAS020L.NSL"); w.Code != 200 {
		t.Fatalf("upload: %d %s", w.Code, w.Body)
	}
	if w := upload(t, h, "CLIM0100.NSP"); w.Code != 200 {
		t.Fatalf("upload: %d %s", w.Code, w.Body)
	}
	var res struct {
		Programs []engine.BatchResult `json:"programas"`
		Code     int                  `json:"codigo"`
		ByStatus map[string]int       `json:"por_estado"`
	}
	w := do(t, h, "POST", "/api/corridas", map[string]any{"todos": true, "paralelo": 2}, nil)
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &res) != nil || len(res.Programs) != 2 || res.Code != 3 || res.ByStatus["nuevo"] != 2 {
		t.Fatalf("todos: %d %s", w.Code, w.Body)
	}
	w = do(t, h, "POST", "/api/corridas", map[string]any{"programas": []string{"CLIM0100", "NOEXISTE"}}, nil)
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &res) != nil || res.Code != 2 || res.Programs[1].Error == "" {
		t.Fatalf("con uno que no existe: %d %s", w.Code, w.Body)
	}
	if w := do(t, h, "POST", "/api/corridas", map[string]any{"programas": []string{}}, nil); w.Code != 400 {
		t.Fatalf("sin programas: %d", w.Code)
	}
	if w := do(t, h, "POST", "/api/corridas", map[string]any{"programas": []string{"CLIM0100"}, "adabas": "x"}, nil); w.Code != 400 {
		t.Fatalf("adabas inválido: %d", w.Code)
	}
}
