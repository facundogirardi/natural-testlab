package casegen

import (
	"fmt"
	"math/big"
	"sort"
	"strings"
	"time"

	"natural-testlab/internal/codec"
	"natural-testlab/internal/natural"
)

// --- MASK ---

// maskTok es una posición (o grupo de posiciones) de una máscara de Natural.
type maskTok struct {
	kind string // DD MM YY YYYY JJJ N A U L C H ANY STAR LIT
	lit  string
}

// parseMask interpreta una máscara: (DDMMYYYY), (NNN'-'NN), (A..), (MM/DD/YY). ok = false si
// tiene algo que no se sabe evaluar.
func parseMask(m string) ([]maskTok, bool) {
	m = strings.TrimSuffix(strings.TrimPrefix(strings.TrimSpace(m), "("), ")")
	var out []maskTok
	for i := 0; i < len(m); {
		rest := m[i:]
		switch {
		case rest[0] == '\'' || rest[0] == '"':
			j := strings.IndexByte(rest[1:], rest[0])
			if j < 0 {
				return nil, false
			}
			out = append(out, maskTok{kind: "LIT", lit: rest[1 : j+1]})
			i += j + 2
			continue
		case strings.HasPrefix(rest, "YYYY"):
			out = append(out, maskTok{kind: "YYYY"})
			i += 4
			continue
		case strings.HasPrefix(rest, "JJJ"):
			out = append(out, maskTok{kind: "JJJ"})
			i += 3
			continue
		case strings.HasPrefix(rest, "DD"), strings.HasPrefix(rest, "MM"), strings.HasPrefix(rest, "YY"):
			out = append(out, maskTok{kind: rest[:2]})
			i += 2
			continue
		}
		switch c := rest[0]; c {
		case 'N', 'A', 'U', 'L', 'C', 'H':
			out = append(out, maskTok{kind: string(c)})
		case '.', '?', '_':
			out = append(out, maskTok{kind: "ANY"})
		case '*', '%':
			out = append(out, maskTok{kind: "STAR"})
		case '/', '-', ':':
			out = append(out, maskTok{kind: "LIT", lit: string(c)})
		default:
			return nil, false
		}
		i++
	}
	return out, len(out) > 0
}

func tokLen(t maskTok) int {
	switch t.kind {
	case "LIT":
		return len(t.lit)
	case "DD", "MM", "YY":
		return 2
	case "YYYY":
		return 4
	case "JJJ":
		return 3
	case "STAR":
		return 0
	}
	return 1
}

