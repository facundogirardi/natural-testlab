// Package natural analiza fuentes Natural (Software AG): el DEFINE DATA, las entradas y salidas
// (work files, INPUT, reportes, Adabas) y las reglas (IF, DECIDE, ACCEPT/REJECT) con sus consecuencias.
//
// No es un compilador: reconoce lo que hace falta para generar y ejecutar casos de prueba,
// y avisa lo que no pudo resolver (por ejemplo, una data area que no se cargó).
package natural

import (
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Field es un campo del DEFINE DATA. Los grupos no tienen formato y su largo es la suma de los hijos.
type Field struct {
	Level    int      `json:"nivel"`
	Name     string   `json:"nombre"`
	Format   string   `json:"formato,omitempty"` // A, N, P, I, B, D, T, L, F, C ("" = grupo o vista)
	Length   int      `json:"largo,omitempty"`   // A10 → 10, N7.2 → 7 (enteros), I4 → 4
	Decimals int      `json:"decimales,omitempty"`
	Dynamic  bool     `json:"dinamico,omitempty"`
	Occurs   int      `json:"ocurrencias,omitempty"` // (A10/1:5) → 5
	View     string   `json:"vista,omitempty"`       // si es campo de una vista: nombre de la vista
	DDM      string   `json:"ddm,omitempty"`         // en la vista misma: el DDM
	Section  string   `json:"seccion"`               // LOCAL, PARAMETER, GLOBAL
	Source   string   `json:"origen,omitempty"`      // data area de donde vino (LOCAL USING X)
	Children []*Field `json:"hijos,omitempty"`
	Redefine bool     `json:"redefine,omitempty"`
	Init     bool     `json:"init,omitempty"`       // tiene INIT o CONST: arranca con un valor
	Comment  string   `json:"comentario,omitempty"` // comentario de la línea (/* ...): suele decir qué es el campo
}

// IsGroup dice si el campo es un grupo (o una vista).
func (f *Field) IsGroup() bool { return f.Format == "" }

// Bytes es el largo en bytes del campo (en un work file), por ocurrencia.
func (f *Field) Bytes() int {
	if f.IsGroup() {
		n := 0
		for _, c := range f.Children {
			if !c.Redefine {
				n += c.Bytes() * max(1, c.Occurs)
			}
		}
		return n
	}
	digits := f.Length + f.Decimals
	switch f.Format {
	case "A", "B", "I", "F", "C":
		return f.Length
	case "N":
		return digits
	case "P":
		return digits/2 + 1
	case "D":
		return 4 // P6
	case "T":
		return 7 // P12 (décimas de segundo)
	case "L":
		return 1
	}
	return f.Length
}

// FormatString devuelve el formato como se escribe en Natural: A10, N7.2, P11.2, D.
func (f *Field) FormatString() string {
	switch {
	case f.IsGroup():
		return ""
	case f.Dynamic:
		return f.Format + " DYNAMIC"
	case f.Format == "D" || f.Format == "T" || f.Format == "L" || f.Format == "C":
		return f.Format
	case f.Decimals > 0:
		return fmt.Sprintf("%s%d.%d", f.Format, f.Length, f.Decimals)
	default:
		return fmt.Sprintf("%s%d", f.Format, f.Length)
	}
}

// Elementary devuelve los campos elementales del grupo (o el campo mismo), en orden, sin REDEFINE.
func (f *Field) Elementary() []*Field {
	if !f.IsGroup() {
		return []*Field{f}
	}
	var out []*Field
	for _, c := range f.Children {
		if c.Redefine {
			continue
		}
		out = append(out, c.Elementary()...)
	}
	return out
}

// DataDef es el DEFINE DATA resuelto.
type DataDef struct {
	Roots    []*Field          `json:"campos"`
	byName   map[string]*Field // nombre en mayúsculas, sin calificar
	byQual   map[string]*Field // NIVEL1.CAMPO (vista, grupo o REDEFINE de nivel 1)
	topOf    map[*Field]string // campo de nivel 1 que lo contiene
	dups     map[string]bool   // nombres repetidos: en los work files van calificados
	fillers  int
	redef    map[string]*Field // campo redefinido → su (primer) REDEFINE
	Missing  []string          `json:"data_areas_faltantes,omitempty"`
	Warnings []string          `json:"advertencias,omitempty"`
}

// Lookup busca un campo por nombre (acepta VISTA.CAMPO y subíndices: #A(1)).
func (d *DataDef) Lookup(name string) *Field {
	n := strings.ToUpper(strings.TrimSpace(name))
	if i := strings.IndexByte(n, '('); i > 0 {
		n = n[:i]
	}
	if i := strings.LastIndexByte(n, '.'); i > 0 && i < len(n)-1 {
		if f := d.byQual[n]; f != nil {
			return f
		}
		n = n[i+1:]
	}
	return d.byName[n]
}

// AreaLoader devuelve el fuente de una data area (LDA/PDA/GDA) por nombre, o "" si no la tiene.
type AreaLoader func(name string) string

var (
	formatRe = regexp.MustCompile(`^\(\s*([ANPIBDTLFC])\s*(\d*)(?:[.,](\d+))?\s*(?:/\s*([^)]*))?\)$`)
	fieldRe  = regexp.MustCompile(`^(\d{1,2})\s*([#\p{Lu}@$&_][#\p{Lu}0-9@$&_\-]*)\s*(.*)$`) // 01ÑDATE (D): sin blanco también vale
	viewRe   = regexp.MustCompile(`^VIEW\s+(?:OF\s+)?([A-Z0-9\-_]+)`)
	usingRe  = regexp.MustCompile(`^(LOCAL|PARAMETER|GLOBAL)\s+USING\s+([\p{Lu}0-9#@$\-_]+)`)
)

// parseDefineData lee las líneas del DEFINE DATA (sin comentarios, en mayúsculas) y resuelve las data areas.
func parseDefineData(lines []srcLine, load AreaLoader, d *DataDef, depth int) {
	if d.byName == nil {
		d.byName = map[string]*Field{}
	}
	if d.redef == nil {
		d.redef = map[string]*Field{}
	}
	section := "LOCAL"
	var stack []*Field
	var lastView string
	var last *Field
	source := ""
	var split []srcLine // "02 #A (P11) 02 #B (N4)": varias definiciones en una línea
	for _, l := range lines {
		for _, p := range splitLevels(l.Text) {
			split = append(split, srcLine{N: l.N, Text: p, Comment: l.Comment})
		}
	}
	for _, l := range split {
		text := strings.TrimSpace(l.Text)
		up := strings.ToUpper(text)
		switch {
		case up == "" || strings.HasPrefix(up, "DEFINE DATA") && strings.TrimSpace(strings.TrimPrefix(up, "DEFINE DATA")) == "":
			continue
		case strings.HasPrefix(up, "END-DEFINE"):
			return
		}
		up = strings.TrimSpace(strings.TrimPrefix(up, "DEFINE DATA "))
		if m := usingRe.FindStringSubmatch(up); m != nil {
			src := load(m[2])
			if src == "" || depth > 5 {
				d.Missing = append(d.Missing, m[2])
				continue
			}
			sub := splitLines(src)
			// la data area tiene su propio DEFINE DATA (LDA) o solo los campos
			before := len(d.Roots)
			parseDefineData(sub, load, d, depth+1)
			for _, f := range d.Roots[before:] {
				markSection(f, m[1], m[2])
			}
			continue
		}
		if up == "LOCAL" || up == "PARAMETER" || up == "GLOBAL" || up == "INDEPENDENT" || up == "CONTEXT" {
			section, stack, source = up, nil, ""
			continue
		}
		m := fieldRe.FindStringSubmatch(up)
		if m == nil {
			// INIT en otra línea, comentarios sueltos, etc.
			if last != nil && initRe.MatchString(up) {
				last.Init = true
			}
			continue
		}
		level, _ := strconv.Atoi(m[1])
		f := &Field{Level: level, Name: m[2], Section: section, Source: source, Comment: l.Comment}
		rest := strings.TrimSpace(m[3])
		f.Init = initRe.MatchString(rest)
		last = f
		switch {
		case m[2] == "REDEFINE": // forma estándar: 1 REDEFINE #CAMPO
			f.Redefine = true
			f.Name = rest
			if i := strings.IndexAny(f.Name, " ("); i > 0 {
				f.Name = f.Name[:i]
			}
		case strings.HasPrefix(rest, "REDEFINE"):
			f.Redefine = true
			f.Name = strings.TrimSpace(strings.TrimPrefix(rest, "REDEFINE"))
			if i := strings.IndexAny(f.Name, " ("); i > 0 {
				f.Name = f.Name[:i]
			}
		case fillerRe.MatchString(rest): // FILLER 68X: relleno de n bytes
			fm := fillerRe.FindStringSubmatch(rest)
			n, _ := strconv.Atoi(fm[1] + fm[2])
			f.Format, f.Length = "A", n
		case viewRe.MatchString(rest):
			f.DDM = viewRe.FindStringSubmatch(rest)[1]
			lastView = f.Name
		case strings.HasPrefix(rest, "("):
			end := strings.IndexByte(rest, ')')
			if end < 0 {
				d.Warnings = append(d.Warnings, fmt.Sprintf("línea %d: formato sin cerrar: %s", l.N, text))
				continue
			}
			fm := formatRe.FindStringSubmatch(rest[:end+1])
			if fm == nil {
				// grupo con dimensión: 1 #TABLA (1:10)
				if strings.Contains(rest[:end], ":") {
					f.Occurs = occurs(rest[1:end])
				}
				break
			}
			f.Format = fm[1]
			f.Length, _ = strconv.Atoi(fm[2])
			f.Decimals, _ = strconv.Atoi(fm[3])
			f.Occurs = occurs(fm[4])
			if f.Format == "C" && f.Length == 0 {
				f.Length = 2
			}
			if f.Length == 0 && strings.Contains(rest[end:], "DYNAMIC") {
				f.Dynamic = true
			}
			if f.Length == 0 && !f.Dynamic && f.Format != "D" && f.Format != "T" && f.Format != "L" {
				f.Dynamic = true
			}
		}
		// ubicar en el árbol
		for len(stack) > 0 && stack[len(stack)-1].Level >= level {
			stack = stack[:len(stack)-1]
		}
		if len(stack) == 0 {
			d.Roots = append(d.Roots, f)
			if f.DDM == "" {
				lastView = ""
			}
		} else {
			parent := stack[len(stack)-1]
			parent.Children = append(parent.Children, f)
			if lastView != "" {
				f.View = lastView
			}
		}
		if f.Name == "FILLER" { // no se pueden referenciar: un nombre propio para cada uno
			if d.fillers++; d.fillers > 1 {
				f.Name = fmt.Sprintf("FILLER@%d", d.fillers)
			}
		}
		top := ""
		if len(stack) > 0 {
			top = stack[0].Name
		}
		// El REDEFINE se apila (sus hijos cuelgan de él) pero no se indexa con el nombre del campo
		// redefinido: Lookup sigue devolviendo el original y RedefineOf la redefinición.
		stack = append(stack, f)
		if f.Redefine {
			if _, dup := d.redef[f.Name]; !dup {
				d.redef[f.Name] = f
			}
			continue
		}
		d.index(f, top)
	}
}

// index registra un campo por nombre. Si el nombre se repite, el nombre sin calificar es el del
// campo que no es de una vista (en Natural el de la vista se usa calificado: VISTA.CAMPO).
func (d *DataDef) index(f *Field, top string) {
	if d.byQual == nil {
		d.byQual, d.topOf, d.dups = map[string]*Field{}, map[*Field]string{}, map[string]bool{}
	}
	if top != "" {
		d.topOf[f] = top
		if k := top + "." + f.Name; d.byQual[k] == nil {
			d.byQual[k] = f
		}
	}
	old, dup := d.byName[f.Name]
	if dup && old != f {
		d.dups[f.Name] = true
	}
	if !dup || old.View != "" && f.View == "" {
		d.byName[f.Name] = f
	}
}

// RefName es el nombre con el que se identifica el campo en un registro: calificado (NIVEL1.CAMPO)
// si el nombre solo apunta a otro campo con el mismo nombre.
func (d *DataDef) RefName(f *Field) string {
	if d.dups[f.Name] && d.byName[f.Name] != f && d.topOf[f] != "" {
		return d.topOf[f] + "." + f.Name
	}
	return f.Name
}

func markSection(f *Field, section, source string) {
	f.Section, f.Source = section, source
	for _, c := range f.Children {
		markSection(c, section, source)
	}
}

// occurs interpreta "1:5", "5", "1:5,1:3" (se multiplica).
func occurs(s string) int {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0
	}
	total := 1
	for _, dim := range strings.Split(s, ",") {
		lo, hi, ok := strings.Cut(strings.TrimSpace(dim), ":")
		if !ok {
			n, err := strconv.Atoi(strings.TrimSpace(lo))
			if err != nil {
				return 0
			}
			total *= n
			continue
		}
		a, e1 := strconv.Atoi(strings.TrimSpace(lo))
		b, e2 := strconv.Atoi(strings.TrimSpace(hi))
		if e1 != nil || e2 != nil || b < a {
			return 0 // dimensión variable (1:V): no se puede saber
		}
		total *= b - a + 1
	}
	return total
}

