// Package casegen genera casos de prueba a partir del análisis de un programa Natural.
//
// Estrategia:
//  1. Un registro/pantalla "nominal" que recorre el camino normal: evita todas las reglas que
//     terminan en error (REINPUT, ESCAPE, TERMINATE, REJECT) y las ramas especiales.
//  2. Un caso por regla que depende de la entrada: cambia solo los campos de esa regla para que
//     se cumpla, y deriva lo esperado (el mensaje del REINPUT, el RC del TERMINATE, los textos
//     que el programa mueve o escribe).
//  3. Casos límite para las comparaciones numéricas (el valor justo antes de que la regla se cumpla).
//  4. En batch: archivo vacío y un lote completo con todos los registros juntos (totales, cortes).
//  5. Las reglas sobre datos de Adabas quedan como casos con precondición: hay que completar el
//     dato de la base de prueba antes de ejecutarlos.
package casegen

import (
	"fmt"
	"math/big"
	"sort"
	"strconv"
	"strings"

	"natural-testlab/internal/codec"
	"natural-testlab/internal/natural"
)

// Expect es lo que se espera de la ejecución. Lo que no se puede derivar del fuente queda en
// Notes y lo valida el usuario al aprobar la línea base.
type Expect struct {
	RC         *int        `json:"rc,omitempty"`
	Texts      []string    `json:"textos,omitempty"`          // deben aparecer en alguna salida
	NotTexts   []string    `json:"textos_ausentes,omitempty"` // no deben aparecer
	MinRecords map[int]int `json:"min_registros,omitempty"`   // work file de salida → mínimo de registros
	Records    map[int]int `json:"registros,omitempty"`       // work file de salida → cantidad exacta de registros
	Notes      []string    `json:"notas,omitempty"`
}

// Case es un caso de prueba.
type Case struct {
	ID            string                      `json:"id"`
	Title         string                      `json:"titulo"`
	Purpose       string                      `json:"que_prueba"`
	Kind          string                      `json:"tipo"` // nominal | regla | limite | vacio | lote | precondicion | salida
	RuleID        string                      `json:"regla,omitempty"`
	Field         string                      `json:"campo,omitempty"` // en robustez: el campo sin validar que se altera
	Line          int                         `json:"linea,omitempty"`
	WorkFiles     map[int][]map[string]string `json:"work_files,omitempty"`
	Screens       []map[string]string         `json:"pantallas,omitempty"` // "_TECLA": ENTER | PF3 ...
	Params        map[string]string           `json:"parametros,omitempty"`
	Expect        Expect                      `json:"esperado"`
	Preconditions []string                    `json:"precondiciones,omitempty"`
	DBChecks      []DBCheck                   `json:"verificar_adabas,omitempty"` // precondiciones verificables con ntl precondiciones
	Pending       string                      `json:"pendiente,omitempty"`        // qué falta completar antes de ejecutarlo
	// AdabasReal: el caso graba de verdad en Adabas (STORE/UPDATE/DELETE). Por defecto se simula; se
	// marca solo cuando hace falta (p. ej. el programa vuelve a leer lo que grabó) y con motivo.
	AdabasReal   bool   `json:"adabas_real,omitempty"`
	AdabasReason string `json:"adabas_motivo,omitempty"`
	Origin       string `json:"origen"` // generado | manual
}

// KeyField es el nombre especial para la tecla en una pantalla.
const KeyField = "_TECLA"

// PFKey es la variable de sistema con la tecla presionada: en los valores de un caso, la tecla.
const PFKey = "*PF-KEY"

type gen struct {
	a       *natural.Analysis
	inputs  map[string]bool
	fields  map[string]*natural.Field
	aliases map[string]natural.Alias // redefiniciones de campos de entrada
	nominal map[string]string
	cases   []Case
}

