package natural

import (
	"fmt"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// Tipos de programa.
const (
	KindBatch      = "batch"
	KindOnline     = "online"
	KindSubprogram = "subprograma"
)

// AnalyzerVersion cambia cuando el análisis mejora de forma que los programas
// ya importados deben reanalizarse (p. ej. formatos que antes no se entendían).
const AnalyzerVersion = 13 // 8: revisión del código (Review); 9: comentario de cada campo; 10: DDM y clave de hallazgos; 11: sin el encabezado de exportación en el comentario; 12: pantallas repetidas en el resumen; 13: áreas por aplicación, campos calificados, avisos agrupados

// Analysis es el resultado del análisis de un programa.
type Analysis struct {
	load         AreaLoader // data areas y mapas (no se guarda)
	Program      string     `json:"programa"`
	Kind         string     `json:"tipo"`
	KindReason   string     `json:"tipo_motivo"`
	Lines        int        `json:"lineas"`
	Data         *DataDef   `json:"datos"`
	WorkFilesIn  []WorkFile `json:"work_files_entrada"`
	WorkFilesOut []WorkFile `json:"work_files_salida"`
	Screens      []Screen   `json:"pantallas"`
	Parameters   []string   `json:"parametros"`
	Reports      []Report   `json:"reportes"`
	Adabas       []DBAccess `json:"adabas"`
	Calls        []Call     `json:"llamadas"`
	Rules        []Rule     `json:"reglas"`
	Warnings     []string   `json:"advertencias"`
	Subroutines  []string   `json:"subrutinas,omitempty"`
	// Fields dice, por cada campo de entrada, si el programa lo valida (valores y formato) y cómo lo usa.
	Fields []FieldCheck `json:"campos_entrada"`
	// Review es la revisión del código: qué hace, relaciones y hallazgos (variables sin uso,
	// validaciones cruzadas, incongruencias, código inalcanzable...).
	Review *Review `json:"revision,omitempty"`
	// DDMs: por cada archivo Adabas que usa (si se cargó su DDM), número de archivo y campos usados.
	DDMs    map[string]*DDM `json:"ddms,omitempty"`
	ddmFull map[string]*DDM // los DDM completos, mientras se analiza
}

// WorkFile es un READ/WRITE WORK FILE con los campos elementales del registro.
type WorkFile struct {
	Number int      `json:"numero"`
	Fields []string `json:"campos"`
	Bytes  int      `json:"lrecl"`
	Line   int      `json:"linea"`
}

// Screen es un INPUT (con o sin mapa).
type Screen struct {
	Map    string   `json:"mapa,omitempty"`
	Fields []string `json:"campos"`
	Line   int      `json:"linea"`
}

// Report es un reporte (0 = CMPRINT, 1 = CMPRT01, ...).
type Report struct {
	Number int   `json:"numero"`
	Lines  []int `json:"lineas"`
}

// DBAccess es un acceso a Adabas.
type DBAccess struct {
	Statement  string `json:"sentencia"` // READ, FIND, HISTOGRAM, GET, STORE, UPDATE, DELETE
	View       string `json:"vista,omitempty"`
	DDM        string `json:"ddm,omitempty"`
	Descriptor string `json:"descriptor,omitempty"`
	Value      string `json:"valor,omitempty"`
	Line       int    `json:"linea"`
	LastLine   int    `json:"linea_fin,omitempty"`
}

// Call es una llamada a otro objeto.
type Call struct {
	Kind string `json:"tipo"` // CALLNAT, FETCH, PERFORM, INCLUDE
	Name string `json:"nombre"`
	Line int    `json:"linea"`
}

// Comparison es una comparación simple dentro de una condición.
type Comparison struct {
	Field      string `json:"campo"`
	Op         string `json:"op"` // =, !=, <, <=, >, >=, IS, MASK, THRU
	Value      string `json:"valor,omitempty"`
	ValueField string `json:"contra_campo,omitempty"`
	Thru       string `json:"hasta,omitempty"`
	Via        string `json:"via,omitempty"` // el campo del fuente, si es una copia de Field (MOVE #ENT TO #X)
}

// Rule es una decisión del programa con lo que pasa cuando se cumple.
type Rule struct {
	ID          string       `json:"id"`
	Line        int          `json:"linea"`
	Kind        string       `json:"tipo"` // IF, WHEN, VALUE, NONE, ACCEPT, REJECT, NOREC
	Text        string       `json:"texto"`
	Logic       string       `json:"logica,omitempty"`    // AND / OR entre comparaciones
	Expr        string       `json:"expresion,omitempty"` // con lógica MIXTA: cómo se combinan (índices de Comparisons)
	Comparisons []Comparison `json:"comparaciones"`
	Effects     []string     `json:"efectos"`
	Source      string       `json:"sobre"` // entrada | adabas | interno
	DecideField string       `json:"campo_decide,omitempty"`
	Values      []string     `json:"valores_decide,omitempty"` // en NONE: los VALUE anteriores
	Parent      string       `json:"dentro_de,omitempty"`      // regla que la contiene (hay que cumplirla para llegar)
	start, end  int
}

type srcLine struct {
	N       int
	Text    string // sin comentarios; en mayúsculas fuera de los literales
	Comment string // comentario al final de la línea (/* ...), tal cual
}

var seqNumRe = regexp.MustCompile(`^\d{4}\s`)

var defineRe = regexp.MustCompile(`^(\s*)DEFINE\s+DATA\b`)

// normDefine deja "DEFINE DATA" con un solo blanco: en los fuentes aparece "DEFINE  DATA".
func normDefine(up string) string {
	return defineRe.ReplaceAllString(up, "${1}DEFINE DATA")
}

// splitLines quita comentarios y numeración, y pasa a mayúsculas fuera de los literales.
func splitLines(src string) []srcLine {
	var out []srcLine
	for i, raw := range strings.Split(strings.ReplaceAll(src, "\r\n", "\n"), "\n") {
		line := strings.TrimRight(raw, " \t\r")
		if seqNumRe.MatchString(line) {
			line = line[5:]
		}
		t := strings.TrimSpace(line)
		if strings.HasPrefix(line, "*") || strings.HasPrefix(t, "/*") || strings.HasPrefix(t, "**") {
			continue
		}
		code := stripComment(line)
		comment := ""
		if len(code) < len(line) {
			comment = strings.TrimSpace(strings.Trim(strings.TrimSpace(line[len(code)+2:]), "*/ "))
		}
		out = append(out, srcLine{N: i + 1, Text: normDefine(upperCode(code)), Comment: comment})
	}
	return out
}

func stripComment(s string) string {
	quote := byte(0)
	depth := 0 // (A6/*): dentro de paréntesis "/*" es un límite variable, no un comentario
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case quote != 0:
			if c == quote {
				quote = 0
			}
		case c == '\'' || c == '"':
			quote = c
		case c == '(':
			depth++
		case c == ')' && depth > 0:
			depth--
		case c == '/' && i+1 < len(s) && s[i+1] == '*' && depth == 0:
			return s[:i]
		}
	}
	return s
}

func upperCode(s string) string {
	var b strings.Builder
	quote := rune(0)
	for _, c := range s {
		switch {
		case quote != 0:
			if c == quote {
				quote = 0
			}
			b.WriteRune(c)
		case c == '\'' || c == '"':
			quote = c
			b.WriteRune(c)
		default:
			b.WriteString(strings.ToUpper(string(c)))
		}
	}
	return b.String()
}

// tokenize separa literales, paréntesis, operadores y palabras.
func tokenize(s string) []string {
	toks, _ := tokenizePos(s)
	return toks
}

