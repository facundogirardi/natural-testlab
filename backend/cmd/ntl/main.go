// ntl es la línea de comandos de natural-testlab.
//
//	ntl analizar FUENTE [-I carpeta] [-json]   analiza un programa y muestra los casos que generaría
//	ntl importar FUENTE [DATA-AREAS...]        lo carga en la raíz de trabajo con sus casos
//	ntl probar PROGRAMA [-casos ...] [-adabas simulado|real]  ejecuta y compara con la línea base
//	ntl aprobar PROGRAMA CORRIDA -por NOMBRE   aprueba la corrida (pasa a ser la línea base)
//	ntl reporte PROGRAMA CORRIDA [-o archivo]  genera el reporte Markdown (o .html, .zip)
//	ntl preparar PROGRAMA -o CARPETA          arma entradas EBCDIC y JCL para el host, sin enviar nada
//	ntl servir                                 levanta la interfaz web
//
// La raíz de trabajo es NTL_RAIZ (por defecto ./pruebas). Códigos de salida de "probar":
// 0 todo pasó, 1 algún caso falló o dio error, 3 hay casos nuevos pendientes de aprobación.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"natural-testlab/internal/api"
	"natural-testlab/internal/casegen"
	"natural-testlab/internal/engine"
	"natural-testlab/internal/natural"
	"natural-testlab/internal/report"
)

const usage = `ntl - pruebas de programas Natural/Adabas

Uso:
  ntl analizar FUENTE [-I carpeta] [-json]    analiza y muestra los casos que generaría
  ntl importar FUENTE [DATA-AREAS...]         carga el programa y genera sus casos
  ntl probar PROGRAMA [-casos C01,C02] [-adabas simulado|real]
                                              ejecuta los casos y compara con la línea base
  ntl aprobar PROGRAMA CORRIDA -por NOMBRE [-comentario TEXTO] [-rechazar] [-casos C01,C02]
  ntl reporte PROGRAMA CORRIDA [-o archivo.md|archivo.html|archivo.zip]
  ntl preparar PROGRAMA -o CARPETA [-casos C01,C02] [-hlq HLQ]
                                              arma entradas EBCDIC y JCL para el host, sin enviar nada
  ntl servir                                  interfaz web (http://127.0.0.1:8080)

Raíz de trabajo: NTL_RAIZ (por defecto ./pruebas). La configuración está en <raíz>/ntl.json.
Códigos de salida de "probar": 0 todo pasó · 1 falló algún caso · 3 hay casos nuevos para aprobar.
`

func main() {
	code, err := run(os.Args[1:])
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
	}
	os.Exit(code)
}

func root() string {
	if r := os.Getenv("NTL_RAIZ"); r != "" {
		return r
	}
	return "pruebas"
}

func run(args []string) (int, error) {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" || args[0] == "ayuda" {
		fmt.Print(usage)
		return 0, nil
	}
	cmd, rest := args[0], args[1:]
	switch cmd {
	case "analizar":
		return analizar(rest)
	case "servir":
		return servir()
	}
	e, err := engine.Open(root())
	if err != nil {
		return 2, err
	}
	switch cmd {
	case "importar":
		return importar(e, rest)
	case "probar":
		return probar(e, rest)
	case "aprobar":
		return aprobar(e, rest)
	case "reporte":
		return reporte(e, rest)
	case "preparar":
		return preparar(e, rest)
	}
	return 2, fmt.Errorf("comando desconocido %q\n\n%s", cmd, usage)
}

// parse permite opciones antes o después de los argumentos.
func parse(fs *flag.FlagSet, args []string, boolFlags ...string) ([]string, error) {
	isBool := map[string]bool{}
	for _, b := range boolFlags {
		isBool[b] = true
	}
	var flags, pos []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		if strings.HasPrefix(a, "-") && len(a) > 1 {
			flags = append(flags, a)
			name := strings.TrimLeft(a, "-")
			if !strings.Contains(a, "=") && !isBool[name] && i+1 < len(args) {
				i++
				flags = append(flags, args[i])
			}
			continue
		}
		pos = append(pos, a)
	}
	return pos, fs.Parse(flags)
}