// Generate genera los casos para el análisis.
func Generate(a *natural.Analysis) []Case {
	g := &gen{a: a, inputs: a.InputFields(), fields: map[string]*natural.Field{}}
	for name := range g.inputs {
		if f := a.Data.Lookup(name); f != nil {
			g.fields[name] = f
		}
	}
	g.aliases = map[string]natural.Alias{}
	for name, al := range a.Data.Aliases() {
		if g.inputs[name] && g.inputs[al.Base] {
			g.aliases[name] = al
		}
	}
	if len(a.Screens) > 0 {
		g.inputs[PFKey] = true // la tecla que se presiona es parte de la entrada
	}
	g.nominal = g.buildNominal()
	g.consistentNominal()
	if g.inputs[PFKey] {
		g.nominal[PFKey] = "ENTR" // así guarda Natural el Enter en *PF-KEY
	}

	switch a.Kind {
	case natural.KindOnline:
		g.online()
	case natural.KindSubprogram:
		g.subprogram()
	default:
		g.batch()
	}
	for i := range g.cases {
		g.cases[i].ID = fmt.Sprintf("C%02d", i+1)
		g.cases[i].Origin = "generado"
	}
	return g.cases
}

// --- reglas y valores ---

func isErrorEffect(effects []string) bool {
	for _, e := range effects {
		for _, p := range []string{"REINPUT", "TERMINATE", "ESCAPE TOP", "ESCAPE ROUTINE", "REJECT", "STOP"} {
			if strings.HasPrefix(e, p) {
				return true
			}
		}
	}
	return false
}

func (g *gen) inputRules() []natural.Rule {
	var out []natural.Rule
	for _, r := range g.a.Rules {
		if r.Source == "entrada" {
			out = append(out, r)
		}
	}
	return out
}

// candidates devuelve valores de prueba para un campo: los literales de sus comparaciones,
// sus vecinos (límites) y valores genéricos según el formato.
func (g *gen) candidates(name string) []string {
	f := g.fields[name]
	var out []string
	seen := map[string]bool{}
	add := func(v string) {
		if !seen[v] && fits(f, v) {
			seen[v] = true
			out = append(out, v)
		}
	}
	if name == PFKey {
		add("ENTR")
		for _, r := range g.a.Rules {
			for _, c := range r.Comparisons {
				if c.Field == PFKey && c.ValueField == "" {
					add(strings.ToUpper(unquote(c.Value)))
				}
			}
		}
		add("PF24") // una tecla que el programa no trata
		return out
	}
	numeric := f != nil && isNumericFormat(f.Format)
	if f != nil {
		add(typical(f)) // primero el valor típico: en caso de empate, el nominal es "normal"
	}
	for _, r := range g.a.Rules {
		for _, c := range r.Comparisons {
			if c.Field != name || c.Value == "" {
				continue
			}
			if c.Op == "MASK" || c.Op == "NOT MASK" {
				if toks, ok := parseMask(c.Value); ok {
					good, bad := maskValues(toks)
					add(good)
					for _, k := range sortedKeys(bad) {
						b := bad[k]
						if f != nil && isNumericFormat(f.Format) && !fits(f, b) {
							b = codec.RawPrefix + b // letras en un numérico: se graban tal cual
						}
						add(b)
					}
				}
				continue
			}
			v := unquote(c.Value)
			if f != nil && f.Format == "B" {
				v = binLiteral(v, f.Length)
			}
			if f != nil && (f.Format == "D" || f.Format == "T") {
				v = dateLiteral(v)
			}
			add(v)
			if numeric {
				for _, d := range neighbours(v, f.Decimals) {
					add(d)
				}
			}
		}
	}
	// un N que se controla contra el signo (IF #N < 0): Natural acepta N con signo
	if f != nil && f.Format == "N" {
		for _, r := range g.a.Rules {
			for _, c := range r.Comparisons {
				if c.Field == name && (c.Op == "<" || c.Op == ">=") && orZero(unquote(c.Value)) == "0" && !seen["-1"] {
					seen["-1"] = true
					out = append(out, "-1")
				}
			}
		}
	}
	if f == nil {
		add("X")
		return out
	}
	switch {
	case numeric:
		for _, v := range []string{typical(f), "1", "100", "0", maxValue(f), "-1"} {
			add(v)
		}
	case f.Format == "A":
		for _, v := range []string{typical(f), "X", "Z", "9", "ABC", ""} {
			add(v)
		}
	case f.Format == "L":
		add("X")
		add("")
	default:
		add(typical(f))
	}
	return out
}