// UnmarshalJSON reconstruye el índice por nombre al leer un análisis guardado.
func (d *DataDef) UnmarshalJSON(b []byte) error {
	type plain DataDef
	var p plain
	if err := json.Unmarshal(b, &p); err != nil {
		return err
	}
	*d = DataDef(p)
	d.byName, d.redef = map[string]*Field{}, map[string]*Field{}
	var walk func(fs []*Field, top string)
	walk = func(fs []*Field, top string) {
		for _, f := range fs {
			sub := top
			if sub == "" {
				sub = f.Name
			}
			if f.Redefine {
				if _, dup := d.redef[f.Name]; !dup {
					d.redef[f.Name] = f
				}
				walk(f.Children, sub)
				continue
			}
			d.index(f, top)
			walk(f.Children, sub)
		}
	}
	walk(d.Roots, "")
	return nil
}

// Layout devuelve los campos elementales con los que conviene armar un registro de work file:
// si el campo es un alfanumérico redefinido por completo (01 #REG (A79) + REDEFINE con sus
// subcampos), se usan los subcampos, que es como lo lee el programa.
func (d *DataDef) Layout(f *Field) []*Field {
	if r := d.redef[f.Name]; r != nil && !f.IsGroup() {
		sub := r.Elementary()
		n := 0
		for _, e := range sub {
			n += e.Bytes() * max(1, e.Occurs)
		}
		if n == f.Bytes()*max(1, f.Occurs) && len(sub) > 0 {
			return sub
		}
	}
	return f.Elementary()
}