// tokenizePos es tokenize con la posición (byte) donde empieza cada token.
func tokenizePos(s string) ([]string, []int) {
	var toks []string
	var pos []int
	i := 0
	depth := 0
	for i < len(s) {
		c := s[i]
		switch {
		case c == ' ' || c == '\t' || c == ',' || c == ';':
			i++
		case c == '\'' || c == '"':
			j := i + 1
			for j < len(s) && s[j] != c {
				j++
			}
			pos = append(pos, i)
			toks = append(toks, s[i:min(j+1, len(s))])
			i = j + 1
		case c == '(' || c == ')' || c == '/':
			if c == '(' {
				depth++
			} else if c == ')' && depth > 0 {
				depth--
			}
			pos = append(pos, i)
			toks = append(toks, string(c))
			i++
		case c == '<' || c == '>' || c == '=' || c == '^':
			if i+1 < len(s) && (s[i+1] == '=' || (c == '<' && s[i+1] == '>')) {
				pos = append(pos, i)
				toks = append(toks, s[i:i+2])
				i += 2
			} else {
				pos = append(pos, i)
				toks = append(toks, string(c))
				i++
			}
		default:
			j := i
			for j < len(s) && !strings.ContainsRune(" \t,;'\"()<>=^/", rune(s[j])) {
				j++
			}
			// coma decimal fuera de paréntesis: 999999999999,99 es un solo número
			if depth == 0 && j+1 < len(s) && s[j] == ',' && isDigits(s[i:j]) && s[j+1] >= '0' && s[j+1] <= '9' {
				k := j + 1
				for k < len(s) && s[k] >= '0' && s[k] <= '9' {
					k++
				}
				pos = append(pos, i)
				toks = append(toks, s[i:j]+"."+s[j+1:k])
				i = k
				continue
			}
			pos = append(pos, i)
			toks = append(toks, s[i:j])
			i = j
		}
	}
	return toks, pos
}

// Palabras con las que empieza una sentencia: sirven para unir las líneas de continuación.
var stmtKeywords = toSet(`ACCEPT ADD ASSIGN AT BACKOUT BEFORE CALL CALLNAT CLOSE COMPRESS COMPUTE DECIDE DEFINE
DELETE DISPLAY DIVIDE DO DOEND EJECT ELSE END END-ALL END-BEFORE END-BREAK END-DECIDE END-ENDDATA END-ENDFILE
END-ENDPAGE END-ERROR END-FIND END-FOR END-HISTOGRAM END-IF END-NOREC END-PARSE END-READ END-REPEAT END-RESULT
END-SORT END-START END-SUBROUTINE END-TOPPAGE END-WORK ESCAPE EXAMINE EXPAND FETCH FIND FOR FORMAT GET HISTOGRAM IF
IGNORE INCLUDE INPUT LIMIT MOVE MULTIPLY NEWPAGE NONE OBTAIN ON PASSW PERFORM PRINT PROCESS READ REDEFINE
REDUCE REINPUT REJECT RELEASE REPEAT RESET RESIZE RETRY RUN SELECT SEPARATE SET SKIP SORT STACK STOP STORE
SUBTRACT SUSPEND TERMINATE UNTIL UPDATE VALUE WHEN WHILE WRITE LOOP OPEN SEND COMMIT ROLLBACK CALLDBPROC PARSE REQUEST
CREATE DOWNLOAD UPLOAD`)

func toSet(s string) map[string]bool {
	m := map[string]bool{}
	for _, w := range strings.Fields(s) {
		m[w] = true
	}
	return m
}

type stmt struct {
	Line  int
	Last  int    // última línea de la sentencia
	Label string // R1. READ ... → R1
	Off   int    // posición del primer token en la sentencia física (si salió de partir otra)
	Toks  []string
	Text  string
}

func (s stmt) kw(i int) string {
	if i < len(s.Toks) {
		return s.Toks[i]
	}
	return ""
}

var labelRe = regexp.MustCompile(`^[\p{Lu}0-9#Ñ]+\.$`)

// statements une las líneas en sentencias lógicas.
func statements(lines []srcLine) []stmt {
	var out []stmt
	for _, l := range lines {
		toks := tokenize(l.Text)
		if len(toks) == 0 {
			continue
		}
		label := ""
		if labelRe.MatchString(toks[0]) && len(toks) > 1 { // R1. READ ...
			label = strings.TrimSuffix(toks[0], ".")
			toks = toks[1:]
		}
		if toks[0] == "VALUES" { // DECIDE ... VALUES 1: variante de VALUE
			toks[0] = "VALUE"
		}
		// "NONE" y en la línea siguiente "VALUES": es una sola cláusula (NONE [VALUE[S]])
		if toks[0] == "VALUE" && len(toks) == 1 && len(out) > 0 && out[len(out)-1].kw(0) == "NONE" && len(out[len(out)-1].Toks) == 1 {
			last := &out[len(out)-1]
			last.Last = l.N
			last.Toks = append(last.Toks, toks...)
			last.Text += " " + strings.TrimSpace(l.Text)
			continue
		}
		anyValue := (toks[0] == "ANY" || toks[0] == "ALL") && len(toks) > 1 && strings.HasPrefix(toks[1], "VALUE") // DECIDE: ANY VALUE / ALL VALUE
		if stmtKeywords[toks[0]] || len(out) == 0 || isAssignment(toks) || anyValue {
			out = append(out, stmt{Line: l.N, Last: l.N, Label: label, Toks: toks, Text: strings.TrimSpace(l.Text)})
			continue
		}
		last := &out[len(out)-1]
		last.Last = l.N
		last.Toks = append(last.Toks, toks...)
		last.Text += " " + strings.TrimSpace(l.Text)
	}
	// Una sentencia puede traer otra en la misma línea: "IF #A = 1 ESCAPE TOP".
	// Se parten solo los casos de condición seguida de una acción.
	// También "DO IF ..." y "ELSE ESCAPE ..." (modo reporte). Lo que queda se vuelve a partir.
	var res []stmt
	var split func(s stmt)
	split = func(s stmt) {
		cut := -1
		switch k := s.kw(0); {
		case (k == "IF" || k == "WHEN" || k == "VALUE" || k == "NONE") && len(s.Toks) > 1:
			if c := actionStart(s.Toks[1:]); c > 0 {
				cut = c + 1
			}
		case (k == "DO" || k == "ELSE") && len(s.Toks) > 1 && (stmtKeywords[s.Toks[1]] || isAssignment(s.Toks[1:])):
			cut = 1
		}
		// "IF #A NE 0 PERFORM X END-IF" en una línea: el END-IF (o el ELSE) cierra el bloque,
		// no es parte del PERFORM
		if k := s.kw(0); cut <= 0 && k != "IF" && k != "WHEN" && k != "VALUE" && k != "NONE" {
			for j := 1; j < len(s.Toks); j++ {
				if t := s.Toks[j]; t == "ELSE" || strings.HasPrefix(t, "END-") && stmtKeywords[t] {
					cut = j
					break
				}
			}
		}
		if cut <= 0 {
			res = append(res, s)
			return
		}
		res = append(res, stmt{Line: s.Line, Last: s.Last, Label: s.Label, Off: s.Off, Toks: s.Toks[:cut], Text: s.Text})
		split(stmt{Line: s.Line, Last: s.Last, Off: s.Off + cut, Toks: s.Toks[cut:], Text: strings.Join(s.Toks[cut:], " ")})
	}
	for _, s := range out {
		split(s)
	}
	return res
}

// palabras de sentencia que pueden aparecer dentro de una condición
var inCondition = toSet(`VALUE NONE WHEN ANY ALL`)

var actionKeywords = toSet(`ADD ASSIGN CALLNAT COMPRESS COMPUTE DISPLAY ESCAPE FETCH IGNORE INPUT MOVE PERFORM PRINT
REINPUT RESET STOP STORE SUBTRACT TERMINATE UPDATE WRITE DO`)