// typical arma un valor "normal" según el nombre y el formato del campo.
func typical(f *natural.Field) string {
	n := strings.ToUpper(f.Name)
	if n == "FILLER" || strings.HasPrefix(n, "FILLER@") {
		return "" // relleno: en blanco
	}
	switch f.Format {
	case "N", "P", "I":
		if strings.Contains(n, "FECHA") && f.Length+f.Decimals == 8 {
			return "20261201"
		}
		if (strings.Contains(n, "PERIODO") || strings.Contains(n, "AAAAMM")) && f.Length+f.Decimals == 6 {
			return "202612"
		}
		v := "12345"
		if f.Format == "I" && f.Length == 1 {
			v = "12"
		}
		if f.Length < len(v) {
			v = strings.Repeat("1", max(1, f.Length))
		}
		if f.Decimals > 0 {
			v += "." + strings.Repeat("5", f.Decimals)
		}
		return v
	case "A":
		if strings.Contains(n, "CUENTA") || strings.Contains(n, "NRO") || strings.Contains(n, "NUM") {
			return padNum("12345", f.Length)
		}
		v := "PRUEBA"
		if len(v) > f.Length {
			v = v[:f.Length]
		}
		return v
	case "D":
		return "20261201"
	case "L":
		return "X"
	}
	return ""
}

func padNum(s string, n int) string {
	if n < len(s) {
		return s[len(s)-n:]
	}
	return strings.Repeat("0", n-len(s)) + s
}

func isNumericFormat(f string) bool { return f == "N" || f == "P" || f == "I" }

func maxValue(f *natural.Field) string {
	switch f.Format {
	case "I":
		return map[int]string{1: "127", 2: "32767", 4: "2147483647"}[f.Length]
	}
	v := strings.Repeat("9", max(1, f.Length))
	if f.Decimals > 0 {
		v += "." + strings.Repeat("9", f.Decimals)
	}
	return v
}

func fits(f *natural.Field, v string) bool {
	if f == nil {
		return true
	}
	if rest, ok := strings.CutPrefix(v, codec.RawPrefix); ok {
		return len(rest) <= max(f.Bytes(), f.Length)
	}
	switch f.Format {
	case "B":
		_, err := codec.BinaryHex(v, f.Length)
		return err == nil
	case "D", "T":
		return codec.CheckDateTime(v, f.Format) == nil
	case "A":
		return len([]rune(v)) <= f.Length
	case "N", "P", "I":
		r, ok := new(big.Rat).SetString(v)
		if !ok {
			return false
		}
		if f.Format == "N" && r.Sign() < 0 {
			return false // N sin signo en la práctica
		}
		ip, frac, _ := strings.Cut(strings.TrimPrefix(v, "-"), ".")
		if len(strings.TrimRight(frac, "0")) > f.Decimals {
			return false
		}
		if f.Format == "I" {
			lim := map[int]int64{1: 127, 2: 32767, 4: 2147483647}[f.Length]
			return r.IsInt() && r.Num().IsInt64() && abs(r.Num().Int64()) <= lim
		}
		return len(strings.TrimLeft(ip, "0")) <= f.Length
	}
	return true
}

func abs(n int64) int64 {
	if n < 0 {
		return -n
	}
	return n
}

// neighbours devuelve v-ε y v+ε (ε = la unidad del último decimal).
func neighbours(v string, decimals int) []string {
	r, ok := new(big.Rat).SetString(v)
	if !ok {
		return nil
	}
	eps := new(big.Rat).SetFrac64(1, pow10(decimals))
	lo := new(big.Rat).Sub(r, eps)
	hi := new(big.Rat).Add(r, eps)
	return []string{lo.FloatString(decimals), hi.FloatString(decimals)}
}

func pow10(n int) int64 {
	p := int64(1)
	for i := 0; i < n; i++ {
		p *= 10
	}
	return p
}

func unquote(v string) string {
	if len(v) >= 2 && (v[0] == '\'' || v[0] == '"') {
		v = v[1 : len(v)-1]
	}
	if strings.TrimSpace(v) == "" {
		return ""
	}
	return v
}