// Alias es un campo que redefine otro (o una parte): 2 #FECHA-A (A8) + REDEFINE #FECHA-A + 3 #FECHA (N8).
type Alias struct {
	Field  *Field `json:"-"`
	Base   string `json:"base"`
	Offset int    `json:"desde"` // byte donde empieza dentro del campo redefinido
}

// Aliases devuelve, por nombre, los campos elementales que redefinen a otro campo elemental.
// Todas las redefiniciones cuentan (un campo puede tener varias).
func (d *DataDef) Aliases() map[string]Alias {
	out := map[string]Alias{}
	var walk func(fs []*Field)
	walk = func(fs []*Field) {
		for _, f := range fs {
			if f.Redefine {
				base := d.byName[f.Name]
				if base != nil && !base.IsGroup() && base.Occurs <= 1 {
					off := 0
					for _, e := range f.Elementary() {
						if e.Occurs <= 1 {
							if _, dup := out[e.Name]; !dup {
								out[e.Name] = Alias{Field: e, Base: base.Name, Offset: off}
							}
						}
						off += e.Bytes() * max(1, e.Occurs)
					}
				}
			}
			walk(f.Children)
		}
	}
	walk(d.Roots)
	return out
}

var initRe = regexp.MustCompile(`(^|[\s)])(INIT|CONST)\b`)

