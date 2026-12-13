package natural

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// CoverageLRECL es el largo de los registros del work file de cobertura: el id de la regla.
const CoverageLRECL = 8

// Probes describe la cobertura que se puede medir con la copia instrumentada.
type Probes struct {
	WorkFile int      `json:"work_file"`
	Rules    []string `json:"reglas"` // reglas con sonda
	// Unmeasurable son las reglas en las que no se pudo poner una sonda sin cambiar lo que hace
	// el programa, con el motivo. No se cuentan como ejecutadas ni como no ejecutadas.
	Unmeasurable map[string]string `json:"sin_sonda,omitempty"`
}

// Instrument devuelve una copia del fuente con una sonda en cada regla: la primera sentencia de
// la rama (IF, WHEN, VALUE, NONE, IF NO RECORDS) graba el id de la regla en el work file wf; en
// ACCEPT/REJECT IF, la sonda va antes, con la misma condición. Así, al correr los casos con la
// copia, el work file dice qué reglas ejecutó de verdad el programa. La sonda no cambia el
// comportamiento: solo mueve el id a una variable nueva y la escribe.
func Instrument(src string, a *Analysis, wf int) (string, *Probes, error) {
	return TestCopy(src, a, CopyOptions{CoverageWF: wf})
}

var (
	// sentencias que abren un bloque
	blockOpeners  = toSet(`IF DECIDE FOR REPEAT READ FIND HISTOGRAM SORT AT BEFORE ON DEFINE DO`)
	acceptIfRe    = regexp.MustCompile(`(?i)^(\s*)(?:ACCEPT|REJECT)(\s+IF\b)`)
	structuredEnd = toSet(`END-IF END-DECIDE END-READ END-FIND END-WORK END-FOR END-REPEAT END-SUBROUTINE END-NOREC END-HISTOGRAM`)
)

func isCommentLine(l string) bool {
	t := strings.TrimSpace(l)
	return strings.HasPrefix(l, "*") || strings.HasPrefix(t, "/*") || strings.HasPrefix(t, "**")
}

// cutPos busca dónde empieza el token n (base 0) de la sentencia que arranca en la línea first
// (base 1) y sigue hasta last, contando los tokens como statements (sin la etiqueta "R1.").
// Devuelve la línea (base 0) y la columna; ok=false si n está más allá del final.
func (sf *sourceFile) cutPos(first, last, n int) (line, col int, ok bool) {
	for i := first - 1; i <= last-1 && i < len(sf.lines); i++ {
		if isCommentLine(sf.lines[i]) {
			continue
		}
		toks, pos := tokenizePos(sf.code(i))
		if i == first-1 && len(toks) > 1 && labelRe.MatchString(toks[0]) {
			toks, pos = toks[1:], pos[1:]
		}
		if n < len(toks) {
			return i, pos[n], true
		}
		n -= len(toks)
	}
	return 0, 0, false
}

// split corta la línea i en la columna col e inserta ahí las líneas dadas.
type split struct {
	col   int
	lines []string
}