// eval dice si el valor cumple la comparación. ok = false si no se puede evaluar.
func eval(c natural.Comparison, v string, f *natural.Field) (result, ok bool) {
	if c.ValueField != "" {
		return false, false
	}
	if c.Op == "MASK" || c.Op == "NOT MASK" {
		return evalMask(c, v, f)
	}
	if c.Op == "IS" || c.Op == "IS NOT" {
		_, err := strconv.ParseFloat(strings.TrimSpace(v), 64)
		res := strings.HasPrefix(c.Value, "N") && err == nil || strings.HasPrefix(c.Value, "A")
		if c.Op == "IS NOT" {
			res = !res
		}
		return res, true
	}
	lit := unquote(c.Value)
	if f != nil && f.Format == "L" && (c.Op == "=" || c.Op == "!=") {
		res := truthy(v) == truthy(lit)
		return res == (c.Op == "="), true
	}
	if f != nil && (f.Format == "D" || f.Format == "T") {
		lit = dateLiteral(lit)
	}
	var cmp int
	if f != nil && f.Format == "B" && c.Op != "THRU" {
		a, err1 := codec.BinaryHex(v, f.Length)
		b, err2 := codec.BinaryHex(binLiteral(lit, f.Length), f.Length)
		if err1 != nil || err2 != nil {
			return false, false
		}
		cmp = strings.Compare(a, b)
	} else if f != nil && isNumericFormat(f.Format) {
		a, ok1 := new(big.Rat).SetString(orZero(v))
		b, ok2 := new(big.Rat).SetString(orZero(lit))
		if !ok1 || !ok2 {
			return false, false
		}
		cmp = a.Cmp(b)
		if c.Op == "THRU" {
			t, ok3 := new(big.Rat).SetString(unquote(c.Thru))
			return ok3 && cmp >= 0 && a.Cmp(t) <= 0, ok3
		}
	} else {
		cmp = strings.Compare(strings.TrimRight(v, " "), strings.TrimRight(lit, " "))
		if c.Op == "THRU" {
			return cmp >= 0 && strings.TrimRight(v, " ") <= unquote(c.Thru), true
		}
	}
	switch c.Op {
	case "=":
		return cmp == 0, true
	case "!=":
		return cmp != 0, true
	case "<":
		return cmp < 0, true
	case "<=":
		return cmp <= 0, true
	case ">":
		return cmp > 0, true
	case ">=":
		return cmp >= 0, true
	}
	return false, false
}

func orZero(s string) string {
	if strings.TrimSpace(s) == "" {
		return "0"
	}
	return strings.TrimSpace(s)
}

// ruleFires dice si la regla se cumple con estos valores (solo comparaciones evaluables).
func (g *gen) ruleFires(r natural.Rule, values map[string]string) (fires, ok bool) {
	if r.Kind == "NONE" {
		v, has := values[r.DecideField]
		if !has {
			return false, false
		}
		for _, x := range r.Values {
			if lo, hi, ok := strings.Cut(x, ":"); ok && !strings.HasPrefix(x, "'") {
				in, known := eval(natural.Comparison{Field: r.DecideField, Op: "THRU", Value: lo, Thru: hi}, v, g.fields[r.DecideField])
				if !known {
					return false, false
				}
				if in {
					return false, true
				}
				continue
			}
			if !strings.HasPrefix(x, "'") && !strings.HasPrefix(x, `"`) && !isNum(x) {
				return false, false // algún VALUE es una variable del programa: no se puede evaluar
			}
			if unquote(x) == strings.TrimRight(v, " ") {
				return false, true
			}
		}
		return true, true
	}
	if len(r.Comparisons) == 0 {
		return false, false
	}
	switch ruleTree(r).eval(func(i int) tri { return g.evalComp(r.Comparisons[i], values) }) {
	case isTrue:
		return true, true
	case isFalse:
		return false, true
	}
	return false, false
}

