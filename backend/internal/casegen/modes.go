package casegen

import (
	"fmt"
	"maps"
	"strings"

	"natural-testlab/internal/codec"
	"natural-testlab/internal/natural"
)

// add agrega el caso. En un batch que recibe parámetros por INPUT, el caso lleva esos datos.
func (g *gen) add(c Case) {
	if g.a.Kind == natural.KindBatch && len(g.a.Screens) > 0 && c.Screens == nil {
		c.Screens = []map[string]string{subset(g.fold(g.nominal), g.a.Screens[0].Fields)}
	}
	if c.DBChecks == nil && len(c.Preconditions) > 0 {
		c.DBChecks = g.dbChecks(firstValues(c), true)
	}
	g.cases = append(g.cases, c)
}

// records arma los registros de cada work file de entrada a partir de los valores.
func (g *gen) records(vals ...map[string]string) map[int][]map[string]string {
	out := map[int][]map[string]string{}
	for _, wf := range g.a.WorkFilesIn {
		recs := []map[string]string{}
		for _, v := range vals {
			recs = append(recs, subset(g.fold(v), wf.Fields))
		}
		out[wf.Number] = recs
	}
	return out
}

func (g *gen) batch() {
	hasInput := len(g.a.WorkFilesIn) > 0
	errs := g.errorTexts()
	var variants []map[string]string

	if !hasInput {
		g.add(Case{
			Title:         "Ejecución completa contra la base de prueba",
			Purpose:       "El programa no lee work files: se ejecuta contra los datos de Adabas de prueba y se guarda la salida como línea base.",
			Kind:          "nominal",
			Preconditions: g.dbPreconditions(nil),
			Expect:        Expect{NotTexts: errs, Notes: []string{"Revisar el listado contra los datos cargados en la base de prueba antes de aprobar."}},
		})
	} else {
		g.add(Case{
			Title:   "Archivo de entrada vacío",
			Purpose: "Que el programa no cancele sin registros y que los totales salgan en cero.",
			Kind:    "vacio",
			WorkFiles: func() map[int][]map[string]string {
				m := map[int][]map[string]string{}
				for _, wf := range g.a.WorkFilesIn {
					m[wf.Number] = []map[string]string{}
				}
				return m
			}(),
			Expect: Expect{NotTexts: errs, Notes: []string{"Contadores y totales en cero."}},
		})
		g.add(Case{
			Title:         "Registro válido (camino normal)",
			Purpose:       "Un registro que no dispara ninguna validación ni rama especial: " + describeValues(g.nominal),
			Kind:          "nominal",
			WorkFiles:     g.records(g.nominal),
			Preconditions: g.dbPreconditions(g.nominal),
			Expect:        Expect{NotTexts: errs},
		})
	}

	for _, r := range g.inputRules() {
		vs := g.trigger(r)
		if len(vs) == 0 {
			pending := "No se encontró automáticamente un valor que cumpla la condición: completá el registro a mano."
			if ref := valueRef(r); ref != "" {
				pending = "El valor a comparar es " + ref + ", que el programa calcula: completá el registro con el valor que toma para los parámetros de este caso."
			}
			g.add(Case{Title: fmt.Sprintf("Regla %s (completar)", r.ID), Purpose: describe(r), Kind: "regla", RuleID: r.ID, Line: r.Line,
				WorkFiles: g.records(g.nominal), Screens: g.batchScreens(g.nominal), Expect: g.expectFor(r),
				Pending: pending})
			continue
		}
		for _, v := range vs {
			variants = append(variants, v)
			g.add(Case{
				Title:     fmt.Sprintf("%s: %s", ruleLabel(r), changedOr(g.nominal, v, fieldsOf(r))),
				Purpose:   describe(r),
				Kind:      "regla",
				RuleID:    r.ID,
				Line:      r.Line,
				WorkFiles: g.records(v),
				Screens:   g.batchScreens(v),
				Expect:    g.expectFor(r),
			})
		}
		for _, x := range g.coverage(r, vs) {
			g.add(g.coverageCase(r, x, Case{WorkFiles: g.records(x.vals), Screens: g.batchScreens(x.vals)}))
		}
	}

	// reglas internas con TERMINATE: se arma un lote solo con registros que se rechazan
	if hasInput {
		var rejected []map[string]string
		for _, v := range variants {
			if g.firesError(v) {
				rejected = append(rejected, v)
			}
		}
		for _, r := range g.a.Rules {
			if r.Source != "interno" || !hasEffect(r, "TERMINATE") || len(rejected) == 0 {
				continue
			}
			e := g.expectFor(r)
			rc := e.RC
			e.RC = nil
			if rc != nil {
				e.Notes = append(e.Notes, fmt.Sprintf("Si la condición %q se cumple con este lote, el programa termina con TERMINATE %d. Verificalo en la salida.", r.Text, *rc))
			}
			g.add(Case{
				Title:     fmt.Sprintf("Lote con todos los registros rechazados (regla %s)", r.ID),
				Purpose:   describe(r),
				Kind:      "lote",
				RuleID:    r.ID,
				Line:      r.Line,
				WorkFiles: g.records(rejected...),
				Expect:    e,
			})
		}
		if len(variants) > 0 {
			all := append([]map[string]string{g.nominal}, variants...)
			g.add(Case{
				Title:     fmt.Sprintf("Lote completo (%d registros)", len(all)),
				Purpose:   "Todos los registros juntos: totales, contadores y cortes de control con una mezcla de válidos y rechazados.",
				Kind:      "lote",
				WorkFiles: g.records(all...),
				Expect:    Expect{Notes: []string{fmt.Sprintf("Leídos: %d. Verificar que aplicados + rechazados = leídos y los totales del listado.", len(all))}},
			})
		}
	}
	build := func(vals map[string]string) Case {
		return Case{WorkFiles: g.records(vals), Screens: g.batchScreens(vals)}
	}
	if hasInput || len(g.a.Screens) > 0 {
		g.robustness(build)
	}
	g.adabasRules(build)
}