// actionStart devuelve la posición donde empieza una acción (o cualquier otra sentencia, como
// un DECIDE o un FIND) dentro de una condición, o -1.
func actionStart(toks []string) int {
	for i, t := range toks {
		if i > 0 && (actionKeywords[t] || stmtKeywords[t] && !inCondition[t]) && !isOperator(toks[i-1]) && toks[i-1] != "(" {
			return i
		}
	}
	return -1
}

// Analyze analiza el fuente de un programa. name es el nombre del archivo (la extensión ayuda a
// saber el tipo); load resuelve las data areas.
func Analyze(name, src string, load AreaLoader) *Analysis {
	if load == nil {
		load = func(string) string { return "" }
	}
	base := strings.ToUpper(filepath.Base(name))
	ext := filepath.Ext(base)
	a := &Analysis{Program: strings.TrimSuffix(base, ext), Data: &DataDef{}, load: load}
	lines := splitLines(src)
	a.Lines = strings.Count(src, "\n") + 1

	// DEFINE DATA ... END-DEFINE
	var dd, body []srcLine
	inDD := false
	for _, l := range lines {
		up := strings.TrimSpace(l.Text)
		switch {
		case strings.HasPrefix(up, "DEFINE DATA"):
			inDD = true
			dd = append(dd, l)
		case inDD && strings.HasPrefix(up, "END-DEFINE"):
			inDD = false
		case inDD:
			dd = append(dd, l)
		default:
			body = append(body, l)
		}
	}
	parseDefineData(dd, load, a.Data, 0)
	a.Data.padRedefines()
	a.loadDDMs()
	for _, m := range a.Data.Missing {
		a.Warnings = append(a.Warnings, fmt.Sprintf("No se cargó la data area %s: sus campos no se conocen. Subila junto al programa.", m))
	}
	a.Warnings = append(a.Warnings, a.Data.Warnings...)

	sts := statements(body)
	subEffects := subroutineEffects(sts)
	for name := range subEffects {
		a.Subroutines = append(a.Subroutines, name)
	}
	sortStrings(a.Subroutines)

	reports := map[int][]int{}
	decideField := ""
	var decideValues []string
	ruleN := 0
	curStmt := 0
	newRule := func(r Rule) {
		r.start = curStmt
		_, r.end = blockRange(sts, curStmt)
		ruleN++
		r.ID = fmt.Sprintf("R%d", ruleN)
		a.Rules = append(a.Rules, r)
	}

	loopView := map[string]DBAccess{}
	for i, s := range sts {
		curStmt = i
		k := s.kw(0)
		switch {
		case k == "READ" && s.kw(1) == "WORK":
			wf := a.workFile(s, 2)
			a.WorkFilesIn = append(a.WorkFilesIn, wf)
		case k == "WRITE" && s.kw(1) == "WORK":
			a.WorkFilesOut = append(a.WorkFilesOut, a.workFile(s, 2))
		case k == "INPUT":
			a.Screens = append(a.Screens, a.screen(s))
		case k == "WRITE" || k == "DISPLAY" || k == "PRINT":
			n := 0
			if s.kw(1) == "(" {
				if v, err := strconv.Atoi(s.kw(2)); err == nil {
					n = v
				}
			}
			reports[n] = append(reports[n], s.Line)
		case k == "READ" || k == "FIND" || k == "HISTOGRAM" || k == "GET" || k == "STORE":
			if acc, ok := a.dbAccess(s); ok {
				acc.LastLine = s.Last
				a.Adabas = append(a.Adabas, acc)
				if s.Label != "" && acc.View != "" {
					loopView[s.Label] = acc
				}
			}
		case k == "UPDATE" || k == "DELETE":
			a.Adabas = append(a.Adabas, a.writeTarget(s, loopView))
		case k == "CALLNAT" || k == "FETCH":
			name := s.kw(1)
			if name == "RETURN" || name == "REPEAT" {
				name = s.kw(2)
			}
			a.Calls = append(a.Calls, Call{Kind: k, Name: strings.Trim(name, `'"`), Line: s.Line})
		case k == "PERFORM":
			a.Calls = append(a.Calls, Call{Kind: k, Name: s.kw(1), Line: s.Line})
		case k == "INCLUDE":
			a.Calls = append(a.Calls, Call{Kind: k, Name: s.kw(1), Line: s.Line})
		}

		// Reglas
		switch {
		case k == "IF" && s.kw(1) == "NO" && (s.kw(2) == "RECORDS" || s.kw(2) == "RECORD" || s.kw(2) == ""):
			newRule(Rule{Line: s.Line, Kind: "NOREC", Text: "IF NO RECORDS FOUND", Effects: blockEffects(sts, i, subEffects), Source: "adabas"})
		case k == "IF" || k == "WHEN" || (k == "ACCEPT" || k == "REJECT") && s.kw(1) == "IF":
			start := 1
			if k == "ACCEPT" || k == "REJECT" {
				start = 2
			}
			if k == "WHEN" && (s.kw(1) == "NONE" || s.kw(1) == "ANY" || s.kw(1) == "ALL") {
				break
			}
			cond := s.Toks[start:]
			comps, logic, expr := parseConditionExpr(cond, a.Data)
			r := Rule{Line: s.Line, Kind: k, Text: strings.Join(append([]string{k}, s.Toks[1:]...), " "), Comparisons: comps, Logic: logic}
			if logic == "MIXTA" {
				r.Expr = strings.Join(expr, " ")
			}
			if k == "ACCEPT" || k == "REJECT" {
				r.Effects = []string{k + " (el registro " + map[string]string{"ACCEPT": "se procesa", "REJECT": "se descarta"}[k] + ")"}
			} else {
				r.Effects = blockEffects(sts, i, subEffects)
			}
			newRule(r)
		case k == "DECIDE" && s.kw(1) == "ON":
			decideField, decideValues = "", nil
			for j, t := range s.Toks {
				if t == "OF" && j+1 < len(s.Toks) {
					decideField = s.Toks[j+1]
				}
			}
		case k == "VALUE" && decideField != "":
			ops := s.Toks[1:]
			if cut := actionStart(s.Toks); cut > 0 { // VALUE 'A' MOVE 'X' TO #B: el MOVE no es un valor
				ops = s.Toks[1:cut]
			}
			vals, refs := valueOperands(ops, a.Data)
			decideValues = append(decideValues, vals...)
			var comps []Comparison
			for _, v := range vals {
				if lo, hi, ok := strings.Cut(v, ":"); ok && isRange(v) {
					comps = append(comps, Comparison{Field: decideField, Op: "THRU", Value: lo, Thru: hi})
					continue
				}
				comps = append(comps, Comparison{Field: decideField, Op: "=", Value: v})
			}
			for _, ref := range refs { // VALUE #TABLA(1): se compara contra una variable del programa
				comps = append(comps, Comparison{Field: decideField, Op: "=", ValueField: ref})
				vals = append(vals, ref)
			}
			newRule(Rule{Line: s.Line, Kind: "VALUE", Text: "DECIDE ON " + decideField + " VALUE " + strings.Join(vals, ", "),
				Comparisons: comps, Logic: "OR", Effects: blockEffects(sts, i, subEffects), DecideField: decideField})
		case k == "NONE" && decideField != "":
			newRule(Rule{Line: s.Line, Kind: "NONE", Text: "DECIDE ON " + decideField + " NONE (ningún VALUE)",
				Effects: blockEffects(sts, i, subEffects), DecideField: decideField, Values: append([]string(nil), decideValues...)})
		case k == "END-DECIDE":
			decideField, decideValues = "", nil
		}
	}

	// Regla padre: la rama más interna que contiene a la regla.
	for i := range a.Rules {
		best := -1
		for j := range a.Rules {
			p := a.Rules[j]
			if i == j || p.Kind == "ACCEPT" || p.Kind == "REJECT" {
				continue
			}
			if p.start < a.Rules[i].start && a.Rules[i].start < p.end && (best < 0 || p.start > a.Rules[best].start) {
				best = j
			}
		}
		if best >= 0 {
			a.Rules[i].Parent = a.Rules[best].ID
		}
	}

	for n, ls := range reports {
		a.Reports = append(a.Reports, Report{Number: n, Lines: ls})
	}
	sortReports(a.Reports)
	a.Parameters = a.parameterFields()
	a.classify(ext)
	a.followCopies(sts)
	a.markSources()
	a.adabasWarnings()
	a.Fields = a.fieldChecks(sts)
	if a.WorkFilesIn == nil {
		a.WorkFilesIn = []WorkFile{}
	}
	ensureSlices(a)
	a.Review = a.review(src, sts)
	a.condenseDDMs()
	return a
}