func allDigits(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

// maskMatch dice si el valor cumple la máscara (desde la posición 1; lo que sobra no se mira,
// salvo que la máscara termine en * o %, que acepta cualquier cosa).
func maskMatch(toks []maskTok, v string) (bool, bool) {
	pos := 0
	var day, month, year string
	for _, t := range toks {
		if t.kind == "STAR" {
			return true, true // lo que sigue a un * no se evalúa
		}
		n := tokLen(t)
		if pos+n > len(v) {
			return false, true
		}
		s := v[pos : pos+n]
		pos += n
		ok := true
		switch t.kind {
		case "LIT":
			ok = s == t.lit
		case "N":
			ok = allDigits(s)
		case "A":
			ok = (s[0] >= 'A' && s[0] <= 'Z') || (s[0] >= 'a' && s[0] <= 'z')
		case "U":
			ok = s[0] >= 'A' && s[0] <= 'Z'
		case "L":
			ok = s[0] >= 'a' && s[0] <= 'z'
		case "C":
			ok = s[0] == ' ' || allDigits(s) || (s[0] >= 'A' && s[0] <= 'Z') || (s[0] >= 'a' && s[0] <= 'z')
		case "H":
			ok = strings.ContainsRune("0123456789ABCDEF", rune(s[0]))
		case "DD":
			ok, day = allDigits(s) && s >= "01" && s <= "31", s
		case "MM":
			ok, month = allDigits(s) && s >= "01" && s <= "12", s
		case "YY", "YYYY":
			ok, year = allDigits(s), s
		case "JJJ":
			ok = allDigits(s) && s >= "001" && s <= "366"
		}
		if !ok {
			return false, true
		}
	}
	if day != "" && month != "" { // la fecha tiene que existir (31/04 no)
		y := year
		switch len(y) {
		case 0:
			y = "2000" // bisiesto: acepta 29/02
		case 2:
			y = "20" + y
		}
		if _, err := time.Parse("20060102", y+month+day); err != nil {
			return false, true
		}
	}
	return true, true
}

// maskValues devuelve un valor que cumple la máscara y valores que no, cada uno con la razón.
func maskValues(toks []maskTok) (good string, bad map[string]string) {
	parts := make([]string, len(toks))
	for i, t := range toks {
		parts[i] = map[string]string{"DD": "15", "MM": "06", "YY": "26", "YYYY": "2026", "JJJ": "100", "N": "1", "A": "A",
			"U": "A", "L": "a", "C": "A", "H": "A", "ANY": "X", "STAR": "", "LIT": t.lit}[t.kind]
	}
	good = strings.Join(parts, "")
	bad = map[string]string{}
	repl := func(i int, v, why string) {
		p := append([]string(nil), parts...)
		p[i] = v
		bad[why] = strings.Join(p, "")
	}
	for i, t := range toks {
		switch t.kind {
		case "DD":
			repl(i, "32", "día 32")
			repl(i, "00", "día 00")
		case "MM":
			repl(i, "13", "mes 13")
			repl(i, "00", "mes 00")
		case "N":
			repl(i, "X", fmt.Sprintf("letra en la posición %d (va un número)", i+1))
		case "A", "U":
			repl(i, "9", fmt.Sprintf("número en la posición %d (va una letra)", i+1))
		case "LIT":
			if t.lit != "#" {
				repl(i, strings.Repeat("#", len(t.lit)), fmt.Sprintf("texto fijo distinto de '%s'", t.lit))
			}
		}
	}
	var hasDay, hasMonth bool
	for _, t := range toks {
		hasDay = hasDay || t.kind == "DD"
		hasMonth = hasMonth || t.kind == "MM"
	}
	if hasDay && hasMonth {
		p := append([]string(nil), parts...)
		for i, t := range toks {
			if t.kind == "DD" {
				p[i] = "31"
			}
			if t.kind == "MM" {
				p[i] = "04"
			}
		}
		bad["fecha inexistente (31 de abril)"] = strings.Join(p, "")
	}
	if good != "" {
		bad["vacío"] = ""
	}
	return good, bad
}

// evalMask evalúa MASK / NOT MASK. Los numéricos se miran con sus ceros a la izquierda.
func evalMask(c natural.Comparison, v string, f *natural.Field) (bool, bool) {
	toks, ok := parseMask(c.Value)
	if !ok {
		return false, false
	}
	if rest, raw := strings.CutPrefix(v, codec.RawPrefix); raw {
		v = rest
	} else if f != nil && isNumericFormat(f.Format) && f.Decimals == 0 && allDigits(strings.TrimSpace(v)) && f.Length > 0 {
		v = padNum(strings.TrimSpace(v), f.Length)
	}
	res, ok := maskMatch(toks, v)
	if c.Op == "NOT MASK" {
		res = !res
	}
	return res, ok
}

// --- cobertura ---

// covCase es un caso de cobertura: valores de entrada, si la regla se tiene que cumplir y por qué.
type covCase struct {
	vals    map[string]string
	fires   bool
	title   string
	purpose string
	kind    string
}

func fingerprint(vals map[string]string) string {
	keys := make([]string, 0, len(vals))
	for k := range vals {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var b strings.Builder
	for _, k := range keys {
		b.WriteString(k + "=" + vals[k] + "\x00")
	}
	return b.String()
}

// coverage recorre cada condición de la regla y arma casos para todo lo que la valida:
//   - límites de cada comparación numérica (valor −ε, valor, valor +ε; THRU en sus dos puntas),
//     con lo que se espera en cada uno (se cumple o no);
//   - en un AND, cada condición por separado en falso con las demás en verdadero (la regla no
//     se tiene que cumplir: prueba que cada condición pesa);
//   - en un MASK, un valor por cada forma de no cumplirla (mes 13, día 32, letra donde va número…).
//
// trig son los valores con los que la regla ya se cumple (no se repiten).
func (g *gen) coverage(r natural.Rule, trig []map[string]string) []covCase {
	if r.Kind == "NONE" || len(r.Comparisons) == 0 {
		return nil
	}
	seen := map[string]bool{fingerprint(g.nominal): true}
	for _, t := range trig {
		seen[fingerprint(t)] = true
	}
	base := g.context(r)
	if len(trig) > 0 {
		base = trig[0]
	}
	var out []covCase
	try := func(vals map[string]string, title, purpose, kind string) {
		fires, ok := g.ruleFires(r, vals)
		if !ok || seen[fingerprint(vals)] {
			return
		}
		seen[fingerprint(vals)] = true
		state := "no se tiene que cumplir"
		if fires {
			state = "se tiene que cumplir"
		}
		out = append(out, covCase{vals: copyMap(vals), fires: fires, kind: kind,
			title:   fmt.Sprintf("%s (%s)", title, state),
			purpose: fmt.Sprintf("%s. %s: la regla %s %s.", purpose, describe(r), r.ID, state)})
	}

	and := r.Logic != "OR" && r.Kind != "VALUE"
	for i, c := range r.Comparisons {
		f := g.fields[c.Field]
		if f == nil || c.ValueField != "" {
			continue
		}
		// en un OR, las otras condiciones van en falso para ver el efecto de esta sola
		vals := copyMap(base)
		if !and && len(trig) > i {
			vals = copyMap(trig[i])
		}
		switch {
		case c.Op == "MASK" || c.Op == "NOT MASK":
			toks, ok := parseMask(c.Value)
			if !ok {
				continue
			}
			good, bad := maskValues(toks)
			whys := make([]string, 0, len(bad))
			for w := range bad {
				whys = append(whys, w)
			}
			sort.Strings(whys)
			cands := append([]string{good}, make([]string, 0, len(bad))...)
			labels := []string{"valor que cumple la máscara"}
			for _, w := range whys {
				cands = append(cands, bad[w])
				labels = append(labels, w)
			}
			for k, v := range cands {
				if !fits(f, v) {
					continue
				}
				vals[c.Field] = v
				try(vals, fmt.Sprintf("Máscara %s de %s: %s = %q (%s)", c.Value, c.Field, c.Field, v, labels[k]),
					"Formato: "+labels[k], "formato")
			}
		case isNumericFormat(f.Format) && c.Value != "" && c.Op != "IS" && c.Op != "IS NOT":
			points := []string{unquote(c.Value)}
			if c.Op == "THRU" && c.Thru != "" {
				points = append(points, unquote(c.Thru))
			}
			for _, p := range points {
				for _, v := range append([]string{p}, neighbours(p, f.Decimals)...) {
					if !fits(f, v) {
						continue
					}
					vals[c.Field] = v
					try(vals, fmt.Sprintf("Límite de %s %s %s: %s = %s", c.Field, c.Op, c.Value, c.Field, v),
						"Valor límite", "limite")
				}
			}
		}
	}

	// AND: cada condición en falso con las demás en verdadero
	if and && len(r.Comparisons) > 1 && len(trig) > 0 {
		for i, c := range r.Comparisons {
			if c.ValueField != "" {
				continue
			}
			for _, cand := range g.candidates(c.Field) {
				vals := copyMap(trig[0])
				vals[c.Field] = cand
				if res, ok := eval(c, cand, g.fields[c.Field]); !ok || res {
					continue
				}
				others := true
				for j, o := range r.Comparisons {
					if j != i {
						if res, ok := eval(o, vals[o.Field], g.fields[o.Field]); ok && !res {
							others = false
						}
					}
				}
				if !others {
					continue
				}
				try(vals, fmt.Sprintf("%s sin la condición %d (%s %s %s): %s = %s", ruleLabel(r), i+1, c.Field, c.Op, c.Value, c.Field, show(cand)),
					fmt.Sprintf("Condición %d en falso y las demás en verdadero", i+1), "condicion")
				break
			}
		}
	}
	return out
}

func show(v string) string {
	if v == "" {
		return "(blanco)"
	}
	return v
}

// coverageCase arma el caso de cobertura con lo esperado: los textos de la regla si se tiene
// que cumplir, o que no aparezcan si no.
func (g *gen) coverageCase(r natural.Rule, x covCase, inputs Case) Case {
	c := inputs
	c.Title, c.Purpose, c.Kind, c.RuleID, c.Line = x.title, x.purpose, x.kind, r.ID, r.Line
	if x.fires {
		c.Expect = g.expectFor(r)
	} else {
		c.Expect = Expect{NotTexts: g.expectFor(r).Texts}
	}
	return c
}

func sortedKeys(m map[string]string) []string {
	k := make([]string, 0, len(m))
	for x := range m {
		k = append(k, x)
	}
	sort.Strings(k)
	return k
}

// --- campos sin validar ---

// robustness arma casos con datos que el programa no controla, uno por campo de entrada con
// riesgo (ver natural.FieldCheck): no numéricos o blancos en numéricos sin control de formato,
// extremos en numéricos sin validación, fechas inexistentes, y blancos, símbolos y el largo
// máximo en alfanuméricos sin validación. Lo esperado: que no cancele; si acepta el dato, el
// usuario decide si está bien o falta una validación.
func (g *gen) robustness(build func(map[string]string) Case) {
	for _, fc := range g.a.Unvalidated() {
		f := g.fields[fc.Field]
		if f == nil {
			continue
		}
		type variant struct{ v, why string }
		var vs []variant
		numeric := isNumericFormat(f.Format) || fc.Numeric
		w := max(f.Length, 1)
		if numeric && !fc.Shape {
			vs = append(vs,
				variant{codec.RawPrefix + strings.Repeat("A", min(w, 3)), "dato no numérico (letras)"},
				variant{codec.RawPrefix, "campo en blancos"})
		}
		if isNumericFormat(f.Format) && !fc.Checked {
			vs = append(vs, variant{"0", "cero"}, variant{maxValue(f), "valor máximo"})
			if f.Format != "N" {
				vs = append(vs, variant{"-1", "negativo"})
			}
		}
		if fc.Date && !fc.Shape {
			for _, d := range []variant{{"20261332", "fecha inexistente (mes 13, día 32)"}, {"20260230", "fecha inexistente (30 de febrero)"}, {"00000000", "fecha en ceros"}} {
				if fits(f, d.v) || f.Format == "A" && len(d.v) <= f.Length {
					vs = append(vs, d)
				}
			}
		}
		if f.Format == "A" && !fc.Checked {
			vs = append(vs,
				variant{"", "en blanco"},
				variant{strings.Repeat("#@$%&*", w)[:w], "caracteres especiales"},
				variant{strings.Repeat("Z", w), fmt.Sprintf("largo máximo (%d)", w)})
		}
		seen := map[string]bool{}
		for _, x := range vs {
			key := x.v
			if r, ok := new(big.Rat).SetString(x.v); ok && numeric {
				key = r.RatString() // "0" y "00000000" son el mismo dato
			}
			if seen[key] || !fits(f, x.v) {
				continue
			}
			seen[key] = true
			vals := copyMap(g.nominal)
			vals[fc.Field] = x.v
			c := build(vals)
			c.Title = fmt.Sprintf("Campo sin validar %s: %s", fc.Field, x.why)
			c.Purpose = fmt.Sprintf("%s (%s, %s): %s. Se manda %s y el resto del registro es el del camino normal.",
				fc.Field, fc.Format, fc.Origin, fc.Risk, describeRaw(x.v))
			c.Kind = "robustez"
			c.Field = fc.Field
			c.Expect = Expect{Notes: []string{
				fmt.Sprintf("El programa no controla este dato de %s. Si cancela (NAT1305, S0C7, ABEND), falta una validación. Si lo acepta, decidí si es correcto o si debería rechazarlo.", fc.Field),
			}}
			g.add(c)
		}
	}
}

func describeRaw(v string) string {
	if rest, ok := strings.CutPrefix(v, codec.RawPrefix); ok {
		if rest == "" {
			return "el campo en blancos"
		}
		return fmt.Sprintf("%q grabado tal cual", rest)
	}
	if v == "" {
		return "el campo vacío"
	}
	return fmt.Sprintf("%q", v)
}
