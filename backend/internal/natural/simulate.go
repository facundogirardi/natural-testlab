package natural

import (
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// CaptureLRECL es el largo de los registros del work file de captura.
const CaptureLRECL = 250

// CaptureColumns son las columnas de cada registro capturado: una fila por campo de la vista.
var CaptureColumns = []string{"operación", "nro", "vista", "campo", "valor"}

// Simulate devuelve una copia del fuente en la que cada STORE, UPDATE y DELETE se reemplaza por
// la escritura de lo que se habría grabado en el work file wf, de modo que la prueba no toca
// Adabas. Cada campo de la vista va en un registro "OPERACION;NRO;VISTA;CAMPO;VALOR" (alfa de
// CaptureLRECL). Las sentencias originales quedan comentadas con "*NTL ". Si el programa no graba,
// devuelve el fuente sin cambios y ok=false.
func Simulate(src string, a *Analysis, wf int) (out string, ok bool, err error) {
	if len(a.Writes()) == 0 {
		return src, false, nil
	}
	out, _, err = TestCopy(src, a, CopyOptions{SimulateWF: wf})
	return out, err == nil, err
}

// CopyOptions dice qué cambios lleva la copia de prueba del programa.
type CopyOptions struct {
	SimulateWF int // > 0: simula los STORE/UPDATE/DELETE dejando lo que grabarían en este work file
	CoverageWF int // > 0: agrega las sondas de cobertura (ver Instrument) que escriben en este work file
}

// TestCopy arma la copia de prueba del fuente: con Adabas simulado, con sondas de cobertura o con
// las dos cosas. Devuelve también la cobertura que se puede medir con esa copia (si CoverageWF > 0).
func TestCopy(src string, a *Analysis, o CopyOptions) (string, *Probes, error) {
	sf, err := newSourceFile(src)
	if err != nil {
		return "", nil, err
	}
	for _, wf := range []int{o.SimulateWF, o.CoverageWF} {
		if wf > 0 && a.usesWorkFile(wf) {
			return "", nil, fmt.Errorf("el programa ya usa el work file %d: configurá otro (adabas.work_file_simulacion / cobertura.work_file)", wf)
		}
	}
	if o.SimulateWF > 0 && o.SimulateWF == o.CoverageWF {
		return "", nil, fmt.Errorf("la simulación de Adabas y la cobertura no pueden usar el mismo work file (%d)", o.SimulateWF)
	}
	if o.SimulateWF > 0 && len(a.Writes()) > 0 {
		if err := sf.simulate(a, o.SimulateWF); err != nil {
			return "", nil, err
		}
	}
	var pr *Probes
	if o.CoverageWF > 0 {
		pr = sf.instrument(a, o.CoverageWF)
	}
	out, err := sf.render()
	return out, pr, err
}

func (a *Analysis) usesWorkFile(wf int) bool {
	for _, w := range append(append([]WorkFile{}, a.WorkFilesIn...), a.WorkFilesOut...) {
		if w.Number == wf {
			return true
		}
	}
	return false
}

// sourceFile es el fuente de un programa con los cambios a aplicar, indexados por línea (base 0).
type sourceFile struct {
	lines           []string
	eol             string
	endDefine       int
	lastInlineLocal bool
	before, after   map[int][]string
	skip            map[int]bool
	splits          map[int][]split
	simStore        map[int]bool // líneas (base 1) de los STORE simulados
	decl            []string     // declaraciones para el DEFINE DATA
	inlineDecl      []string     // las mismas, para un programa sin DEFINE DATA (modo reporte)
}

func newSourceFile(src string) (*sourceFile, error) {
	sf := &sourceFile{eol: "\n", endDefine: -1, before: map[int][]string{}, after: map[int][]string{}, skip: map[int]bool{}, splits: map[int][]split{}, simStore: map[int]bool{}}
	if strings.Contains(src, "\r\n") {
		sf.eol = "\r\n"
	}
	sf.lines = strings.Split(strings.ReplaceAll(src, "\r\n", "\n"), "\n")
	numbered := false
	for _, l := range sf.lines {
		if strings.TrimSpace(l) != "" && !strings.HasPrefix(l, "*") {
			numbered = seqNumRe.MatchString(l)
			break
		}
	}
	if numbered { // fuente con numeración de líneas: se quita, el catalogador la vuelve a poner
		for i, l := range sf.lines {
			if seqNumRe.MatchString(l) {
				sf.lines[i] = l[5:]
			}
		}
	}
	for i, l := range sf.lines {
		up := normDefine(strings.ToUpper(strings.TrimSpace(stripComment(l))))
		switch {
		case up == "END-DEFINE":
			sf.endDefine = i
		case up == "LOCAL" || up == "DEFINE DATA LOCAL":
			sf.lastInlineLocal = true
		case strings.HasPrefix(up, "LOCAL USING") || strings.HasPrefix(up, "DEFINE DATA") ||
			strings.HasPrefix(up, "PARAMETER") || strings.HasPrefix(up, "GLOBAL") || strings.HasPrefix(up, "INDEPENDENT"):
			sf.lastInlineLocal = false
		}
		if sf.endDefine >= 0 {
			break
		}
	}
	return sf, nil
}

func indentOf(l string) string { return l[:len(l)-len(strings.TrimLeft(l, " \t"))] }

// code devuelve la línea i (base 0) sin comentarios y en mayúsculas fuera de los literales.
func (sf *sourceFile) code(i int) string {
	if i < 0 || i >= len(sf.lines) {
		return ""
	}
	return upperCode(stripComment(sf.lines[i]))
}

func (sf *sourceFile) render() (string, error) {
	decl, at := sf.decl, sf.endDefine
	if len(decl) > 0 && !sf.lastInlineLocal {
		decl = append([]string{"LOCAL"}, decl...)
	}
	if at < 0 { // sin DEFINE DATA: se definen con RESET antes de la primera sentencia
		decl = sf.inlineDecl
		for i, l := range sf.lines {
			if strings.TrimSpace(l) != "" && !isCommentLine(l) {
				at = i
				break
			}
		}
	}
	var res []string
	newLine := make([]int, len(sf.lines)) // línea original (base 0) → línea en la copia (base 1)
	for i, l := range sf.lines {
		if i == at {
			res = append(res, decl...)
		}
		res = append(res, sf.before[i]...)
		newLine[i] = len(res) + 1
		if !sf.skip[i] {
			sp := sf.splits[i]
			sort.SliceStable(sp, func(a, b int) bool { return sp[a].col < sp[b].col })
			from := 0
			for _, c := range sp {
				if part := strings.TrimRight(l[from:c.col], " \t"); strings.TrimSpace(part) != "" {
					if from > 0 {
						part = c.lines[0][:len(indentOf(c.lines[0]))] + strings.TrimLeft(part, " \t")
					}
					res = append(res, part)
				}
				res = append(res, c.lines...)
				from = c.col
			}
			if from == 0 {
				res = append(res, l)
			} else if rest := strings.TrimSpace(l[from:]); rest != "" {
				res = append(res, indentOf(sp[len(sp)-1].lines[0])+rest)
			}
		}
		res = append(res, sf.after[i]...)
	}
	// Las referencias a sentencias por número de línea (*ISN(0249), CAMPO (0270), ESCAPE
	// BOTTOM (0310)) son la línea física en un fuente sin numeración: al insertar líneas hay que
	// llevarlas a la nueva posición. Se renumeran las que apuntan a una línea que abre un loop o
	// un acceso a la base (las únicas referenciables).
	// Las que vienen después de un operador (IF *ERROR-LINE = (0356)) apuntan a cualquier sentencia.
	target, any := map[int]int{}, map[int]int{}
	for i := sf.endDefine + 1; i < len(sf.lines); i++ {
		toks := tokenize(sf.code(i))
		if len(toks) > 1 && labelRe.MatchString(toks[0]) {
			toks = toks[1:]
		}
		if len(toks) == 0 || isCommentLine(sf.lines[i]) {
			continue
		}
		any[i+1] = newLine[i]
		if referenceable[toks[0]] {
			target[i+1] = newLine[i]
		}
	}
	bodyFrom := 0
	if sf.endDefine >= 0 {
		bodyFrom = newLine[sf.endDefine]
	}
	for k, l := range res {
		if k < bodyFrom {
			continue
		}
		// el ISN que habría dado un STORE simulado: el número de operación de la simulación
		if !isCommentLine(l) && len(sf.simStore) > 0 {
			res[k] = isnRe.ReplaceAllStringFunc(l, func(m string) string {
				n, _ := strconv.Atoi(isnRe.FindStringSubmatch(m)[1])
				if sf.simStore[n] {
					return "#NTL-OPN"
				}
				return m
			})
			l = res[k]
		}
		if (isCommentLine(l) && !strings.HasPrefix(l, "*NTL ")) || !strings.Contains(l, "(") {
			continue
		}
		var err error
		if res[k], err = remapRefs(l, target, any); err != nil {
			return "", err
		}
	}
	return strings.Join(res, sf.eol), nil
}

var isnRe = regexp.MustCompile(`\*ISN\s*\(\s*(\d{4})\s*\)`)

var referenceable = toSet(`READ FIND HISTOGRAM FOR REPEAT SORT GET STORE CALL SELECT SETTIME`)

// remapRefs cambia las referencias "(nnnn)" fuera de literales y comentarios según target.
func remapRefs(l string, target, any map[int]int) (string, error) {
	var b strings.Builder
	if strings.HasPrefix(l, "*NTL ") { // sentencia comentada por la simulación
		b.WriteString("*NTL ")
		l = l[5:]
	}
	quote := byte(0)
	for i := 0; i < len(l); i++ {
		c := l[i]
		switch {
		case quote != 0:
			if c == quote {
				quote = 0
			}
		case c == '\'' || c == '"':
			quote = c
		case c == '/' && i+1 < len(l) && l[i+1] == '*':
			b.WriteString(l[i:])
			return b.String(), nil
		case c == '(' && i+5 < len(l) && l[i+5] == ')' && isDigits(l[i+1:i+5]):
			n, _ := strconv.Atoi(l[i+1 : i+5])
			to, ok := target[n]
			if !ok && afterOperator(l[:i]) {
				to, ok = any[n]
			}
			if ok {
				if to > 9999 {
					return "", fmt.Errorf("la copia pasa las 9999 líneas: no se puede renumerar la referencia (%04d)", n)
				}
				fmt.Fprintf(&b, "(%04d)", to)
				i += 5
				continue
			}
		}
		b.WriteByte(c)
	}
	return b.String(), nil
}

func (sf *sourceFile) simulate(a *Analysis, wf int) error {
	if sf.endDefine < 0 {
		return fmt.Errorf("el programa no tiene DEFINE DATA (modo reporte): no se puede simular Adabas; corré el caso con escritura real o pasalo a modo estructurado")
	}
	for _, w := range a.Writes() {
		first, last := w.Line-1, max(w.LastLine, w.Line)-1
		if first < 0 || last >= len(sf.lines) {
			return fmt.Errorf("línea %d fuera del fuente", w.Line)
		}
		toks := tokenize(sf.code(first))
		if len(toks) > 1 && labelRe.MatchString(toks[0]) {
			toks = toks[1:]
		}
		if len(toks) == 0 || toks[0] != w.Statement {
			return fmt.Errorf("línea %d: el %s comparte la línea con otra sentencia; pasalo a una línea propia para poder simularlo", w.Line, w.Statement)
		}
		if w.View == "" {
			return fmt.Errorf("línea %d: no se pudo saber sobre qué vista hace el %s", w.Line, w.Statement)
		}
		view := a.Data.Lookup(w.View)
		if view == nil {
			return fmt.Errorf("línea %d: la vista %s no está en el DEFINE DATA", w.Line, w.View)
		}
		if w.Statement == "STORE" {
			sf.simStore[w.Line] = true
		}
		indent := indentOf(sf.lines[first])
		block := []string{}
		for i := first; i <= last; i++ {
			block = append(block, "*NTL "+sf.lines[i])
			sf.skip[i] = true
		}
		block = append(block,
			fmt.Sprintf("%s/* NTL: %s de %s SIMULADO (no graba en Adabas)", indent, w.Statement, w.View),
			indent+"ADD 1 TO #NTL-OPN")
		for _, f := range viewFields(view) {
			block = append(block,
				fmt.Sprintf("%sCOMPRESS NUMERIC '%s' #NTL-OPN '%s' '%s'", indent, w.Statement, w.View, f.label),
				fmt.Sprintf("%s  %s INTO #NTL-LINEA WITH ALL DELIMITERS ';'", indent, f.ref),
				fmt.Sprintf("%sWRITE WORK FILE %d #NTL-LINEA", indent, wf))
		}
		sf.before[first] = append(sf.before[first], block...)
	}
	sf.decl = append(sf.decl, "1 #NTL-LINEA (A"+fmt.Sprint(CaptureLRECL)+")  /* NTL: captura de Adabas simulado", "1 #NTL-OPN   (N7)")
	return nil
}

type viewRef struct{ label, ref string }

var nonNameRe = regexp.MustCompile(`[^\p{Lu}0-9#@$&_\-]`)

// viewFields devuelve los campos elementales de la vista, calificados con el nombre de la vista
// (VISTA.CAMPO) y con (*) si tienen ocurrencias propias o de un grupo.
func viewFields(view *Field) []viewRef {
	var out []viewRef
	var walk func(f *Field, arr bool)
	walk = func(f *Field, arr bool) {
		arr = arr || f.Occurs > 0
		if f.Redefine {
			return
		}
		if !f.IsGroup() {
			ref := view.Name + "." + f.Name
			if arr {
				ref += "(*)"
			}
			out = append(out, viewRef{label: nonNameRe.ReplaceAllString(f.Name, ""), ref: ref})
			return
		}
		for _, c := range f.Children {
			walk(c, arr)
		}
	}
	for _, c := range view.Children {
		walk(c, false)
	}
	return out
}

var compareOps = toSet(`= < > <= >= <> ^= EQ NE GT LT GE LE`)

// afterOperator dice si lo anterior a una referencia termina en un operador de comparación.
func afterOperator(prefix string) bool {
	toks := tokenize(upperCode(prefix))
	return len(toks) > 0 && compareOps[toks[len(toks)-1]]
}
