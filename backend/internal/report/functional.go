package report

import (
	"fmt"
	"io"
	"regexp"
	"slices"
	"strings"
	"time"

	"natural-testlab/internal/casegen"
	"natural-testlab/internal/engine"
	"natural-testlab/internal/natural"
)

// FunctionalMarkdown escribe el documento funcional de un programa: qué hace y para qué, cómo
// se ejecuta, entradas y salidas, reglas de negocio en lenguaje funcional, casos de uso con sus
// flujos alternativos, escenarios de aceptación (de los casos de prueba), mensajes, dependencias,
// puntos de atención y una plantilla para pedir un cambio. Describe el comportamiento actual tal
// como está codificado: el área funcional lo completa y lo usa como base de un pedido de cambio.
//
// u (opcional) dice quién usa el programa y en qué jobs corre; sale de la biblioteca cargada.
func FunctionalMarkdown(w io.Writer, p *engine.Program, u *engine.Usage, generated time.Time) error {
	f := newFunctional(p)
	f.u = u
	f.write(generated)
	_, err := io.WriteString(w, f.b.String())
	return err
}

type functional struct {
	p      *engine.Program
	a      *natural.Analysis
	b      strings.Builder
	fields map[string]*natural.Field
	checks map[string]natural.FieldCheck
	subs   map[string]string // subrutina interna → qué hace
	u      *engine.Usage     // quién lo usa y dónde corre (puede ser nil)
}

func newFunctional(p *engine.Program) *functional {
	f := &functional{p: p, a: p.Analysis, fields: map[string]*natural.Field{}, checks: map[string]natural.FieldCheck{}, subs: map[string]string{}}
	if f.a.Data != nil {
		var walk func([]*natural.Field)
		walk = func(fs []*natural.Field) {
			for _, x := range fs {
				if _, ok := f.fields[x.Name]; !ok {
					f.fields[x.Name] = x
				}
				walk(x.Children)
			}
		}
		walk(f.a.Data.Roots)
	}
	for _, c := range f.a.Fields {
		f.checks[c.Field] = c
	}
	if f.a.Review != nil {
		for _, r := range f.a.Review.Relations {
			if r.Kind == natural.RelSubInt {
				f.subs[r.Name] = r.Detail
			}
		}
	}
	return f
}

var kindName = map[string]string{"batch": "Batch (proceso por lotes)", "online": "Online (pantalla)", "subprograma": "Subprograma (se invoca con CALLNAT)"}

const toFill = "_(a completar por el área funcional)_"

func (f *functional) write(generated time.Time) {
	a, b := f.a, &f.b
	fmt.Fprintf(b, "# Documento funcional — %s\n\n", a.Program)
	fmt.Fprintf(b, "> **Borrador generado automáticamente** a partir del fuente (versión `%s`, %s). Describe el comportamiento **actual** del programa tal como está codificado. "+
		"Los puntos marcados _a completar_ no se pueden deducir del código: completalos con el área usuaria. "+
		"Para pedir un cambio, usá la [plantilla del final](#12-pedido-de-cambio) y citá las reglas (R1, R2…) y los escenarios (C01, C02…) de este documento.\n\n",
		short(f.p.SourceHash), generated.Format("02/01/2006"))

	b.WriteString("## Contenido\n\n1. Identificación\n2. Objetivo\n3. Cómo se ejecuta\n4. Entradas\n5. Salidas\n6. Datos en Adabas\n7. Reglas de negocio\n8. Casos de uso\n9. Escenarios de aceptación\n10. Mensajes\n11. Dependencias y puntos de atención\n12. Pedido de cambio\n\n")

	// 1. Identificación
	b.WriteString("## 1. Identificación\n\n| | |\n|---|---|\n")
	fmt.Fprintf(b, "| Programa | `%s` |\n| Tipo | %s |\n", a.Program, orDefault(kindName[a.Kind], a.Kind))
	fmt.Fprintf(b, "| Fuentes | %s |\n", cell(strings.Join(f.p.Files, ", ")))
	fmt.Fprintf(b, "| Tamaño | %d líneas · %d reglas (decisiones) · %d campos de entrada |\n", a.Lines, len(a.Rules), len(a.Fields))
	fmt.Fprintf(b, "| Versión del fuente | `%s` |\n", short(f.p.SourceHash))
	fmt.Fprintf(b, "| Sistema / aplicación | %s |\n| Área usuaria y responsable | %s |\n| Frecuencia / cuándo se usa | %s |\n\n", toFill, toFill, toFill)

	// 2. Objetivo
	b.WriteString("## 2. Objetivo\n\n")
	if a.Review != nil && len(a.Review.Comment) > 0 {
		b.WriteString("Según el comentario del fuente:\n\n")
		for _, c := range a.Review.Comment {
			fmt.Fprintf(b, "> %s\n", c)
		}
		b.WriteString("\n")
	} else {
		fmt.Fprintf(b, "**Objetivo de negocio:** %s\n\n", toFill)
	}
	if a.Review != nil && a.Review.Summary != "" {
		fmt.Fprintf(b, "**Qué hace:** %s\n\n", a.Review.Summary)
	}
	var callers, jobs []string
	if f.u != nil {
		for _, c := range f.u.CalledBy {
			callers = append(callers, c.Program)
		}
		for _, j := range f.u.Jobs {
			jobs = append(jobs, j.Job)
		}
	}
	b.WriteString("**Vista general** (de dónde recibe datos, a dónde los deja y con quién se relaciona):\n\n")
	b.WriteString(contextDiagram(a, callers, jobs))

	f.execution()
	f.inputs()
	f.outputs()
	f.adabas()
	f.rules()
	f.useCases()
	f.scenarios()
	f.messages()
	f.attention()
	f.changeTemplate()

	fmt.Fprintf(b, "---\n\n_Generado el %s por natural-testlab a partir del fuente y de los casos de prueba. Es una descripción del código: no reemplaza la validación del área usuaria._\n", generated.Format("02/01/2006 15:04"))
}

// ---------- 3. Cómo se ejecuta ----------