func ensureSlices(a *Analysis) {
	if a.WorkFilesOut == nil {
		a.WorkFilesOut = []WorkFile{}
	}
	if a.Screens == nil {
		a.Screens = []Screen{}
	}
	if a.Parameters == nil {
		a.Parameters = []string{}
	}
	if a.Reports == nil {
		a.Reports = []Report{}
	}
	if a.Adabas == nil {
		a.Adabas = []DBAccess{}
	}
	if a.Calls == nil {
		a.Calls = []Call{}
	}
	if a.Rules == nil {
		a.Rules = []Rule{}
	}
	if a.Warnings == nil {
		a.Warnings = []string{}
	}
}

// workFile lee "READ WORK FILE n [ONCE] campos..." desde el token from (después de WORK).
func (a *Analysis) workFile(s stmt, from int) WorkFile {
	wf := WorkFile{Line: s.Line}
	i := from
	if s.kw(i) == "FILE" {
		i++
	}
	wf.Number, _ = strconv.Atoi(s.kw(i))
	i++
	for ; i < len(s.Toks); i++ {
		t := s.Toks[i]
		if t == "ONCE" || t == "RECORD" || t == "VARIABLE" || t == "COMMAND" {
			continue
		}
		if t == "(" { // subíndice o atributos: saltear
			depth := 0
			for ; i < len(s.Toks); i++ {
				if s.Toks[i] == "(" {
					depth++
				} else if s.Toks[i] == ")" {
					depth--
					if depth == 0 {
						break
					}
				}
			}
			continue
		}
		f := a.Data.Lookup(t)
		if f == nil {
			if !strings.HasPrefix(t, "'") && t != "AT" && t != "END" {
				a.Warnings = append(a.Warnings, fmt.Sprintf("línea %d: el campo %s del work file %d no está en el DEFINE DATA", s.Line, t, wf.Number))
			}
			continue
		}
		for _, e := range a.Data.Layout(f) {
			wf.Fields = append(wf.Fields, a.Data.RefName(e))
			wf.Bytes += e.Bytes() * max(1, e.Occurs)
			if e.Dynamic {
				a.Warnings = append(a.Warnings, fmt.Sprintf("línea %d: %s es DYNAMIC: el largo del registro no se puede calcular", s.Line, e.Name))
			}
		}
	}
	return wf
}

func (a *Analysis) screen(s stmt) Screen {
	sc := Screen{Line: s.Line}
	toks := s.Toks[1:]
	for i := 0; i < len(toks); i++ {
		t := toks[i]
		switch {
		case t == "USING" && i+2 < len(toks) && toks[i+1] == "MAP":
			sc.Map = strings.Trim(toks[i+2], `'"`)
			i += 2
		case t == "(":
			for i < len(toks) && toks[i] != ")" {
				i++
			}
		case t == "MARK" || t == "WINDOW" || t == "ALARM" || t == "TEXT":
			i++ // MARK *#CAMPO / WINDOW 'X' / WITH TEXT #MENSAJE
		default:
			if f := a.Data.Lookup(t); f != nil {
				for _, e := range f.Elementary() {
					sc.Fields = append(sc.Fields, e.Name)
				}
			}
		}
	}
	mapSrc := ""
	if sc.Map != "" && len(sc.Fields) == 0 && a.load != nil {
		mapSrc = a.load(sc.Map)
		sc.Fields = a.mapFields(mapSrc)
	}
	if sc.Fields == nil {
		sc.Fields = []string{} // mapa sin campos de entrada (solo texto y teclas)
	}
	if sc.Map != "" && len(sc.Fields) == 0 && mapSrc == "" {
		a.Warnings = append(a.Warnings, fmt.Sprintf("línea %d: INPUT USING MAP '%s' sin lista de campos: completá los campos del mapa en los casos", s.Line, sc.Map))
	}
	return sc
}

func (a *Analysis) dbAccess(s stmt) (DBAccess, bool) {
	acc := DBAccess{Statement: s.kw(0), Line: s.Line}
	i := 1
	if s.kw(i) == "(" { // READ (10) ...
		for i < len(s.Toks) && s.Toks[i] != ")" {
			i++
		}
		i++
	}
	for _, skip := range []string{"MULTI-FETCH", "PHYSICAL", "LOGICAL", "FIRST", "UNIQUE", "NUMBER", "RECORD", "IN", "FILE"} {
		if s.kw(i) == skip {
			i++
		}
	}
	view := s.kw(i)
	f := a.Data.Lookup(view)
	if f == nil || f.DDM == "" {
		if acc.Statement == "READ" { // READ sin vista conocida (p. ej. READ WORK ya se trató)
			return acc, false
		}
	} else {
		acc.View, acc.DDM = f.Name, f.DDM
	}
	for j := i + 1; j < len(s.Toks); j++ {
		switch s.Toks[j] {
		case "WITH", "BY", "DESCRIPTOR":
			if j+1 < len(s.Toks) && acc.Descriptor == "" {
				acc.Descriptor = s.Toks[j+1]
			}
		case "=", "EQ", "FROM", "STARTING":
			if acc.Descriptor != "" && acc.Value == "" {
				k := j + 1
				if s.kw(k) == "FROM" {
					k++
				}
				acc.Value = strings.Join(s.Toks[k:min(len(s.Toks), k+3)], " ")
				acc.Value = cutAt(acc.Value, " THRU", " ENDING", " WHERE", " SORTED")
			}
		}
	}
	if acc.Statement == "GET" {
		acc.Descriptor = "ISN"
		acc.Value = s.kw(i + 1)
	}
	return acc, true
}

func cutAt(s string, seps ...string) string {
	for _, sep := range seps {
		if i := strings.Index(s, sep); i >= 0 {
			s = s[:i]
		}
	}
	return strings.TrimSpace(s)
}

func (a *Analysis) parameterFields() []string {
	var out []string
	for _, r := range a.Data.Roots {
		if r.Section == "PARAMETER" {
			for _, e := range r.Elementary() {
				out = append(out, e.Name)
			}
		}
	}
	return out
}