var fillerRe = regexp.MustCompile(`^(?:(\d+)X|\(X(\d+)\))$`)

// padRedefines completa con un relleno las redefiniciones parciales de un campo A o N que tienen
// subcampos binarios, empaquetados o de fecha: esos valores no se pueden volcar como texto en el
// campo original, así que el registro se arma con los subcampos y el relleno hasta el largo total.
func (d *DataDef) padRedefines() {
	bases := make([]string, 0, len(d.redef))
	for b := range d.redef {
		bases = append(bases, b)
	}
	sort.Strings(bases) // numeración estable de los rellenos
	for _, base := range bases {
		r := d.redef[base]
		f := d.byName[base]
		if f == nil || f.Occurs > 1 || f.Format != "A" && f.Format != "N" || len(r.Children) == 0 {
			continue
		}
		sub := r.Elementary()
		n, binary := 0, false
		for _, e := range sub {
			n += e.Bytes() * max(1, e.Occurs)
			if e.Dynamic {
				n = -1
				break
			}
			switch e.Format {
			case "B", "P", "I", "D", "T", "F", "L":
				binary = true
			}
		}
		if !binary || n <= 0 || n >= f.Bytes() {
			continue
		}
		d.fillers++
		pad := &Field{Level: r.Children[0].Level, Name: fmt.Sprintf("FILLER@%d", d.fillers), Format: "A",
			Length: f.Bytes() - n, Section: r.Section, Source: r.Source, View: r.View}
		r.Children = append(r.Children, pad)
		d.index(pad, d.topOf[r.Children[0]])
	}
}