func (sf *sourceFile) instrument(a *Analysis, wf int) *Probes {
	pr := &Probes{WorkFile: wf, Rules: []string{}, Unmeasurable: map[string]string{}}
	var body []srcLine
	inDD := false
	for _, l := range splitLines(strings.Join(sf.lines, "\n")) {
		up := strings.TrimSpace(l.Text)
		switch {
		case strings.HasPrefix(up, "DEFINE DATA"):
			inDD = true
		case inDD && strings.HasPrefix(up, "END-DEFINE"):
			inDD = false
		case !inDD:
			body = append(body, l)
		}
	}
	sts := statements(body)
	structured := false
	for _, s := range sts {
		for _, t := range s.Toks {
			structured = structured || structuredEnd[t]
		}
	}

	used := map[int]bool{}
	find := func(r Rule) int {
		kw := r.Kind
		if kw == "NOREC" {
			kw = "IF"
		}
		for j, s := range sts {
			if !used[j] && s.Line == r.Line && s.kw(0) == kw {
				used[j] = true
				return j
			}
		}
		return -1
	}
	probe := func(id, indent string) []string {
		return []string{
			fmt.Sprintf("%sMOVE '%s' TO #NTL-COB  /* NTL: cobertura", indent, id),
			fmt.Sprintf("%sWRITE WORK FILE %d #NTL-COB", indent, wf),
		}
	}
	// at pone las líneas justo antes del token n de la sentencia que arranca en la línea first,
	// o después de la línea last si la sentencia termina antes de ese token.
	at := func(first, last, n int, mk func(indent string) []string) bool {
		if line, col, ok := sf.cutPos(first, last, n); ok {
			if strings.TrimSpace(sf.lines[line][:col]) == "" { // el token empieza la línea
				sf.before[line] = append(sf.before[line], mk(indentOf(sf.lines[line]))...)
				return true
			}
			sf.splits[line] = append(sf.splits[line], split{col: col, lines: mk(indentOf(sf.lines[line]) + "  ")})
			return true
		}
		next := last
		indent := indentOf(sf.lines[last-1]) + "  "
		if next < len(sf.lines) && strings.TrimSpace(sf.code(next)) != "" {
			indent = indentOf(sf.lines[next])
			if t := tokenize(sf.code(next)); len(t) > 0 && (t[0] == "ELSE" || t[0] == "WHEN" || t[0] == "VALUE" || t[0] == "NONE" || t[0] == "DOEND" || strings.HasPrefix(t[0], "END-")) {
				indent += "  "
			}
		}
		sf.after[last-1] = append(sf.after[last-1], mk(indent)...)
		return true
	}
	ok := func(id string) { pr.Rules = append(pr.Rules, id) }

	for _, r := range a.Rules {
		j := find(r)
		if j < 0 {
			pr.Unmeasurable[r.ID] = "no se encontró la sentencia en el fuente"
			continue
		}
		s := sts[j]
		mk := func(indent string) []string { return probe(r.ID, indent) }
		sameLine := j+1 < len(sts) && sts[j+1].Line == s.Line // "IF cond acción": statements la partió
		switch r.Kind {
		case "ACCEPT", "REJECT":
			first, last := s.Line-1, s.Last-1
			if s.Off > 0 || (j > 0 && sts[j-1].Last >= s.Line) || sameLine || (j+1 < len(sts) && sts[j+1].Line <= s.Last) || !acceptIfRe.MatchString(sf.lines[first]) {
				pr.Unmeasurable[r.ID] = "el " + r.Kind + " comparte la línea con otra sentencia"
				continue
			}
			indent := indentOf(sf.lines[first])
			block := []string{acceptIfRe.ReplaceAllString(sf.lines[first], "${1}IF")}
			block = append(block, sf.lines[first+1:last+1]...)
			if !structured {
				block = append(block, indent+"  DO")
			}
			block = append(block, probe(r.ID, indent+"  ")...)
			if structured {
				block = append(block, indent+"END-IF")
			} else {
				block = append(block, indent+"  DOEND")
			}
			sf.before[first] = append(sf.before[first], block...)
			ok(r.ID)

		case "VALUE", "NONE":
			c := 1
			if r.Kind == "NONE" && (s.kw(1) == "VALUE" || s.kw(1) == "VALUES") {
				c = 2
			}
			for r.Kind == "VALUE" && c < len(s.Toks) && !stmtKeywords[s.Toks[c]] && !actionKeywords[s.Toks[c]] {
				c++
			}
			at(s.Line, s.Last, s.Off+c, mk)
			ok(r.ID)

		default: // IF, WHEN, NOREC
			n := len(s.Toks)                   // la rama empieza después de la condición
			for i := 1; i < len(s.Toks); i++ { // ... o en una sentencia que quedó pegada a la condición
				if (stmtKeywords[s.Toks[i]] || actionKeywords[s.Toks[i]]) && !isOperator(s.Toks[i-1]) && s.Toks[i-1] != "(" {
					n = i
					break
				}
			}
			if structured || r.Kind == "WHEN" {
				at(s.Line, s.Last, s.Off+n, mk)
				ok(r.ID)
				continue
			}
			// modo reporte: el IF toma una sola sentencia; la sonda va dentro del DO ... DOEND, o
			// se arma uno alrededor de la sentencia si es simple
			act := j + 1
			if act >= len(sts) {
				pr.Unmeasurable[r.ID] = "modo reporte: el IF no tiene sentencia"
				continue
			}
			x := sts[act]
			if x.kw(0) == "DO" {
				at(x.Line, x.Last, x.Off+1, mk)
				ok(r.ID)
				continue
			}
			if blockOpeners[x.kw(0)] || x.kw(0) == "ELSE" || (act+1 < len(sts) && sts[act+1].Line <= x.Last) {
				pr.Unmeasurable[r.ID] = "modo reporte: el IF no tiene DO ... DOEND y su sentencia no es simple"
				continue
			}
			at(x.Line, x.Last, x.Off, func(indent string) []string { return append([]string{indent + "DO"}, mk(indent)...) })
			sf.after[x.Last-1] = append(sf.after[x.Last-1], indentOf(sf.lines[x.Last-1])+"DOEND")
			ok(r.ID)
		}
	}
	if len(pr.Rules) > 0 {
		sf.decl = append(sf.decl, fmt.Sprintf("1 #NTL-COB (A%d)  /* NTL: cobertura medida", CoverageLRECL))
		sf.inlineDecl = append(sf.inlineDecl, fmt.Sprintf("RESET #NTL-COB (A%d)  /* NTL: cobertura medida", CoverageLRECL))
	}
	return pr
}