func analizar(args []string) (int, error) {
	fs := flag.NewFlagSet("analizar", flag.ContinueOnError)
	inc := fs.String("I", "", "carpeta de las data areas")
	asJSON := fs.Bool("json", false, "salida JSON")
	pos, err := parse(fs, args, "json")
	if err != nil || len(pos) != 1 {
		return 2, fmt.Errorf("uso: ntl analizar FUENTE [-I carpeta] [-json]")
	}
	src, err := os.ReadFile(pos[0])
	if err != nil {
		return 2, err
	}
	dir := *inc
	if dir == "" {
		dir = filepath.Dir(pos[0])
	}
	a := natural.Analyze(pos[0], string(src), func(area string) string {
		for _, ext := range []string{".NSL", ".NSA", ".NSG", ".nsl", ".nsa", ".nsg"} {
			if b, err := os.ReadFile(filepath.Join(dir, area+ext)); err == nil {
				return string(b)
			}
		}
		return ""
	})
	cases := casegen.Generate(a)
	if *asJSON {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		return 0, enc.Encode(map[string]any{"analisis": a, "casos": cases})
	}
	fmt.Printf("%s · %s (%s)\n", a.Program, a.Kind, a.KindReason)
	for _, wf := range a.WorkFilesIn {
		fmt.Printf("  entrada  work file %d  LRECL %-4d %s\n", wf.Number, wf.Bytes, strings.Join(wf.Fields, ", "))
	}
	for _, sc := range a.Screens {
		fmt.Printf("  pantalla %-14s %s\n", sc.Map, strings.Join(sc.Fields, ", "))
	}
	for _, wf := range a.WorkFilesOut {
		fmt.Printf("  salida   work file %d  LRECL %-4d %s\n", wf.Number, wf.Bytes, strings.Join(wf.Fields, ", "))
	}
	for _, d := range a.Adabas {
		fmt.Printf("  adabas   %-9s %s %s %s (línea %d)\n", d.Statement, d.DDM, d.Descriptor, d.Value, d.Line)
	}
	fmt.Printf("\nReglas (%d):\n", len(a.Rules))
	for _, r := range a.Rules {
		fmt.Printf("  %-4s línea %-4d [%s] %s\n", r.ID, r.Line, r.Source, r.Text)
		for _, e := range r.Effects {
			fmt.Printf("         → %s\n", strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(e), "→")))
		}
	}
	fmt.Printf("\nCasos (%d):\n", len(cases))
	for _, c := range cases {
		extra := ""
		if c.Pending != "" {
			extra = "  [PENDIENTE: " + c.Pending + "]"
		}
		fmt.Printf("  %s %-12s %s%s\n", c.ID, c.Kind, c.Title, extra)
	}
	for _, w := range a.Warnings {
		fmt.Println("⚠", w)
	}
	return 0, nil
}

func importar(e *engine.Engine, args []string) (int, error) {
	if len(args) == 0 {
		return 2, errors.New("uso: ntl importar FUENTE [DATA-AREAS...]")
	}
	files := map[string][]byte{}
	for _, a := range args {
		b, err := os.ReadFile(a)
		if err != nil {
			return 2, err
		}
		files[filepath.Base(a)] = b
	}
	p, err := e.Import(files)
	if err != nil {
		return 2, err
	}
	fmt.Printf("%s importado: %s, %d casos, %d reglas.\n", p.Name, p.Analysis.Kind, len(p.Cases), len(p.Analysis.Rules))
	for _, w := range p.Analysis.Warnings {
		fmt.Println("⚠", w)
	}
	return 0, nil
}