// buildNominal elige, campo por campo, un valor que no dispare ninguna regla de error ni rama
// especial. En DECIDE ON VALUE se elige el primer VALUE que no sea un error.
func (g *gen) buildNominal() map[string]string {
	nom := map[string]string{}
	names := make([]string, 0, len(g.fields))
	for n := range g.fields {
		names = append(names, n)
	}
	sort.Strings(names)
	rules := g.inputRules()
	for _, name := range names {
		best := ""
		bestScore := -1
		for _, cand := range g.candidates(name) {
			score := 0
			for _, r := range rules {
				if !mentions(r, name) {
					continue
				}
				fires, ok := g.ruleFires(r, map[string]string{name: cand})
				if !ok {
					continue
				}
				switch {
				case r.Kind == "VALUE" && fires && !isErrorEffect(r.Effects):
					score += 2 // un VALUE "bueno": es el camino normal del DECIDE
				case fires && isErrorEffect(r.Effects):
					score -= 100
				case fires:
					score -= 10 // rama especial (p. ej. importe alto): no es el nominal
				}
			}
			if score > bestScore || best == "" && bestScore == -1 {
				best, bestScore = cand, score
			}
		}
		nom[name] = best
	}
	return nom
}

func mentions(r natural.Rule, field string) bool {
	if r.DecideField == field {
		return true
	}
	for _, c := range r.Comparisons {
		if c.Field == field {
			return true
		}
	}
	return false
}

// rule devuelve la regla por ID.
func (g *gen) rule(id string) *natural.Rule {
	for i := range g.a.Rules {
		if g.a.Rules[i].ID == id {
			return &g.a.Rules[i]
		}
	}
	return nil
}

// ancestors devuelve las reglas que contienen a r, de la más externa a la más interna.
func (g *gen) ancestors(r natural.Rule) []natural.Rule {
	var out []natural.Rule
	for p := g.rule(r.Parent); p != nil && len(out) < 10; p = g.rule(p.Parent) {
		out = append([]natural.Rule{*p}, out...)
	}
	return out
}

// context arma los valores para llegar a la regla: el nominal más lo necesario para cumplir
// cada regla que la contiene (p. ej. el VALUE 'B' de un DECIDE).
func (g *gen) context(r natural.Rule) map[string]string {
	vals := copyMap(g.nominal)
	for _, p := range g.ancestors(r) {
		if p.Source != "entrada" {
			continue
		}
		if fires, ok := g.ruleFires(p, vals); ok && fires {
			continue
		}
		if v := g.search(p, vals, nil); v != nil {
			vals = v
		}
	}
	return vals
}

// collateral cuenta cuántas otras reglas de error se cumplen con estos valores: en un caso
// tiene que dispararse solo la regla que se prueba.
func (g *gen) collateral(vals map[string]string, skip map[string]bool) int {
	n := 0
	for _, o := range g.inputRules() {
		if skip[o.ID] || !isErrorEffect(o.Effects) {
			continue
		}
		if fires, ok := g.ruleFires(o, vals); ok && fires {
			n++
		}
	}
	return n
}

// search busca, partiendo de base, valores de los campos de r para que r se cumpla,
// con la menor cantidad de otras reglas de error disparadas.
func (g *gen) search(r natural.Rule, base map[string]string, skip map[string]bool) map[string]string {
	fields := ruleFields(r)
	if r.Kind == "NONE" {
		fields = []string{r.DecideField}
	}
	var best map[string]string
	bestCost := 1 << 30
	consider := func(vals map[string]string) {
		if fires, ok := g.ruleFires(r, vals); !ok || !fires {
			return
		}
		if cost := g.collateral(vals, skip); cost < bestCost {
			best, bestCost = copyMap(vals), cost
		}
	}
	vals := copyMap(base)
	for _, f := range fields {
		for _, cand := range g.candidates(f) {
			vals[f] = cand
			consider(vals)
		}
		vals[f] = base[f]
	}
	if len(fields) == 2 && best == nil {
		for _, c1 := range g.candidates(fields[0]) {
			for _, c2 := range g.candidates(fields[1]) {
				vals[fields[0]], vals[fields[1]] = c1, c2
				consider(vals)
			}
		}
	}
	if best == nil && r.Kind != "NONE" { // AND de varios campos, comparaciones entre campos, lógica mixta
		for _, term := range ruleTree(r).dnf(false, 8) {
			if v := g.satisfy(r, term, base); v != nil {
				consider(v)
			}
		}
	}
	return best
}