func (a *Analysis) classify(ext string) {
	switch {
	case ext == ".NSN":
		a.Kind, a.KindReason = KindSubprogram, "subprograma (.NSN): se prueba con sus parámetros"
	case len(a.Screens) > 0 && len(a.WorkFilesIn) > 0 && !a.hasMap():
		a.Kind = KindBatch
		a.KindReason = fmt.Sprintf("lee %d work file(s); el INPUT sin mapa recibe parámetros (en batch vienen por CMOBJIN)", len(a.WorkFilesIn))
	case len(a.Screens) > 0 && len(a.WorkFilesOut) > 0 && !a.hasMap():
		a.Kind = KindBatch
		a.KindReason = fmt.Sprintf("graba %d work file(s); el INPUT sin mapa recibe parámetros (en batch vienen por CMOBJIN)", len(a.WorkFilesOut))
	case len(a.Screens) > 0:
		a.Kind, a.KindReason = KindOnline, fmt.Sprintf("tiene %d INPUT: se prueba alimentando las pantallas", len(a.Screens))
	case len(a.Parameters) > 0 && len(a.WorkFilesIn) == 0:
		a.Kind, a.KindReason = KindSubprogram, "tiene PARAMETER y no lee work files: se prueba con sus parámetros"
	default:
		a.Kind = KindBatch
		a.KindReason = "no tiene INPUT: se prueba como batch"
		if len(a.WorkFilesIn) > 0 {
			a.KindReason = fmt.Sprintf("lee %d work file(s) y no tiene INPUT", len(a.WorkFilesIn))
		}
	}
}

// InputFields devuelve los campos que el caso de prueba controla: work files leídos, pantallas y parámetros.
func (a *Analysis) InputFields() map[string]bool {
	m := map[string]bool{}
	for _, wf := range a.WorkFilesIn {
		for _, f := range wf.Fields {
			m[f] = true
		}
	}
	for _, sc := range a.Screens {
		for _, f := range sc.Fields {
			m[f] = true
		}
	}
	for _, p := range a.Parameters {
		m[p] = true
	}
	// lo que redefine un campo de entrada también es entrada (#FECHA (N8) sobre #FECHA-A (A8))
	for name, al := range a.Data.Aliases() {
		if m[al.Base] {
			m[name] = true
		}
	}
	return m
}

func (a *Analysis) markSources() {
	inputs := a.InputFields()
	for i := range a.Rules {
		r := &a.Rules[i]
		if r.Source != "" {
			continue
		}
		r.Source = "interno"
		fields := []string{r.DecideField}
		for _, c := range r.Comparisons {
			fields = append(fields, c.Field)
		}
		for _, f := range fields {
			if f == "" {
				continue
			}
			if inputs[f] || f == "*PF-KEY" && len(a.Screens) > 0 { // la tecla la elige el caso
				r.Source = "entrada"
				break
			}
			if fd := a.Data.Lookup(f); fd != nil && fd.View != "" {
				r.Source = "adabas"
			}
		}
		if r.Comparisons == nil {
			r.Comparisons = []Comparison{}
		}
		if r.Effects == nil {
			r.Effects = []string{}
		}
	}
}

// --- condiciones ---

var opMap = map[string]string{
	"=": "=", "EQ": "=", "EQUAL": "=",
	"NE": "!=", "<>": "!=", "^=": "!=", "NOT=": "!=", "¬=": "!=",
	"<": "<", "LT": "<", "LESS": "<",
	"<=": "<=", "LE": "<=",
	">": ">", "GT": ">", "GREATER": ">",
	">=": ">=", "GE": ">=",
}

func isOperator(t string) bool { _, ok := opMap[t]; return ok }

// parseCondition reconoce comparaciones "campo op valor" unidas por AND/OR, incluida la forma
// abreviada de Natural: #A = 'X' OR = 'Y'. logic es AND, OR, "" (una sola) o MIXTA; en MIXTA la
// expresión (con los índices de las comparaciones) dice cómo se combinan.
func parseCondition(toks []string, d *DataDef) ([]Comparison, string) {
	comps, logic, _ := parseConditionExpr(toks, d)
	return comps, logic
}

var arith = toSet("+ - * /")

func parseConditionExpr(toks []string, d *DataDef) ([]Comparison, string, []string) {
	var comps []Comparison
	var expr []string
	logic := ""
	lastField := ""
	join := func(l string) {
		if logic == "" {
			logic = l
		} else if l != "" && logic != l {
			logic = "MIXTA"
		}
	}
	addComp := func(c Comparison) {
		expr = append(expr, strconv.Itoa(len(comps)))
		comps = append(comps, c)
	}
	// skipSub saltea un subíndice o paréntesis de valor: devuelve la posición del ")" o k
	skipSub := func(k int) int {
		if k+1 < len(toks) && toks[k+1] == "(" {
			return matchParen(toks, k+1)
		}
		return k
	}
	for i := 0; i < len(toks); i++ {
		t := toks[i]
		if t == "AND" || t == "OR" {
			join(t)
			expr = append(expr, t)
			continue
		}
		// NOT ( ... ): se niega el grupo (De Morgan si se puede)
		if t == "NOT" && i+1 < len(toks) && toks[i+1] == "(" {
			end := matchParen(toks, i+1)
			inner, l, ie := parseConditionExpr(toks[i+2:end], d)
			neg, ok := negateAll(inner)
			off := len(comps)
			if ok && l != "MIXTA" {
				if len(inner) > 1 {
					join(map[string]string{"AND": "OR", "OR": "AND"}[l])
				}
				expr = append(expr, "(")
				for n := range neg {
					if n > 0 {
						expr = append(expr, map[string]string{"AND": "OR", "OR": "AND"}[l])
					}
					expr = append(expr, strconv.Itoa(off+n))
				}
				expr = append(expr, ")")
				comps = append(comps, neg...)
			} else {
				join("MIXTA")
				expr = append(expr, "NOT", "(")
				expr = append(expr, shiftExpr(ie, off)...)
				expr = append(expr, ")")
				comps = append(comps, inner...)
			}
			i = end
			continue
		}
		// variable lógica sola: IF #FIN, IF NOT #FIN
		not := t == "NOT"
		lt := t
		if not && i+1 < len(toks) {
			lt = toks[i+1]
		}
		if f := d.Lookup(lt); f != nil && f.Format == "L" {
			next := i + 1
			if not {
				next++
			}
			if next >= len(toks) || toks[next] == "AND" || toks[next] == "OR" || toks[next] == ")" || toks[next] == "THEN" {
				v := "TRUE"
				if not {
					v = "FALSE"
				}
				addComp(Comparison{Field: lt, Op: "=", Value: v})
				lastField = lt
				i = next - 1
				continue
			}
		}
		if t == "(" || t == ")" {
			expr = append(expr, t)
			continue
		}
		if t == "NOT" || t == "THEN" {
			continue
		}
		field := ""
		j := i
		if isOperator(t) || t == "IS" {
			field = lastField // forma abreviada
		} else if isFieldToken(t, d) {
			field = t
			j = i + 1
			if j < len(toks) && toks[j] == "(" && !strings.HasPrefix(toks[min(j+1, len(toks)-1)], "N") { // subíndice
				j = matchParen(toks, j) + 1
			}
		} else {
			if !strings.HasPrefix(t, "'") && !isNumber(t) {
				start := i
				i = skipSub(i) // campo desconocido con subíndice
				// SUBSTR(#A,4,1) = '5' o *COUNTER = 0: la comparación no se evalúa, y lo que sigue en
				// forma abreviada (OR = '6') no es del campo de la comparación anterior
				if i+2 < len(toks) && isOperator(toks[i+1]) {
					addComp(Comparison{Op: "?", Value: strings.Join(toks[start:i+3], " ")})
					i += 2
					lastField = ""
				}
			}
			continue
		}
		if field == "" || j >= len(toks) {
			continue
		}
		op := toks[j]
		if arith[op] { // #A + #B > #C: una cuenta, no se evalúa
			k := j
			for k < len(toks) && !isOperator(toks[k]) && toks[k] != "AND" && toks[k] != "OR" {
				k++
			}
			if k+1 < len(toks) {
				k = skipSub(k + 1)
			}
			addComp(Comparison{Op: "?", Value: strings.Join(toks[i:min(k+1, len(toks))], " ")})
			lastField = ""
			i = k
			continue
		}
		neg := false
		if (op == "NOT" || op == "¬") && j+1 < len(toks) {
			neg, j = true, j+1
			op = toks[j]
		}
		switch {
		case op == "IS" && j+2 < len(toks) && toks[j+1] == "(":
			c := Comparison{Field: field, Op: "IS", Value: toks[j+2]}
			if neg {
				c.Op = "IS NOT"
			}
			addComp(c)
			lastField = field
			i = j + 3
		case isOperator(op):
			o := opMap[op]
			k := j + 1
			for k < len(toks) && (toks[k] == "TO" || toks[k] == "THAN") {
				k++
			}
			if k >= len(toks) {
				i = k
				continue
			}
			if neg && o == "=" {
				o = "!="
			}
			c := Comparison{Field: field, Op: o}
			switch {
			case toks[k] == "MASK" && k+2 < len(toks):
				c.Op = "MASK"
				if neg || o == "!=" {
					c.Op = "NOT MASK"
				}
				k += 2 // MASK (
				start := k
				for k < len(toks) && toks[k] != ")" {
					k++
				}
				c.Value = strings.Join(toks[start:k], "") // (DD/MM/YYYY) viene partido en tokens
			case isFieldToken(toks[k], d):
				c.ValueField = toks[k]
				k = skipSub(k)
			case strings.HasPrefix(toks[k], "'") || strings.HasPrefix(toks[k], `"`) || isNumber(toks[k]) ||
				strings.HasPrefix(toks[k], "H'") || strings.HasPrefix(toks[k], "D'") || strings.HasPrefix(toks[k], "T'") ||
				toks[k] == "TRUE" || toks[k] == "FALSE":
				c.Value = toks[k]
			default: // otra cosa (campo que no se conoce, *variable, cuenta): no se puede evaluar
				c.Op, c.Value = "?", strings.Join(toks[i:min(k+1, len(toks))], " ")
				c.Field = ""
				k = skipSub(k)
			}
			if k+1 < len(toks) && arith[toks[k+1]] { // #A > #B + 1
				c.Op, c.Field, c.ValueField = "?", "", ""
				for k+1 < len(toks) && toks[k+1] != "AND" && toks[k+1] != "OR" && toks[k+1] != ")" {
					k++
				}
			}
			if k+2 < len(toks) && toks[k+1] == "THRU" {
				c.Op, c.Thru = "THRU", toks[k+2]
				k += 2
			}
			addComp(c)
			lastField = field
			i = k
		default:
			lastField = field
		}
	}
	return comps, logic, expr
}