func (g *gen) online() {
	sc := g.a.Screens[0]
	exitKey := ""
	for _, r := range g.a.Rules {
		for _, c := range r.Comparisons {
			if c.Field == "*PF-KEY" && hasEffect(r, "ESCAPE") {
				exitKey = unquote(c.Value)
			}
		}
	}
	screen := func(vals map[string]string) []map[string]string {
		s := subset(g.fold(vals), sc.Fields)
		s[KeyField] = keyOf(vals)
		seq := []map[string]string{s}
		if exitKey != "" && s[KeyField] != exitKey {
			seq = append(seq, map[string]string{KeyField: exitKey})
		}
		return seq
	}
	errs := g.errorTexts()
	noteExit := []string{}
	if exitKey == "" {
		noteExit = append(noteExit, "No se encontró una tecla de salida (*PF-KEY): el caso termina cuando se acaban los datos de entrada.")
	}

	g.add(Case{
		Title:         "Pantalla válida (camino normal)",
		Purpose:       "Datos válidos en " + mapLabel(sc) + ": " + describeValues(subset(g.nominal, sc.Fields)),
		Kind:          "nominal",
		Screens:       screen(g.nominal),
		Preconditions: g.dbPreconditions(g.nominal),
		Expect:        Expect{NotTexts: errs, Notes: noteExit},
	})
	if exitKey != "" {
		g.add(Case{
			Title:   "Salir con " + exitKey,
			Purpose: "Que " + exitKey + " termine el programa sin procesar nada.",
			Kind:    "regla",
			Screens: []map[string]string{{KeyField: exitKey}},
			Expect:  Expect{NotTexts: errs},
		})
	}
	for _, r := range g.inputRules() {
		vs := g.trigger(r)
		if len(vs) == 0 {
			g.add(Case{Title: fmt.Sprintf("Regla %s (completar)", r.ID), Purpose: describe(r), Kind: "regla", RuleID: r.ID, Line: r.Line,
				Screens: screen(g.nominal), Expect: g.expectFor(r),
				Pending: "No se encontró automáticamente un valor que cumpla la condición: completá la pantalla a mano."})
			continue
		}
		for _, v := range vs {
			g.add(Case{
				Title:         fmt.Sprintf("%s: %s", ruleLabel(r), changedOr(g.nominal, v, fieldsOf(r))),
				Purpose:       describe(r),
				Kind:          "regla",
				RuleID:        r.ID,
				Line:          r.Line,
				Screens:       screen(v),
				Preconditions: g.dbPreconditions(v),
				Expect:        g.expectFor(r),
			})
		}
		for _, x := range g.coverage(r, vs) {
			g.add(g.coverageCase(r, x, Case{Screens: screen(x.vals), Preconditions: g.dbPreconditions(x.vals)}))
		}
	}
	g.robustness(func(vals map[string]string) Case { return Case{Screens: screen(vals)} })
	g.adabasRules(func(vals map[string]string) Case { return Case{Screens: screen(vals)} })
}