// splitLevels parte una línea del DEFINE DATA que tiene más de una definición: un número de nivel
// (1 o 2 dígitos) seguido de un nombre, fuera de paréntesis, comillas e INIT <...>.
func splitLevels(line string) []string {
	t := strings.TrimSpace(line)
	if t == "" || t[0] < '0' || t[0] > '9' {
		return []string{line}
	}
	var out []string
	start, depth, quote := 0, 0, byte(0)
	for i := 1; i < len(t); i++ {
		c := t[i]
		switch {
		case quote != 0:
			if c == quote {
				quote = 0
			}
			continue
		case c == '\'' || c == '"':
			quote = c
			continue
		case c == '(' || c == '<':
			depth++
			continue
		case (c == ')' || c == '>') && depth > 0:
			depth--
			continue
		}
		if depth > 0 || t[i-1] != ' ' || c < '0' || c > '9' {
			continue
		}
		j := i
		for j < len(t) && t[j] >= '0' && t[j] <= '9' {
			j++
		}
		if j-i > 2 || j+1 >= len(t) || t[j] != ' ' {
			continue
		}
		k := j
		for k < len(t) && t[k] == ' ' {
			k++
		}
		if k < len(t) && isNameStart(t[k:]) {
			out = append(out, strings.TrimSpace(t[start:i]))
			start = i
		}
	}
	return append(out, strings.TrimSpace(t[start:]))
}

func isNameStart(s string) bool {
	r, _ := utf8.DecodeRuneInString(s)
	return r == '#' || r == '+' || r == '&' || unicode.IsLetter(r)
}

// All devuelve todos los campos (grupos, elementales y REDEFINE) en orden de definición.
func (d *DataDef) All() []*Field {
	var out []*Field
	var walk func([]*Field)
	walk = func(fs []*Field) {
		for _, f := range fs {
			out = append(out, f)
			walk(f.Children)
		}
	}
	walk(d.Roots)
	return out
}