func (f *functional) execution() {
	a, b := f.a, &f.b
	b.WriteString("## 3. Cómo se ejecuta\n\n")
	switch a.Kind {
	case "online":
		b.WriteString("Es un programa **online**: el usuario trabaja en una pantalla de la transacción.\n\n")
		for _, s := range uniqueScreens(a.Screens) {
			name := "una pantalla (INPUT)"
			if s.Map != "" {
				name = "el mapa `" + s.Map + "`"
			}
			fmt.Fprintf(b, "- Muestra %s y el usuario ingresa: %s.\n", name, f.fieldList(s.Fields))
		}
		if keys := f.pfKeys(); len(keys) > 0 {
			fmt.Fprintf(b, "- Teclas con función: %s.\n", strings.Join(keys, "; "))
		}
	case "subprograma":
		b.WriteString("Es un **subprograma**: no se ejecuta solo, lo invocan otros programas con `CALLNAT` pasándole parámetros.\n\n")
		if len(a.Parameters) > 0 {
			fmt.Fprintf(b, "- Parámetros: %s.\n", f.fieldList(a.Parameters))
		}
		fmt.Fprintf(b, "- Programas que lo invocan: %s\n", f.callers())
	default:
		b.WriteString("Es un programa **batch**: corre en un paso de un job (JCL), sin intervención del usuario.\n\n")
		for _, wf := range a.WorkFilesIn {
			fmt.Fprintf(b, "- Lee el work file %d (DD `CMWKF%02d`, registro de %d bytes).\n", wf.Number, wf.Number, wf.Bytes)
		}
		for _, wf := range uniqWF(a.WorkFilesOut) {
			fmt.Fprintf(b, "- Graba el work file %d (DD `CMWKF%02d`).\n", wf.Number, wf.Number)
		}
		for _, r := range a.Reports {
			fmt.Fprintf(b, "- Emite el reporte %d (DD `%s`).\n", r.Number, reportDD(r.Number))
		}
		f.jobs()
	}
	if a.Kind == "online" && f.u != nil && len(f.u.CalledBy) > 0 {
		fmt.Fprintf(b, "- Se llega desde: %s\n", f.callers())
	}
	if rcs := f.returnCodes(); len(rcs) > 0 {
		fmt.Fprintf(b, "- Termina con código de retorno distinto de 0: %s.\n", strings.Join(rcs, "; "))
	}
	b.WriteString("\n")
}

func (f *functional) pfKeys() []string {
	var out []string
	for _, r := range f.a.Rules {
		for _, c := range r.Comparisons {
			if c.Field == "*PF-KEY" && c.Op == "=" {
				out = append(out, fmt.Sprintf("**%s**: %s (%s)", unquote(c.Value), strings.Join(f.effects(r), ", "), r.ID))
			}
		}
	}
	return out
}

var terminateRe = regexp.MustCompile(`^TERMINATE\s+(\d+)`)

func (f *functional) returnCodes() []string {
	var out []string
	for _, r := range f.a.Rules {
		for _, e := range r.Effects {
			if m := terminateRe.FindStringSubmatch(strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(e), "→"))); m != nil {
				out = append(out, fmt.Sprintf("RC %s si %s (%s)", m[1], f.condition(r), r.ID))
			}
		}
	}
	return out
}

// ---------- 4 y 5. Entradas y salidas ----------

func (f *functional) inputs() {
	a, b := f.a, &f.b
	b.WriteString("## 4. Entradas\n\n")
	any := false
	for _, wf := range a.WorkFilesIn {
		any = true
		fmt.Fprintf(b, "### Work file %d (registro de %d bytes)\n\n", wf.Number, wf.Bytes)
		f.fieldTable(wf.Fields, true)
	}
	for _, s := range uniqueScreens(a.Screens) {
		any = true
		if s.Map != "" {
			fmt.Fprintf(b, "### Pantalla: mapa `%s`\n\n", s.Map)
		} else {
			b.WriteString("### Pantalla (INPUT)\n\n")
		}
		f.fieldTable(s.Fields, true)
	}
	if len(a.Parameters) > 0 {
		any = true
		b.WriteString("### Parámetros\n\n")
		f.fieldTable(a.Parameters, true)
	}
	if !any {
		b.WriteString("No recibe archivos, pantallas ni parámetros.\n\n")
	}
}

func (f *functional) outputs() {
	a, b := f.a, &f.b
	b.WriteString("## 5. Salidas\n\n")
	any := false
	for _, wf := range uniqWF(a.WorkFilesOut) {
		any = true
		fmt.Fprintf(b, "### Work file %d (registro de %d bytes)\n\n", wf.Number, wf.Bytes)
		f.fieldTable(wf.Fields, false)
	}
	for _, r := range a.Reports {
		any = true
		if f.screenOutput(r.Number) {
			b.WriteString("### Datos que muestra en pantalla (WRITE / DISPLAY)\n\n")
		} else {
			fmt.Fprintf(b, "### Reporte %d (`%s`)\n\n", r.Number, reportDD(r.Number))
		}
		if texts := f.reportTexts(r.Number); len(texts) > 0 {
			fmt.Fprintf(b, "Textos fijos que imprime: %s.\n\n", strings.Join(texts, ", "))
		}
		fmt.Fprintf(b, "Contenido y destinatario: %s\n\n", toFill)
	}
	var writes []string
	for _, d := range a.Adabas {
		if op := writeOp[d.Statement]; op != "" {
			writes = append(writes, fmt.Sprintf("%s en `%s`", op, orDefault(d.DDM, d.View)))
		}
	}
	if writes = slices.Compact(writes); len(writes) > 0 {
		any = true
		fmt.Fprintf(b, "### Actualizaciones en Adabas\n\n%s (detalle en la sección 6).\n\n", capitalize(strings.Join(writes, "; ")))
	}
	if a.Kind == "subprograma" && len(a.Parameters) > 0 {
		any = true
		b.WriteString("### Parámetros devueltos\n\nDevuelve al programa que lo llamó los mismos parámetros, con los valores que les asignó (ver sección 4).\n\n")
	}
	if !any {
		b.WriteString("No graba archivos, reportes ni datos en Adabas.\n\n")
	}
}

var writeLitRe = regexp.MustCompile(`^(?:WRITE|PRINT|DISPLAY)\s*\((\d+)\)[^']*'([^']+)'`)