// ParseCoverage lee los ids de regla del work file de cobertura (ya decodificado a texto, un
// registro por línea).
func ParseCoverage(text string) []string {
	seen := map[string]bool{}
	var out []string
	for _, l := range strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
		id := strings.TrimSpace(l)
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		out = append(out, id)
	}
	return out
}

// CheckCopy controla una copia de prueba contra el original: que el analizador encuentre las
// mismas reglas (más el IF de cada sonda de ACCEPT/REJECT) y que cada referencia por número de
// línea siga apuntando al mismo tipo de sentencia.
func CheckCopy(orig, cp string, a *Analysis, pr *Probes) error {
	extra := 0
	if pr != nil {
		for _, id := range pr.Rules {
			for _, r := range a.Rules {
				if r.ID == id && (r.Kind == "ACCEPT" || r.Kind == "REJECT") {
					extra++
				}
			}
		}
	}
	b := Analyze(a.Program+".NSP", cp, nil)
	if len(b.Rules) != len(a.Rules)+extra {
		return fmt.Errorf("la copia tiene %d reglas y el original %d (+%d de las sondas de ACCEPT/REJECT)", len(b.Rules), len(a.Rules), extra)
	}
	// (la sonda de un ACCEPT repite su condición: una referencia repetida seguida cuenta una vez)
	if x, y := slices.Compact(refTargets(orig)), slices.Compact(refTargets(cp)); strings.Join(x, ",") != strings.Join(y, ",") {
		return fmt.Errorf("las referencias por número de línea no apuntan a lo mismo: %v / %v", x, y)
	}
	return nil
}

// refTargets devuelve, en orden, la primera palabra de la sentencia a la que apunta cada
// referencia (nnnn) del fuente (solo las que apuntan a una sentencia referenciable).
func refTargets(src string) []string {
	sf, _ := newSourceFile(src)
	first := func(n int, anyStmt bool) string {
		if n-1 <= sf.endDefine {
			return ""
		}
		toks := tokenize(sf.code(n - 1))
		if len(toks) > 1 && labelRe.MatchString(toks[0]) {
			toks = toks[1:]
		}
		// los STORE simulados no están en la copia: su *ISN pasa a ser #NTL-OPN
		if len(toks) > 0 && (referenceable[toks[0]] || anyStmt) && toks[0] != "STORE" && !isCommentLine(sf.lines[n-1]) {
			return toks[0]
		}
		return ""
	}
	var out []string
	for k, l := range sf.lines {
		if k <= sf.endDefine {
			continue
		}
		l = strings.TrimPrefix(l, "*NTL ") // sentencia comentada por la simulación
		if isCommentLine(l) {
			continue
		}
		code := stripComment(l)
		quote := byte(0)
		for i := 0; i < len(code); i++ {
			c := code[i]
			switch {
			case quote != 0:
				if c == quote {
					quote = 0
				}
			case c == '\'' || c == '"':
				quote = c
			case c == '(' && i+5 < len(code) && code[i+5] == ')' && isDigits(code[i+1:i+5]):
				if n, _ := strconv.Atoi(code[i+1 : i+5]); n > 0 && n <= len(sf.lines) {
					if t := first(n, afterOperator(code[:i])); t != "" {
						out = append(out, t)
					}
				}
			}
		}
	}
	return out
}