func probar(e *engine.Engine, args []string) (int, error) {
	fs := flag.NewFlagSet("probar", flag.ContinueOnError)
	casos := fs.String("casos", "", "casos a ejecutar")
	adabas := fs.String("adabas", "", "simulado | real: si los STORE/UPDATE/DELETE graban en Adabas (por defecto, adabas.modo de ntl.json)")
	pos, err := parse(fs, args)
	if err != nil || len(pos) != 1 {
		return 2, errors.New("uso: ntl probar PROGRAMA [-casos C01,C02] [-adabas simulado|real]")
	}
	var ids []string
	if *casos != "" {
		ids = strings.Split(*casos, ",")
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	r, err := e.RunCasesWith(ctx, strings.ToUpper(pos[0]), ids, engine.RunOptions{Adabas: *adabas})
	if err != nil {
		return 2, err
	}
	fmt.Printf("Corrida %s · %s · %d casos\n", r.ID, r.Runner, r.Summary.Total)
	switch r.Adabas {
	case "real":
		fmt.Println("⚠ Adabas: REAL. Los STORE/UPDATE/DELETE grabaron en la base.")
	case "simulado":
		fmt.Println("Adabas: simulado (no se grabó nada; ver la salida «Adabas SIMULADO»).")
	}
	fmt.Println()
	for _, c := range r.Results {
		fmt.Printf("  %-8s %s  %s\n", c.Status, c.CaseID, c.Title)
		if c.Error != "" {
			fmt.Printf("           %s\n", c.Error)
		}
		for _, ch := range c.Checks {
			if !ch.OK {
				if ch.Detail != "" {
					fmt.Printf("           ✖ %s (%s)\n", ch.What, ch.Detail)
				} else {
					fmt.Printf("           ✖ %s\n", ch.What)
				}
			}
		}
		for _, d := range c.Diffs {
			if !d.Equal {
				fmt.Printf("           ✖ %s distinto de la línea base\n", d.What)
			}
		}
	}
	s := r.Summary
	fmt.Printf("\nPasaron %d · fallaron %d · error %d · nuevos %d · omitidos %d\n", s.Passed, s.Failed, s.Errors, s.New, s.Skipped)
	fmt.Printf("Reporte: ntl reporte %s %s -o %s-%s.md\n", r.Program, r.ID, r.Program, r.ID)
	switch {
	case s.Failed > 0 || s.Errors > 0:
		return 1, nil
	case s.New > 0:
		fmt.Printf("Hay casos nuevos: revisalos y aprobalos con  ntl aprobar %s %s -por \"Nombre\"\n", r.Program, r.ID)
		return 3, nil
	}
	return 0, nil
}

func aprobar(e *engine.Engine, args []string) (int, error) {
	fs := flag.NewFlagSet("aprobar", flag.ContinueOnError)
	by := fs.String("por", "", "quién aprueba")
	comment := fs.String("comentario", "", "comentario")
	reject := fs.Bool("rechazar", false, "rechazar en vez de aprobar")
	casos := fs.String("casos", "", "casos (por defecto todos)")
	pos, err := parse(fs, args, "rechazar")
	if err != nil || len(pos) != 2 {
		return 2, errors.New("uso: ntl aprobar PROGRAMA CORRIDA -por NOMBRE [-comentario TEXTO] [-rechazar]")
	}
	decision := "aprobado"
	if *reject {
		decision = "rechazado"
	}
	var ids []string
	if *casos != "" {
		ids = strings.Split(*casos, ",")
	}
	r, err := e.Approve(strings.ToUpper(pos[0]), pos[1], decision, *by, *comment, ids)
	if err != nil {
		return 2, err
	}
	last := r.Approvals[len(r.Approvals)-1]
	fmt.Printf("Corrida %s %s por %s (%d casos).\n", r.ID, last.Decision, last.By, len(last.Cases))
	return 0, nil
}

func reporte(e *engine.Engine, args []string) (int, error) {
	fs := flag.NewFlagSet("reporte", flag.ContinueOnError)
	out := fs.String("o", "", "archivo de salida (.md, .html o .zip; por defecto .md)")
	pos, err := parse(fs, args)
	if err != nil || len(pos) != 2 {
		return 2, errors.New("uso: ntl reporte PROGRAMA CORRIDA [-o archivo]")
	}
	prog := strings.ToUpper(pos[0])
	w := os.Stdout
	if *out != "" {
		f, err := os.Create(*out)
		if err != nil {
			return 2, err
		}
		defer f.Close()
		w = f
	}
	switch ext := strings.ToLower(filepath.Ext(*out)); ext {
	case ".zip":
		err = report.Zip(w, e, prog, pos[1])
	case ".html", ".htm":
		err = report.HTML(w, e, prog, pos[1])
	default:
		if *out == "" {
			err = report.Markdown(w, e, prog, pos[1])
			break
		}
		// junto al .md, la carpeta de evidencia con las entradas y salidas de cada caso
		var ev []report.EvidenceFile
		if ev, err = report.Evidence(e, prog, pos[1]); err != nil {
			break
		}
		dir := strings.TrimSuffix(*out, filepath.Ext(*out)) + "-evidencia"
		if err = os.RemoveAll(dir); err != nil {
			break
		}
		if err = report.WriteEvidence(dir, ev); err != nil {
			break
		}
		err = report.MarkdownWithEvidence(w, e, prog, pos[1], filepath.Base(dir), ev)
		if err == nil {
			fmt.Printf("Evidencia: %s (%d archivos)\n", dir, len(ev))
		}
	}
	if err != nil {
		return 2, err
	}
	if *out != "" {
		fmt.Println("Reporte:", *out)
	}
	return 0, nil
}

func servir() (int, error) {
	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stdout, nil)))
	e, err := engine.Open(root())
	if err != nil {
		return 2, err
	}
	static := os.Getenv("STATIC_DIR")
	if static == "" {
		static = "../frontend/dist"
	}
	if _, err := os.Stat(static); err != nil {
		slog.Warn("no se encontró el front compilado; solo se sirve la API", "dir", static)
		static = ""
	}
	host, port := os.Getenv("HOST"), os.Getenv("PORT")
	if host == "" {
		host = "127.0.0.1" // sin login: solo local, salvo que se ponga detrás de un SSO
	}
	if port == "" {
		port = "8080"
	}
	srv := &api.Server{Engine: e, UserHeader: os.Getenv("USER_HEADER")}
	httpSrv := &http.Server{Addr: host + ":" + port, Handler: srv.Handler(static), ReadHeaderTimeout: 10 * time.Second}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go func() {
		slog.Info("natural-testlab escuchando", "addr", httpSrv.Addr, "raiz", e.Store.Root, "entorno", e.Runner.Name())
		if err := httpSrv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			slog.Error("servidor", "err", err)
			stop()
		}
	}()
	<-ctx.Done()
	sh, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return 0, httpSrv.Shutdown(sh)
}