func (f *functional) reportTexts(n int) []string {
	var out []string
	for _, r := range f.a.Rules {
		for _, e := range r.Effects {
			if m := writeLitRe.FindStringSubmatch(clean(e)); m != nil && m[1] == fmt.Sprint(n) {
				out = append(out, "«"+strings.TrimSpace(m[2])+"»")
			}
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

func (f *functional) fieldTable(names []string, input bool) {
	b := &f.b
	if input {
		b.WriteString("| Campo | Formato | Descripción | Validación en el programa |\n|---|---|---|---|\n")
	} else {
		b.WriteString("| Campo | Formato | Descripción |\n|---|---|---|\n")
	}
	for _, n := range names {
		fd := f.field(n)
		desc := toFill
		format := "—"
		if fd != nil {
			format = fieldFormat(fd)
			if fd.Comment != "" {
				desc = cell(fd.Comment)
			}
		}
		if !input {
			fmt.Fprintf(b, "| `%s` | %s | %s |\n", n, format, desc)
			continue
		}
		fmt.Fprintf(b, "| `%s` | %s | %s | %s |\n", n, format, desc, cell(f.validation(n)))
	}
	b.WriteString("\n")
}

func (f *functional) validation(name string) string {
	c, ok := f.checks[name]
	if !ok {
		return "—"
	}
	var parts []string
	if len(c.Rules) > 0 {
		parts = append(parts, "reglas "+strings.Join(c.Rules, ", "))
	}
	if c.Shape {
		parts = append(parts, "controla el formato")
	}
	if c.Key {
		parts = append(parts, "se usa para buscar en Adabas")
	}
	if c.Unused {
		parts = append(parts, "el programa no lo usa")
	}
	if c.Risk != "" {
		parts = append(parts, "⚠ "+c.Risk)
	}
	if len(parts) == 0 {
		return "no se valida"
	}
	return strings.Join(parts, " · ")
}

// ---------- 6. Adabas ----------

var dbOp = map[string]string{"READ": "lectura", "FIND": "búsqueda", "GET": "lectura por ISN", "HISTOGRAM": "conteo de valores", "STORE": "alta", "UPDATE": "modificación", "DELETE": "baja"}
var writeOp = map[string]string{"STORE": "alta", "UPDATE": "modificación", "DELETE": "baja"}

func (f *functional) adabas() {
	a, b := f.a, &f.b
	b.WriteString("## 6. Datos en Adabas\n\n")
	if len(a.Adabas) == 0 {
		b.WriteString("No accede a Adabas.\n\n")
		return
	}
	b.WriteString("| Archivo | File | Operación | Por | Línea |\n|---|---:|---|---|---:|\n")
	for _, d := range a.Adabas {
		file, ddm := "—", a.DDMs[d.DDM]
		if ddm != nil && ddm.File > 0 {
			file = fmt.Sprint(ddm.File)
		}
		by := "—"
		if d.Descriptor != "" {
			by = "`" + d.Descriptor + "`"
			if d.Value != "" {
				by += " = `" + d.Value + "`"
			}
			if ddm != nil {
				if df, ok := ddm.Field(d.Descriptor); ok && df.Remark != "" {
					by += " (" + df.Remark + ")"
				}
			}
		}
		fmt.Fprintf(b, "| `%s` | %s | %s | %s | %d |\n", orDefault(d.DDM, d.View), file, orDefault(dbOp[d.Statement], d.Statement), cell(by), d.Line)
	}
	b.WriteString("\n")
	f.ddmFields()
	if pre := f.preconditions(); len(pre) > 0 {
		b.WriteString("Datos que tienen que existir en la base para el camino normal:\n\n")
		for _, x := range pre {
			fmt.Fprintf(b, "- %s\n", x)
		}
		b.WriteString("\n")
	}
}

func (f *functional) preconditions() []string {
	for _, c := range f.p.Cases {
		if c.Kind == "nominal" {
			return c.Preconditions
		}
	}
	return nil
}

// ddmFields: los campos de Adabas que usa, con la observación del DDM (si se cargó).
func (f *functional) ddmFields() {
	b := &f.b
	any := false
	for _, v := range f.a.Data.Roots {
		d := f.a.DDMs[v.DDM]
		if v.DDM == "" || d == nil || len(v.Children) == 0 {
			continue
		}
		for _, c := range v.Children {
			df, ok := d.Field(c.Name)
			if !ok {
				continue
			}
			if !any {
				b.WriteString("Campos de Adabas que usa (según el DDM):\n\n| Archivo | Campo | Formato | Clave | Observación del DDM |\n|---|---|---|---|---|\n")
				any = true
			}
			key := "—"
			if df.IsKey() {
				key = orDefault(map[string]string{"D": "descriptor", "U": "única", "S": "superdescriptor", "P": "fonética", "H": "hiperdescriptor"}[df.Descriptor], df.Descriptor)
			}
			fmt.Fprintf(b, "| `%s` | `%s` | %s | %s | %s |\n", d.Name, df.Name, fmtLen(df.Format, df.Length, df.Decimals), key, orDefault(cell(df.Remark), "—"))
		}
	}
	if any {
		b.WriteString("\n")
	}
}

func fmtLen(format string, length, dec int) string {
	if format == "" {
		return "grupo"
	}
	s := fmt.Sprintf("%s%d", format, length)
	if dec > 0 {
		s += fmt.Sprintf(".%d", dec)
	}
	return s
}

// callers: los programas que lo usan (CALLNAT, FETCH, PERFORM), según la biblioteca cargada.
func (f *functional) callers() string {
	if f.u == nil || len(f.u.CalledBy) == 0 {
		return toFill + " (no se encontró en los programas cargados)"
	}
	var out []string
	for _, c := range f.u.CalledBy {
		out = append(out, fmt.Sprintf("`%s` (%s)", c.Program, c.Kind))
	}
	return joinMax(out, 15)
}

// jobs: en qué jobs y pasos corre, con los datasets de sus work files.
func (f *functional) jobs() {
	b := &f.b
	if f.u == nil || len(f.u.Jobs) == 0 {
		fmt.Fprintf(b, "- Job y cadena en la que corre: %s (no se encontró en los JCL cargados)\n", toFill)
		return
	}
	for _, s := range f.u.Jobs {
		fmt.Fprintf(b, "- Corre en el job **%s**, paso `%s` (miembro %s, biblioteca %s).", s.Job, s.Step, s.File, orDefault(s.Library, "—"))
		if s.Comment != "" {
			fmt.Fprintf(b, " Comentario del JCL: «%s».", s.Comment)
		}
		b.WriteString("\n")
		for _, wf := range f.a.WorkFilesIn {
			if ds := s.WorkFile(wf.Number); ds != "" {
				fmt.Fprintf(b, "  - Work file %d de entrada: `%s`\n", wf.Number, ds)
			}
		}
		for _, wf := range uniqWF(f.a.WorkFilesOut) {
			if ds := s.WorkFile(wf.Number); ds != "" {
				fmt.Fprintf(b, "  - Work file %d de salida: `%s`\n", wf.Number, ds)
			}
		}
	}
}

// ---------- 7. Reglas ----------

var sourceTitle = []struct{ src, title, intro string }{
	{"entrada", "Validaciones y decisiones sobre los datos de entrada", "Dependen de lo que recibe el programa."},
	{"adabas", "Decisiones sobre lo que hay en Adabas", "Dependen de los datos que encuentra (o no) en la base."},
	{"interno", "Reglas de proceso", "Dependen de datos que calcula el programa (contadores, marcas, resultados de llamadas)."},
}

func (f *functional) rules() {
	b := &f.b
	b.WriteString("## 7. Reglas de negocio\n\n")
	if len(f.a.Rules) == 0 {
		b.WriteString("El programa no toma decisiones (no tiene IF, DECIDE, ACCEPT ni REJECT).\n\n")
		return
	}
	b.WriteString("Cada decisión del programa, en el orden del fuente, con lo que provoca. El número de línea sirve para ubicarla en el código.\n\n")
	for _, s := range sourceTitle {
		var rs []natural.Rule
		for _, r := range f.a.Rules {
			if r.Source == s.src {
				rs = append(rs, r)
			}
		}
		if len(rs) == 0 {
			continue
		}
		fmt.Fprintf(b, "### %s\n\n%s\n\n", s.title, s.intro)
		for _, r := range rs {
			fmt.Fprintf(b, "- **%s** (línea %d) — %s", r.ID, r.Line, f.ruleSentence(r))
			if r.Parent != "" {
				fmt.Fprintf(b, " _Solo aplica dentro de %s._", r.Parent)
			}
			b.WriteString("\n")
		}
		b.WriteString("\n")
	}
}

func (f *functional) ruleSentence(r natural.Rule) string {
	eff := f.effects(r)
	then := "no hace nada especial (sigue el proceso)"
	if len(eff) > 0 {
		then = strings.Join(eff, "; ")
	}
	switch r.Kind {
	case "ACCEPT":
		return fmt.Sprintf("Solo procesa los registros en que %s.", f.condition(r))
	case "REJECT":
		return fmt.Sprintf("Descarta los registros en que %s.", f.condition(r))
	}
	return fmt.Sprintf("%s → %s.", capitalize(f.condition(r)), then)
}

// condition traduce la condición de una regla a lenguaje funcional ("si #TIPO no es «D» ni «C»").
func (f *functional) condition(r natural.Rule) string {
	switch r.Kind {
	case "NOREC":
		return "si no encuentra el registro buscado" + f.norecFile(r)
	case "NONE":
		vals := make([]string, len(r.Values))
		for i, v := range r.Values {
			vals[i] = value(v)
		}
		return fmt.Sprintf("si `%s` no es ninguno de estos valores: %s", r.DecideField, strings.Join(vals, ", "))
	}
	cs := r.Comparisons
	raw := "si se cumple `" + strings.TrimPrefix(strings.TrimPrefix(r.Text, "IF "), "DECIDE ON ") + "`"
	if len(cs) == 0 || r.Expr != "" {
		return raw
	}
	lead := "si "
	if r.Kind == "VALUE" || r.Kind == "WHEN" {
		lead = "cuando "
	}
	// Varias comparaciones del mismo campo: "no es «D» ni «C»" / "es «A» o «B»".
	same := true
	for _, c := range cs[1:] {
		same = same && c.Field == cs[0].Field && c.Op == cs[0].Op && c.ValueField == "" && c.Op != "THRU"
	}
	if len(cs) > 1 && same && cs[0].ValueField == "" {
		vals := make([]string, len(cs))
		for i, c := range cs {
			vals[i] = value(c.Value)
		}
		switch {
		case cs[0].Op == "!=" && r.Logic == "AND":
			return fmt.Sprintf("%s`%s` no es %s", lead, cs[0].Field, joinWord(vals, "ni"))
		case cs[0].Op == "=" && r.Logic == "OR":
			return fmt.Sprintf("%s`%s` es %s", lead, cs[0].Field, joinWord(vals, "o"))
		}
	}
	parts := make([]string, 0, len(cs))
	for _, c := range cs {
		t, ok := comparison(c)
		if !ok {
			return raw
		}
		parts = append(parts, t)
	}
	join := " y "
	if r.Logic == "OR" {
		join = " o "
	}
	return lead + strings.Join(parts, join)
}

func (f *functional) norecFile(r natural.Rule) string {
	best := natural.DBAccess{}
	for _, d := range f.a.Adabas {
		if _, w := writeOp[d.Statement]; !w && d.Line <= r.Line && d.Line > best.Line {
			best = d
		}
	}
	if best.Line == 0 {
		return " en Adabas"
	}
	s := " en `" + orDefault(best.DDM, best.View) + "`"
	if best.Descriptor != "" {
		s += " por `" + best.Descriptor + "`"
	}
	return s
}

func comparison(c natural.Comparison) (string, bool) {
	field := "`" + c.Field + "`"
	if c.Field == "*PF-KEY" && c.Op == "=" {
		return "el usuario presiona " + unquote(c.Value), true
	}
	val := value(c.Value)
	if c.ValueField != "" {
		val = "`" + c.ValueField + "`"
	}
	blank := c.ValueField == "" && strings.TrimSpace(unquote(c.Value)) == "" && strings.HasPrefix(c.Value, "'")
	switch c.Op {
	case "=":
		if blank {
			return field + " está en blanco", true
		}
		return field + " es " + val, true
	case "!=":
		if blank {
			return field + " no está en blanco", true
		}
		return field + " no es " + val, true
	case "<":
		return field + " es menor que " + val, true
	case "<=":
		return field + " es menor o igual a " + val, true
	case ">":
		return field + " es mayor que " + val, true
	case ">=":
		return field + " es mayor o igual a " + val, true
	case "THRU":
		return fmt.Sprintf("%s está entre %s y %s", field, val, value(c.Thru)), true
	case "IS":
		return fmt.Sprintf("%s tiene un valor válido para el formato %s", field, strings.Trim(c.Value, "()")), true
	case "MASK":
		return fmt.Sprintf("%s cumple la máscara `%s`", field, c.Value), true
	}
	return "", false
}

// ---------- efectos ----------

var effectRules = []struct {
	re  *regexp.Regexp
	fmt func(m []string) string
}{
	{regexp.MustCompile(`^REINPUT\s+(?:FULL\s+)?'([^']*)'`), func(m []string) string { return "rechaza el ingreso y muestra el mensaje «" + m[1] + "»" }},
	{regexp.MustCompile(`^REINPUT`), func([]string) string { return "vuelve a mostrar la pantalla para corregir" }},
	{regexp.MustCompile(`^MOVE\s+'([^']*)'\s+TO\s+(\S+)`), func(m []string) string { return "carga «" + m[1] + "» en `" + m[2] + "`" }},
	{regexp.MustCompile(`^MOVE\s+(?:ROUNDED\s+)?(\S+)\s+TO\s+(\S+)`), func(m []string) string { return "pasa `" + m[1] + "` a `" + m[2] + "`" }},
	{regexp.MustCompile(`^RESET\s+(.+)`), func(m []string) string { return "limpia `" + m[1] + "`" }},
	{regexp.MustCompile(`^ADD\s+(\S+)\s+TO\s+(\S+)`), func(m []string) string { return "suma " + m[1] + " a `" + m[2] + "`" }},
	{regexp.MustCompile(`^SUBTRACT\s+(\S+)\s+FROM\s+(\S+)`), func(m []string) string { return "resta " + m[1] + " a `" + m[2] + "`" }},
	{regexp.MustCompile(`^(?:COMPUTE\s+)?(?:ROUNDED\s+)?(\S+)\s*:?=\s*(.+)`), func(m []string) string { return "calcula `" + m[1] + " = " + m[2] + "`" }},
	{regexp.MustCompile(`^ESCAPE\s+TOP`), func([]string) string { return "deja este registro y sigue con el próximo" }},
	{regexp.MustCompile(`^ESCAPE\s+BOTTOM`), func([]string) string { return "termina el ciclo de proceso" }},
	{regexp.MustCompile(`^ESCAPE\s+ROUTINE`), func([]string) string { return "termina la rutina" }},
	{regexp.MustCompile(`^ESCAPE\s+MODULE`), func([]string) string { return "termina el programa y vuelve a quien lo llamó" }},
	{regexp.MustCompile(`^TERMINATE\s+(\d+)`), func(m []string) string { return "**termina el programa con código de retorno " + m[1] + "**" }},
	{regexp.MustCompile(`^(?:TERMINATE|STOP)\b`), func([]string) string { return "**termina el programa**" }},
	{regexp.MustCompile(`^PERFORM\s+(\S+)`), func(m []string) string { return "ejecuta la rutina `" + m[1] + "`" }},
	{regexp.MustCompile(`^CALLNAT\s+'?([^'\s]+)'?`), func(m []string) string { return "llama al subprograma `" + m[1] + "`" }},
	{regexp.MustCompile(`^FETCH\s+(?:RETURN\s+)?'?([^'\s]+)'?`), func(m []string) string { return "pasa al programa `" + m[1] + "`" }},
	{regexp.MustCompile(`^WRITE\s+WORK\s+(?:FILE\s+)?(\d+)`), func(m []string) string { return "graba un registro en el work file " + m[1] }},
	{regexp.MustCompile(`^(?:WRITE|PRINT|DISPLAY)\s*\((\d+)\)[^']*'([^']+)'`), func(m []string) string { return "imprime «" + strings.TrimSpace(m[2]) + "» en el reporte " + m[1] }},
	{regexp.MustCompile(`^(?:WRITE|PRINT|DISPLAY)\s*\((\d+)\)`), func(m []string) string { return "imprime una línea en el reporte " + m[1] }},
	{regexp.MustCompile(`^(?:WRITE|PRINT|DISPLAY)\b[^']*'([^']+)'`), func(m []string) string { return "muestra «" + strings.TrimSpace(m[1]) + "»" }},
	{regexp.MustCompile(`^STORE\b`), func([]string) string { return "da de alta el registro en Adabas" }},
	{regexp.MustCompile(`^UPDATE\b`), func([]string) string { return "modifica el registro en Adabas" }},
	{regexp.MustCompile(`^DELETE\b`), func([]string) string { return "borra el registro en Adabas" }},
	{regexp.MustCompile(`^END\s+(?:OF\s+)?TRANSACTION`), func([]string) string { return "confirma los cambios en la base" }},
	{regexp.MustCompile(`^BACKOUT`), func([]string) string { return "deshace los cambios en la base" }},
	{regexp.MustCompile(`^(?:INPUT|IGNORE)\b`), func(m []string) string {
		if strings.HasPrefix(m[0], "IGNORE") {
			return "no hace nada (sigue)"
		}
		return "muestra la pantalla"
	}},
}

// effects traduce lo que provoca una regla; lo que pasa dentro de una rutina (→) va entre paréntesis.
func (f *functional) effects(r natural.Rule) []string {
	var out []string
	const max = 8
	for i, e := range r.Effects {
		nested := strings.HasPrefix(strings.TrimSpace(e), "→")
		t := effect(clean(e))
		if nested && len(out) > 0 {
			last := out[len(out)-1]
			if strings.HasSuffix(last, ")") {
				out[len(out)-1] = last[:len(last)-1] + ", " + t + ")"
			} else {
				out[len(out)-1] = last + " (que " + t + ")"
			}
			continue
		}
		if len(out) == max {
			out = append(out, fmt.Sprintf("y %d acciones más", len(r.Effects)-i))
			break
		}
		out = append(out, t)
	}
	return out
}

func clean(e string) string {
	return strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(e), "→"))
}

func effect(e string) string {
	for _, x := range effectRules {
		if m := x.re.FindStringSubmatch(e); m != nil {
			return x.fmt(m)
		}
	}
	return "`" + strings.ReplaceAll(e, "`", "ˋ") + "`"
}

// exception dice si la regla corta el camino normal: rechaza, muestra un error, sale o termina.
func exception(r natural.Rule) bool {
	if r.Kind == "REJECT" || r.Kind == "NOREC" {
		return true
	}
	msg, writes := false, false
	for _, e := range r.Effects {
		c := clean(e)
		for _, p := range []string{"ESCAPE", "REINPUT", "TERMINATE", "STOP"} {
			if strings.HasPrefix(c, p) {
				return true
			}
		}
		if writeEffRe.MatchString(c) {
			writes = true
		}
		if m := msgMoveRe.FindStringSubmatch(c); m != nil && msgFieldRe.MatchString(m[2]) {
			msg = true
		}
	}
	// Un mensaje en un campo es un error si la regla no hace otra cosa: «CLIENTE DADO DE BAJA»
	// después de un UPDATE es el resultado del camino normal.
	return msg && !writes
}

var (
	writeEffRe = regexp.MustCompile(`^(?:STORE|UPDATE|DELETE|WRITE\s+WORK|CALLNAT|FETCH)\b`)
	msgMoveRe  = regexp.MustCompile(`^MOVE\s+'([^']*)'\s+TO\s+(\S+)`)
	msgFieldRe = regexp.MustCompile(`MSG|MENS|ERR|MOTIVO|LEYENDA|OBSERV|RECHAZ`)
)

// ---------- 8. Casos de uso ----------

func (f *functional) useCases() {
	a, b := f.a, &f.b
	b.WriteString("## 8. Casos de uso\n\n")
	var exc, proc []natural.Rule
	for _, r := range a.Rules {
		if exception(r) {
			exc = append(exc, r)
		} else if r.Kind != "VALUE" && len(r.Effects) > 0 {
			proc = append(proc, r)
		}
	}
	title, actor, trigger := "Procesar el archivo de entrada", "Proceso batch (planificador u operador)", "Se ejecuta el job que corre el programa."
	switch a.Kind {
	case "online":
		title, actor, trigger = "Operar la pantalla", "Usuario de la transacción", "El usuario entra a la transacción."
		if len(a.Screens) > 0 && a.Screens[0].Map != "" {
			title = "Operar la pantalla " + a.Screens[0].Map
		}
	case "subprograma":
		title, actor, trigger = "Atender la invocación", "Programa que lo invoca", "Otro programa hace CALLNAT "+a.Program+"."
	}
	fmt.Fprintf(b, "### CU-01 — %s\n\n", title)
	fmt.Fprintf(b, "- **Actor:** %s\n- **Disparador:** %s\n- **Objetivo:** %s\n", actor, trigger, toFill)
	b.WriteString("- **Precondiciones:**\n")
	switch a.Kind {
	case "online":
		b.WriteString("  - El usuario tiene acceso a la transacción.\n")
	case "subprograma":
		b.WriteString("  - El programa que lo invoca carga los parámetros de entrada.\n")
	default:
		for _, wf := range a.WorkFilesIn {
			fmt.Fprintf(b, "  - Está disponible el archivo de entrada (work file %d).\n", wf.Number)
		}
	}
	for _, x := range f.preconditions() {
		fmt.Fprintf(b, "  - %s\n", x)
	}

	b.WriteString("\n**Flujo principal**\n\n")
	n := 0
	step := func(format string, args ...any) {
		n++
		fmt.Fprintf(b, "%d. %s\n", n, fmt.Sprintf(format, args...))
	}
	switch a.Kind {
	case "online":
		for _, s := range a.Screens {
			step("El sistema muestra %s.", orDefault(prefix("el mapa `", s.Map, "`"), "la pantalla"))
			if len(s.Fields) > 0 {
				step("El usuario completa %s y presiona Enter.", f.fieldList(s.Fields))
			}
		}
	case "subprograma":
		if len(a.Parameters) > 0 {
			step("Recibe los parámetros %s.", f.fieldList(a.Parameters))
		}
	default:
		for _, wf := range a.WorkFilesIn {
			step("Lee cada registro del work file %d (%s).", wf.Number, f.fieldList(wf.Fields))
		}
	}
	if len(exc) > 0 {
		step("Valida los datos: si alguna validación no se cumple, sigue un flujo alternativo (FA-1 a FA-%d).", len(exc))
	}
	if reads := f.dbOps(false); len(reads) > 0 {
		step("Consulta en Adabas: %s.", strings.Join(reads, "; "))
	}
	for _, v := range f.variants() {
		step("%s", v)
	}
	if len(proc) > 0 {
		ids := make([]string, len(proc))
		for i, r := range proc {
			ids[i] = r.ID
		}
		step("Aplica las reglas de proceso %s (sección 7).", joinMax(ids, 12))
	}
	if writes := f.dbOps(true); len(writes) > 0 {
		step("Actualiza Adabas: %s.", strings.Join(writes, "; "))
	}
	for _, wf := range uniqWF(a.WorkFilesOut) {
		step("Graba el resultado en el work file %d.", wf.Number)
	}
	for _, r := range a.Reports {
		if f.screenOutput(r.Number) {
			step("Muestra los datos en pantalla.")
		} else {
			step("Emite el reporte %d.", r.Number)
		}
	}
	switch a.Kind {
	case "online":
		step("Muestra el resultado y vuelve a la pantalla para una nueva operación.")
	case "subprograma":
		step("Devuelve los parámetros al programa que lo llamó.")
	default:
		step("Al terminar el archivo, finaliza el proceso.")
	}

	if len(exc) > 0 {
		b.WriteString("\n**Flujos alternativos y de excepción**\n\n")
		for i, r := range exc {
			fmt.Fprintf(b, "- **FA-%d** (%s, línea %d): %s → %s.\n", i+1, r.ID, r.Line, capitalize(f.condition(r)), strings.Join(f.effects(r), "; "))
		}
	}
	b.WriteString("\n**Postcondiciones**\n\n")
	var post []string
	for _, wf := range uniqWF(a.WorkFilesOut) {
		post = append(post, fmt.Sprintf("Queda grabado el work file %d.", wf.Number))
	}
	for _, r := range a.Reports {
		if f.screenOutput(r.Number) {
			continue
		}
		post = append(post, fmt.Sprintf("Queda emitido el reporte %d.", r.Number))
	}
	if w := f.dbOps(true); len(w) > 0 {
		post = append(post, "Adabas queda actualizado ("+strings.Join(w, "; ")+").")
	}
	if len(post) == 0 {
		post = append(post, "No deja datos grabados: solo informa.")
	}
	for _, p := range post {
		fmt.Fprintf(b, "- %s\n", p)
	}

	// Subrutinas como procesos internos.
	if len(f.subs) > 0 {
		b.WriteString("\n**Procesos internos (subrutinas)**\n\n")
		names := make([]string, 0, len(f.subs))
		for n := range f.subs {
			names = append(names, n)
		}
		slices.Sort(names)
		for _, n := range names {
			fmt.Fprintf(b, "- `%s`: %s. Propósito: %s\n", n, cell(f.subs[n]), toFill)
		}
	}
	b.WriteString("\n")
}

// variants describe las ramas de un DECIDE sobre un dato de entrada (p. ej. la opción elegida).
func (f *functional) variants() []string {
	byField := map[string][]natural.Rule{}
	var order []string
	for _, r := range f.a.Rules {
		if (r.Kind == "VALUE") && r.Parent == "" && r.Source == "entrada" && r.DecideField != "" {
			if _, ok := byField[r.DecideField]; !ok {
				order = append(order, r.DecideField)
			}
			byField[r.DecideField] = append(byField[r.DecideField], r)
		}
	}
	var out []string
	for _, fld := range order {
		rs := byField[fld]
		if len(rs) > 4 {
			// Muchas ramas: solo los valores y dónde están las reglas.
			var vals []string
			for _, r := range rs {
				for _, c := range r.Comparisons {
					vals = append(vals, value(c.Value))
				}
			}
			slices.Sort(vals)
			vals = slices.Compact(vals)
			out = append(out, fmt.Sprintf("Según `%s` (%s) el proceso sigue un camino distinto: ver %s a %s en la sección 7.",
				fld, joinMax(vals, 8), rs[0].ID, rs[len(rs)-1].ID))
			continue
		}
		var parts []string
		for _, r := range rs {
			vals := make([]string, 0, len(r.Comparisons))
			for _, c := range r.Comparisons {
				vals = append(vals, value(c.Value))
			}
			what := strings.Join(f.effects(r), ", ")
			for _, child := range f.a.Rules {
				if child.Parent == r.ID {
					what = strings.TrimPrefix(what+"; "+fmt.Sprintf("controla %s", child.ID), "; ")
				}
			}
			parts = append(parts, fmt.Sprintf("%s: %s", strings.Join(vals, " o "), orDefault(what, "sigue el proceso")))
		}
		out = append(out, fmt.Sprintf("Según `%s`: %s.", fld, strings.Join(parts, " · ")))
	}
	return out
}

func (f *functional) dbOps(writes bool) []string {
	seen := map[string]bool{}
	var out []string
	for _, d := range f.a.Adabas {
		_, isWrite := writeOp[d.Statement]
		if isWrite != writes {
			continue
		}
		s := orDefault(dbOp[d.Statement], d.Statement) + " en `" + orDefault(d.DDM, d.View) + "`"
		if d.Descriptor != "" {
			s += " por `" + d.Descriptor + "`"
		}
		if !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	return out
}

// ---------- 9. Escenarios ----------

var caseKind = map[string]string{
	"nominal": "Camino normal", "regla": "Regla", "limite": "Límite", "condicion": "Condición", "formato": "Formato",
	"robustez": "Robustez", "precondicion": "Datos Adabas", "vacio": "Archivo vacío", "lote": "Lote", "salida": "Salida",
}

func (f *functional) scenarios() {
	b := &f.b
	b.WriteString("## 9. Escenarios de aceptación\n\n")
	if len(f.p.Cases) == 0 {
		b.WriteString("Todavía no hay casos de prueba.\n\n")
		return
	}
	main := map[string]bool{"nominal": true, "regla": true, "vacio": true, "lote": true, "salida": true, "precondicion": true}
	var shown []casegen.Case
	others := map[string]int{}
	for _, c := range f.p.Cases {
		if main[c.Kind] || c.Origin != "generado" {
			shown = append(shown, c)
		} else {
			others[caseKind[c.Kind]]++
		}
	}
	const max = 150
	b.WriteString("Salen de los casos de prueba del testlab: cada uno dice qué situación prueba y qué se espera. Sirven como criterios de aceptación; ante un cambio, indicá cuáles cambian.\n\n")
	b.WriteString("| Escenario | Tipo | Dado / cuando | Entonces |\n|---|---|---|---|\n")
	for i, c := range shown {
		if i == max {
			break
		}
		given := c.Purpose
		if r := f.rule(c.RuleID); r != nil && strings.HasPrefix(c.Purpose, "Regla ") {
			given = fmt.Sprintf("Se da la regla %s: %s.", r.ID, f.condition(*r))
		}
		if len(c.Preconditions) > 0 {
			given += " Requiere: " + strings.Join(c.Preconditions, " ")
		}
		if c.Pending != "" {
			given += " _(a completar: " + c.Pending + ")_"
		}
		fmt.Fprintf(b, "| **%s** %s | %s | %s | %s |\n", c.ID, cell(c.Title), orDefault(caseKind[c.Kind], c.Kind), cell(given), cell(expectText(c.Expect)))
	}
	b.WriteString("\n")
	if len(shown) > max {
		fmt.Fprintf(b, "_Y %d escenarios más del mismo tipo (ver la pestaña Casos del testlab)._\n\n", len(shown)-max)
	}
	if len(others) > 0 {
		var parts []string
		for _, k := range []string{"Límite", "Condición", "Formato", "Robustez"} {
			if others[k] > 0 {
				parts = append(parts, fmt.Sprintf("%d de %s", others[k], strings.ToLower(k)))
			}
		}
		if len(parts) > 0 {
			fmt.Fprintf(b, "Además hay casos técnicos que no se listan acá: %s (valores en el borde, condiciones por separado, formatos y datos inválidos).\n\n", strings.Join(parts, ", "))
		}
	}
}

func expectText(e casegen.Expect) string {
	var out []string
	if e.RC != nil {
		out = append(out, fmt.Sprintf("termina con RC %d", *e.RC))
	}
	for _, t := range e.Texts {
		out = append(out, "aparece «"+t+"»")
	}
	for wf, n := range e.Records {
		out = append(out, fmt.Sprintf("el work file %d tiene %d registro(s)", wf, n))
	}
	for wf, n := range e.MinRecords {
		out = append(out, fmt.Sprintf("el work file %d tiene al menos %d registro(s)", wf, n))
	}
	if len(e.NotTexts) > 0 && len(e.Texts) == 0 {
		out = append(out, "no aparece ningún mensaje de error")
	}
	out = append(out, e.Notes...)
	if len(out) == 0 {
		return "No cancela; el resultado queda como referencia (línea base)."
	}
	s := strings.Join(out, "; ")
	return strings.ToUpper(s[:1]) + s[1:] + "."
}

// ---------- 10. Mensajes ----------

func (f *functional) messages() {
	b := &f.b
	type msg struct{ text, where, rules string }
	var list []msg
	idx := map[string]int{}
	add := func(text, where, rule string) {
		k := text + "|" + where
		if i, ok := idx[k]; ok {
			list[i].rules += ", " + rule
			return
		}
		idx[k] = len(list)
		list = append(list, msg{text, where, rule})
	}
	reinput := regexp.MustCompile(`^REINPUT\s+(?:FULL\s+)?'([^']+)'`)
	for _, r := range f.a.Rules {
		for _, e := range r.Effects {
			c := clean(e)
			switch m1, m2, m3 := reinput.FindStringSubmatch(c), msgMoveRe.FindStringSubmatch(c), writeLitRe.FindStringSubmatch(c); {
			case m1 != nil:
				add(m1[1], "pantalla", r.ID)
			case m2 != nil && len(strings.TrimSpace(m2[1])) > 3:
				add(m2[1], "campo `"+m2[2]+"`", r.ID)
			case m3 != nil:
				add(strings.TrimSpace(m3[2]), "reporte "+m3[1], r.ID)
			}
		}
	}
	b.WriteString("## 10. Mensajes\n\n")
	if len(list) == 0 {
		b.WriteString("No se encontraron mensajes de texto fijo asociados a reglas.\n\n")
		return
	}
	b.WriteString("Textos fijos que el programa muestra, graba o imprime según las reglas.\n\n| Mensaje | Dónde | Cuándo (regla) |\n|---|---|---|\n")
	for _, m := range list {
		fmt.Fprintf(b, "| «%s» | %s | %s |\n", cell(m.text), m.where, m.rules)
	}
	b.WriteString("\n")
}

// ---------- 11. Dependencias y puntos de atención ----------

func (f *functional) attention() {
	a, b := f.a, &f.b
	b.WriteString("## 11. Dependencias y puntos de atención\n\n")
	if a.Review != nil && len(a.Review.Relations) > 0 {
		b.WriteString("### Objetos relacionados\n\nUn cambio puede afectar (o requerir cambios en) estos objetos.\n\n| Tipo | Objeto | Detalle |\n|---|---|---|\n")
		for _, r := range a.Review.Relations {
			d := r.Detail
			if r.Note != "" {
				d = strings.TrimSpace(d + " ⚠ " + r.Note)
			}
			fmt.Fprintf(b, "| %s | `%s` | %s |\n", r.Kind, r.Name, cell(d))
		}
		b.WriteString("\n")
	}
	var notes []natural.Finding
	if a.Review != nil {
		for _, x := range a.Review.Findings {
			if x.Dismissed == nil && (x.Severity == natural.SevHigh || x.Severity == natural.SevMed) {
				notes = append(notes, x)
			}
		}
	}
	b.WriteString("### Comportamiento actual a tener en cuenta\n\n")
	if len(notes) == 0 {
		b.WriteString("La revisión del código no encontró problemas de severidad alta o media.\n\n")
		return
	}
	b.WriteString("La revisión del código encontró estas situaciones. Conviene decidir si el cambio las corrige o las mantiene.\n\n")
	for _, x := range notes {
		line := ""
		if x.Line > 0 {
			line = fmt.Sprintf(" (línea %d)", x.Line)
		}
		fmt.Fprintf(b, "- **%s**%s: %s", capitalize(x.Category), line, x.Message)
		if x.Hint != "" {
			fmt.Fprintf(b, " _Sugerencia: %s_", x.Hint)
		}
		b.WriteString("\n")
	}
	b.WriteString("\n")
}

// ---------- 12. Pedido de cambio ----------

func (f *functional) changeTemplate() {
	b := &f.b
	fmt.Fprintf(b, `## 12. Pedido de cambio

Copiá esta sección para pedir un cambio sobre %[1]s. Citá las reglas (R…), los flujos (FA-…) y los escenarios (C…) de este documento.

| | |
|---|---|
| Programa | %[1]s (versión del fuente %[2]s) |
| Solicitante / área | |
| Fecha | |
| Prioridad y fecha requerida | |

**1. Situación actual:** qué hace hoy el programa (citá las reglas o flujos de este documento).

**2. Cambio pedido:** qué tiene que hacer distinto.

**3. Motivo / beneficio:**

**4. Reglas afectadas:**

| Regla | Hoy | Nuevo comportamiento |
|---|---|---|
| R… | | |

**5. Datos afectados** (campos nuevos o modificados en pantallas, archivos o Adabas):

| Campo / archivo | Hoy | Nuevo |
|---|---|---|
| | | |

**6. Mensajes nuevos o modificados:**

**7. Escenarios de aceptación:**

| Escenario | Dado | Cuando | Entonces |
|---|---|---|---|
| Nuevo-1 | | | |
| C… (cambia) | | | |

**8. Otros objetos que podrían verse afectados** (ver sección 11):

**9. Observaciones:**

`, "`"+f.a.Program+"`", "`"+short(f.p.SourceHash)+"`")
}

// ---------- utilidades ----------

func (f *functional) rule(id string) *natural.Rule {
	for i := range f.a.Rules {
		if id != "" && f.a.Rules[i].ID == id {
			return &f.a.Rules[i]
		}
	}
	return nil
}

// screenOutput: en un programa online, lo que se escribe en el reporte 0 sale en la pantalla.
func (f *functional) screenOutput(n int) bool { return n == 0 && f.a.Kind == "online" }

func (f *functional) field(name string) *natural.Field {
	if i := strings.LastIndexByte(name, '.'); i >= 0 {
		name = name[i+1:]
	}
	return f.fields[strings.ToUpper(name)]
}

// fieldList: "#A, #B y 3 campos más", con la descripción del campo si la tiene.
func (f *functional) fieldList(names []string) string {
	if len(names) == 0 {
		return "ningún campo"
	}
	out := make([]string, 0, 6)
	for i, n := range names {
		if i == 6 {
			out = append(out, fmt.Sprintf("y %d campos más", len(names)-6))
			break
		}
		s := "`" + n + "`"
		if fd := f.field(n); fd != nil && fd.Comment != "" {
			s += " (" + fd.Comment + ")"
		}
		out = append(out, s)
	}
	return strings.Join(out, ", ")
}

func fieldFormat(fd *natural.Field) string {
	if fd.Format == "" {
		if fd.DDM != "" {
			return "vista de " + fd.DDM
		}
		return "grupo"
	}
	s := fmt.Sprintf("%s%d", fd.Format, fd.Length)
	if fd.Dynamic {
		s = fd.Format + " dinámico"
	}
	if fd.Decimals > 0 {
		s += fmt.Sprintf(".%d", fd.Decimals)
	}
	if fd.Occurs > 0 {
		s += fmt.Sprintf(" ×%d", fd.Occurs)
	}
	return s
}

func uniqWF(ws []natural.WorkFile) []natural.WorkFile {
	var out []natural.WorkFile
	seen := map[int]bool{}
	for _, w := range ws {
		if !seen[w.Number] {
			seen[w.Number] = true
			out = append(out, w)
		}
	}
	return out
}

func reportDD(n int) string {
	if n == 0 {
		return "CMPRINT"
	}
	return fmt.Sprintf("CMPRT%02d", n)
}

func value(v string) string {
	if strings.HasPrefix(v, "'") || strings.HasPrefix(v, `"`) {
		u := unquote(v)
		if strings.TrimSpace(u) == "" {
			return "blanco"
		}
		return "«" + strings.TrimRight(u, " ") + "»"
	}
	return v
}

func unquote(v string) string {
	if len(v) >= 2 && (v[0] == '\'' || v[0] == '"') && v[len(v)-1] == v[0] {
		return v[1 : len(v)-1]
	}
	return v
}

func joinWord(xs []string, word string) string {
	if len(xs) == 1 {
		return xs[0]
	}
	return strings.Join(xs[:len(xs)-1], ", ") + " " + word + " " + xs[len(xs)-1]
}

func joinMax(xs []string, n int) string {
	if len(xs) <= n {
		return strings.Join(xs, ", ")
	}
	return strings.Join(xs[:n], ", ") + fmt.Sprintf(" y %d más", len(xs)-n)
}

func capitalize(s string) string {
	if s == "" {
		return s
	}
	r := []rune(s)
	return strings.ToUpper(string(r[0])) + string(r[1:])
}

func orDefault(s, def string) string {
	if s == "" {
		return def
	}
	return s
}

func prefix(pre, s, post string) string {
	if s == "" {
		return ""
	}
	return pre + s + post
}

func short(h string) string {
	if len(h) > 10 {
		return h[:10]
	}
	return h
}

// uniqueScreens saca las pantallas repetidas: el mismo mapa con los mismos campos se muestra
// varias veces (al entrar, después de un error...) pero para el documento es una sola.
func uniqueScreens(xs []natural.Screen) []natural.Screen {
	seen := map[string]bool{}
	var out []natural.Screen
	for _, s := range xs {
		k := s.Map + "|" + strings.Join(s.Fields, ",")
		if !seen[k] {
			seen[k] = true
			out = append(out, s)
		}
	}
	return out
}
