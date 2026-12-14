// ntl es la línea de comandos de natural-testlab.
//
//	ntl analizar FUENTE [-I carpeta] [-json] [-o analisis.md]  analiza un programa: qué hace, revisión del código y casos
//	ntl importar FUENTE [DATA-AREAS...]        lo carga en la raíz de trabajo con sus casos
//	ntl biblioteca CARPETA                     carga una biblioteca entera (programas, areas, DDMs, JCL)
//	ntl funcional PROGRAMA [-o archivo]        documento funcional en Markdown, Word o HTML
//	ntl probar PROGRAMA [-casos ...] [-adabas simulado|real]  ejecuta y compara con la línea base
//	ntl probar PROG1 PROG2 ... | -todos [-paralelo N]          varios programas a la vez
//	ntl aprobar PROGRAMA CORRIDA -por NOMBRE   fija las salidas de la corrida como línea base
//	ntl reporte PROGRAMA CORRIDA [-o archivo]  genera el reporte Markdown (o el .zip con entradas y salidas)
//	ntl preparar PROGRAMA -o CARPETA          arma entradas EBCDIC y JCL para el host, sin enviar nada
//	ntl servir                                 levanta la interfaz web
//
// La raíz de trabajo es NTL_RAIZ (por defecto ./pruebas). Códigos de salida de "probar":
// 0 todo pasó, 1 algún caso falló o dio error, 3 hay casos nuevos sin línea base.
package main

import (
	"bytes"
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
	"slices"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"

	"natural-testlab/internal/api"
	"natural-testlab/internal/casegen"
	"natural-testlab/internal/doc"
	"natural-testlab/internal/engine"
	"natural-testlab/internal/natural"
	"natural-testlab/internal/report"
	"natural-testlab/internal/runner"
)