// shiftExpr suma off a los índices de comparación de una expresión.
func shiftExpr(e []string, off int) []string {
	out := make([]string, len(e))
	for i, t := range e {
		if n, err := strconv.Atoi(t); err == nil {
			t = strconv.Itoa(n + off)
		}
		out[i] = t
	}
	return out
}

func isFieldToken(t string, d *DataDef) bool {
	if strings.HasPrefix(t, "*") { // *PF-KEY, *COUNTER...
		return t == "*PF-KEY"
	}
	return d.Lookup(t) != nil
}

func literals(toks []string) []string {
	var out []string
	for _, t := range toks {
		if strings.HasPrefix(t, "'") || strings.HasPrefix(t, `"`) || isNumber(t) {
			out = append(out, t)
		}
	}
	return out
}

func isNumber(s string) bool {
	_, err := strconv.ParseFloat(strings.Replace(s, ",", ".", 1), 64)
	return err == nil
}

// --- efectos de un bloque ---

var blockOpen = toSet("IF DECIDE FOR REPEAT FIND READ HISTOGRAM SORT")
var blockClose = toSet("END-IF END-DECIDE END-FOR END-REPEAT END-FIND END-READ END-HISTOGRAM END-SORT END-NOREC END-WORK")

// blockEffects junta lo que pasa en el bloque que abre la sentencia i (hasta ELSE/END-IF, o hasta el
// próximo WHEN/VALUE/NONE de un DECIDE).
func blockEffects(sts []stmt, i int, subs map[string][]string) []string {
	end, _ := blockRange(sts, i)
	var out []string
	depth := 0
	for j := i + 1; j < end; j++ {
		k := sts[j].kw(0)
		if blockClose[k] {
			depth--
			continue
		}
		if depth == 0 {
			out = append(out, effect(sts[j], subs)...)
		}
		if blockOpen[k] {
			depth++
		}
	}
	return out
}

// blockRange devuelve el índice de la primera sentencia fuera de la rama que abre la sentencia i
// (ELSE, END-IF, el próximo VALUE/WHEN...). Las reglas entre i y ese índice solo se alcanzan si
// la regla i se cumple. Se devuelve dos veces por comodidad de los llamadores.
func blockRange(sts []stmt, i int) (int, int) {
	depth := 0
	first := sts[i].kw(0)
	for j := i + 1; j < len(sts); j++ {
		k := sts[j].kw(0)
		if depth == 0 {
			if first == "IF" && (k == "ELSE" || k == "END-IF" || k == "END-NOREC") {
				return j, j
			}
			if (first == "WHEN" || first == "VALUE" || first == "NONE") && (k == "WHEN" || k == "VALUE" || k == "NONE" || k == "END-DECIDE" || k == "ANY" || k == "ALL") {
				return j, j
			}
		}
		if blockOpen[k] {
			depth++
		}
		if blockClose[k] {
			depth--
			if depth < 0 {
				return j, j
			}
		}
	}
	return len(sts), len(sts)
}

func effect(s stmt, subs map[string][]string) []string {
	k := s.kw(0)
	switch {
	case k == "REINPUT":
		msg := ""
		for _, t := range s.Toks[1:] {
			if strings.HasPrefix(t, "'") || strings.HasPrefix(t, `"`) {
				msg = t
				break
			}
		}
		return []string{"REINPUT " + msg}
	case k == "TERMINATE":
		return []string{strings.TrimSpace("TERMINATE " + s.kw(1))}
	case k == "ESCAPE" || k == "STOP":
		return []string{strings.Join(s.Toks[:min(2, len(s.Toks))], " ")}
	case k == "WRITE" && s.kw(1) == "WORK":
		return []string{fmt.Sprintf("WRITE WORK FILE %s", s.kw(3))}
	case k == "WRITE" || k == "DISPLAY" || k == "PRINT":
		var lit []string
		for _, t := range s.Toks {
			if strings.HasPrefix(t, "'") {
				lit = append(lit, t)
			}
		}
		txt := k
		if s.kw(1) == "(" {
			txt += " (" + s.kw(2) + ")"
		}
		if len(lit) > 0 && strings.HasPrefix(lit[0], "'") {
			txt += " " + lit[0]
		}
		return []string{txt}
	case k == "MOVE" && len(s.Toks) >= 4 && strings.HasPrefix(s.kw(1), "'"):
		return []string{fmt.Sprintf("MOVE %s TO %s", s.kw(1), s.kw(3))}
	case k == "PERFORM":
		out := []string{"PERFORM " + s.kw(1)}
		for _, e := range subs[s.kw(1)] {
			out = append(out, "  → "+e)
		}
		return out
	case k == "CALLNAT" || k == "FETCH":
		return []string{k + " " + s.kw(1)}
	case k == "STORE" || k == "UPDATE" || k == "DELETE":
		return []string{k + " (Adabas)"}
	case k == "END" && s.kw(1) == "TRANSACTION":
		return []string{"END TRANSACTION"}
	}
	return nil
}