func preparar(e *engine.Engine, args []string) (int, error) {
	fs := flag.NewFlagSet("preparar", flag.ContinueOnError)
	outDir := fs.String("o", "", "carpeta de salida")
	ids := fs.String("casos", "", "casos separados por coma (por defecto todos)")
	hlq := fs.String("hlq", "HLQ.NTL", "calificador de los datasets si zowe.hlq no está configurado")
	pos, err := parse(fs, args)
	if err != nil || len(pos) != 1 || *outDir == "" {
		return 2, errors.New("uso: ntl preparar PROGRAMA -o CARPETA [-casos C01,C02] [-hlq HLQ]")
	}
	var only []string
	if *ids != "" {
		only = strings.Split(*ids, ",")
	}
	prep, err := e.Prepare(pos[0], *outDir, only, *hlq)
	if err != nil {
		return 2, err
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%s · paquete para el host (NO se envió nada)\n\n", pos[0])
	for _, p := range prep {
		if p.Skipped != "" {
			fmt.Fprintf(&b, "%s  omitido: %s\n\n", p.CaseID, p.Skipped)
			continue
		}
		fmt.Fprintf(&b, "%s  %s\n", p.CaseID, filepath.Join(p.Dir, "entradas", "JOB.jcl"))
		switch p.Adabas {
		case "simulado":
			fmt.Fprintf(&b, "   adabas   SIMULADO: catalogá %s en la librería simulada antes del submit\n", p.Source)
		case "real":
			fmt.Fprintf(&b, "   adabas   ESCRIBE EN ADABAS DE VERDAD\n")
		}
		for _, f := range p.Inputs {
			fmt.Fprintf(&b, "   entrada  %-8s %s\n", f.DD, f.What)
		}
		for _, f := range p.Outputs {
			fmt.Fprintf(&b, "   salida   %-8s LRECL %-4d %s\n", f.DD, f.LRECL, f.What)
		}
		b.WriteString("\n")
	}
	fmt.Print(b.String())
	return 0, os.WriteFile(filepath.Join(*outDir, "LEEME.txt"), []byte(b.String()), 0o644)
}