const usage = `ntl - pruebas de programas Natural/Adabas

Uso:
  ntl analizar FUENTE [-I carpeta] [-json] [-o analisis.md|.docx|.html]
                                              analiza: qué hace, relaciones, revisión del código
                                              (variables sin uso, validaciones cruzadas...) y casos
  ntl importar FUENTE [DATA-AREAS...]         carga el programa y genera sus casos
  ntl biblioteca CARPETA                      carga todos los fuentes de la carpeta (programas, areas,
                                              mapas, DDMs y JCL) y arma el índice del sistema
  ntl probar PROGRAMA [-casos C01,C02] [-adabas simulado|real] [-confirmar]
                                              ejecuta los casos y compara con la línea base
  ntl probar PROG1 PROG2 ... | -todos | -lista archivo [-paralelo N] [-o resumen.md|.json]
                                              varios programas a la vez, con un resumen por programa
  ntl aprobar PROGRAMA CORRIDA -por NOMBRE [-casos C01,C02]
                                              fija las salidas de la corrida como línea base
  ntl reporte PROGRAMA CORRIDA [-o archivo.md|archivo.zip]
  ntl funcional PROGRAMA [-o archivo.md|.docx|.html]
                                              documento funcional: objetivo, reglas de negocio, casos de uso,
                                              escenarios de aceptación y plantilla para pedir un cambio
  ntl host verificar [-job]                   verifica la conexión con el mainframe (Zowe, perfil, STEPLIB)
                                              sin correr nada; con -job somete un IEFBR14 de prueba
  ntl preparar PROGRAMA -o CARPETA [-casos C01,C02] [-hlq HLQ]
                                              arma entradas EBCDIC y JCL para el host, sin enviar nada
  ntl precondiciones PROGRAMA [-fuente archivo.NSP] [-casos C01,C02] [-confirmar]
                                              verifica en Adabas (solo lectura) los datos que piden los casos
  ntl calibrar CARPETA [-v]                   analiza todos los fuentes de la carpeta y resume qué no reconoce
                                              (solo muestra estadísticas; no guarda ni envía nada)
  ntl servir                                  interfaz web (http://127.0.0.1:8080)

Raíz de trabajo: NTL_RAIZ (por defecto ./pruebas). La configuración está en <raíz>/ntl.json.
Códigos de salida de "probar": 0 todo pasó · 1 falló algún caso · 3 hay casos nuevos sin línea base
· 2 (con varios programas) alguno no se pudo ejecutar.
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
	case "calibrar":
		return calibrar(rest)
	case "analizar":
		return analizar(rest)
	case "servir":
		return servir()
	case "host":
		return host(rest)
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
	case "funcional":
		return funcional(e, rest)
	case "biblioteca":
		return biblioteca(e, rest)
	case "preparar":
		return preparar(e, rest)
	case "precondiciones":
		return precondiciones(e, rest)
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
	out := fs.String("o", "", "escribe el análisis completo en Markdown (qué hace, relaciones, revisión del código)")
	pos, err := parse(fs, args, "json")
	if err != nil || len(pos) != 1 {
		return 2, fmt.Errorf("uso: ntl analizar FUENTE [-I carpeta] [-json] [-o analisis.md]")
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
		for _, ext := range []string{".NSL", ".NSA", ".NSG", ".NSM", ".NSC", ".nsl", ".nsa", ".nsg", ".nsm", ".nsc"} {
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
	if *out != "" {
		var md bytes.Buffer
		if err := report.AnalysisMarkdown(&md, a, time.Now()); err != nil {
			return 2, err
		}
		if err := writeDoc(*out, md.String(), time.Now()); err != nil {
			return 2, err
		}
		fmt.Println("Análisis:", *out)
		return 0, nil
	}
	fmt.Printf("%s · %s (%s)\n", a.Program, a.Kind, a.KindReason)
	if a.Review != nil {
		fmt.Printf("\n%s\n\n", a.Review.Summary)
	}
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
	if r := a.Review; r != nil {
		if len(r.Relations) > 0 {
			fmt.Printf("\nRelaciones (%d):\n", len(r.Relations))
			for _, rel := range r.Relations {
				fmt.Printf("  %-24s %-14s %s\n", rel.Kind, rel.Name, rel.Detail)
				if rel.Note != "" {
					fmt.Printf("  %-24s %-14s ⚠ %s\n", "", "", rel.Note)
				}
			}
		}
		fmt.Printf("\nRevisión del código (%d hallazgos):\n", len(r.Findings))
		for _, f := range r.Findings {
			line := ""
			if f.Line > 0 {
				line = fmt.Sprintf("línea %d", f.Line)
			}
			fmt.Printf("  %-5s %-11s %-26s %s\n", f.Severity, line, f.Category, f.Message)
		}
		if len(r.Findings) == 0 {
			fmt.Println("  ninguno")
		}
	}
	for _, w := range a.Warnings {
		fmt.Println("⚠", w)
	}
	if a.Review != nil {
		fmt.Printf("\nEl análisis completo en Markdown: ntl analizar %s -o %s-analisis.md\n", pos[0], a.Program)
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
	if im, _ := e.Impact(p.Name); im != nil && im.NewHash == p.SourceHash {
		printImpact(im)
	}
	cv := casegen.Measure(p.Analysis, p.Cases, nil)
	fmt.Printf("Cobertura: %d%% (%d/%d reglas con caso listo, %d/%d campos sin riesgo", cv.Percent, cv.RulesCovered, cv.Rules, cv.FieldsSafe, cv.Fields)
	if len(cv.FieldsRisk) > 0 {
		fmt.Printf("; con riesgo: %s", strings.Join(cv.FieldsRisk, ", "))
	}
	fmt.Println(")")
	if len(cv.RulesInternal) > 0 {
		fmt.Printf("Sin las %d reglas internas (dependen de datos que calcula el programa): %d%%\n", len(cv.RulesInternal), cv.PercentInput)
	}
	return 0, nil
}

func printImpact(im *engine.Impact) {
	if im.Empty() {
		fmt.Println("Cambió el fuente, sin impacto en reglas, campos ni casos.")
		return
	}
	fmt.Println("Impacto del cambio de fuente:")
	for _, r := range im.RulesChanged {
		fmt.Printf("  ~ regla %s (línea %d): %s → %s\n", r.ID, r.Line, r.Before, r.After)
	}
	for _, r := range im.RulesAdded {
		fmt.Printf("  + regla %s (línea %d): %s\n", r.ID, r.Line, r.After)
	}
	for _, r := range im.RulesRemoved {
		fmt.Printf("  - regla %s: %s\n", r.ID, r.Before)
	}
	list := func(title string, xs []string) {
		if len(xs) > 0 {
			fmt.Printf("  %s:\n", title)
			for _, x := range xs {
				fmt.Println("    ", x)
			}
		}
	}
	list("campos nuevos", im.FieldsAdded)
	list("campos quitados", im.FieldsRemoved)
	list("campos modificados", im.FieldsChanged)
	list("registros modificados", im.LayoutChanged)
	list("casos nuevos", im.CasesAdded)
	list("casos quitados", im.CasesRemoved)
	list("casos manuales a revisar", im.CasesReview)
	list("⚠ líneas base que ya no corresponden (volvé a ejecutar y fijar la línea base)", im.BaselineStale)
}

func probar(e *engine.Engine, args []string) (int, error) {
	fs := flag.NewFlagSet("probar", flag.ContinueOnError)
	casos := fs.String("casos", "", "casos a ejecutar")
	adabas := fs.String("adabas", "", "simulado | real: si los STORE/UPDATE/DELETE graban en Adabas (por defecto, adabas.modo de ntl.json)")
	confirmar := fs.Bool("confirmar", false, "confirma ejecutar en el mainframe (revisá antes el plan con ntl preparar)")
	todos := fs.Bool("todos", false, "ejecuta todos los programas cargados")
	lista := fs.String("lista", "", "archivo con los programas a ejecutar (uno por línea; # comenta)")
	paralelo := fs.Int("paralelo", 0, "cuántos programas a la vez (por defecto 4; 2 en el mainframe)")
	out := fs.String("o", "", "con varios programas: escribe el resumen en Markdown (.md) o JSON (.json)")
	pos, err := parse(fs, args, "confirmar", "todos")
	usage := "uso: ntl probar PROGRAMA [-casos C01,C02] [-adabas simulado|real] [-confirmar]\n" +
		"     ntl probar PROG1 PROG2 ... | -todos | -lista archivo  [-paralelo N] [-o resumen.md] [-adabas ...] [-confirmar]"
	if err != nil {
		return 2, errors.New(usage)
	}
	progs := pos
	if *lista != "" {
		b, err := os.ReadFile(*lista)
		if err != nil {
			return 2, err
		}
		for _, l := range strings.Split(string(b), "\n") {
			if l = strings.TrimSpace(strings.SplitN(l, "#", 2)[0]); l != "" {
				progs = append(progs, strings.Fields(l)...)
			}
		}
	}
	if *todos {
		all, err := e.ProgramNames()
		if err != nil {
			return 2, err
		}
		progs = append(progs, all...)
	}
	if len(progs) == 0 {
		return 2, errors.New(usage)
	}
	if len(progs) > 1 || *todos || *lista != "" {
		if *casos != "" {
			return 2, errors.New("-casos es para un solo programa")
		}
		return probarVarios(e, progs, engine.RunOptions{Adabas: *adabas, HostConfirmed: *confirmar}, *paralelo, *out)
	}
	pos = progs
	var ids []string
	if *casos != "" {
		ids = strings.Split(*casos, ",")
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	r, err := e.RunCasesWith(ctx, strings.ToUpper(pos[0]), ids, engine.RunOptions{Adabas: *adabas, HostConfirmed: *confirmar})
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
		fmt.Printf("Hay casos nuevos: si las salidas son correctas, fijalas como línea base con  ntl aprobar %s %s -por \"Nombre\"\n", r.Program, r.ID)
		return 3, nil
	}
	return 0, nil
}

func aprobar(e *engine.Engine, args []string) (int, error) {
	fs := flag.NewFlagSet("aprobar", flag.ContinueOnError)
	by := fs.String("por", "", "quién fija la línea base")
	casos := fs.String("casos", "", "casos (por defecto todos)")
	pos, err := parse(fs, args)
	if err != nil || len(pos) != 2 {
		return 2, errors.New("uso: ntl aprobar PROGRAMA CORRIDA -por NOMBRE [-casos C01,C02]")
	}
	var ids []string
	if *casos != "" {
		ids = strings.Split(*casos, ",")
	}
	r, err := e.Approve(strings.ToUpper(pos[0]), pos[1], "aprobado", *by, "", ids)
	if err != nil {
		return 2, err
	}
	last := r.Approvals[len(r.Approvals)-1]
	fmt.Printf("Línea base fijada desde la corrida %s por %s (%d casos).\n", r.ID, last.By, len(last.Cases))
	return 0, nil
}

func reporte(e *engine.Engine, args []string) (int, error) {
	fs := flag.NewFlagSet("reporte", flag.ContinueOnError)
	out := fs.String("o", "", "archivo de salida (.md o .zip; por defecto .md)")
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

// funcional escribe el documento funcional de un programa ya importado: objetivo, entradas y
// salidas, reglas de negocio, casos de uso, escenarios de aceptación y plantilla de pedido de cambio.
func funcional(e *engine.Engine, args []string) (int, error) {
	fs := flag.NewFlagSet("funcional", flag.ContinueOnError)
	out := fs.String("o", "", "archivo de salida (.md, .docx o .html); por defecto, la pantalla")
	pos, err := parse(fs, args)
	if err != nil || len(pos) != 1 {
		return 2, errors.New("uso: ntl funcional PROGRAMA [-o archivo.md|.docx|.html]")
	}
	p, err := e.Load(strings.ToUpper(pos[0]))
	if err != nil {
		return 2, err
	}
	u, _ := e.Usages(p.Name)
	var md bytes.Buffer
	if err := report.FunctionalMarkdown(&md, p, u, e.Now()); err != nil {
		return 2, err
	}
	if *out == "" {
		_, err := os.Stdout.Write(md.Bytes())
		return 0, err
	}
	if err := writeDoc(*out, md.String(), e.Now()); err != nil {
		return 2, err
	}
	fmt.Println("Documento funcional:", *out)
	return 0, nil
}

// writeDoc escribe un documento Markdown en el formato que indica la extensión del archivo:
// .docx (Word), .html (imprimible, para guardar como PDF) o Markdown para cualquier otra.
func writeDoc(path, md string, now time.Time) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	switch strings.ToLower(filepath.Ext(path)) {
	case ".docx":
		err = doc.DOCX(f, md, now)
	case ".html", ".htm":
		err = doc.HTML(f, md)
	default:
		_, err = f.WriteString(md)
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	return err
}

// biblioteca carga en la raíz de trabajo todos los fuentes de una carpeta (y sus subcarpetas):
// programas, subprogramas, mapas, data areas, DDMs y JCL. Arma el índice del sistema para el
// análisis de impacto y la búsqueda de "quién usa qué".
func biblioteca(e *engine.Engine, args []string) (int, error) {
	if len(args) != 1 {
		return 2, errors.New("uso: ntl biblioteca CARPETA")
	}
	files := map[string][]byte{}
	total := 0
	res := engine.LibraryResult{Errors: map[string]string{}}
	flush := func() error {
		if len(files) == 0 {
			return nil
		}
		r, err := e.ImportLibrary(files)
		if err != nil {
			return err
		}
		res.Programs = append(res.Programs, r.Programs...)
		res.Objects += r.Objects
		res.JCL += r.JCL
		for k, v := range r.Errors {
			res.Errors[k] = v
		}
		res.Duplicates = append(res.Duplicates, r.Duplicates...)
		res.Ignored += r.Ignored
		files = map[string][]byte{}
		total = 0
		return nil
	}
	// Primero los objetos de biblioteca (data areas, mapas, DDMs, JCL) y después los programas,
	// para que al analizar cada programa ya estén disponibles sus areas y DDMs.
	for _, programs := range []bool{false, true} {
		err := filepath.WalkDir(args[0], func(path string, d os.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return err
			}
			if engine.IsProgramFile(d.Name()) != programs {
				return nil
			}
			b, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			files[path] = b
			total += len(b)
			if len(files) >= 200 || total >= 32<<20 {
				fmt.Fprintf(os.Stderr, "  ...%d programas cargados\r", len(res.Programs))
				return flush()
			}
			return nil
		})
		if err != nil {
			return 2, err
		}
		if err := flush(); err != nil {
			return 2, err
		}
	}
	fmt.Fprint(os.Stderr, "\r                                        \r")
	fmt.Printf("Programas: %d · objetos de biblioteca: %d · JCL: %d · repetidos: %d · ignorados: %d\n",
		len(res.Programs), res.Objects, res.JCL, len(res.Duplicates), res.Ignored)
	names := make([]string, 0, len(res.Errors))
	for k := range res.Errors {
		names = append(names, k)
	}
	sort.Strings(names)
	for i, k := range names {
		if i == 20 {
			fmt.Printf("  ... y %d errores más\n", len(names)-20)
			break
		}
		fmt.Printf("  %s: %s\n", k, res.Errors[k])
	}
	fmt.Println("Mirá el sistema en la web: ntl servir → Sistema")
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
			fmt.Fprintf(&b, "   adabas   SIMULADO (no graba)\n")
		case "real":
			fmt.Fprintf(&b, "   adabas   ESCRIBE EN ADABAS DE VERDAD\n")
		}
		if p.Source != "" {
			fmt.Fprintf(&b, "   copia    catalogá %s en la librería de prueba (zowe.libreria_simulada) antes del submit\n", p.Source)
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

func precondiciones(e *engine.Engine, args []string) (int, error) {
	fs := flag.NewFlagSet("precondiciones", flag.ContinueOnError)
	fuente := fs.String("fuente", "", "escribe el programa de verificación en este archivo y no ejecuta nada")
	casos := fs.String("casos", "", "casos a verificar")
	confirmar := fs.Bool("confirmar", false, "confirma ejecutar la verificación en el mainframe")
	pos, err := parse(fs, args, "confirmar")
	if err != nil || len(pos) != 1 {
		return 2, errors.New("uso: ntl precondiciones PROGRAMA [-fuente archivo.NSP] [-casos C01,C02] [-confirmar]")
	}
	prog := strings.ToUpper(pos[0])
	var ids []string
	if *casos != "" {
		ids = strings.Split(*casos, ",")
	}
	src, checks, err := e.VerifierPlan(prog, ids)
	if err != nil {
		return 2, err
	}
	if *fuente != "" {
		if err := os.WriteFile(*fuente, []byte(src), 0o644); err != nil {
			return 2, err
		}
		fmt.Printf("Programa de verificación (solo lectura, %d chequeos) en %s. Catalogalo como %s en la librería de prueba.\n", len(checks), *fuente, engine.VerifyProgram)
		return 0, nil
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	v, err := e.VerifyPreconditions(ctx, prog, ids, engine.RunOptions{HostConfirmed: *confirmar})
	if err != nil {
		return 2, err
	}
	if v.Error != "" {
		return 2, errors.New(v.Error)
	}
	code := 0
	for _, r := range v.Results {
		mark, n := "✔", "?"
		if r.Count != nil {
			n = fmt.Sprint(*r.Count)
		}
		if !r.OK {
			mark, code = "✖", 1
		}
		fmt.Printf("%s %s: hay %s · casos %s\n", mark, r.Check, n, strings.Join(r.Cases, ", "))
	}
	return code, nil
}

// probarVarios ejecuta varios programas en paralelo y muestra un resumen por programa.
func probarVarios(e *engine.Engine, progs []string, opt engine.RunOptions, parallel int, out string) (int, error) {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	if parallel <= 0 {
		parallel = e.DefaultParallel()
	}
	start := time.Now()
	fmt.Printf("Ejecutando %d programas, hasta %d a la vez (%s). Ctrl+C corta los que faltan.\n\n", len(progs), min(parallel, len(progs)), e.Runner.Name())
	icon := map[string]string{"paso": "✔ PASO ", "fallo": "✖ FALLO", "nuevo": "● NUEVO", "error": "✖ ERROR"}
	n := 0
	rs, err := e.RunMany(ctx, progs, opt, parallel, func(r engine.BatchResult) {
		n++
		s := r.Summary
		detail := fmt.Sprintf("%d casos: %d pasaron, %d fallaron, %d error, %d nuevos  (%.1fs)", s.Total, s.Passed, s.Failed, s.Errors, s.New, float64(r.Millis)/1000)
		if r.Error != "" {
			detail = r.Error
		}
		fmt.Printf("[%*d/%d] %s  %-8s %s\n", len(strconv.Itoa(len(progs))), n, len(progs), icon[r.Status()], r.Program, detail)
	})
	if err != nil {
		return 2, err
	}
	tot, by := engine.BatchTotals(rs)
	fmt.Printf("\n%d programas en %s: %d pasaron · %d fallaron · %d con casos nuevos · %d no se ejecutaron\n",
		len(rs), time.Since(start).Round(time.Second), by["paso"], by["fallo"], by["nuevo"], by["error"])
	fmt.Printf("Casos: %d · pasaron %d · fallaron %d · error %d · nuevos %d · omitidos %d\n", tot.Total, tot.Passed, tot.Failed, tot.Errors, tot.New, tot.Skipped)
	sorted := slices.Clone(rs)
	engine.SortByStatus(sorted)
	var look []string
	for _, r := range sorted {
		if r.Status() == "fallo" || r.Status() == "error" {
			look = append(look, r.Program)
		}
	}
	if len(look) > 0 {
		fmt.Printf("Para mirar: %s\n", strings.Join(look, ", "))
	}
	if by["nuevo"] > 0 {
		fmt.Println("Los programas con casos nuevos necesitan línea base: revisá las salidas y usá  ntl aprobar PROGRAMA CORRIDA -por \"Nombre\"")
	}
	if out != "" {
		if err := writeBatchSummary(out, sorted, tot, time.Since(start)); err != nil {
			return 2, err
		}
		fmt.Println("Resumen:", out)
	}
	return engine.WorstStatus(rs), nil
}

func writeBatchSummary(path string, rs []engine.BatchResult, tot engine.Summary, took time.Duration) error {
	if strings.EqualFold(filepath.Ext(path), ".json") {
		b, err := json.MarshalIndent(map[string]any{"programas": rs, "casos": tot, "duracion_s": int(took.Seconds())}, "", "  ")
		if err != nil {
			return err
		}
		return os.WriteFile(path, b, 0o644)
	}
	var b strings.Builder
	label := map[string]string{"paso": "✔ pasó", "fallo": "✖ falló", "nuevo": "● casos nuevos", "error": "✖ no se ejecutó"}
	fmt.Fprintf(&b, "# Corrida de %d programas\n\n%s · %s\n\n", len(rs), time.Now().Format("2006-01-02 15:04"), took.Round(time.Second))
	fmt.Fprintf(&b, "Casos: **%d** · pasaron %d · fallaron %d · error %d · nuevos %d · omitidos %d\n\n", tot.Total, tot.Passed, tot.Failed, tot.Errors, tot.New, tot.Skipped)
	b.WriteString("| Programa | Resultado | Casos | Pasaron | Fallaron | Error | Nuevos | Corrida |\n|---|---|---:|---:|---:|---:|---:|---|\n")
	for _, r := range rs {
		s := r.Summary
		run := r.RunID
		if r.Error != "" {
			run = r.Error
		}
		fmt.Fprintf(&b, "| `%s` | %s | %d | %d | %d | %d | %d | %s |\n", r.Program, label[r.Status()], s.Total, s.Passed, s.Failed, s.Errors, s.New, strings.ReplaceAll(run, "|", "/"))
	}
	b.WriteString("\nEl detalle de cada programa: `ntl reporte PROGRAMA CORRIDA`.\n")
	return os.WriteFile(path, []byte(b.String()), 0o644)
}

// host verifica la conexión con el mainframe sin correr ningún programa.
func host(args []string) (int, error) {
	fs := flag.NewFlagSet("host", flag.ContinueOnError)
	job := fs.Bool("job", false, "además somete un job vacío (IEFBR14) para probar la tarjeta JOB")
	pos, err := parse(fs, args, "job")
	if err != nil || len(pos) != 1 || pos[0] != "verificar" {
		return 2, errors.New("uso: ntl host verificar [-job]")
	}
	cfg, err := engine.LoadConfig(root())
	if err != nil {
		return 2, err
	}
	fmt.Printf("Verificando la conexión con el mainframe (configuración: %s)\n", filepath.Join(root(), "ntl.json"))
	if cfg.Runner != "zowe" {
		fmt.Printf("  (hoy runner es %q: las corridas no van al mainframe hasta poner \"runner\": \"zowe\")\n", cfg.Runner)
	}
	if *job {
		fmt.Println("  con -job: se somete un job vacío (IEFBR14), que no ejecuta Natural ni toca datos")
	}
	fmt.Println()
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	bad := 0
	for _, c := range runner.CheckHost(ctx, cfg.Zowe, cfg.Online, nil, *job, os.TempDir()) {
		mark := "✔"
		switch {
		case c.Skip:
			mark = "–"
		case !c.OK:
			mark = "✖"
			bad++
		}
		fmt.Printf("%s %s", mark, c.What)
		if c.Detail != "" {
			fmt.Printf(": %s", c.Detail)
		}
		fmt.Println()
		if c.Hint != "" && (!c.OK || c.Skip) {
			fmt.Printf("    → %s\n", c.Hint)
		}
	}
	fmt.Println()
	if bad > 0 {
		fmt.Println("Hay puntos para corregir antes de correr en el mainframe.")
		return 1, nil
	}
	fmt.Println("Listo. Siguiente paso: ntl preparar PROGRAMA -o CARPETA para revisar el JCL, y después ntl probar PROGRAMA -casos C01 -confirmar.")
	return 0, nil
}