func subroutineEffects(sts []stmt) map[string][]string {
	m := map[string][]string{}
	cur := ""
	for _, s := range sts {
		switch {
		case s.kw(0) == "DEFINE" && s.kw(1) == "SUBROUTINE":
			cur = s.kw(2)
			m[cur] = nil
		case s.kw(0) == "END-SUBROUTINE" || s.kw(0) == "RETURN" && cur != "":
			cur = ""
		case cur != "":
			if s.kw(0) != "PERFORM" { // sin recursión
				m[cur] = append(m[cur], effect(s, nil)...)
			}
		}
	}
	return m
}

func sortStrings(s []string) {
	for i := 1; i < len(s); i++ {
		for j := i; j > 0 && s[j] < s[j-1]; j-- {
			s[j], s[j-1] = s[j-1], s[j]
		}
	}
}

func sortReports(r []Report) {
	for i := 1; i < len(r); i++ {
		for j := i; j > 0 && r[j].Number < r[j-1].Number; j-- {
			r[j], r[j-1] = r[j-1], r[j]
		}
	}
}

// valueOperands separa los operandos de un VALUE en literales y referencias a campos
// (con su subíndice: #V-PERIODO(1)). Los números dentro de un subíndice no son valores.
func valueOperands(toks []string, d *DataDef) (lits, refs []string) {
	for i := 0; i < len(toks); i++ {
		t := toks[i]
		switch {
		case strings.Contains(t, ":") && isRange(t): // VALUE 1:5 (rango)
			lits = append(lits, t)
		case i+2 < len(toks) && toks[i+1] == ":" && isRange(t+":"+toks[i+2]):
			lits = append(lits, t+":"+toks[i+2])
			i += 2
		case strings.HasPrefix(t, "'") || strings.HasPrefix(t, `"`) || isNumber(t):
			lits = append(lits, t)
		case isFieldToken(t, d):
			ref := t
			if i+1 < len(toks) && toks[i+1] == "(" {
				j := i + 1
				for j < len(toks) && toks[j] != ")" {
					j++
				}
				ref += "(" + strings.Join(toks[i+2:min(j, len(toks))], "") + ")"
				i = j
			}
			refs = append(refs, ref)
		}
	}
	return lits, refs
}

func (a *Analysis) hasMap() bool {
	for _, s := range a.Screens {
		if s.Map != "" {
			return true
		}
	}
	return false
}

// writeTarget resuelve la vista de un UPDATE o DELETE: la del READ/FIND/GET con la etiqueta o el
// que nombra ("UPDATE (R1.)") o, si no, la del
// último acceso anterior con vista.
func (a *Analysis) writeTarget(s stmt, byLabel map[string]DBAccess) DBAccess {
	acc := DBAccess{Statement: s.kw(0), Line: s.Line, LastLine: s.Last}
	i := 1
	if s.kw(i) == "RECORD" {
		i++
	}
	var from *DBAccess
	if s.kw(i) == "(" {
		ref := strings.TrimSuffix(s.kw(i+1), ".")
		if r, ok := byLabel[ref]; ok {
			from = &r
		}
	}
	if from == nil {
		for j := len(a.Adabas) - 1; j >= 0; j-- {
			if st := a.Adabas[j].Statement; a.Adabas[j].View != "" && (st == "READ" || st == "FIND" || st == "GET") {
				from = &a.Adabas[j]
				break
			}
		}
	}
	if from != nil {
		acc.View, acc.DDM = from.View, from.DDM
	}
	return acc
}

// Writes devuelve los STORE, UPDATE y DELETE del programa.
func (a *Analysis) Writes() []DBAccess {
	var w []DBAccess
	for _, d := range a.Adabas {
		if d.Statement == "STORE" || d.Statement == "UPDATE" || d.Statement == "DELETE" {
			w = append(w, d)
		}
	}
	return w
}

// adabasWarnings avisa lo que la simulación de STORE/UPDATE/DELETE no cubre.
func (a *Analysis) adabasWarnings() {
	var subs []string
	for _, c := range a.Calls {
		if c.Kind == "CALLNAT" && !slices.Contains(subs, c.Name) {
			subs = append(subs, c.Name)
		}
	}
	if len(subs) > 0 {
		a.Warnings = append(a.Warnings, fmt.Sprintf("La simulación de Adabas cubre solo las grabaciones de este programa: si %s graba (STORE/UPDATE/DELETE), eso NO se simula y la prueba graba de verdad. Revisalo antes de correr.", strings.Join(subs, ", ")))
	}
	writes := a.Writes()
	for _, w := range writes {
		if w.DDM == "" {
			continue
		}
		for _, r := range a.Adabas {
			if r.DDM == w.DDM && r.Line > w.Line && (r.Statement == "READ" || r.Statement == "FIND" || r.Statement == "GET" || r.Statement == "HISTOGRAM") {
				a.Warnings = append(a.Warnings, fmt.Sprintf("Graba %s (línea %d) y lo vuelve a leer (línea %d): las pruebas simulan la grabación, así que esa lectura no ve el cambio. Si un caso depende de eso, marcalo para escribir en Adabas.", w.DDM, w.Line, r.Line))
				break
			}
		}
	}
}

// FieldCheck es lo que el programa controla de un campo de entrada.
type FieldCheck struct {
	Field   string   `json:"campo"`
	Format  string   `json:"formato"`            // A10, N8, P7.2
	Origin  string   `json:"origen"`             // work file 1 | pantalla | parámetro
	Rules   []string `json:"reglas,omitempty"`   // reglas que lo comparan
	Checked bool     `json:"valida_valor"`       // alguna regla mira su valor
	Shape   bool     `json:"valida_formato"`     // IS (N..) o MASK: controla que el dato sea válido
	Calc    []int    `json:"calculos,omitempty"` // líneas donde se usa en una cuenta
	Risk    string   `json:"riesgo,omitempty"`   // por qué conviene probarlo
	Date    bool     `json:"parece_fecha,omitempty"`
	Key     bool     `json:"clave_adabas,omitempty"`   // se usa para buscar en Adabas
	Unused  bool     `json:"sin_uso,omitempty"`        // el programa lo recibe pero no lo usa
	Via     []string `json:"redefiniciones,omitempty"` // REDEFINE por los que se lo valida o usa
	Numeric bool     `json:"numerico,omitempty"`       // se usa como número (él o una redefinición)
}

var calcVerbs = toSet(`ADD SUBTRACT MULTIPLY DIVIDE COMPUTE`)