// trigger busca valores para que la regla se cumpla, cambiando solo lo necesario.
// Si la regla tiene OR (o es un VALUE con varios valores), devuelve una variante por comparación.
func (g *gen) trigger(r natural.Rule) []map[string]string {
	base := g.context(r)
	skip := map[string]bool{r.ID: true}
	for _, p := range g.ancestors(r) {
		skip[p.ID] = true
	}
	if r.Expr != "" { // lógica mixta: un caso por cada forma de cumplirla (hasta 4)
		var variants []map[string]string
		for _, term := range ruleTree(r).dnf(false, 8) {
			v := g.satisfy(r, term, base)
			if v == nil {
				continue
			}
			if fires, ok := g.ruleFires(r, v); ok && fires {
				variants = append(variants, v)
			}
			if len(variants) == 4 {
				break
			}
		}
		return variants
	}
	if (r.Logic == "OR" || r.Kind == "VALUE") && len(r.Comparisons) > 1 {
		var variants []map[string]string
		for _, c := range r.Comparisons {
			single := r
			single.Comparisons, single.Logic = []natural.Comparison{c}, ""
			if v := g.search(single, base, skip); v != nil {
				variants = append(variants, v)
			}
		}
		return variants
	}
	if v := g.search(r, base, skip); v != nil {
		return []map[string]string{v}
	}
	return nil
}

// boundary devuelve, para una comparación numérica de desigualdad, el valor justo del otro lado
// (la regla NO se tiene que cumplir).
func (g *gen) boundary(r natural.Rule) (map[string]string, string) {
	if len(r.Comparisons) != 1 {
		return nil, ""
	}
	c := r.Comparisons[0]
	f := g.fields[c.Field]
	if f == nil || !isNumericFormat(f.Format) || c.Value == "" {
		return nil, ""
	}
	n := neighbours(unquote(c.Value), f.Decimals)
	var v string
	switch c.Op {
	case "<":
		v = unquote(c.Value) // el límite mismo no cumple "<"
	case "<=":
		v = n[1]
	case ">":
		v = unquote(c.Value)
	case ">=":
		v = n[0]
	default:
		return nil, ""
	}
	if !fits(f, v) {
		return nil, ""
	}
	vals := g.context(r)
	vals[c.Field] = v
	if fires, ok := g.ruleFires(r, vals); !ok || fires {
		return nil, ""
	}
	return vals, v
}

func ruleFields(r natural.Rule) []string {
	seen := map[string]bool{}
	var out []string
	for _, c := range r.Comparisons {
		if c.Field != "" && !seen[c.Field] {
			seen[c.Field] = true
			out = append(out, c.Field)
		}
	}
	return out
}

func copyMap(m map[string]string) map[string]string {
	out := make(map[string]string, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}

// expectFor deriva lo esperado de los efectos de una regla.
func (g *gen) expectFor(r natural.Rule) Expect {
	var e Expect
	for _, eff := range r.Effects {
		eff = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(eff), "→"))
		switch {
		case strings.HasPrefix(eff, "REINPUT "):
			if msg := unquote(strings.TrimPrefix(eff, "REINPUT ")); msg != "" {
				e.Texts = append(e.Texts, msg)
			}
		case strings.HasPrefix(eff, "TERMINATE"):
			arg := strings.TrimSpace(strings.TrimPrefix(eff, "TERMINATE"))
			if rc, err := strconv.Atoi(arg); err == nil || arg == "" {
				e.RC = &rc
			} else { // TERMINATE #RC: el código sale de una variable
				e.Notes = append(e.Notes, fmt.Sprintf("Termina con TERMINATE %s: verificar el RC (el valor sale de %s).", arg, arg))
			}
		case strings.HasPrefix(eff, "MOVE '"):
			lit := eff[len("MOVE "):]
			if i := strings.Index(lit, "' TO "); i > 0 {
				if msg := unquote(lit[:i+1]); len(msg) >= 3 && g.reachesOutput(strings.TrimSpace(lit[i+5:])) {
					e.Texts = append(e.Texts, msg)
				}
			}
		case strings.HasPrefix(eff, "WRITE WORK FILE "):
			n, _ := strconv.Atoi(strings.TrimPrefix(eff, "WRITE WORK FILE "))
			if e.MinRecords == nil {
				e.MinRecords = map[int]int{}
			}
			e.MinRecords[n] = 1
		case strings.HasPrefix(eff, "WRITE") || strings.HasPrefix(eff, "DISPLAY") || strings.HasPrefix(eff, "PRINT"):
			if i := strings.Index(eff, "'"); i >= 0 {
				if msg := unquote(eff[i:]); msg != "" {
					e.Texts = append(e.Texts, msg)
				}
			}
		}
	}
	return e
}

