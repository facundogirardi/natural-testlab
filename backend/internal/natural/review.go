package natural

import (
	"crypto/sha1"
	"encoding/hex"
	"fmt"
	"math"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Review es la revisión estática del programa: qué hace, con qué se relaciona y lo que conviene
// revisar en el código (variables sin uso, validaciones cruzadas, incongruencias de formato,
// código inalcanzable, riesgos con Adabas). Es independiente de los casos de prueba: sale solo
// del fuente y de sus data areas.
type Review struct {
	Summary   string         `json:"resumen"`
	Comment   []string       `json:"comentario,omitempty"` // comentario de cabecera del fuente
	Relations []Relation     `json:"relaciones"`
	Findings  []Finding      `json:"hallazgos"`
	Counts    map[string]int `json:"por_severidad"`
	Variables int            `json:"variables"` // campos elementales propios revisados
}

// Relation es algo con lo que el programa se relaciona: data areas, mapas, subrutinas,
// subprogramas, archivos Adabas, work files y reportes.
type Relation struct {
	Kind   string `json:"tipo"`
	Name   string `json:"nombre"`
	Detail string `json:"detalle,omitempty"`
	Lines  []int  `json:"lineas,omitempty"`
	Note   string `json:"nota,omitempty"` // algo a revisar: no cargada, no se usa...
}

// Finding es un hallazgo de la revisión.
type Finding struct {
	Severity string `json:"severidad"` // alta | media | baja | info
	Category string `json:"categoria"`
	Line     int    `json:"linea,omitempty"`
	Field    string `json:"campo,omitempty"`
	Message  string `json:"mensaje"`
	Hint     string `json:"sugerencia,omitempty"`
	// Key identifica el hallazgo aunque se muevan las líneas del fuente (sirve para descartarlo).
	Key string `json:"clave"`
	// Dismissed: alguien decidió que no es un problema (no se cuenta ni sale en los reportes).
	Dismissed *Dismissal `json:"descartado,omitempty"`
}

// Dismissal es la decisión de que un hallazgo no es un problema.
type Dismissal struct {
	By     string    `json:"por"`
	Reason string    `json:"motivo,omitempty"`
	At     time.Time `json:"fecha"`
}

var digitsRe = regexp.MustCompile(`\d+`)

// FindingKey: categoría, campo y mensaje sin números (las líneas cambian al editar el fuente).
func FindingKey(f Finding) string {
	sum := sha1.Sum([]byte(f.Category + "|" + f.Field + "|" + digitsRe.ReplaceAllString(f.Message, "#")))
	return hex.EncodeToString(sum[:6])
}

// Severidades, de mayor a menor.
const (
	SevHigh = "alta"
	SevMed  = "media"
	SevLow  = "baja"
	SevInfo = "info"
)

// Severities es el orden de las severidades.
var Severities = []string{SevHigh, SevMed, SevLow, SevInfo}

// Categorías de hallazgo.
const (
	CatUnused      = "variable sin uso"
	CatWriteOnly   = "se asigna y no se usa"
	CatNoValue     = "se usa sin valor"
	CatCross       = "validación cruzada"
	CatContradict  = "condición contradictoria"
	CatFormat      = "incongruencia de formato"
	CatTruncate    = "truncamiento"
	CatDead        = "código inalcanzable"
	CatSubroutine  = "subrutina"
	CatUnvalidated = "campo sin validación"
	CatOrder       = "orden de validación"
	CatAdabas      = "Adabas"
	CatRuntime     = "error en ejecución"
)

// Tipos de relación.
const (
	RelDataArea  = "data area"
	RelMap       = "mapa"
	RelSubInt    = "subrutina interna"
	RelSubExt    = "subrutina externa"
	RelCallnat   = "subprograma (CALLNAT)"
	RelFetch     = "programa (FETCH)"
	RelCopycode  = "copycode (INCLUDE)"
	RelAdabas    = "archivo Adabas"
	RelWorkIn    = "work file de entrada"
	RelWorkOut   = "work file de salida"
	RelReport    = "reporte"
	RelParameter = "parámetros"
)

// ---------------------------------------------------------------------------------------------
// estructura de bloques

type blocks struct {
	sts     []stmt
	sub     []string // subrutina que contiene cada sentencia ("" = cuerpo principal)
	decide  []int    // DECIDE dueño de cada VALUE/NONE (-1)
	closeOf map[int]int
	subs    map[string][2]int // subrutina → índices de DEFINE y END-SUBROUTINE
}

var extraOpen = toSet("AT ON BEFORE")
var extraClose = toSet("END-ENDDATA END-BREAK END-ERROR END-START END-TOPPAGE END-ENDPAGE END-BEFORE END-SUBROUTINE")

func (b *blocks) opener(i int) bool {
	s := b.sts[i]
	k := s.kw(0)
	switch {
	case k == "READ" && s.kw(1) == "WORK":
		return !slices.Contains(s.Toks, "ONCE")
	case k == "FIND" && s.kw(1) == "NUMBER":
		return false
	case k == "DEFINE":
		return s.kw(1) == "SUBROUTINE"
	case extraOpen[k]:
		return true
	}
	return blockOpen[k]
}

func (b *blocks) closer(i int) bool {
	k := b.sts[i].kw(0)
	return blockClose[k] || extraClose[k]
}

func newBlocks(sts []stmt) *blocks {
	b := &blocks{sts: sts, sub: make([]string, len(sts)), decide: make([]int, len(sts)), closeOf: map[int]int{}, subs: map[string][2]int{}}
	var stack, decides []int
	cur, curStart := "", -1
	for i, s := range sts {
		b.decide[i] = -1
		k := s.kw(0)
		if k == "DEFINE" && s.kw(1) == "SUBROUTINE" {
			cur, curStart = s.kw(2), i
		}
		b.sub[i] = cur
		if (k == "VALUE" || k == "NONE") && len(decides) > 0 {
			b.decide[i] = decides[len(decides)-1]
		}
		if b.closer(i) && len(stack) > 0 {
			open := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			b.closeOf[open] = i
			if sts[open].kw(0) == "DECIDE" && len(decides) > 0 {
				decides = decides[:len(decides)-1]
			}
		}
		if k == "END-SUBROUTINE" && cur != "" {
			b.subs[cur] = [2]int{curStart, i}
			cur = ""
		}
		if b.opener(i) {
			stack = append(stack, i)
			if k == "DECIDE" {
				decides = append(decides, i)
			}
		}
	}
	if cur != "" {
		b.subs[cur] = [2]int{curStart, len(sts) - 1}
	}
	return b
}

// scopeEnd es el índice donde termina el bloque que contiene a la sentencia i: lo que está entre
// i y ese índice se ejecuta después de i en la misma pasada.
func (b *blocks) scopeEnd(i int) int {
	depth := 0
	for j := i; j < len(b.sts); j++ {
		k := b.sts[j].kw(0)
		if j > i && depth == 0 && (k == "ELSE" || k == "WHEN" || k == "VALUE" || k == "NONE" || k == "ANY" || k == "ALL") {
			return j
		}
		if b.opener(j) {
			depth++
		}
		if b.closer(j) {
			if depth--; depth < 0 {
				return j
			}
		}
	}
	return len(b.sts)
}

func (b *blocks) end(open int) int {
	if e, ok := b.closeOf[open]; ok {
		return e
	}
	return len(b.sts)
}

// ---------------------------------------------------------------------------------------------
// uso de los campos

type usage struct {
	d        *DataDef
	parent   map[*Field]*Field
	redefOf  map[*Field]*Field   // campo de un REDEFINE → campo redefinido
	redefs   map[*Field][]*Field // campo redefinido → campos elementales de sus REDEFINE
	inRedef  map[*Field]bool
	read     map[*Field][]int // índices de sentencia
	write    map[*Field][]int
	dbViews  map[*Field]bool // vistas que se leen de Adabas
	dbRead   map[int]bool    // sentencias que leen de Adabas (asignan los campos de la vista)
	stViews  map[*Field]bool // vistas que se graban (STORE / UPDATE)
	inputs   map[string]bool
	opaque   []string // mapas o copycodes que usa y no se cargaron: no se sabe qué campos usan
	all      []*Field // todos los campos, en orden
	relCache map[*Field][]*Field
}

func (a *Analysis) usage(sts []stmt) *usage {
	u := &usage{d: a.Data, parent: map[*Field]*Field{}, redefOf: map[*Field]*Field{}, redefs: map[*Field][]*Field{},
		inRedef: map[*Field]bool{}, read: map[*Field][]int{}, write: map[*Field][]int{}, dbViews: map[*Field]bool{},
		stViews: map[*Field]bool{}, dbRead: map[int]bool{}, inputs: a.InputFields(), relCache: map[*Field][]*Field{}}
	var walk func(fs []*Field, p *Field, base *Field)
	walk = func(fs []*Field, p *Field, base *Field) {
		for _, f := range fs {
			u.all = append(u.all, f)
			if p != nil {
				u.parent[f] = p
			}
			b := base
			if f.Redefine {
				b = a.Data.byName[f.Name]
			}
			if b != nil && f != b && !f.Redefine {
				u.inRedef[f] = true
				u.redefOf[f] = b
				if !f.IsGroup() {
					u.redefs[b] = append(u.redefs[b], f)
				}
			}
			walk(f.Children, f, b)
		}
	}
	walk(a.Data.Roots, nil, nil)

	mark := func(m map[*Field][]int, f *Field, i int) {
		if f != nil {
			m[f] = append(m[f], i)
		}
	}
	refs := func(toks []string, fn func(f *Field, top bool)) {
		depth := 0
		for _, t := range toks {
			switch t {
			case "(":
				depth++
				continue
			case ")":
				depth--
				continue
			}
			if f := a.Data.Lookup(t); f != nil {
				fn(f, depth <= 0)
			}
		}
	}
	readAll := func(toks []string, i int) { refs(toks, func(f *Field, _ bool) { mark(u.read, f, i) }) }
	// writeTop marca como asignados los campos fuera de paréntesis; los de adentro (subíndices) se leen
	writeTop := func(toks []string, i int, alsoRead bool) {
		refs(toks, func(f *Field, top bool) {
			if top {
				mark(u.write, f, i)
				if alsoRead {
					mark(u.read, f, i)
				}
			} else {
				mark(u.read, f, i)
			}
		})
	}
	idx := func(toks []string, words ...string) int {
		depth := 0
		for j, t := range toks {
			if t == "(" {
				depth++
			} else if t == ")" {
				depth--
			} else if depth == 0 && slices.Contains(words, t) {
				return j
			}
		}
		return -1
	}
	viewAt := map[int]*Field{}
	for _, d := range a.Adabas {
		if d.View != "" {
			viewAt[d.Line] = a.Data.Lookup(d.View)
		}
	}
	screens := map[int][]string{}
	for _, sc := range a.Screens {
		screens[sc.Line] = sc.Fields
	}
	// mapas (INPUT/WRITE USING MAP o FORM) y copycodes (INCLUDE): los campos que usan cuentan
	// como leídos y asignados (un mapa muestra y recibe). Si no se cargaron, no se sabe.
	external := func(kind, name string, i int, listed bool) {
		if listed { // INPUT USING MAP 'X' #A #B: los campos están en la sentencia
			return
		}
		if strings.HasPrefix(name, "#") || strings.HasPrefix(name, "Ñ") || name == "" {
			u.opaque = appendUnique(u.opaque, kind+" en variable (línea "+strconv.Itoa(sts[i].Line)+")")
			return
		}
		src := ""
		if a.load != nil {
			src = a.load(name)
		}
		if src == "" {
			u.opaque = appendUnique(u.opaque, kind+" "+name)
			return
		}
		for _, l := range splitLines(src) {
			for _, t := range tokenize(l.Text) {
				if f := a.Data.Lookup(t); f != nil {
					mark(u.read, f, i)
					mark(u.write, f, i)
				}
			}
		}
	}
	for i, s := range sts {
		if s.kw(0) == "INCLUDE" {
			external("copycode", s.kw(1), i, false)
		}
		for j := 0; j+2 < len(s.Toks); j++ {
			if s.Toks[j] == "USING" && (s.Toks[j+1] == "MAP" || s.Toks[j+1] == "FORM") {
				listed := false
				for _, t := range s.Toks[j+3:] {
					if a.Data.Lookup(t) != nil {
						listed = true
					}
				}
				external("mapa", strings.Trim(s.Toks[j+2], `'"`), i, listed)
			}
		}
	}
	for i, s := range sts {
		k := s.kw(0)
		toks := s.Toks
		switch {
		case k == "DEFINE" || k == "END-SUBROUTINE" || k == "PERFORM" || k == "ESCAPE":
		case k == "MOVE":
			if t := idx(toks, "TO"); t > 0 {
				readAll(toks[1:t], i)
				writeTop(toks[t+1:], i, false)
			} else {
				readAll(toks, i)
			}
		case k == "RESET":
			writeTop(toks[1:], i, false)
		case k == "ASSIGN" || k == "COMPUTE" || isAssignment(toks):
			if t := idx(toks, "="); t > 0 {
				writeTop(toks[:t], i, false)
				readAll(toks[t+1:], i)
			}
		case k == "ADD" || k == "SUBTRACT" || k == "MULTIPLY" || k == "DIVIDE":
			if g := idx(toks, "GIVING"); g > 0 {
				readAll(toks[:g], i)
				rest := toks[g+1:]
				if r := idx(rest, "REMAINDER"); r >= 0 {
					writeTop(rest[r+1:], i, false)
					rest = rest[:r]
				}
				writeTop(rest, i, false)
				break
			}
			if k == "MULTIPLY" {
				if t := idx(toks, "BY"); t > 0 {
					writeTop(toks[1:t], i, false)
					readAll(toks[t+1:], i)
				}
				break
			}
			sep := map[string]string{"ADD": "TO", "SUBTRACT": "FROM", "DIVIDE": "INTO"}[k]
			if t := idx(toks, sep); t > 0 {
				readAll(toks[1:t], i)
				rest := toks[t+1:]
				if r := idx(rest, "REMAINDER"); r >= 0 {
					writeTop(rest[r+1:], i, false)
					rest = rest[:r]
				}
				writeTop(rest, i, false)
			} else {
				readAll(toks, i)
			}
		case k == "COMPRESS" || k == "SEPARATE":
			if t := idx(toks, "INTO"); t > 0 {
				readAll(toks[1:t], i)
				writeTop(toks[t+1:], i, false)
			} else {
				readAll(toks, i)
			}
		case k == "EXAMINE":
			g := idx(toks, "GIVING")
			body := toks
			if g > 0 {
				body = toks[:g]
				writeTop(toks[g+1:], i, false)
			}
			if slices.Contains(body, "REPLACE") || slices.Contains(body, "DELETE") {
				writeTop(body, i, true)
			} else {
				readAll(body, i)
			}
		case k == "READ" && s.kw(1) == "WORK":
			writeTop(toks[2:], i, false)
		case k == "INPUT":
			for _, name := range screens[s.Line] {
				if f := a.Data.Lookup(name); f != nil {
					mark(u.write, f, i)
					mark(u.read, f, i)
				}
			}
			readAll(toks, i)
		case k == "CALLNAT" || k == "SORT" || k == "OBTAIN":
			writeTop(toks[1:], i, true)
		case k == "FOR":
			if len(toks) > 1 {
				writeTop(toks[1:2], i, true)
				readAll(toks[2:], i)
			}
		case k == "READ" || k == "FIND" || k == "HISTOGRAM" || k == "GET":
			v := viewAt[s.Line]
			if v != nil {
				u.dbViews[v] = true
				u.dbRead[i] = true
				// cada registro leído cambia los campos de la vista
				var all func(f *Field)
				all = func(f *Field) {
					if f != v {
						mark(u.write, f, i)
					}
					for _, c := range f.Children {
						all(c)
					}
				}
				all(v)
			}
			refs(toks[1:], func(f *Field, _ bool) {
				if f != v {
					mark(u.read, f, i)
				}
			})
		case k == "STORE" || k == "UPDATE" || k == "DELETE":
			if v := viewAt[s.Line]; v != nil && k != "DELETE" {
				u.stViews[v] = true
				var all func(f *Field)
				all = func(f *Field) {
					mark(u.read, f, i)
					for _, c := range f.Children {
						all(c)
					}
				}
				all(v)
			}
			readAll(toks[1:], i)
		default:
			readAll(toks, i)
		}
	}
	return u
}

func (u *usage) ancestors(f *Field) []*Field {
	var out []*Field
	for p := u.parent[f]; p != nil; p = u.parent[p] {
		out = append(out, p)
	}
	return out
}

// related son los campos cuyo uso cuenta como uso de f: f, sus grupos, el campo que redefine
// (o los que lo redefinen) y los grupos de estos.
func (u *usage) related(f *Field) []*Field {
	if r, ok := u.relCache[f]; ok {
		return r
	}
	seen := map[*Field]bool{}
	var out []*Field
	add := func(x *Field) {
		if x != nil && !seen[x] {
			seen[x] = true
			out = append(out, x)
		}
	}
	// hacia arriba, hasta el final: grupos y campos redefinidos (un REDEFINE puede estar dentro
	// de otro: #DD dentro de REDEFINE #FECHA dentro de REDEFINE #REG)
	add(f)
	for i := 0; i < len(out); i++ {
		x := out[i]
		add(u.parent[x])
		if b := u.redefOf[x]; b != nil {
			add(b)
			if b.IsGroup() {
				for _, e := range b.Elementary() {
					add(e)
				}
			}
		}
	}
	// hacia abajo: lo que redefine a cualquiera de ellos (también anidado)
	for i := 0; i < len(out); i++ {
		for _, r := range u.redefs[out[i]] {
			add(r)
		}
	}
	u.relCache[f] = out
	return out
}

// assigned dice si el código le asigna un valor a f (sin contar las lecturas de Adabas, que
// llenan los campos de la vista).
func (u *usage) assigned(f *Field) bool {
	for _, x := range u.related(f) {
		for _, i := range u.write[x] {
			if !u.dbRead[i] {
				return true
			}
		}
	}
	return false
}

func (u *usage) any(m map[*Field][]int, f *Field) bool {
	for _, x := range u.related(f) {
		if len(m[x]) > 0 {
			return true
		}
	}
	return false
}

// writtenIn dice si f (o algo relacionado) se asigna en alguna sentencia de (from, to).
func (u *usage) writtenIn(f *Field, from, to int) bool {
	for _, x := range u.related(f) {
		for _, i := range u.write[x] {
			if i > from && i < to {
				return true
			}
		}
	}
	return false
}

func (u *usage) viewOf(f *Field) *Field {
	for p := f; p != nil; p = u.parent[p] {
		if p.DDM != "" {
			return p
		}
	}
	return nil
}

// ---------------------------------------------------------------------------------------------
// revisión

type reviewer struct {
	a          *Analysis
	structured bool // tiene DEFINE DATA (en modo reporte las variables se definen en el código)
	sts        []stmt
	b          *blocks
	u          *usage
	out        []Finding
	seen       map[string]bool
	rules      map[string]*Rule
}

func (rv *reviewer) add(f Finding) {
	key := f.Category + "|" + strconv.Itoa(f.Line) + "|" + f.Field + "|" + f.Message
	if rv.seen[key] {
		return
	}
	rv.seen[key] = true
	f.Key = FindingKey(f)
	rv.out = append(rv.out, f)
}

func (rv *reviewer) line(i int) int {
	if i >= 0 && i < len(rv.sts) {
		return rv.sts[i].Line
	}
	return 0
}

// review arma la revisión. sts son las sentencias del cuerpo (las mismas con las que se
// numeraron las reglas).
func (a *Analysis) review(src string, sts []stmt) *Review {
	rv := &reviewer{a: a, sts: sts, b: newBlocks(sts), seen: map[string]bool{}, rules: map[string]*Rule{}}
	rv.u = a.usage(sts)
	rv.structured = defineDataRe.MatchString(src) && !strings.Contains(strings.ToUpper(src), ":MODE R")
	for i := range a.Rules {
		rv.rules[a.Rules[i].ID] = &a.Rules[i]
	}
	r := &Review{Comment: headerComment(src)}
	r.Relations = rv.relations()
	r.Variables = rv.variables()
	rv.undefined()
	rv.subroutines()
	rv.deadCode()
	rv.literals()
	rv.moves()
	rv.crossValidations()
	rv.inputFields()
	rv.runtime()
	rv.adabas()
	rv.ddmChecks()
	sevRank := map[string]int{SevHigh: 0, SevMed: 1, SevLow: 2, SevInfo: 3}
	sort.SliceStable(rv.out, func(i, j int) bool {
		if sevRank[rv.out[i].Severity] != sevRank[rv.out[j].Severity] {
			return sevRank[rv.out[i].Severity] < sevRank[rv.out[j].Severity]
		}
		return rv.out[i].Line < rv.out[j].Line
	})
	r.Findings = rv.out
	if r.Findings == nil {
		r.Findings = []Finding{}
	}
	r.Counts = map[string]int{}
	for _, f := range r.Findings {
		r.Counts[f.Severity]++
	}
	r.Summary = a.describe(r.Comment)
	return r
}

var commentStripRe = regexp.MustCompile(`^[\s*/]+`)

// headerComment devuelve el comentario con el que empieza el fuente (sin las líneas decorativas).
func headerComment(src string) []string {
	var out []string
	for _, raw := range strings.Split(strings.ReplaceAll(src, "\r\n", "\n"), "\n") {
		line := strings.TrimRight(raw, " \t\r")
		if seqNumRe.MatchString(line) {
			line = line[5:]
		}
		t := strings.TrimSpace(line)
		if t == "" {
			continue
		}
		if !strings.HasPrefix(t, "*") && !strings.HasPrefix(t, "/*") {
			break
		}
		t = strings.TrimSpace(commentStripRe.ReplaceAllString(t, ""))
		t = strings.TrimSpace(strings.TrimRight(t, "*"))
		if t == "" || strings.Trim(t, "-=_*. ") == "" || sourceHeader(t) {
			continue
		}
		out = append(out, t)
		if len(out) == 10 {
			break
		}
	}
	return out
}

// sourceHeader reconoce el encabezado que agregan NaturalONE y SYSOBJH al exportar un fuente
// (">Natural Source Header", ":Mode S", ":CP", ":LineIncrement 10", "<Natural Source Header"):
// no es parte del comentario del programa.
func sourceHeader(t string) bool {
	return strings.Contains(t, "Natural Source Header") || (strings.HasPrefix(t, ":") && len(t) > 1 && t[1] >= 'A' && t[1] <= 'Z')
}

// ---------------------------------------------------------------------------------------------
// relaciones

func (rv *reviewer) relations() []Relation {
	a := rv.a
	var out []Relation
	// data areas
	areas := map[string]string{}
	var order []string
	for _, f := range a.Data.Roots {
		if f.Source != "" {
			if _, ok := areas[f.Source]; !ok {
				order = append(order, f.Source)
			}
			areas[f.Source] = f.Section
		}
	}
	for _, name := range order {
		rel := Relation{Kind: RelDataArea, Name: name, Detail: map[string]string{"LOCAL": "LDA (LOCAL USING)", "PARAMETER": "PDA (PARAMETER USING)", "GLOBAL": "GDA (GLOBAL USING)"}[areas[name]]}
		used := false
		for _, f := range rv.u.all {
			if f.Source == name && (len(rv.u.read[f]) > 0 || len(rv.u.write[f]) > 0) {
				used = true
				break
			}
		}
		if !used {
			rel.Note = "ningún campo de la data area se usa en el programa"
		}
		out = append(out, rel)
	}
	for _, m := range a.Data.Missing {
		out = append(out, Relation{Kind: RelDataArea, Name: m, Note: "no se cargó: sus campos no se conocen y la revisión puede marcar falsos «sin valor»"})
	}
	if len(a.Parameters) > 0 && len(order) == 0 {
		out = append(out, Relation{Kind: RelParameter, Name: "PARAMETER", Detail: strings.Join(a.Parameters, ", ")})
	}
	for _, sc := range a.Screens {
		if sc.Map != "" {
			out = append(out, Relation{Kind: RelMap, Name: sc.Map, Detail: "INPUT USING MAP: " + listOr(sc.Fields, "sin campos de entrada"), Lines: []int{sc.Line}})
		}
	}
	// subrutinas
	performed := map[string][]int{}
	for _, c := range a.Calls {
		if c.Kind == "PERFORM" {
			performed[c.Name] = append(performed[c.Name], c.Line)
		}
	}
	for _, name := range a.Subroutines {
		rel := Relation{Kind: RelSubInt, Name: name, Lines: performed[name]}
		if se, ok := rv.b.subs[name]; ok {
			rel.Detail = fmt.Sprintf("definida en la línea %d", rv.line(se[0]))
			if eff := subroutineEffects(rv.sts)[name]; len(eff) > 0 {
				rel.Detail += "; hace: " + strings.Join(eff, ", ")
			}
		}
		if len(performed[name]) == 0 {
			rel.Note = "nadie la llama (PERFORM)"
		} else {
			rel.Detail = strings.TrimPrefix(rel.Detail+"; se llama desde las líneas "+joinInts(performed[name]), "; ")
		}
		out = append(out, rel)
	}
	var ext []string
	for name := range performed {
		if !slices.Contains(a.Subroutines, name) {
			ext = append(ext, name)
		}
	}
	sort.Strings(ext)
	for _, name := range ext {
		out = append(out, Relation{Kind: RelSubExt, Name: name, Detail: "PERFORM a una subrutina que no está en el fuente (objeto externo, .NSS)", Lines: performed[name]})
	}
	// llamadas
	type call struct {
		kind  string
		lines []int
		args  []string
	}
	calls := map[string]*call{}
	var callOrder []string
	for _, s := range rv.sts {
		k := s.kw(0)
		if k != "CALLNAT" && k != "FETCH" && k != "INCLUDE" {
			continue
		}
		i := 1
		ret := false
		if k == "FETCH" && (s.kw(1) == "RETURN" || s.kw(1) == "REPEAT") {
			ret = s.kw(1) == "RETURN"
			i = 2
		}
		name := strings.Trim(s.kw(i), `'"`)
		kind := map[string]string{"CALLNAT": RelCallnat, "FETCH": RelFetch, "INCLUDE": RelCopycode}[k]
		key := kind + "|" + name
		c := calls[key]
		if c == nil {
			c = &call{kind: kind}
			calls[key] = c
			callOrder = append(callOrder, key)
		}
		c.lines = append(c.lines, s.Line)
		if k == "FETCH" && !ret {
			c.args = appendUnique(c.args, "sin RETURN: el programa termina y no vuelve")
		}
		if k == "CALLNAT" {
			for _, t := range s.Toks[i+1:] {
				if f := rv.a.Data.Lookup(t); f != nil && !slices.Contains(c.args, f.Name) {
					c.args = append(c.args, f.Name)
				}
			}
		}
	}
	for _, key := range callOrder {
		c := calls[key]
		rel := Relation{Kind: c.kind, Name: strings.SplitN(key, "|", 2)[1], Lines: c.lines}
		if c.kind == RelCallnat {
			rel.Detail = "parámetros: " + listOr(c.args, "ninguno")
			rel.Note = "si graba en Adabas, eso no se simula en las pruebas"
		} else if len(c.args) > 0 {
			rel.Detail = strings.Join(c.args, "; ")
		}
		if strings.HasPrefix(rel.Name, "#") {
			rel.Note = strings.TrimPrefix(rel.Note+"; el nombre está en una variable: el objeto real se decide en ejecución", "; ")
		}
		out = append(out, rel)
	}
	// Adabas, por archivo
	type file struct {
		views []string
		ops   []string
		lines []int
		write bool
	}
	files := map[string]*file{}
	var fileOrder []string
	for _, d := range a.Adabas {
		name := d.DDM
		if name == "" {
			name = d.View
		}
		if name == "" {
			name = "(vista sin resolver)"
		}
		f := files[name]
		if f == nil {
			f = &file{}
			files[name] = f
			fileOrder = append(fileOrder, name)
		}
		if d.View != "" && !slices.Contains(f.views, d.View) {
			f.views = append(f.views, d.View)
		}
		op := d.Statement
		if d.Descriptor != "" {
			op += " por " + d.Descriptor
			if d.Value != "" && d.Descriptor != "ISN" {
				op += " = " + d.Value
			}
		}
		f.ops = append(f.ops, fmt.Sprintf("%s (l. %d)", op, d.Line))
		f.lines = append(f.lines, d.Line)
		if d.Statement == "STORE" || d.Statement == "UPDATE" || d.Statement == "DELETE" {
			f.write = true
		}
	}
	for _, name := range fileOrder {
		f := files[name]
		mode := "solo lectura"
		if f.write {
			mode = "lectura y grabación"
		}
		det := mode
		if len(f.views) > 0 {
			det += " · vista " + strings.Join(f.views, ", ")
		}
		out = append(out, Relation{Kind: RelAdabas, Name: name, Detail: det + " · " + strings.Join(f.ops, ", "), Lines: f.lines})
	}
	for _, wf := range a.WorkFilesIn {
		out = append(out, Relation{Kind: RelWorkIn, Name: fmt.Sprintf("work file %d (CMWKF%02d)", wf.Number, wf.Number), Detail: fmt.Sprintf("LRECL %d: %s", wf.Bytes, strings.Join(wf.Fields, ", ")), Lines: []int{wf.Line}})
	}
	seen := map[int]int{}
	for _, wf := range a.WorkFilesOut {
		if j, ok := seen[wf.Number]; ok {
			out[j].Lines = append(out[j].Lines, wf.Line)
			continue
		}
		seen[wf.Number] = len(out)
		out = append(out, Relation{Kind: RelWorkOut, Name: fmt.Sprintf("work file %d (CMWKF%02d)", wf.Number, wf.Number), Detail: fmt.Sprintf("LRECL %d: %s", wf.Bytes, strings.Join(wf.Fields, ", ")), Lines: []int{wf.Line}})
	}
	for _, r := range a.Reports {
		dd := "CMPRINT"
		if r.Number > 0 {
			dd = fmt.Sprintf("CMPRT%02d", r.Number)
		}
		out = append(out, Relation{Kind: RelReport, Name: fmt.Sprintf("reporte %d (%s)", r.Number, dd), Lines: r.Lines})
	}
	if out == nil {
		out = []Relation{}
	}
	return out
}

// ---------------------------------------------------------------------------------------------
// variables

// variables revisa los campos sin uso, los que se asignan y nunca se usan, y los que se usan sin
// que nadie les asigne un valor. Devuelve cuántos campos elementales propios revisó.
func (rv *reviewer) variables() int {
	u := rv.u
	if len(u.opaque) > 0 {
		rv.add(Finding{Severity: SevInfo, Category: CatUnused,
			Message: "No se revisaron las variables sin uso ni las que nunca se asignan: el programa usa " + joinAnd(u.opaque) + plural(len(u.opaque), ", que no se cargó", ", que no se cargaron") + ", y ahí puede usar cualquier campo.",
			Hint:    "Subí los mapas (.NSM) y copycodes (.NSC) junto al programa para completar la revisión."})
		return 0
	}
	n := 0
	var unusedLocal []string // se informan juntas: una por una tapan los hallazgos importantes
	areaUnused := map[string][]string{}
	var areaOrder []string
	viewUnused := map[string][]string{}
	var viewOrder, paramUnused []string
	viewRef := map[string]string{} // con un solo campo sin uso, el hallazgo apunta al campo
	for _, f := range u.all {
		if f.IsGroup() || f.Redefine || strings.Contains(f.Name, "FILLER") {
			continue
		}
		if f.Section == "GLOBAL" {
			continue // la GDA la comparten otros programas: no se puede saber
		}
		if u.inputs[f.Name] && f.Section != "PARAMETER" {
			continue // los campos de entrada se revisan aparte (campos de entrada sin uso)
		}
		read, written := u.any(u.read, f), u.assigned(f)
		view := u.viewOf(f)
		firstLine := 0
		for _, x := range u.related(f) {
			for _, i := range u.write[x] {
				if l := rv.line(i); firstLine == 0 || l < firstLine {
					firstLine = l
				}
			}
		}
		switch {
		case view != nil:
			n++
			if !read && !written && !u.stViews[view] && !u.inRedef[f] {
				if _, ok := viewUnused[view.Name]; !ok {
					viewOrder = append(viewOrder, view.Name)
				}
				viewUnused[view.Name] = append(viewUnused[view.Name], f.Name)
				viewRef[view.Name] = rv.ref(f)
			}
			if u.stViews[view] && !u.dbViews[view] && !written && !f.Init {
				rv.add(Finding{Severity: SevMed, Category: CatNoValue, Field: rv.ref(f),
					Message: fmt.Sprintf("%s se graba en Adabas (STORE sobre %s) y el programa nunca le asigna un valor: va en blanco o cero.", f.Name, view.Name),
					Hint:    "Asignarlo antes del STORE o sacarlo de la vista si no corresponde."})
			}
			continue
		case f.Source != "" && f.Section == "LOCAL":
			n++
			if !read && !written && !u.inRedef[f] {
				if _, ok := areaUnused[f.Source]; !ok {
					areaOrder = append(areaOrder, f.Source)
				}
				areaUnused[f.Source] = append(areaUnused[f.Source], f.Name)
				continue
			}
		case f.Section == "PARAMETER":
			n++
			if !read && !written {
				paramUnused = append(paramUnused, f.Name)
			}
			continue
		default:
			n++
		}
		init := f.Init
		for _, x := range u.related(f) {
			init = init || x.Init
		}
		switch {
		case !read && !written && !init:
			if u.inRedef[f] {
				continue // una parte de un REDEFINE sin uso es normal (describe el registro)
			}
			unusedLocal = append(unusedLocal, fmt.Sprintf("%s (%s)", f.Name, f.FormatString()))
		case !read && !written && init:
			if !u.inRedef[f] {
				rv.add(Finding{Severity: SevInfo, Category: CatUnused, Field: f.Name,
					Message: fmt.Sprintf("%s tiene INIT/CONST y no se usa.", f.Name)})
			}
		case written && !read && !u.inRedef[f]:
			rv.add(Finding{Severity: SevLow, Category: CatWriteOnly, Field: f.Name, Line: firstLine,
				Message: fmt.Sprintf("A %s se le asigna un valor (línea %d) pero nunca se lee: no se muestra, no se graba ni se compara.", f.Name, firstLine),
				Hint:    "Cálculo de más, o falta mostrarlo/grabarlo (¿un contador o total que no sale en el reporte?)."})
		case read && !written && !init && f.Section == "LOCAL" && len(u.read[f]) > 0:
			// solo si se lee el campo mismo: leído como parte de un grupo (una línea de reporte, un
			// registro) es normal que una parte quede en blanco
			firstRead := 0
			for _, x := range []*Field{f} {
				for _, i := range u.read[x] {
					if l := rv.line(i); firstRead == 0 || l < firstRead {
						firstRead = l
					}
				}
			}
			rv.add(Finding{Severity: SevMed, Category: CatNoValue, Field: f.Name, Line: firstRead,
				Message: fmt.Sprintf("%s se usa (línea %d) y nunca se le asigna un valor ni tiene INIT: siempre vale %s.", f.Name, firstRead, emptyValue(f)),
				Hint:    "Falta asignarlo, o es una constante que conviene declarar con INIT/CONST."})
		}
	}
	switch {
	case len(unusedLocal) == 1:
		rv.add(Finding{Severity: SevLow, Category: CatUnused, Field: strings.SplitN(unusedLocal[0], " ", 2)[0],
			Message: unusedLocal[0] + " está definida y no se usa.",
			Hint:    "Sacarla del DEFINE DATA (o revisar si falta código que la use)."})
	case len(unusedLocal) > 1:
		rv.add(Finding{Severity: SevLow, Category: CatUnused,
			Message: fmt.Sprintf("%d variables están definidas y no se usan: %s.", len(unusedLocal), strings.Join(unusedLocal, ", ")),
			Hint:    "Sacarlas del DEFINE DATA (o revisar si falta código que las use). Achica el programa y evita confusiones."})
	}
	for _, view := range viewOrder {
		names := viewUnused[view]
		msg := fmt.Sprintf("De la vista %s no se usan %d campos: %s. Adabas los lee igual en cada acceso.", view, len(names), strings.Join(names, ", "))
		field := view
		if len(names) == 1 {
			msg = fmt.Sprintf("El campo %s de la vista %s no se usa: Adabas lo lee igual en cada acceso.", names[0], view)
			field = viewRef[view]
		}
		rv.add(Finding{Severity: SevInfo, Category: CatUnused, Field: field, Message: msg,
			Hint: "Sacarlos de la vista achica el registro que se lee (mejor rendimiento)."})
	}
	switch {
	case len(paramUnused) == 1:
		rv.add(Finding{Severity: SevLow, Category: CatUnused, Field: paramUnused[0],
			Message: fmt.Sprintf("El parámetro %s no se usa en el programa.", paramUnused[0]),
			Hint:    "Si quedó de una versión anterior, revisar a quién llama con él antes de sacarlo."})
	case len(paramUnused) > 1:
		rv.add(Finding{Severity: SevLow, Category: CatUnused,
			Message: fmt.Sprintf("%d parámetros no se usan en el programa: %s.", len(paramUnused), strings.Join(paramUnused, ", ")),
			Hint:    "Si quedaron de una versión anterior, revisar a quién llama con ellos antes de sacarlos."})
	}
	for _, area := range areaOrder {
		names := areaUnused[area]
		rv.add(Finding{Severity: SevInfo, Category: CatUnused, Field: area,
			Message: fmt.Sprintf("De la data area %s no se usan %d campo(s): %s.", area, len(names), strings.Join(names, ", ")),
			Hint:    "Normal si la LDA la comparten varios programas; si es propia, se pueden sacar."})
	}
	return n
}

func (rv *reviewer) ref(f *Field) string {
	if v := rv.u.viewOf(f); v != nil && v != f {
		return v.Name + "." + f.Name
	}
	return f.Name
}

func emptyValue(f *Field) string {
	switch f.Format {
	case "A", "B":
		return "blanco"
	case "L":
		return "FALSE"
	}
	return "cero"
}

// ---------------------------------------------------------------------------------------------
// subrutinas y código inalcanzable

var defineDataRe = regexp.MustCompile(`(?im)^\s*(\d{4}\s+)?DEFINE\s+DATA\b`)

var userVarRe = regexp.MustCompile(`^[#Ñ][\p{Lu}0-9\-_@$&#Ñ]*$`)

// undefined busca variables de usuario (#X) que el código usa y no están en el DEFINE DATA. Solo
// si se cargaron todas las data areas: si falta alguna, la variable puede estar ahí.
func (rv *reviewer) undefined() {
	if len(rv.a.Data.Missing) > 0 || !rv.structured {
		return
	}
	seen := map[string]bool{}
	for _, s := range rv.sts {
		for _, t := range s.Toks {
			t = strings.TrimPrefix(t, "*") // MARK *#CAMPO
			if seen[t] || strings.HasSuffix(t, ".") || !userVarRe.MatchString(t) || len(t) < 2 {
				continue
			}
			seen[t] = true
			if rv.a.Data.Lookup(t) == nil {
				rv.add(Finding{Severity: SevHigh, Category: CatNoValue, Line: s.Line, Field: t,
					Message: fmt.Sprintf("%s se usa en la línea %d y no está definida en el DEFINE DATA ni en sus data areas: así no compila, o la data area cargada no es la versión que usa el programa catalogado.", t, s.Line),
					Hint:    "Definirla, o corregir el nombre si es un error de tipeo."})
			}
		}
	}
}

func (rv *reviewer) subroutines() {
	performed := map[string]bool{}
	for _, c := range rv.a.Calls {
		if c.Kind == "PERFORM" {
			performed[c.Name] = true
		}
	}
	for _, name := range rv.a.Subroutines {
		if !performed[name] {
			line := 0
			if se, ok := rv.b.subs[name]; ok {
				line = rv.line(se[0])
			}
			rv.add(Finding{Severity: SevLow, Category: CatSubroutine, Line: line, Field: name,
				Message: fmt.Sprintf("La subrutina %s está definida y nadie la llama: es código muerto.", name),
				Hint:    "Sacarla, o revisar si falta el PERFORM."})
		}
	}
}

func isExit(s stmt) bool {
	switch s.kw(0) {
	case "REINPUT", "TERMINATE", "STOP", "RETRY":
		return true
	case "ESCAPE":
		return s.kw(1) == "TOP" || s.kw(1) == "BOTTOM" || s.kw(1) == "ROUTINE" || s.kw(1) == "MODULE"
	case "FETCH":
		return s.kw(1) != "RETURN"
	}
	return false
}

func (rv *reviewer) deadCode() {
	ifs, ends := 0, 0
	for _, s := range rv.sts {
		switch s.kw(0) {
		case "IF":
			ifs++
		case "END-IF", "END-NOREC":
			ends++
		}
	}
	if ifs != ends { // modo reporte (IF sin END-IF): no se puede saber dónde termina cada rama
		return
	}
	for i, s := range rv.sts {
		if !isExit(s) || i+1 >= len(rv.sts) {
			continue
		}
		next := rv.sts[i+1]
		k := next.kw(0)
		if strings.HasPrefix(k, "END") || k == "ELSE" || k == "WHEN" || k == "VALUE" || k == "NONE" || k == "DOEND" ||
			k == "DEFINE" || k == "RETURN" || k == "LOOP" || k == "CLOSE" {
			continue
		}
		after := strings.Join(s.Toks[:min(2, len(s.Toks))], " ")
		if isExit(next) { // REINPUT + ESCAPE BOTTOM: la segunda salida sobra, pero no hace daño
			rv.add(Finding{Severity: SevInfo, Category: CatDead, Line: next.Line,
				Message: fmt.Sprintf("La línea %d (%s) sobra: el %s de la línea %d ya sale del bloque.", next.Line, clip(next.Text, 40), after, s.Line)})
			continue
		}
		rv.add(Finding{Severity: SevMed, Category: CatDead, Line: next.Line,
			Message: fmt.Sprintf("La línea %d (%s) no se ejecuta nunca: viene después de %s (línea %d) en el mismo bloque.", next.Line, clip(next.Text, 60), after, s.Line),
			Hint:    "Mover la sentencia antes de la salida o sacarla."})
	}
}

// ---------------------------------------------------------------------------------------------
// literales y formatos

type lit struct {
	s     string // sin comillas ni blancos finales, o el número normalizado
	num   bool
	n     float64
	alpha bool // entre comillas
	raw   string
}

func parseLit(v string) (lit, bool) {
	if len(v) >= 2 && (v[0] == '\'' || v[0] == '"') && v[len(v)-1] == v[0] {
		return lit{s: strings.TrimRight(v[1:len(v)-1], " "), alpha: true, raw: v}, true
	}
	if v == "TRUE" || v == "FALSE" {
		return lit{s: v, raw: v}, true
	}
	if f, err := strconv.ParseFloat(strings.Replace(v, ",", ".", 1), 64); err == nil {
		return lit{s: strconv.FormatFloat(f, 'f', -1, 64), num: true, n: f, raw: v}, true
	}
	return lit{}, false
}

func (l lit) key() string {
	if l.num {
		return "n:" + l.s
	}
	return "s:" + l.s
}

func isNumericFormat(f *Field) bool {
	return f.Format == "N" || f.Format == "P" || f.Format == "I" || f.Format == "F"
}

// maxValue es el mayor valor que entra en un numérico (sin signo), o 0 si no se sabe.
func maxValue(f *Field) float64 {
	switch f.Format {
	case "N", "P":
		if f.Length <= 0 {
			return 0
		}
		return math.Pow10(f.Length) - math.Pow10(-f.Decimals)
	case "I":
		return map[int]float64{1: 127, 2: 32767, 4: 2147483647}[f.Length]
	}
	return 0
}

func decDigits(raw string) int {
	raw = strings.Replace(raw, ",", ".", 1)
	if i := strings.IndexByte(raw, '.'); i >= 0 {
		return len(strings.TrimRight(raw[i+1:], "0"))
	}
	return 0
}

// literals revisa las comparaciones contra literales que no entran en el campo o no son de su formato.
func (rv *reviewer) literals() {
	for _, r := range rv.a.Rules {
		for _, c := range r.Comparisons {
			if r.Kind == "VALUE" && c.Op == "=" && strings.Contains(c.Value, ".") {
				continue // VALUE 740,741 llega como 740.741: es una lista, no un decimal
			}
			if c.Field == "" || c.ValueField != "" || c.Op == "?" || strings.Contains(c.Op, "MASK") || strings.HasPrefix(c.Op, "IS") {
				continue
			}
			f := rv.a.Data.Lookup(c.Field)
			if f == nil || f.IsGroup() || f.Dynamic {
				continue
			}
			l, ok := parseLit(c.Value)
			if !ok {
				continue
			}
			where := fmt.Sprintf("%s (línea %d)", r.ID, r.Line)
			switch {
			case f.Format == "A" && l.num:
				rv.add(Finding{Severity: SevMed, Category: CatFormat, Line: r.Line, Field: c.Field,
					Message: fmt.Sprintf("%s compara %s, que es alfanumérico (%s), con el número %s.", where, c.Field, f.FormatString(), c.Value),
					Hint:    "Comparar con un literal entre comillas ('…') o usar el campo numérico que corresponde."})
			case isNumericFormat(f) && l.alpha && l.s != "":
				rv.add(Finding{Severity: SevLow, Category: CatFormat, Line: r.Line, Field: c.Field,
					Message: fmt.Sprintf("%s compara %s, que es numérico (%s), con el literal alfanumérico %s.", where, c.Field, f.FormatString(), c.Value),
					Hint:    "Comparar con un número, o con la redefinición alfanumérica del campo."})
			case f.Format == "A" && l.alpha && f.Length > 0 && len([]rune(l.s)) > f.Length:
				res := "nunca se cumple"
				if c.Op == "!=" {
					res = "siempre se cumple"
				}
				rv.add(Finding{Severity: SevHigh, Category: CatFormat, Line: r.Line, Field: c.Field,
					Message: fmt.Sprintf("%s compara %s (%s) con %s, que tiene %d caracteres: no entra en el campo y la condición %s.", where, c.Field, f.FormatString(), c.Value, len([]rune(l.s)), res),
					Hint:    "Revisar el largo del campo o el literal."})
			case isNumericFormat(f) && l.num && maxValue(f) > 0 && math.Abs(l.n) > maxValue(f):
				res := map[string]string{"=": "nunca se cumple", "!=": "siempre se cumple", ">": "nunca se cumple", ">=": "nunca se cumple", "<": "siempre se cumple", "<=": "siempre se cumple"}[c.Op]
				if l.n < 0 {
					res = map[string]string{"=": "nunca se cumple", "!=": "siempre se cumple", "<": "nunca se cumple", "<=": "nunca se cumple", ">": "siempre se cumple", ">=": "siempre se cumple"}[c.Op]
				}
				if res == "" {
					res = "no tiene sentido"
				}
				rv.add(Finding{Severity: SevHigh, Category: CatFormat, Line: r.Line, Field: c.Field,
					Message: fmt.Sprintf("%s compara %s (%s, hasta %s) con %s, que no entra en el campo: la condición %s.", where, c.Field, f.FormatString(), fmtNum(maxValue(f)), c.Value, res),
					Hint:    "Revisar el formato del campo o el límite."})
			case (f.Format == "N" || f.Format == "P") && l.num && c.Op == "=" && decDigits(l.raw) > f.Decimals && !strings.Contains(l.raw, ","):
				// (con coma no se sabe si es un decimal o una lista mal separada: VALUE 740,741)
				rv.add(Finding{Severity: SevMed, Category: CatFormat, Line: r.Line, Field: c.Field,
					Message: fmt.Sprintf("%s compara %s (%s, %d decimales) por igual con %s: el campo no puede tener esos decimales y la condición nunca se cumple.", where, c.Field, f.FormatString(), f.Decimals, c.Value)})
			}
		}
	}
}

func fmtNum(n float64) string { return strconv.FormatFloat(n, 'f', -1, 64) }

var moveSkip = toSet("ROUNDED EDITED LEFT RIGHT JUSTIFIED BY NAME POSITION ALL SUBSTRING NORMALIZED ENCODED")

// moves revisa los MOVE y ADD que pueden truncar o desbordar.
func (rv *reviewer) moves() {
	d := rv.a.Data
	for _, s := range rv.sts {
		k := s.kw(0)
		if k != "MOVE" && k != "ADD" && k != "SUBTRACT" {
			continue
		}
		if slices.Contains(s.Toks, "GIVING") {
			continue
		}
		sep := map[string]string{"MOVE": "TO", "ADD": "TO", "SUBTRACT": "FROM"}[k]
		t := slices.Index(s.Toks, sep)
		if t < 2 || moveSkip[s.kw(1)] {
			continue
		}
		srcToks := s.Toks[1:t]
		if j := slices.Index(srcToks, "("); j > 0 {
			srcToks = srcToks[:j] // subíndice o (EM=...)
		}
		if len(srcToks) != 1 {
			continue
		}
		var targets []*Field
		depth := 0
		for _, tk := range s.Toks[t+1:] {
			if depth == 0 && stmtKeywords[tk] && d.Lookup(tk) == nil {
				break // otra sentencia en la misma línea: MOVE 1 TO #A RESET #B
			}
			switch tk {
			case "(":
				depth++
			case ")":
				depth--
			default:
				if f := d.Lookup(tk); f != nil && depth == 0 && !f.IsGroup() {
					targets = append(targets, f)
				}
			}
		}
		src := srcToks[0]
		for _, dst := range targets {
			if dst.Dynamic {
				continue
			}
			if l, ok := parseLit(src); ok {
				switch {
				case k == "MOVE" && l.alpha && dst.Format == "A" && dst.Length > 0 && len([]rune(l.s)) > dst.Length:
					rv.add(Finding{Severity: SevMed, Category: CatTruncate, Line: s.Line, Field: dst.Name,
						Message: fmt.Sprintf("MOVE %s TO %s: el literal tiene %d caracteres y el campo %s; se graba cortado («%s»).", clip(src, 40), dst.Name, len([]rune(l.s)), dst.FormatString(), string([]rune(l.s)[:dst.Length])),
						Hint:    "Agrandar el campo o acortar el texto."})
				case l.num && isNumericFormat(dst) && maxValue(dst) > 0 && math.Abs(l.n) > maxValue(dst):
					rv.add(Finding{Severity: SevHigh, Category: CatTruncate, Line: s.Line, Field: dst.Name,
						Message: fmt.Sprintf("%s %s %s %s: el valor no entra en %s (%s, hasta %s).", k, src, sep, dst.Name, dst.Name, dst.FormatString(), fmtNum(maxValue(dst))),
						Hint:    "Revisar el formato del campo."})
				}
				continue
			}
			sf := d.Lookup(src)
			if sf == nil || sf.IsGroup() || sf.Dynamic || sf == dst {
				continue
			}
			switch {
			case k == "MOVE" && sf.Format == "A" && dst.Format == "A" && sf.Length > dst.Length && dst.Length > 0:
				rv.add(Finding{Severity: SevLow, Category: CatTruncate, Line: s.Line, Field: dst.Name,
					Message: fmt.Sprintf("MOVE %s (%s) TO %s (%s): si el origen trae más de %d caracteres, se corta.", sf.Name, sf.FormatString(), dst.Name, dst.FormatString(), dst.Length)})
			case k == "MOVE" && isNumericFormat(sf) && isNumericFormat(dst) && sf.Format != "I" && dst.Format != "I" && sf.Format != "F" && dst.Format != "F" && sf.Length > dst.Length:
				rv.add(Finding{Severity: SevLow, Category: CatTruncate, Line: s.Line, Field: dst.Name,
					Message: fmt.Sprintf("MOVE %s (%s) TO %s (%s): el destino tiene menos enteros (%d contra %d); un valor grande no entra.", sf.Name, sf.FormatString(), dst.Name, dst.FormatString(), dst.Length, sf.Length),
					Hint:    "Igualar los formatos o controlar el rango antes del MOVE."})
			case k == "MOVE" && isNumericFormat(sf) && isNumericFormat(dst) && sf.Decimals > dst.Decimals && sf.Format != "I" && dst.Format != "I":
				rv.add(Finding{Severity: SevInfo, Category: CatTruncate, Line: s.Line, Field: dst.Name,
					Message: fmt.Sprintf("MOVE %s (%s) TO %s (%s): se pierden decimales (sin ROUNDED se truncan).", sf.Name, sf.FormatString(), dst.Name, dst.FormatString())})
			case k != "MOVE" && isNumericFormat(sf) && isNumericFormat(dst) && (dst.Format == "N" || dst.Format == "P") && (sf.Format == "N" || sf.Format == "P") && sf.Length > dst.Length:
				rv.add(Finding{Severity: SevMed, Category: CatTruncate, Line: s.Line, Field: dst.Name,
					Message: fmt.Sprintf("%s %s (%s) %s %s (%s): el acumulador tiene menos enteros que lo que se le suma; puede desbordar (NAT1305).", k, sf.Name, sf.FormatString(), sep, dst.Name, dst.FormatString()),
					Hint:    "Agrandar el acumulador."})
			}
		}
	}
}

// ---------------------------------------------------------------------------------------------
// validaciones cruzadas

type domain struct {
	allowed  map[string]bool // nil: cualquiera
	allowOrd []string
	excluded map[string]bool
	lo, hi   float64
	hasLo    bool
	hasHi    bool
	loIn     bool
	hiIn     bool
	why      []string
	show     map[string]string // clave → literal como está en el fuente
}

func (d *domain) clone() *domain {
	if d == nil {
		return &domain{}
	}
	c := *d
	if d.allowed != nil {
		c.allowed = map[string]bool{}
		for k := range d.allowed {
			c.allowed[k] = true
		}
	}
	c.allowOrd = slices.Clone(d.allowOrd)
	c.excluded = map[string]bool{}
	for k := range d.excluded {
		c.excluded[k] = true
	}
	c.why = slices.Clone(d.why)
	c.show = map[string]string{}
	for k, v := range d.show {
		c.show[k] = v
	}
	return &c
}

func (d *domain) remember(l lit) {
	if d.show == nil {
		d.show = map[string]string{}
	}
	d.show[l.key()] = l.raw
}

// assert agrega que "campo op l" es verdadero. Devuelve false si no se sabe representar.
func (d *domain) assert(op string, l lit, thru *lit) bool {
	d.remember(l)
	switch op {
	case "=":
		k := l.key()
		if d.allowed == nil {
			d.allowed = map[string]bool{k: true}
			d.allowOrd = []string{k}
		} else {
			keep := d.allowed[k]
			d.allowed = map[string]bool{}
			d.allowOrd = nil
			if keep {
				d.allowed[k] = true
				d.allowOrd = []string{k}
			}
		}
		return true
	case "!=":
		if d.excluded == nil {
			d.excluded = map[string]bool{}
		}
		d.excluded[l.key()] = true
		return true
	case "<", "<=", ">", ">=":
		if !l.num {
			return false
		}
		in := strings.HasSuffix(op, "=")
		if op[0] == '<' {
			if !d.hasHi || l.n < d.hi || l.n == d.hi && !in {
				d.hi, d.hiIn, d.hasHi = l.n, in, true
			}
		} else if !d.hasLo || l.n > d.lo || l.n == d.lo && !in {
			d.lo, d.loIn, d.hasLo = l.n, in, true
		}
		return true
	case "THRU":
		if thru == nil || !l.num || !thru.num {
			return false
		}
		return d.assert(">=", l, nil) && d.assert("<=", *thru, nil)
	}
	return false
}

func (d *domain) inBounds(k string) bool {
	if !strings.HasPrefix(k, "n:") {
		return true
	}
	n, err := strconv.ParseFloat(k[2:], 64)
	if err != nil {
		return true
	}
	if d.hasLo && (n < d.lo || n == d.lo && !d.loIn) {
		return false
	}
	if d.hasHi && (n > d.hi || n == d.hi && !d.hiIn) {
		return false
	}
	return true
}

func (d *domain) sat() bool {
	if d == nil {
		return true
	}
	if d.hasLo && d.hasHi && (d.lo > d.hi || d.lo == d.hi && !(d.loIn && d.hiIn)) {
		return false
	}
	if d.allowed != nil {
		for k := range d.allowed {
			if !d.excluded[k] && d.inBounds(k) {
				return true
			}
		}
		return false
	}
	if d.hasLo && d.hasHi && d.lo == d.hi && d.excluded["n:"+fmtNum(d.lo)] {
		return false
	}
	return true
}

// describe resume lo que se sabe del campo: "solo puede valer 'D' o 'C'", "es > 0".
func (d *domain) describe(field string) string {
	var parts []string
	if d.allowed != nil {
		var vals []string
		for _, k := range d.allowOrd {
			if d.allowed[k] && !d.excluded[k] {
				vals = append(vals, d.show[k])
			}
		}
		if len(vals) == 0 {
			parts = append(parts, "no puede valer nada")
		} else {
			parts = append(parts, "solo puede valer "+joinOr(vals))
		}
	} else if len(d.excluded) > 0 {
		var vals []string
		for k := range d.excluded {
			vals = append(vals, d.show[k])
		}
		sort.Strings(vals)
		parts = append(parts, "no puede valer "+joinOr(vals))
	}
	if d.hasLo {
		parts = append(parts, map[bool]string{true: "es >= ", false: "es > "}[d.loIn]+fmtNum(d.lo))
	}
	if d.hasHi {
		parts = append(parts, map[bool]string{true: "es <= ", false: "es < "}[d.hiIn]+fmtNum(d.hi))
	}
	if len(parts) == 0 {
		return ""
	}
	return field + " " + strings.Join(parts, " y ")
}

type ctxDomains map[string]*domain

func (c ctxDomains) get(f string) *domain {
	if c[f] == nil {
		c[f] = &domain{}
	}
	return c[f]
}

func (c ctxDomains) clone() ctxDomains {
	out := ctxDomains{}
	for k, v := range c {
		out[k] = v.clone()
	}
	return out
}

// literalComp devuelve el campo (nombre canónico) y el literal de una comparación evaluable.
func (rv *reviewer) literalComp(c Comparison) (string, lit, *lit, bool) {
	if c.Field == "" || c.ValueField != "" || c.Op == "?" {
		return "", lit{}, nil, false
	}
	switch c.Op {
	case "=", "!=", "<", "<=", ">", ">=", "THRU":
	default:
		return "", lit{}, nil, false
	}
	f := rv.a.Data.Lookup(c.Field)
	if f == nil || f.IsGroup() || rv.occurs(f) { // en una tabla cada ocurrencia es otro valor: #T(#I) y #T(#J)
		return "", lit{}, nil, false
	}
	l, ok := parseLit(c.Value)
	if !ok {
		return "", lit{}, nil, false
	}
	var th *lit
	if c.Op == "THRU" {
		t, ok := parseLit(c.Thru)
		if !ok {
			return "", lit{}, nil, false
		}
		th = &t
	}
	return rv.a.Data.RefName(f), l, th, true
}

// assertRule agrega al contexto que la condición de r se cumple (holds) o no se cumple.
func (rv *reviewer) assertRule(ctx ctxDomains, r *Rule, holds bool, why string) []string {
	var fields []string
	note := func(f string) {
		d := ctx.get(f)
		d.why = appendUnique(d.why, why)
		fields = appendUnique(fields, f)
	}
	switch {
	case r.Kind == "NONE":
		if holds {
			for _, v := range r.Values {
				if l, ok := parseLit(v); ok && !strings.Contains(v, ":") {
					f := rv.canon(r.DecideField)
					ctx.get(f).assert("!=", l, nil)
					note(f)
				}
			}
			return fields
		}
		var ls []lit
		for _, v := range r.Values {
			l, ok := parseLit(v)
			if !ok || strings.Contains(v, ":") {
				return nil
			}
			ls = append(ls, l)
		}
		f := rv.canon(r.DecideField)
		rv.allowOnly(ctx.get(f), ls)
		note(f)
		return fields
	case r.Kind == "NOREC" || r.Logic == "MIXTA" || len(r.Comparisons) == 0:
		return nil
	}
	logic := r.Logic
	if len(r.Comparisons) == 1 {
		logic = ""
	}
	if r.Kind == "VALUE" {
		logic = "OR"
	}
	if holds == (logic != "OR") { // AND que se cumple / OR que no se cumple: vale cada una (negada si hace falta)
		for _, c := range r.Comparisons {
			f, l, th, ok := rv.literalComp(c)
			if !ok {
				continue
			}
			op := c.Op
			if !holds {
				o, ok := negOp[op]
				if !ok {
					continue
				}
				op = o
			}
			if ctx.get(f).assert(op, l, th) {
				note(f)
			}
		}
		return fields
	}
	// OR que se cumple / AND que no se cumple: solo se sabe algo si todas son sobre el mismo campo
	// y quedan como "= v1 o = v2" (IF #T NE 'D' AND #T NE 'C' → al no cumplirse, #T es 'D' o 'C').
	var ls []lit
	field := ""
	for _, c := range r.Comparisons {
		f, l, _, ok := rv.literalComp(c)
		want := "="
		if !holds {
			want = "!="
		}
		if !ok || c.Op != want || field != "" && f != field {
			return nil
		}
		field = f
		ls = append(ls, l)
	}
	rv.allowOnly(ctx.get(field), ls)
	note(field)
	return fields
}

func (rv *reviewer) allowOnly(d *domain, ls []lit) {
	set := map[string]bool{}
	var ord []string
	for _, l := range ls {
		d.remember(l)
		if !set[l.key()] {
			ord = append(ord, l.key())
		}
		set[l.key()] = true
	}
	if d.allowed != nil {
		for k := range set {
			if !d.allowed[k] {
				delete(set, k)
			}
		}
		ord = slices.DeleteFunc(ord, func(k string) bool { return !set[k] })
	}
	d.allowed, d.allowOrd = set, ord
}

func (rv *reviewer) canon(name string) string {
	if f := rv.a.Data.Lookup(name); f != nil {
		return rv.a.Data.RefName(f)
	}
	return name
}

// evalRule dice si la condición de r puede cumplirse y si se cumple siempre, con lo que se sabe
// en ctx. known = false si no se puede decir nada.
func (rv *reviewer) evalRule(ctx ctxDomains, r *Rule) (possible, always, known bool, fields []string) {
	if r.Logic == "MIXTA" || len(r.Comparisons) == 0 || r.Kind == "NONE" || r.Kind == "NOREC" {
		return true, false, false, nil
	}
	logic := r.Logic
	if r.Kind == "VALUE" {
		logic = "OR"
	}
	if len(r.Comparisons) == 1 {
		logic = ""
	}
	type res struct{ possible, always, known bool }
	var each []res
	unknown := false
	for _, c := range r.Comparisons {
		f, l, th, ok := rv.literalComp(c)
		if !ok {
			unknown = true
			each = append(each, res{true, false, false})
			continue
		}
		fields = appendUnique(fields, f)
		d := ctx[f].clone()
		ok1 := d.assert(c.Op, l, th)
		p := !ok1 || d.sat()
		al := false
		if o, ok := negOp[c.Op]; ok {
			n := ctx[f].clone()
			if n.assert(o, l, th) {
				al = !n.sat()
			}
		}
		each = append(each, res{p, al, ok1})
	}
	if logic == "OR" {
		possible, always = false, false
		for _, e := range each {
			possible = possible || e.possible
			always = always || e.always
		}
		return possible, always, true, fields
	}
	// AND (o una sola): imposible si el conjunto, por campo, no se puede cumplir
	tmp := ctx.clone()
	for _, c := range r.Comparisons {
		if f, l, th, ok := rv.literalComp(c); ok {
			tmp.get(f).assert(c.Op, l, th)
		}
	}
	possible = true
	for _, f := range fields {
		if !tmp[f].sat() {
			possible = false
		}
	}
	always = !unknown
	for _, e := range each {
		always = always && e.always
	}
	return possible, always, true, fields
}

func ruleExits(r *Rule) bool {
	if r.Kind == "REJECT" {
		return true
	}
	for _, e := range r.Effects {
		if strings.HasPrefix(e, " ") || strings.HasPrefix(e, "→") {
			continue
		}
		for _, p := range []string{"ESCAPE TOP", "ESCAPE BOTTOM", "ESCAPE ROUTINE", "ESCAPE MODULE", "REINPUT", "TERMINATE", "STOP"} {
			if strings.HasPrefix(e, p) {
				return true
			}
		}
		if strings.HasPrefix(e, "FETCH ") && !strings.HasPrefix(e, "FETCH RETURN") {
			return true
		}
	}
	return false
}

func ruleDesc(r *Rule) string { return fmt.Sprintf("%s (línea %d)", r.ID, r.Line) }

// performsWriting dice si entre las sentencias from y to hay un PERFORM a una subrutina que
// asigna alguno de los campos.
func (rv *reviewer) performsWriting(fields []string, from, to int) bool {
	for i := from + 1; i < to && i < len(rv.sts); i++ {
		if rv.sts[i].kw(0) != "PERFORM" {
			continue
		}
		se, ok := rv.b.subs[rv.sts[i].kw(1)]
		if !ok {
			return true // subrutina externa: no se sabe
		}
		for _, name := range fields {
			if f := rv.a.Data.Lookup(name); f != nil && rv.u.writtenIn(f, se[0], se[1]) {
				return true
			}
		}
	}
	return false
}

func (rv *reviewer) changed(fields []string, from, to int) bool {
	for _, name := range fields {
		f := rv.a.Data.Lookup(name)
		if f == nil || rv.u.writtenIn(f, from, to) {
			return true
		}
	}
	return rv.performsWriting(fields, from, to)
}

func (rv *reviewer) crossValidations() {
	rules := rv.a.Rules
	// 1. condiciones contradictorias o que siempre se cumplen por sí mismas
	flagged := map[string]bool{}
	for i := range rules {
		r := &rules[i]
		if r.Kind != "IF" && r.Kind != "WHEN" && r.Kind != "ACCEPT" && r.Kind != "REJECT" {
			continue
		}
		if strings.Contains(strings.ReplaceAll(r.Text, " ", ""), ":=") {
			continue // IF #A = 0 #A := 9 en una línea: la asignación quedó dentro de la condición
		}
		if r.Logic == "OR" && len(r.Comparisons) > 1 {
			field, vals := "", map[string]bool{}
			ok := true
			for _, c := range r.Comparisons {
				f, l, _, lok := rv.literalComp(c)
				if !lok || c.Op != "!=" || field != "" && f != field {
					ok = false
					break
				}
				field = f
				vals[l.key()] = true
			}
			if ok && len(vals) > 1 {
				flagged[r.ID] = true
				rv.add(Finding{Severity: SevHigh, Category: CatContradict, Line: r.Line, Field: field,
					Message: fmt.Sprintf("%s: «%s» siempre se cumple: %s no puede ser igual a todos esos valores a la vez.", ruleDesc(r), clip(r.Text, 90), field),
					Hint:    "Casi seguro que quiso decir AND (distinto de todos)."})
				continue
			}
		}
		if p, _, known, _ := rv.evalRule(ctxDomains{}, r); known && !p {
			flagged[r.ID] = true
			rv.add(Finding{Severity: SevHigh, Category: CatContradict, Line: r.Line,
				Message: fmt.Sprintf("%s: «%s» nunca se cumple: las comparaciones se contradicen entre sí.", ruleDesc(r), clip(r.Text, 90)),
				Hint:    "Revisar si alguna comparación debería ir con OR o con otro valor."})
		}
	}
	// 2. DECIDE ON FIRST con un VALUE repetido
	seenVals := map[int]map[string]string{}
	for i := range rules {
		r := &rules[i]
		if r.Kind != "VALUE" || r.start >= len(rv.sts) {
			continue
		}
		owner := rv.b.decide[r.start]
		if owner < 0 || slices.Contains(rv.sts[owner].Toks, "EVERY") {
			continue
		}
		if seenVals[owner] == nil {
			seenVals[owner] = map[string]string{}
		}
		var dup []string
		for _, c := range r.Comparisons {
			if c.Op != "=" || c.ValueField != "" {
				continue
			}
			l, ok := parseLit(c.Value)
			if !ok {
				continue
			}
			if prev, ok := seenVals[owner][l.key()]; ok {
				dup = append(dup, c.Value+" (ya está en "+prev+")")
			} else {
				seenVals[owner][l.key()] = ruleDesc(r)
			}
		}
		if len(dup) > 0 {
			flagged[r.ID] = true
			sev := SevLow
			if len(dup) == len(r.Comparisons) {
				sev = SevMed
			}
			rv.add(Finding{Severity: sev, Category: CatCross, Line: r.Line, Field: r.DecideField,
				Message: fmt.Sprintf("%s: en DECIDE ON FIRST el valor %s se repite; esa rama nunca lo recibe.", ruleDesc(r), strings.Join(dup, ", ")),
				Hint:    "Sacar el valor repetido o revisar si debía ser otro."})
		}
	}
	// 3. lo que se sabe por las validaciones anteriores (guardas) y por las ramas que la contienen
	for i := range rules {
		r := &rules[i]
		if flagged[r.ID] || r.Kind == "NOREC" {
			continue
		}
		ctx := ctxDomains{}
		var reasons []string
		// ramas que la contienen
		for p := rv.rules[r.Parent]; p != nil; p = rv.rules[p.Parent] {
			fields := rv.assertRule(ctxDomains{}, p, true, "")
			if len(fields) == 0 || rv.changed(fields, p.start, r.start) {
				continue
			}
			why := "está dentro de " + ruleDesc(p)
			if fs := rv.assertRule(ctx, p, true, why); len(fs) > 0 {
				reasons = appendUnique(reasons, why)
			}
		}
		// validaciones anteriores que cortan el flujo
		for j := range rules {
			g := &rules[j]
			if g.start >= r.start || g == r || !ruleExits(g) || flagged[g.ID] { // una condición rota no sirve de guarda
				continue
			}
			if r.start >= len(rv.b.sub) || g.start >= len(rv.b.sub) || rv.b.sub[g.start] != rv.b.sub[r.start] {
				continue
			}
			from, after := g.start, g.end
			switch g.Kind {
			case "VALUE", "NONE":
				owner := rv.b.decide[g.start]
				if owner < 0 {
					continue
				}
				from, after = owner, rv.b.end(owner)
			case "ACCEPT", "REJECT":
				after = g.start
			}
			if r.start <= after || r.start >= rv.b.scopeEnd(from) {
				continue
			}
			holds := g.Kind == "ACCEPT"
			fields := rv.assertRule(ctxDomains{}, g, holds, "")
			if len(fields) == 0 || rv.changed(fields, g.start, r.start) {
				continue
			}
			why := ruleDesc(g) + " ya corta el flujo"
			if g.Kind == "ACCEPT" {
				why = ruleDesc(g) + " (ACCEPT) ya filtró"
			}
			rv.assertRule(ctx, g, holds, why)
			reasons = appendUnique(reasons, why)
		}
		if len(reasons) == 0 {
			continue
		}
		explain := func(fields []string) string {
			var ds, ws []string
			for _, f := range fields {
				if d := ctx[f]; d != nil {
					if s := d.describe(f); s != "" {
						ds = append(ds, s)
					}
					ws = append(ws, d.why...)
				}
			}
			slices.Sort(ws)
			ws = slices.Compact(ws)
			if len(ds) == 0 {
				return ""
			}
			return "a esa altura " + strings.Join(ds, "; ") + " (" + strings.Join(ws, "; ") + ")"
		}
		if r.Kind == "NONE" {
			f := rv.canon(r.DecideField)
			d := ctx[f]
			if d == nil || d.allowed == nil {
				continue
			}
			covered := true
			vals := map[string]bool{}
			for _, v := range r.Values {
				if l, ok := parseLit(v); ok {
					vals[l.key()] = true
				}
			}
			for k := range d.allowed {
				if !d.excluded[k] && d.inBounds(k) && !vals[k] {
					covered = false
				}
			}
			if covered {
				rv.add(Finding{Severity: SevLow, Category: CatCross, Line: r.Line, Field: r.DecideField,
					Message: fmt.Sprintf("%s: la rama NONE del DECIDE sobre %s no se ejecuta nunca: %s, y todos esos valores tienen su VALUE.", ruleDesc(r), r.DecideField, explain([]string{f})),
					Hint:    "La validación anterior y el NONE controlan lo mismo: dejar uno solo (o documentar que es defensivo)."})
			}
			continue
		}
		possible, always, known, fields := rv.evalRule(ctx, r)
		if !known {
			continue
		}
		touched := false
		for _, f := range fields {
			if ctx[f] != nil && len(ctx[f].why) > 0 {
				touched = true
			}
		}
		if !touched {
			continue
		}
		ex := explain(fields)
		switch {
		case !possible:
			what := "la condición nunca se cumple: el bloque no se ejecuta"
			if r.Kind == "VALUE" {
				what = "esa rama del DECIDE no se ejecuta nunca"
			}
			rv.add(Finding{Severity: SevMed, Category: CatCross, Line: r.Line, Field: strings.Join(fields, ", "),
				Message: fmt.Sprintf("%s «%s»: %s; %s.", ruleDesc(r), clip(r.Text, 80), what, ex),
				Hint:    "Validación repetida o en el orden equivocado: revisar cuál de las dos sobra."})
		case always && (r.Kind == "IF" || r.Kind == "WHEN"):
			rv.add(Finding{Severity: SevLow, Category: CatCross, Line: r.Line, Field: strings.Join(fields, ", "),
				Message: fmt.Sprintf("%s «%s»: siempre se cumple; %s.", ruleDesc(r), clip(r.Text, 80), ex),
				Hint:    "La condición sobra (la validación ya se hizo antes)."})
		}
	}
}

// ---------------------------------------------------------------------------------------------
// campos de entrada

func (rv *reviewer) inputFields() {
	a := rv.a
	firstRule := map[string]*Rule{}
	for i := range a.Rules {
		r := &a.Rules[i]
		for _, fc := range a.Fields {
			if slices.Contains(fc.Rules, r.ID) {
				if p := firstRule[fc.Field]; p == nil || r.Line < p.Line {
					firstRule[fc.Field] = r
				}
			}
		}
	}
	keyLine := map[string]int{}
	for _, d := range a.Adabas {
		if v := strings.TrimSpace(d.Value); v != "" {
			if _, ok := keyLine[v]; !ok {
				keyLine[v] = d.Line
			}
		}
	}
	condKw := toSet("IF WHEN VALUE DECIDE ACCEPT REJECT INPUT DEFINE REINPUT")
	aliases := a.Data.Aliases()
	inUnused, inLine := map[string][]string{}, map[string]int{}
	var inOrder []string
	defer func() {
		for _, o := range inOrder {
			names := inUnused[o]
			msg := fmt.Sprintf("%s llega en la entrada (%s) y el programa no lo usa.", names[0], o)
			field := names[0]
			if len(names) > 1 {
				msg = fmt.Sprintf("%d campos llegan en la entrada (%s) y el programa no los usa: %s.", len(names), o, strings.Join(names, ", "))
				field = ""
			}
			rv.add(Finding{Severity: SevLow, Category: CatUnused, Field: field, Line: inLine[o], Message: msg,
				Hint: "Si el dato debería influir (p. ej. una fecha de proceso), falta la lógica; si no, es solo parte del layout."})
		}
	}()
	for _, fc := range a.Fields {
		group := append([]string{fc.Field}, fc.Via...)
		for name, info := range aliases {
			if info.Base == fc.Field && !slices.Contains(group, name) {
				group = append(group, name)
			}
		}
		switch {
		case rv.inputUnused(fc):
			if _, ok := inUnused[fc.Origin]; !ok {
				inOrder = append(inOrder, fc.Origin)
				inLine[fc.Origin] = rv.inputLine(fc)
			}
			inUnused[fc.Origin] = append(inUnused[fc.Origin], fc.Field)
		case fc.Risk != "":
			// alta solo si el dato viene de afuera sin control y entra en una cuenta: un parámetro ya
			// lo tipó el que llama y un work file lo escribió otro programa (riesgo real pero menor)
			sev := SevMed
			switch {
			case fc.Origin == "parámetro":
				sev = SevLow
			case len(fc.Calc) > 0 && !strings.HasPrefix(fc.Origin, "work file"):
				sev = SevHigh
			}
			rv.add(Finding{Severity: sev, Category: CatUnvalidated, Field: fc.Field, Line: firstInt(fc.Calc, rv.inputLine(fc)),
				Message: fmt.Sprintf("%s (%s, %s): %s.", fc.Field, fc.Format, fc.Origin, fc.Risk),
				Hint:    validationHint(fc)})
		}
		// usado antes de validarse
		if r := firstRule[fc.Field]; r != nil {
			use, what := 0, ""
			for _, l := range fc.Calc {
				if use == 0 || l < use {
					use, what = l, "en una cuenta"
				}
			}
			for _, g := range group {
				if l, ok := keyLine[g]; ok && (use == 0 || l < use) {
					use, what = l, "para buscar en Adabas"
				}
			}
			if use > 0 && use < r.Line {
				rv.add(Finding{Severity: SevMed, Category: CatOrder, Line: use, Field: fc.Field,
					Message: fmt.Sprintf("%s se usa %s en la línea %d, antes de validarse en %s.", fc.Field, what, use, ruleDesc(r)),
					Hint:    "Mover la validación antes del primer uso."})
			}
		}
		// se valida y después no se usa para nada
		if fc.Checked && !rv.inputUnused(fc) && len(rv.u.opaque) == 0 {
			usedOut := false
			allExit := true
			for _, s := range rv.sts {
				if condKw[s.kw(0)] || s.kw(0) == "READ" && s.kw(1) == "WORK" {
					continue
				}
				for _, g := range group {
					if slices.Contains(s.Toks, g) {
						usedOut = true
					}
				}
			}
			for _, id := range fc.Rules {
				if r := rv.rules[id]; r != nil && !ruleExits(r) {
					allExit = false
				}
			}
			if !usedOut && allExit {
				rv.add(Finding{Severity: SevInfo, Category: CatCross, Field: fc.Field,
					Message: fmt.Sprintf("%s se valida (%s) pero después no se usa: no se graba, no se muestra ni se usa para buscar.", fc.Field, strings.Join(fc.Rules, ", ")),
					Hint:    "Revisar si falta usarlo (p. ej. en el FIND o en la salida) o si la validación sobra."})
			}
		}
	}
}

// inputUnused dice si un campo de entrada no se usa: ni él, ni el registro (grupo) que lo contiene,
// ni una redefinición. Pasar el registro entero a una salida es usarlo.
func (rv *reviewer) inputUnused(fc FieldCheck) bool {
	if !fc.Unused || len(rv.u.opaque) > 0 || strings.Contains(fc.Field, "FILLER") {
		return false
	}
	f := rv.a.Data.Lookup(fc.Field)
	return f != nil && !rv.u.any(rv.u.read, f)
}

// inputLine es la línea donde el programa recibe el campo (READ WORK, INPUT), o 0.
func (rv *reviewer) inputLine(fc FieldCheck) int {
	for _, wf := range rv.a.WorkFilesIn {
		if fmt.Sprintf("work file %d", wf.Number) == fc.Origin && slices.Contains(wf.Fields, fc.Field) {
			return wf.Line
		}
	}
	for _, sc := range rv.a.Screens {
		if slices.Contains(sc.Fields, fc.Field) {
			return sc.Line
		}
	}
	return 0
}

func firstInt(s []int, def int) int {
	if len(s) > 0 {
		return slices.Min(s)
	}
	return def
}

func validationHint(fc FieldCheck) string {
	switch {
	case fc.Numeric:
		return fmt.Sprintf("Controlar el formato antes de usarlo: redefinir %s como alfanumérico y validarlo con IS (%s) o MASK.", fc.Field, fc.Format)
	case fc.Key:
		return "Validar que no venga en blanco y que exista antes del acceso."
	case fc.Date:
		return fmt.Sprintf("Agregar IF %s = MASK(YYYYMMDD) (o el formato que corresponda).", fc.Field)
	}
	return ""
}

// ---------------------------------------------------------------------------------------------
// errores en ejecución

func (rv *reviewer) runtime() {
	a := rv.a
	validated := map[string]bool{}
	for _, r := range a.Rules {
		for _, c := range r.Comparisons {
			validated[rv.canon(c.Field)] = true
			if c.ValueField != "" {
				validated[rv.canon(c.ValueField)] = true
			}
		}
		if r.DecideField != "" {
			validated[rv.canon(r.DecideField)] = true
		}
	}
	inputs := a.InputFields()
	for _, s := range rv.sts {
		k := s.kw(0)
		// división por un campo
		var divisors []string
		switch {
		case k == "DIVIDE":
			if t := slices.Index(s.Toks, "INTO"); t > 1 {
				for _, tk := range s.Toks[1:t] {
					if tk != "ROUNDED" {
						divisors = append(divisors, tk)
						break
					}
				}
			}
		case k == "COMPUTE" || k == "ASSIGN" || isAssignment(s.Toks):
			for j, tk := range s.Toks {
				if tk == "/" && j+1 < len(s.Toks) {
					divisors = append(divisors, s.Toks[j+1])
				}
			}
		}
		for _, dv := range divisors {
			f := a.Data.Lookup(dv)
			if f == nil || f.Init || validated[f.Name] {
				continue
			}
			rv.add(Finding{Severity: SevMed, Category: CatRuntime, Line: s.Line, Field: f.Name,
				Message: fmt.Sprintf("Divide por %s sin controlar antes que no sea cero: si llega en cero el programa cancela (NAT1302).", f.Name),
				Hint:    fmt.Sprintf("Agregar IF %s NE 0 antes de la división.", f.Name)})
		}
		// índices que vienen de la entrada
		if k == "DEFINE" {
			continue
		}
		for j := 0; j+2 < len(s.Toks); j++ {
			arr := a.Data.Lookup(s.Toks[j])
			if arr == nil || s.Toks[j+1] != "(" || !rv.occurs(arr) {
				continue
			}
			ix := a.Data.Lookup(s.Toks[j+2])
			if ix == nil || !inputs[ix.Name] || validated[ix.Name] || rv.assignedInCode(ix) {
				continue
			}
			rv.add(Finding{Severity: SevMed, Category: CatRuntime, Line: s.Line, Field: ix.Name,
				Message: fmt.Sprintf("%s(%s): el índice viene de la entrada y no se controla su rango; un valor fuera de la tabla cancela el programa (NAT1316).", s.Toks[j], ix.Name),
				Hint:    fmt.Sprintf("Validar que %s esté entre 1 y la cantidad de ocurrencias.", ix.Name)})
		}
		if k == "REINPUT" && a.Kind == KindBatch && len(a.Screens) == 0 {
			rv.add(Finding{Severity: SevMed, Category: CatRuntime, Line: s.Line,
				Message: "REINPUT en un programa sin INPUT: no hay pantalla a la que volver y Natural da error en ejecución."})
		}
	}
}

// assignedInCode dice si el programa le asigna un valor a f (no cuenta el INPUT ni el READ WORK que lo reciben).
func (rv *reviewer) assignedInCode(f *Field) bool {
	for _, x := range rv.u.related(f) {
		for _, i := range rv.u.write[x] {
			if s := rv.sts[i]; s.kw(0) != "INPUT" && !(s.kw(0) == "READ" && s.kw(1) == "WORK") {
				return true
			}
		}
	}
	return false
}

func (rv *reviewer) occurs(f *Field) bool {
	for p := f; p != nil; p = rv.u.parent[p] {
		if p.Occurs > 1 {
			return true
		}
	}
	return false
}

// ---------------------------------------------------------------------------------------------
// Adabas

func (rv *reviewer) adabas() {
	a := rv.a
	writes := a.Writes()
	var ets []int
	for i, s := range rv.sts {
		if s.kw(0) == "END" && (s.kw(1) == "TRANSACTION" || s.kw(1) == "OF") || s.kw(0) == "COMMIT" {
			ets = append(ets, i)
		}
	}
	stmtAt := map[int]int{}
	for i, s := range rv.sts {
		if _, ok := stmtAt[s.Line]; !ok {
			stmtAt[s.Line] = i
		}
	}
	if len(writes) > 0 && len(ets) == 0 {
		sev, msg := SevMed, "Graba en Adabas (STORE/UPDATE/DELETE) y no hace END TRANSACTION: la confirmación queda librada al entorno (parámetro ETEOP) y, si el programa cancela, se pierde todo lo grabado."
		if a.Kind == KindSubprogram {
			sev, msg = SevInfo, "Graba en Adabas y no hace END TRANSACTION: la confirmación la tiene que hacer el programa que lo llama."
		}
		rv.add(Finding{Severity: sev, Category: CatAdabas, Line: writes[0].Line, Message: msg,
			Hint: "Agregar END TRANSACTION donde termina cada unidad de trabajo."})
	}
	// grabaciones dentro de un loop de Adabas sin END TRANSACTION en el loop
	for _, w := range writes {
		wi, ok := stmtAt[w.Line]
		if !ok {
			continue
		}
		for _, d := range a.Adabas {
			if d.Statement != "READ" && d.Statement != "FIND" && d.Statement != "HISTOGRAM" {
				continue
			}
			li, ok := stmtAt[d.Line]
			if !ok || !rv.b.opener(li) {
				continue
			}
			end := rv.b.end(li)
			if wi <= li || wi >= end {
				continue
			}
			if strings.Contains(strings.ReplaceAll(rv.sts[li].Text, " ", ""), "(1)") {
				break // FIND (1) / READ (1): un solo registro
			}
			inLoop := slices.ContainsFunc(ets, func(e int) bool { return e > li && e < end })
			if !inLoop && a.Kind != KindSubprogram {
				rv.add(Finding{Severity: SevMed, Category: CatAdabas, Line: w.Line,
					Message: fmt.Sprintf("%s dentro del %s de la línea %d sin END TRANSACTION en el loop: todos los registros quedan retenidos hasta el final; con muchos registros la transacción puede abortar (hold queue o tiempo, NAT3009).", w.Statement, d.Statement, d.Line),
					Hint:    "Hacer END TRANSACTION cada N registros dentro del loop (con un contador)."})
			}
			break
		}
	}
	// FIND sin IF NO RECORDS FOUND en un online; READ sin clave en un online
	norec := map[int]bool{}
	for _, r := range a.Rules {
		if r.Kind == "NOREC" {
			norec[r.Line] = true
		}
	}
	for _, d := range a.Adabas {
		li, ok := stmtAt[d.Line]
		if !ok {
			continue
		}
		switch {
		case d.Statement == "FIND" && a.Kind == KindOnline && rv.b.opener(li):
			end := rv.b.end(li)
			found := false
			for j := li; j < end; j++ {
				if norec[rv.sts[j].Line] {
					found = true
				}
			}
			if !found {
				rv.add(Finding{Severity: SevInfo, Category: CatAdabas, Line: d.Line,
					Message: fmt.Sprintf("FIND sobre %s sin IF NO RECORDS FOUND: si no encuentra nada, el usuario no recibe ningún mensaje.", firstNonEmpty(d.DDM, d.View, "el archivo"))})
			}
		case d.Statement == "READ" && a.Kind == KindOnline && d.Descriptor == "":
			rv.add(Finding{Severity: SevLow, Category: CatAdabas, Line: d.Line,
				Message: fmt.Sprintf("READ de %s sin clave en un programa online: recorre el archivo completo.", d.DDM),
				Hint:    "Usar READ … BY/WITH un descriptor con STARTING FROM, o limitar la cantidad."})
		}
	}
}

// ---------------------------------------------------------------------------------------------
// resumen

func (a *Analysis) describe(comment []string) string {
	var b strings.Builder
	kind := map[string]string{KindBatch: "un programa batch", KindOnline: "un programa online", KindSubprogram: "un subprograma"}[a.Kind]
	if kind == "" {
		kind = "un programa"
	}
	fmt.Fprintf(&b, "%s es %s de %d líneas", a.Program, kind, a.Lines)
	if len(comment) > 0 {
		c := strings.TrimSpace(comment[0])
		c = strings.TrimSpace(strings.TrimLeft(strings.TrimPrefix(c, a.Program), " -:–"))
		if c != "" {
			fmt.Fprintf(&b, " que, según su comentario, «%s»", strings.TrimRight(c, "."))
		}
	}
	b.WriteString(". ")

	var in []string
	for _, wf := range a.WorkFilesIn {
		in = append(in, fmt.Sprintf("el work file %d (%s)", wf.Number, strings.Join(wf.Fields, ", ")))
	}
	said := map[string]bool{} // el mismo mapa se muestra varias veces (por ejemplo, después de un error)
	for _, sc := range a.Screens {
		var s string
		switch {
		case sc.Map != "" && a.Kind == KindOnline:
			s = fmt.Sprintf("la pantalla del mapa %s (%s)", sc.Map, listOr(sc.Fields, "solo teclas"))
		case len(sc.Fields) > 0:
			s = fmt.Sprintf("los datos del INPUT (%s)", strings.Join(sc.Fields, ", "))
		}
		if s != "" && !said[s] {
			said[s] = true
			in = append(in, s)
		}
	}
	if len(a.Parameters) > 0 {
		in = append(in, fmt.Sprintf("los parámetros %s", strings.Join(a.Parameters, ", ")))
	}
	if len(in) > 0 {
		fmt.Fprintf(&b, "Recibe %s. ", joinAnd(in))
	}

	verbs := map[string][]string{}
	var files []string
	for _, d := range a.Adabas {
		name := d.DDM
		if name == "" {
			name = d.View
		}
		if name == "" {
			continue
		}
		v := map[string]string{"READ": "lee", "FIND": "busca", "HISTOGRAM": "recorre los valores", "GET": "lee por ISN", "STORE": "da de alta", "UPDATE": "actualiza", "DELETE": "borra"}[d.Statement]
		if v == "" {
			continue
		}
		if d.Descriptor != "" && d.Descriptor != "ISN" && (d.Statement == "READ" || d.Statement == "FIND") {
			v += " por " + d.Descriptor
		}
		if !slices.Contains(files, name) {
			files = append(files, name)
		}
		verbs[name] = appendUnique(verbs[name], v)
	}
	if len(files) > 0 {
		var parts []string
		for _, f := range files {
			parts = append(parts, f+" ("+joinAnd(verbs[f])+")")
		}
		fmt.Fprintf(&b, "Usa %s %s. ", plural(len(files), "el archivo Adabas", "los archivos Adabas"), joinAnd(parts))
	}

	if n := len(a.Rules); n > 0 {
		cnt := map[string]int{}
		for _, r := range a.Rules {
			cnt[r.Source]++
		}
		var parts []string
		for _, s := range []struct{ k, label string }{{"entrada", "sobre los datos de entrada"}, {"adabas", "sobre lo que lee de Adabas"}, {"interno", "internas (contadores, marcas, resultados de llamadas)"}} {
			if cnt[s.k] > 0 {
				label := s.label
				if cnt[s.k] == 1 {
					label = strings.Replace(label, "internas", "interna", 1)
				}
				parts = append(parts, fmt.Sprintf("%d %s", cnt[s.k], label))
			}
		}
		fmt.Fprintf(&b, "Toma %d %s (IF/DECIDE/ACCEPT/REJECT): %s", n, plural(n, "decisión", "decisiones"), joinAnd(parts))
		var acts []string
		has := func(prefix string) bool {
			for _, r := range a.Rules {
				for _, e := range r.Effects {
					if strings.HasPrefix(strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(e), "→")), prefix) {
						return true
					}
				}
			}
			return false
		}
		if has("REINPUT") {
			acts = append(acts, "devuelve mensajes de error en la pantalla (REINPUT)")
		}
		if has("ESCAPE TOP") || has("REJECT") {
			acts = append(acts, "descarta registros")
		}
		if has("WRITE WORK FILE") {
			acts = append(acts, "separa registros en work files")
		}
		if has("STORE") || has("UPDATE") || has("DELETE") {
			acts = append(acts, "graba en Adabas según el caso")
		}
		if len(acts) > 0 {
			fmt.Fprintf(&b, "; según el resultado %s", joinAnd(acts))
		}
		b.WriteString(". ")
	}

	var out []string
	seen := map[int]bool{}
	for _, wf := range a.WorkFilesOut {
		if !seen[wf.Number] {
			seen[wf.Number] = true
			out = append(out, fmt.Sprintf("el work file %d", wf.Number))
		}
	}
	for _, r := range a.Reports {
		dd := "CMPRINT"
		if r.Number > 0 {
			dd = fmt.Sprintf("CMPRT%02d", r.Number)
		}
		out = append(out, fmt.Sprintf("el reporte %d (%s)", r.Number, dd))
	}
	if len(out) > 0 {
		fmt.Fprintf(&b, "Produce %s. ", joinAnd(out))
	}

	var calls []string
	if len(a.Subroutines) > 0 {
		calls = append(calls, plural(len(a.Subroutines), "la subrutina interna ", "las subrutinas internas ")+strings.Join(a.Subroutines, ", "))
	}
	byKind := map[string][]string{}
	for _, c := range a.Calls {
		if c.Kind == "PERFORM" && slices.Contains(a.Subroutines, c.Name) {
			continue
		}
		byKind[c.Kind] = appendUnique(byKind[c.Kind], c.Name)
	}
	if v := byKind["PERFORM"]; len(v) > 0 {
		calls = append(calls, "las subrutinas externas "+strings.Join(v, ", "))
	}
	if v := byKind["CALLNAT"]; len(v) > 0 {
		calls = append(calls, "los subprogramas "+strings.Join(v, ", ")+" (CALLNAT)")
	}
	if v := byKind["FETCH"]; len(v) > 0 {
		calls = append(calls, "los programas "+strings.Join(v, ", ")+" (FETCH)")
	}
	if v := byKind["INCLUDE"]; len(v) > 0 {
		calls = append(calls, "los copycodes "+strings.Join(v, ", "))
	}
	if len(calls) > 0 {
		fmt.Fprintf(&b, "Usa %s. ", joinAnd(calls))
	}

	for _, r := range a.Rules {
		for _, e := range r.Effects {
			if strings.HasPrefix(e, "TERMINATE") {
				code := strings.TrimSpace(strings.TrimPrefix(e, "TERMINATE"))
				if code == "" {
					code = "0"
				}
				fmt.Fprintf(&b, "Corta con TERMINATE %s cuando %s (línea %d). ", code, strings.TrimPrefix(strings.TrimPrefix(r.Text, "IF "), "WHEN "), r.Line)
			}
		}
	}
	return strings.TrimSpace(b.String())
}

// ---------------------------------------------------------------------------------------------
// utilidades

func appendUnique(s []string, v string) []string {
	if v == "" || slices.Contains(s, v) {
		return s
	}
	return append(s, v)
}

func joinAnd(s []string) string {
	switch len(s) {
	case 0:
		return ""
	case 1:
		return s[0]
	}
	return strings.Join(s[:len(s)-1], ", ") + " y " + s[len(s)-1]
}

func firstNonEmpty(s ...string) string {
	for _, v := range s {
		if v != "" {
			return v
		}
	}
	return ""
}

func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}

func joinOr(s []string) string {
	switch len(s) {
	case 0:
		return ""
	case 1:
		return s[0]
	}
	return strings.Join(s[:len(s)-1], ", ") + " o " + s[len(s)-1]
}

func listOr(s []string, empty string) string {
	if len(s) == 0 {
		return empty
	}
	return strings.Join(s, ", ")
}

func joinInts(n []int) string {
	s := make([]string, len(n))
	for i, v := range n {
		s[i] = strconv.Itoa(v)
	}
	return strings.Join(s, ", ")
}

func clip(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n-1]) + "…"
}
