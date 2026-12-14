package main

import (
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"natural-testlab/internal/casegen"
	"natural-testlab/internal/engine"
	"natural-testlab/internal/natural"
)

// calibrar analiza todos los programas de una carpeta (por ejemplo, el repositorio de fuentes del
// equipo) y resume qué tan bien los entiende el analizador: tipos, reglas, data areas faltantes,
// advertencias, casos por completar y programas que la simulación de Adabas no puede adaptar. Es
// para encontrar los patrones que faltan reconocer. Solo lee y muestra estadísticas: no guarda
// nada ni lo envía a ningún lado.
func calibrar(args []string) (int, error) {
	fset := flag.NewFlagSet("calibrar", flag.ContinueOnError)
	verbose := fset.Bool("v", false, "detalle por programa")
	muestra := fset.Int("muestra", 0, "arma una planilla con N hallazgos al azar para marcar si son reales")
	sevs := fset.String("sev", "alta", "severidades de la muestra: alta, media, baja, info (separadas por coma)")
	out := fset.String("o", "muestra-hallazgos.csv", "planilla de la muestra")
	seed := fset.Uint64("semilla", 1, "semilla del azar (la misma semilla da la misma muestra)")
	check := fset.String("verificar", "", "planilla de muestra ya marcada: calcula la precisión por categoría")
	pos, err := parse(fset, args, "v")
	if err == nil && *check != "" {
		return verificar(*check)
	}
	if err != nil || len(pos) != 1 {
		return 2, errors.New("uso: ntl calibrar CARPETA [-v] [-muestra N [-sev alta,media] [-o muestra.csv]]\n     ntl calibrar -verificar muestra.csv")
	}
	var smp *sampler
	if *muestra > 0 {
		smp = newSampler(*muestra, *sevs, *seed)
	}
	areas := map[string]string{}            // nombre → ruta (la primera que aparece)
	byApp := map[string]map[string]string{} // aplicación → nombre → ruta: se busca primero ahí
	ddms := 0
	var progs []string
	err = filepath.WalkDir(pos[0], func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil // carpetas sin permiso: se saltean
		}
		if d.IsDir() {
			if n := d.Name(); n == ".git" || n == "node_modules" {
				return filepath.SkipDir
			}
			return nil
		}
		ext := strings.ToUpper(filepath.Ext(path))
		name := strings.ToUpper(strings.TrimSuffix(d.Name(), filepath.Ext(d.Name())))
		switch ext {
		case ".NSL", ".NSA", ".NSG", ".NSM", ".NSC":
			if _, ok := areas[name]; !ok {
				areas[name] = path
			}
			if app := engine.AppOf(path); app != "" {
				if byApp[app] == nil {
					byApp[app] = map[string]string{}
				}
				byApp[app][name] = path
			}
		case ".NSD": // DDM: el analizador los pide como "DDM:NOMBRE"
			if _, ok := areas["DDM:"+name]; !ok {
				areas["DDM:"+name] = path
				ddms++
			}
		case ".NSP", ".NSN":
			progs = append(progs, path)
		}
		return nil
	})
	if err != nil {
		return 2, err
	}
	if len(progs) == 0 {
		return 2, fmt.Errorf("no hay programas (.NSP, .NSN) en %s", pos[0])
	}
	sort.Strings(progs)
	loaderFor := func(app string) natural.AreaLoader {
		return func(area string) string {
			area = strings.ToUpper(area)
			p, ok := byApp[app][area]
			if !ok {
				p, ok = areas[area]
			}
			if ok {
				if b, err := os.ReadFile(p); err == nil {
					return string(b)
				}
			}
			return ""
		}
	}

	var st struct {
		total, panics, noRules, noInputs, writers, simOK, cases, pending, fields, unchecked int
		kinds                                                                               map[string]int
		missing, warnings, simErrors                                                        map[string]int
		probed, rulesAll, copyErrs                                                          int
		noProbe                                                                             map[string]int
		noInputWhy                                                                          map[string]int
		noInputSample                                                                       map[string][]string
		review, reviewSev                                                                   map[string]int
		reviewProgs                                                                         int
		badCopies                                                                           int
		badCopyEx                                                                           []string
	}
	st.kinds, st.missing, st.warnings, st.simErrors = map[string]int{}, map[string]int{}, map[string]int{}, map[string]int{}
	st.noProbe = map[string]int{}
	st.noInputWhy, st.noInputSample = map[string]int{}, map[string][]string{}
	st.review, st.reviewSev = map[string]int{}, map[string]int{}
	reviewEx := map[string][]string{}
	cov := newCoverageStats()
	examples := map[string]string{}
	digits := regexp.MustCompile(`\d+`)
	for _, path := range progs {
		src, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		st.total++
		func() {
			defer func() {
				if r := recover(); r != nil {
					st.panics++
					fmt.Printf("✖ %s: el analizador falló: %v\n", filepath.Base(path), r)
				}
			}()
			a := natural.Analyze(filepath.Base(path), string(src), loaderFor(engine.AppOf(path)))
			cases := casegen.Generate(a)
			st.kinds[a.Kind]++
			if len(a.Rules) == 0 {
				st.noRules++
			}
			if len(a.WorkFilesIn)+len(a.Screens)+len(a.Parameters) == 0 {
				st.noInputs++
				why := a.Kind + " que no lee Adabas"
				for _, d := range a.Adabas {
					if d.Statement == "READ" || d.Statement == "FIND" || d.Statement == "GET" || d.Statement == "HISTOGRAM" {
						why = a.Kind + " que recorre Adabas (la entrada es la base)"
						break
					}
				}
				st.noInputWhy[why]++
				if len(st.noInputSample[why]) < 8 {
					st.noInputSample[why] = append(st.noInputSample[why], filepath.Base(path))
				}
			}
			for _, m := range a.Data.Missing {
				st.missing[strings.ToUpper(m)]++
			}
			for _, w := range a.Warnings {
				// se agrupan por texto, sin números ni nombres entre comillas
				k := digits.ReplaceAllString(w, "N")
				if i := strings.IndexAny(k, ":("); i > 20 {
					k = k[:i]
				}
				st.warnings[k]++
				if _, ok := examples[k]; !ok {
					examples[k] = a.Program + ": " + w
				}
			}
			st.cases += len(cases)
			pend := 0
			for _, c := range cases {
				if c.Pending != "" {
					pend++
				}
			}
			st.pending += pend
			cov.add(a, cases)
			st.fields += len(a.Fields)
			st.unchecked += len(a.Unvalidated())
			if a.Review != nil {
				if len(a.Review.Findings) > 0 {
					st.reviewProgs++
				}
				srcLines := strings.Split(strings.ReplaceAll(string(src), "\r\n", "\n"), "\n")
				for _, f := range a.Review.Findings {
					code := ""
					if f.Line > 0 && f.Line <= len(srcLines) {
						code = strings.TrimSpace(srcLines[f.Line-1])
					}
					smp.add(sampleRow{prog: a.Program, sev: f.Severity, cat: f.Category, field: f.Field, msg: f.Message, code: code, line: f.Line})
					k := f.Severity + " · " + f.Category
					st.review[k]++
					st.reviewSev[f.Severity]++
					if len(reviewEx[k]) < 3 {
						reviewEx[k] = append(reviewEx[k], fmt.Sprintf("%s l.%d: %s", a.Program, f.Line, f.Message))
					}
				}
			}
			// cobertura medida: cuántas reglas llevan sonda en la copia instrumentada
			st.rulesAll += len(a.Rules)
			// la copia como la arma una corrida: con Adabas simulado si graba (y se puede) y con sondas
			cp, pr, err := natural.TestCopy(string(src), a, natural.CopyOptions{CoverageWF: 31, SimulateWF: simWF(a)})
			if err != nil && simWF(a) > 0 {
				cp, pr, err = natural.TestCopy(string(src), a, natural.CopyOptions{CoverageWF: 31})
			}
			if err != nil {
				st.copyErrs++
				st.noProbe["no se pudo armar la copia: "+strings.SplitN(err.Error(), ":", 2)[0]] += len(a.Rules)
			} else {
				st.probed += len(pr.Rules)
				if err := natural.CheckCopy(string(src), cp, a, pr); err != nil {
					st.badCopies++
					if len(st.badCopyEx) < 15 {
						st.badCopyEx = append(st.badCopyEx, filepath.Base(path)+": "+err.Error())
					}
				}
				for _, why := range pr.Unmeasurable {
					st.noProbe[digits.ReplaceAllString(why, "N")]++
				}
			}
			simMsg := ""
			if len(a.Writes()) > 0 {
				st.writers++
				if _, _, err := natural.Simulate(string(src), a, 32); err != nil {
					simMsg = err.Error()
					k := digits.ReplaceAllString(simMsg, "N")
					if i := strings.Index(k, ":"); i > 0 {
						k = k[:i]
					}
					st.simErrors[k]++
				} else {
					st.simOK++
				}
			}
			if *verbose {
				fmt.Printf("%-10s %-11s %4d líneas %3d reglas %3d casos (%d a completar) %2d sin validar %d advertencias %s\n",
					a.Program, a.Kind, a.Lines, len(a.Rules), len(cases), pend, len(a.Unvalidated()), len(a.Warnings), simMsg)
			}
		}()
	}

	pct := func(n, d int) string {
		if d == 0 {
			return "—"
		}
		return fmt.Sprintf("%d%%", n*100/d)
	}
	fmt.Printf("\nProgramas analizados: %d (data areas, mapas y copycodes: %d · DDMs: %d)\n", st.total, len(areas)-ddms, ddms)
	for _, k := range sortedByCount(st.kinds) {
		fmt.Printf("  %-12s %d\n", k, st.kinds[k])
	}
	fmt.Printf("Fallas del analizador:          %d\n", st.panics)
	fmt.Printf("Sin reglas detectadas:          %d (%s)\n", st.noRules, pct(st.noRules, st.total))
	fmt.Printf("Sin entradas detectadas:        %d (%s)\n", st.noInputs, pct(st.noInputs, st.total))
	for _, why := range sortedKeys(st.noInputWhy) {
		fmt.Printf("    %6d  %s", st.noInputWhy[why], why)
		if *verbose {
			fmt.Printf(": %s", strings.Join(st.noInputSample[why], ", "))
		}
		fmt.Println()
	}
	fmt.Printf("Casos generados:                %d, %d a completar (%s)\n", st.cases, st.pending, pct(st.pending, st.cases))
	fmt.Printf("Campos de entrada:              %d, %d con riesgo (%s)\n", st.fields, st.unchecked, pct(st.unchecked, st.fields))
	fmt.Printf("Reglas con sonda (medibles):    %d de %d (%s); programas sin copia instrumentable: %d\n", st.probed, st.rulesAll, pct(st.probed, st.rulesAll), st.copyErrs)
	fmt.Printf("Graban en Adabas:               %d, simulables %d (%s)\n", st.writers, st.simOK, pct(st.simOK, st.writers))
	top := func(title string, m map[string]int) {
		if len(m) == 0 {
			return
		}
		fmt.Printf("\n%s:\n", title)
		for i, k := range sortedByCount(m) {
			if i == 15 {
				fmt.Printf("  … y %d más\n", len(m)-15)
				break
			}
			fmt.Printf("  %5d  %s\n", m[k], k)
			if ex, ok := examples[k]; ok && *verbose {
				fmt.Printf("         p. ej. %s\n", ex)
			}
		}
	}
	top("Data areas que faltan", st.missing)
	top("Advertencias más comunes", st.warnings)
	top("Por qué no se puede simular Adabas", st.simErrors)
	top("Reglas sin sonda de cobertura", st.noProbe)
	fmt.Printf("\nRevisión del código: %d hallazgos en %d programas (alta %d · media %d · baja %d · info %d)\n",
		st.reviewSev["alta"]+st.reviewSev["media"]+st.reviewSev["baja"]+st.reviewSev["info"], st.reviewProgs,
		st.reviewSev["alta"], st.reviewSev["media"], st.reviewSev["baja"], st.reviewSev["info"])
	for _, k := range sortedByCount(st.review) {
		fmt.Printf("  %5d  %s\n", st.review[k], k)
		if *verbose {
			for _, ex := range reviewEx[k] {
				fmt.Printf("         p. ej. %s\n", ex)
			}
		}
	}
	fmt.Printf("\nCopias de prueba con problemas (reglas o referencias distintas al original): %d\n", st.badCopies)
	for _, x := range st.badCopyEx {
		fmt.Println("  " + x)
	}
	cov.print(*verbose)
	if smp != nil {
		if err := smp.write(*out); err != nil {
			return 2, err
		}
		fmt.Printf("\nMuestra: %d hallazgos (%s) de %d, en %s.\nMarcá en la columna \"real (si/no)\" si cada uno es un problema de verdad y después:  ntl calibrar -verificar %s\n", len(smp.rows), *sevs, smp.seen, *out, *out)
	}
	if st.panics > 0 || cov.encodeFail > 0 {
		return 1, nil
	}
	return 0, nil
}

func sortedByCount(m map[string]int) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		if m[keys[i]] != m[keys[j]] {
			return m[keys[i]] > m[keys[j]]
		}
		return keys[i] < keys[j]
	})
	return keys
}

// simWF: work file de la simulación de Adabas para la copia de la calibración (0 si no graba o
// si el programa ya usa el 32).
func simWF(a *natural.Analysis) int {
	if len(a.Writes()) == 0 {
		return 0
	}
	for _, w := range append(append([]natural.WorkFile{}, a.WorkFilesIn...), a.WorkFilesOut...) {
		if w.Number == 32 {
			return 0
		}
	}
	return 32
}

// sortedKeys devuelve las claves de mayor a menor valor.
func sortedKeys(m map[string]int) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		if m[keys[i]] != m[keys[j]] {
			return m[keys[i]] > m[keys[j]]
		}
		return keys[i] < keys[j]
	})
	return keys
}