// fieldChecks arma, por campo de entrada, qué validaciones tiene y qué riesgo corre si llega un
// dato que el programa no controla.
func (a *Analysis) fieldChecks(sts []stmt) []FieldCheck {
	origin := map[string]string{}
	var order []string
	add := func(f, o string) {
		if _, ok := origin[f]; !ok {
			origin[f] = o
			order = append(order, f)
		}
	}
	for _, wf := range a.WorkFilesIn {
		for _, f := range wf.Fields {
			add(f, fmt.Sprintf("work file %d", wf.Number))
		}
	}
	for _, sc := range a.Screens {
		for _, f := range sc.Fields {
			add(f, "pantalla")
		}
	}
	for _, p := range a.Parameters {
		add(p, "parámetro")
	}
	// las redefiniciones de un campo cuentan como el campo: #FECHA (N8) sobre #FECHA-A (A8)
	aliases := a.Data.Aliases()
	baseOf := map[string]string{}
	aliasesOf := map[string][]string{}
	for _, name := range order {
		baseOf[name] = name
	}
	for al, info := range aliases {
		if _, ok := origin[info.Base]; ok {
			baseOf[al] = info.Base
			aliasesOf[info.Base] = append(aliasesOf[info.Base], al)
		}
	}
	for _, v := range aliasesOf {
		slices.Sort(v)
	}
	// usado: aparece en alguna sentencia que no es la que lo recibe
	used := map[string]bool{}
	for _, s := range sts {
		if s.kw(0) == "INPUT" || s.kw(0) == "READ" && s.kw(1) == "WORK" || s.kw(0) == "DEFINE" {
			continue
		}
		for _, t := range s.Toks {
			if b, ok := baseOf[t]; ok {
				used[b] = true
			}
		}
	}
	keys := map[string]bool{}
	for _, d := range a.Adabas {
		if v := strings.TrimSpace(d.Value); v != "" {
			keys[v] = true
		}
	}
	out := []FieldCheck{}
	for _, name := range order {
		f := a.Data.Lookup(name)
		fc := FieldCheck{Field: name, Origin: origin[name]}
		numeric := false
		if f != nil {
			fc.Format = f.Format + strconv.Itoa(f.Length)
			if f.Decimals > 0 {
				fc.Format += "." + strconv.Itoa(f.Decimals)
			}
			numeric = f.Format == "N" || f.Format == "P" || f.Format == "I"
		}
		// en pantalla Natural no acepta letras en un campo numérico: el formato ya está controlado
		if numeric && fc.Origin == "pantalla" {
			fc.Shape = true
		}
		up := strings.ToUpper(name)
		fc.Date = strings.Contains(up, "FECHA") || strings.Contains(up, "FEC-") || strings.HasSuffix(up, "-FEC") || strings.Contains(up, "AAAAMMDD")
		group := append([]string{name}, aliasesOf[name]...)
		via := map[string]bool{}
		for _, al := range aliasesOf[name] {
			if af := aliases[al].Field; af != nil && (af.Format == "N" || af.Format == "P" || af.Format == "I") && used[name] {
				for _, s := range sts {
					if s.kw(0) != "DEFINE" && slices.Contains(s.Toks, al) {
						numeric, via[al] = true, true
						break
					}
				}
			}
			ua := strings.ToUpper(al)
			if strings.Contains(ua, "FECHA") || strings.Contains(ua, "FEC-") {
				fc.Date = true
			}
		}
		for _, r := range a.Rules {
			hit := slices.Contains(group, r.DecideField)
			for _, c := range r.Comparisons {
				if slices.Contains(group, c.Field) {
					hit = true
					if c.Field != name {
						via[c.Field] = true
					}
					if c.Op == "IS" || c.Op == "IS NOT" || c.Op == "MASK" || c.Op == "NOT MASK" {
						fc.Shape = true
					}
				}
			}
			if hit {
				fc.Checked = true
				fc.Rules = append(fc.Rules, r.ID)
			}
		}
		for _, s := range sts {
			if !calcVerbs[s.kw(0)] {
				continue
			}
			for _, g := range group {
				if slices.Contains(s.Toks, g) {
					fc.Calc = append(fc.Calc, s.Line)
					break
				}
			}
		}
		key := false
		for _, g := range group {
			key = key || keys[g]
		}
		for v := range via {
			fc.Via = append(fc.Via, v)
		}
		slices.Sort(fc.Via)
		fc.Numeric = numeric
		if key {
			fc.Key = true
		}
		switch {
		case numeric && !fc.Shape && len(fc.Calc) > 0:
			fc.Risk = "numérico sin control de formato y usado en cuentas: un dato no numérico cancela el programa (NAT1305 / S0C7)"
		case numeric && !fc.Shape && fc.Checked:
			fc.Risk = "numérico sin control de formato: un dato no numérico puede cancelar la comparación (NAT1305 / S0C7)"
		case key && !fc.Checked:
			fc.Risk = "se usa para buscar en Adabas sin validarlo: un valor en blanco o inexistente llega a la base"
		case fc.Date && !fc.Shape && used[name]:
			fc.Risk = "parece una fecha, se usa y no se controla con MASK: acepta fechas inexistentes"
		}
		if !used[name] && !fc.Checked {
			fc.Unused = true
		}
		out = append(out, fc)
	}
	return out
}

// Unvalidated devuelve los campos de entrada con algún riesgo por falta de validación.
func (a *Analysis) Unvalidated() []FieldCheck {
	var out []FieldCheck
	for _, f := range a.Fields {
		if f.Risk != "" {
			out = append(out, f)
		}
	}
	return out
}

// isAssignment reconoce una asignación ("#X := 1", "#T(2) := #Y"): empieza una sentencia nueva
// aunque no tenga palabra clave.
func isAssignment(toks []string) bool {
	i := 1
	if i < len(toks) && toks[i] == "(" { // índice del destino
		depth := 0
		for ; i < len(toks); i++ {
			if toks[i] == "(" {
				depth++
			} else if toks[i] == ")" {
				if depth--; depth == 0 {
					i++
					break
				}
			}
		}
	}
	return i+1 < len(toks) && toks[i] == ":" && toks[i+1] == "="
}

func isDigits(s string) bool {
	s = strings.TrimLeft(s, "+-")
	if s == "" {
		return false
	}
	for _, c := range s {
		if c < '0' || c > '9' {
			return false
		}
	}
	return true
}

var mapParamRe = regexp.MustCompile(`^\s*1\s+([^\s(]+)\s*(?:\(([^)]*)\))?`)

// mapFields lee los campos de un mapa (.NSM) de su DEFINE DATA PARAMETER: los que el programa
// también define, sin las variables de control (formato C).
func (a *Analysis) mapFields(src string) []string {
	var out []string
	in := false
	for _, l := range strings.Split(src, "\n") {
		up := strings.ToUpper(strings.TrimSpace(l))
		switch {
		case strings.HasPrefix(up, "DEFINE DATA"):
			in = true
			continue
		case strings.HasPrefix(up, "END-DEFINE"):
			return out
		}
		if !in {
			continue
		}
		m := mapParamRe.FindStringSubmatch(up)
		if m == nil || strings.HasPrefix(strings.TrimSpace(m[2]), "C") {
			continue
		}
		if f := a.Data.Lookup(m[1]); f != nil && !f.IsGroup() && f.View == "" && !slices.Contains(out, f.Name) {
			out = append(out, f.Name)
		}
	}
	return out
}

// matchParen devuelve la posición del ")" que cierra el "(" de toks[open] (o el final).
func matchParen(toks []string, open int) int {
	depth := 0
	for k := open; k < len(toks); k++ {
		switch toks[k] {
		case "(":
			depth++
		case ")":
			depth--
			if depth == 0 {
				return k
			}
		}
	}
	return len(toks) - 1
}

var negOp = map[string]string{"=": "!=", "!=": "=", "<": ">=", ">=": "<", ">": "<=", "<=": ">",
	"MASK": "NOT MASK", "NOT MASK": "MASK", "IS": "IS NOT", "IS NOT": "IS"}

// negateAll niega cada comparación; ok = false si alguna no se sabe negar (THRU).
func negateAll(cs []Comparison) ([]Comparison, bool) {
	out := make([]Comparison, 0, len(cs))
	for _, c := range cs {
		if c.Op == "=" && c.ValueField == "" && (c.Value == "TRUE" || c.Value == "FALSE") {
			c.Value = map[string]string{"TRUE": "FALSE", "FALSE": "TRUE"}[c.Value]
			out = append(out, c)
			continue
		}
		o, ok := negOp[c.Op]
		if !ok {
			return cs, false
		}
		c.Op = o
		out = append(out, c)
	}
	return out, true
}

// isRange dice si t es un rango de VALUE: 1:5, 'A':'F'.
func isRange(t string) bool {
	lo, hi, ok := strings.Cut(t, ":")
	lit := func(s string) bool { return isNumber(s) || len(s) >= 2 && (s[0] == '\'' || s[0] == '"') }
	return ok && lit(lo) && lit(hi)
}