// reachesOutput dice si el campo termina en una salida (work file grabado o reporte).
func (g *gen) reachesOutput(field string) bool {
	for _, wf := range g.a.WorkFilesOut {
		for _, f := range wf.Fields {
			if f == field {
				return true
			}
		}
	}
	return len(g.a.Reports) > 0 || g.a.Kind == natural.KindOnline
}

// errorTexts son los textos de todas las reglas de error: en el caso nominal no deben aparecer.
func (g *gen) errorTexts() []string {
	var out []string
	seen := map[string]bool{}
	for _, r := range g.a.Rules {
		if !isErrorEffect(r.Effects) {
			continue
		}
		for _, t := range g.expectFor(r).Texts {
			if !seen[t] {
				seen[t] = true
				out = append(out, t)
			}
		}
	}
	return out
}

func describe(r natural.Rule) string {
	eff := ""
	if len(r.Effects) > 0 {
		var parts []string
		for _, e := range r.Effects {
			parts = append(parts, strings.TrimSpace(e))
		}
		eff = " → " + strings.Join(parts, "; ")
	}
	return fmt.Sprintf("Regla %s (línea %d): %s%s", r.ID, r.Line, r.Text, eff)
}

func changed(nominal, vals map[string]string) string {
	return changedOr(nominal, vals, nil)
}

// changedOr describe los campos que cambian respecto del nominal; si no cambia ninguno,
// describe los campos de la regla (el caso coincide con el camino normal).
func changedOr(nominal, vals map[string]string, ruleFields []string) string {
	if s := diffValues(nominal, vals); s != "" || len(ruleFields) == 0 {
		return s
	}
	return describeValues(subset(vals, ruleFields)) + " (igual al camino normal)"
}

func diffValues(nominal, vals map[string]string) string {
	var parts []string
	keys := make([]string, 0, len(vals))
	for k := range vals {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		if vals[k] != nominal[k] {
			v := vals[k]
			if v == "" {
				v = "(blanco)"
			}
			parts = append(parts, fmt.Sprintf("%s = %s", k, v))
		}
	}
	return strings.Join(parts, ", ")
}

// subset devuelve solo los campos de la lista (para armar el registro de un work file o una pantalla).
func subset(vals map[string]string, fields []string) map[string]string {
	out := map[string]string{}
	for _, f := range fields {
		out[f] = vals[f]
	}
	return out
}

func isNum(s string) bool {
	_, err := strconv.ParseFloat(s, 64)
	return err == nil
}

// binLiteral pasa una constante del fuente comparada con un campo B a la notación H'..': en
// Natural IF #B2 = 17760 compara el valor binario con el número decimal.
func binLiteral(v string, n int) string {
	if strings.HasPrefix(strings.ToUpper(v), "H'") {
		if h, err := codec.BinaryHex(v, n); err == nil {
			return "H'" + h + "'"
		}
		return v
	}
	if b, ok := codec.DecimalToBinary(v, n); ok {
		return b
	}
	return v
}

// dateLiteral pasa D'2026-12-01' (o T'...') a 20261201, como se cargan las fechas en los casos.
func dateLiteral(v string) string {
	u := strings.ToUpper(v)
	if len(u) > 3 && (u[0] == 'D' || u[0] == 'T') && u[1] == '\'' && strings.HasSuffix(u, "'") {
		return strings.Map(func(r rune) rune {
			if r >= '0' && r <= '9' {
				return r
			}
			return -1
		}, u[2:len(u)-1])
	}
	return v
}

// truthy es el valor de un campo L como lo graba el codec: TRUE, X o 1 es verdadero.
func truthy(v string) bool {
	v = strings.TrimSpace(v)
	return strings.EqualFold(v, "TRUE") || v == "X" || v == "1"
}