func (g *gen) subprogram() {
	params := func(vals map[string]string) map[string]string { return subset(g.fold(vals), g.a.Parameters) }
	note := "Se ejecuta con el programa conductor generado (CALLNAT con estos parámetros y escritura de los parámetros de salida)."
	g.add(Case{Title: "Parámetros válidos (camino normal)", Purpose: describeValues(params(g.nominal)), Kind: "nominal",
		Params: params(g.nominal), Preconditions: g.dbPreconditions(g.nominal), Expect: Expect{NotTexts: g.errorTexts(), Notes: []string{note}}})
	for _, r := range g.inputRules() {
		vs := g.trigger(r)
		if len(vs) == 0 {
			pending := "No se encontró automáticamente un valor que cumpla la condición: completá los parámetros a mano."
			if ref := valueRef(r); ref != "" {
				pending = "El valor a comparar es " + ref + ", que el programa calcula: completá los parámetros con el valor que toma en este caso."
			}
			g.add(Case{Title: fmt.Sprintf("Regla %s (completar)", r.ID), Purpose: describe(r), Kind: "regla", RuleID: r.ID, Line: r.Line,
				Params: params(g.nominal), Expect: g.expectFor(r), Pending: pending})
		}
		for _, v := range vs {
			g.add(Case{Title: fmt.Sprintf("%s: %s", ruleLabel(r), changedOr(g.nominal, v, fieldsOf(r))), Purpose: describe(r), Kind: "regla",
				RuleID: r.ID, Line: r.Line, Params: params(v), Expect: g.expectFor(r)})
		}
		for _, x := range g.coverage(r, vs) {
			g.add(g.coverageCase(r, x, Case{Params: params(x.vals)}))
		}
	}
	g.robustness(func(vals map[string]string) Case { return Case{Params: params(vals)} })
	g.adabasRules(func(vals map[string]string) Case { return Case{Params: params(vals)} })
}

// adabasRules genera casos para las reglas que dependen de datos de Adabas: requieren preparar
// la base de prueba, así que quedan con precondición (y pendientes si falta un dato).
func (g *gen) adabasRules(build func(map[string]string) Case) {
	for _, r := range g.a.Rules {
		if r.Source != "adabas" {
			continue
		}
		key, acc := g.lookupKey()
		vals := copyMap(g.nominal)
		c := build(vals)
		c.Kind, c.RuleID, c.Line, c.Purpose, c.Expect = "precondicion", r.ID, r.Line, describe(r), g.expectFor(r)
		switch {
		case r.Kind == "NOREC" && key != "":
			f := g.fields[key]
			missing := "99999999"
			if f != nil {
				missing = maxValue(f)
			}
			vals[key] = missing
			c = mergeCase(c, build(vals))
			c.Title = fmt.Sprintf("Registro inexistente en %s (regla %s)", acc.DDM, r.ID)
			c.Preconditions = []string{fmt.Sprintf("En %s NO debe existir %s = %s.", acc.DDM, acc.Descriptor, missing)}
			c.DBChecks = g.dbChecks(map[string]string{key: missing}, false)
		default:
			c.Title = fmt.Sprintf("Dato de Adabas: %s (regla %s)", r.Text, r.ID)
			cond := strings.TrimPrefix(r.Text, "IF ")
			if key != "" {
				c.Pending = fmt.Sprintf("Completá %s con un valor que en la base de prueba tenga %s.", key, cond)
				c.Preconditions = []string{fmt.Sprintf("En %s debe existir un registro con %s, y su %s cargado en el caso.", acc.DDM, cond, acc.Descriptor)}
			} else {
				c.Preconditions = []string{fmt.Sprintf("La base de prueba debe tener al menos un registro con %s.", cond)}
			}
		}
		g.add(c)
	}
}

func mergeCase(base, inputs Case) Case {
	base.WorkFiles, base.Screens, base.Params = inputs.WorkFiles, inputs.Screens, inputs.Params
	return base
}

// lookupKey devuelve el campo de entrada con el que se busca en Adabas (FIND ... WITH X = #CAMPO).
func (g *gen) lookupKey() (string, natural.DBAccess) {
	for _, acc := range g.a.Adabas {
		v := strings.TrimSpace(acc.Value)
		if g.inputs[v] {
			return v, acc
		}
	}
	return "", natural.DBAccess{}
}

func (g *gen) dbPreconditions(vals map[string]string) []string {
	var out []string
	seen := map[string]bool{}
	for _, acc := range g.a.Adabas {
		if acc.DDM == "" || acc.Statement == "UPDATE" || acc.Statement == "STORE" || acc.Statement == "DELETE" {
			continue
		}
		var p string
		v := strings.TrimSpace(acc.Value)
		if vals != nil && g.inputs[v] {
			p = fmt.Sprintf("En %s debe existir %s = %s.", acc.DDM, acc.Descriptor, vals[v])
		} else {
			p = fmt.Sprintf("Datos de prueba en %s (%s %s).", acc.DDM, acc.Statement, strings.TrimSpace(acc.Descriptor+" "+acc.Value))
		}
		if !seen[p] {
			seen[p] = true
			out = append(out, p)
		}
	}
	return out
}

func (g *gen) firesError(vals map[string]string) bool {
	for _, r := range g.inputRules() {
		if fires, ok := g.ruleFires(r, vals); ok && fires && isErrorEffect(r.Effects) {
			return true
		}
	}
	return false
}

func hasEffect(r natural.Rule, prefix string) bool {
	for _, e := range r.Effects {
		if strings.HasPrefix(strings.TrimSpace(e), prefix) {
			return true
		}
	}
	return false
}

func ruleLabel(r natural.Rule) string {
	if isErrorEffect(r.Effects) {
		return "Validación " + r.ID
	}
	return "Regla " + r.ID
}

func mapLabel(s natural.Screen) string {
	if s.Map != "" {
		return "el mapa " + s.Map
	}
	return "la pantalla"
}

func describeValues(vals map[string]string) string {
	return changed(map[string]string{}, vals)
}

func fieldsOf(r natural.Rule) []string {
	if r.DecideField != "" {
		return []string{r.DecideField}
	}
	return ruleFields(r)
}

// valueRef devuelve la variable contra la que compara la regla (VALUE #TABLA(1)), si la hay.
func valueRef(r natural.Rule) string {
	for _, c := range r.Comparisons {
		if c.ValueField != "" {
			return c.ValueField
		}
	}
	return ""
}

// dbChecks arma las precondiciones verificables: por cada lectura de Adabas que busca con un
// campo de entrada (FIND ... WITH X = #CAMPO), el valor que trae el caso.
func (g *gen) dbChecks(vals map[string]string, exists bool) []DBCheck {
	var out []DBCheck
	seen := map[string]bool{}
	for _, acc := range g.a.Adabas {
		switch acc.Statement {
		case "READ", "FIND", "GET", "HISTOGRAM":
		default:
			continue
		}
		v := strings.TrimSpace(acc.Value)
		val, ok := vals[v]
		if acc.DDM == "" || acc.Descriptor == "" || !g.inputs[v] || !ok || strings.HasPrefix(val, codec.RawPrefix) {
			continue
		}
		if exists && g.rejectedBefore(vals, acc.Line) {
			continue // una validación anterior lo rechaza: no llega a leer
		}
		f := g.fields[v]
		c := DBCheck{DDM: acc.DDM, Descriptor: acc.Descriptor, Value: strings.TrimSpace(val), Exists: exists,
			Alpha: f == nil || !isNumericFormat(f.Format)}
		if c.Value == "" && !c.Alpha {
			c.Value = "0"
		}
		if k := c.String(); !seen[k] {
			seen[k] = true
			out = append(out, c)
		}
	}
	return out
}

// firstValues junta los valores de entrada del caso: primera pantalla, primer registro de cada
// work file y parámetros.
func firstValues(c Case) map[string]string {
	out := map[string]string{}
	for _, recs := range c.WorkFiles {
		if len(recs) > 0 {
			maps.Copy(out, recs[0])
		}
	}
	if len(c.Screens) > 0 {
		maps.Copy(out, c.Screens[0])
	}
	maps.Copy(out, c.Params)
	return out
}

// rejectedBefore dice si alguna validación de entrada anterior a la línea rechaza estos valores.
func (g *gen) rejectedBefore(vals map[string]string, line int) bool {
	for _, r := range g.inputRules() {
		if r.Line >= line {
			continue
		}
		if fires, ok := g.ruleFires(r, vals); ok && fires && isErrorEffect(r.Effects) {
			return true
		}
	}
	return false
}

// batchScreens: en un batch que recibe parámetros por INPUT (CMOBJIN), la pantalla del caso con
// los valores del caso (nil si no tiene INPUT).
func (g *gen) batchScreens(vals map[string]string) []map[string]string {
	if len(g.a.Screens) == 0 {
		return nil
	}
	s := subset(g.fold(vals), g.a.Screens[0].Fields)
	if k := keyOf(vals); k != "ENTER" {
		s[KeyField] = k
	}
	return []map[string]string{s}
}

// keyOf es la tecla del caso para la pantalla: ENTER salvo que el caso pida otra (*PF-KEY).
func keyOf(vals map[string]string) string {
	k := strings.ToUpper(strings.TrimSpace(vals[PFKey]))
	if k == "" || k == "ENTR" {
		return "ENTER"
	}
	return k
}
