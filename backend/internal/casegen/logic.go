package casegen

import (
	"math/big"
	"strconv"
	"strings"

	"natural-testlab/internal/natural"
)

// tri es un valor de verdad que puede no conocerse (la comparación usa un dato que el caso no controla).
type tri int8

const (
	unknown tri = iota
	isFalse
	isTrue
)

func triOf(b bool) tri {
	if b {
		return isTrue
	}
	return isFalse
}

// evalComp evalúa una comparación con los valores del caso; si compara contra otro campo, usa el
// valor que ese campo tiene en el caso.
func (g *gen) evalComp(c natural.Comparison, vals map[string]string) tri {
	if c.Field == "" || c.Op == "?" {
		return unknown
	}
	v, has := vals[c.Field]
	if !has {
		return unknown
	}
	if c.ValueField != "" {
		other, ok := vals[c.ValueField]
		if !ok {
			return unknown
		}
		c.ValueField, c.Value = "", quoteFor(g.fields[c.Field], other)
	}
	res, ok := eval(c, v, g.fields[c.Field])
	if !ok {
		return unknown
	}
	return triOf(res)
}

// quoteFor arma un literal con el valor de otro campo, para compararlo como constante.
func quoteFor(f *natural.Field, v string) string {
	if f != nil && (isNumericFormat(f.Format) || f.Format == "B" || f.Format == "D" || f.Format == "T") {
		if strings.TrimSpace(v) == "" {
			return "0"
		}
		return strings.TrimSpace(v)
	}
	return "'" + v + "'"
}

// node es la condición como árbol: hoja (índice de comparación), AND, OR o NOT.
type node struct {
	op   string // LIT, AND, OR, NOT
	idx  int
	kids []*node
}

// parseExpr lee la expresión de una regla con lógica mixta ("0 AND ( 1 OR NOT ( 2 ) )").
// Precedencia de Natural: NOT, después AND, después OR.
func parseExpr(s string) *node {
	toks := strings.Fields(s)
	pos := 0
	var or, and, unary func() *node
	or = func() *node {
		n := &node{op: "OR", kids: []*node{and()}}
		for pos < len(toks) && toks[pos] == "OR" {
			pos++
			n.kids = append(n.kids, and())
		}
		if len(n.kids) == 1 {
			return n.kids[0]
		}
		return n
	}
	and = func() *node {
		n := &node{op: "AND", kids: []*node{unary()}}
		for pos < len(toks) && toks[pos] == "AND" {
			pos++
			n.kids = append(n.kids, unary())
		}
		if len(n.kids) == 1 {
			return n.kids[0]
		}
		return n
	}
	unary = func() *node {
		if pos >= len(toks) {
			return nil
		}
		t := toks[pos]
		pos++
		switch t {
		case "NOT":
			return &node{op: "NOT", kids: []*node{unary()}}
		case "(":
			n := or()
			if pos < len(toks) && toks[pos] == ")" {
				pos++
			}
			return n
		}
		if i, err := strconv.Atoi(t); err == nil {
			return &node{op: "LIT", idx: i}
		}
		return nil // token inesperado: desconocido
	}
	return or()
}

func (n *node) eval(lit func(int) tri) tri {
	if n == nil {
		return unknown
	}
	switch n.op {
	case "LIT":
		return lit(n.idx)
	case "NOT":
		switch n.kids[0].eval(lit) {
		case isTrue:
			return isFalse
		case isFalse:
			return isTrue
		}
		return unknown
	case "AND":
		res := isTrue
		for _, k := range n.kids {
			switch k.eval(lit) {
			case isFalse:
				return isFalse
			case unknown:
				res = unknown
			}
		}
		return res
	default: // OR
		res := isFalse
		for _, k := range n.kids {
			switch k.eval(lit) {
			case isTrue:
				return isTrue
			case unknown:
				res = unknown
			}
		}
		return res
	}
}

// lit es una comparación que tiene que dar want en un término de la forma normal disyuntiva.
type lit struct {
	idx  int
	want bool
}

// dnf pasa el árbol a una lista de términos (OR de ANDs); con más de max términos, corta.
func (n *node) dnf(neg bool, max int) [][]lit {
	if n == nil {
		return nil
	}
	switch {
	case n.op == "LIT":
		return [][]lit{{{n.idx, !neg}}}
	case n.op == "NOT":
		return n.kids[0].dnf(!neg, max)
	case n.op == "OR" && !neg || n.op == "AND" && neg: // unión
		var out [][]lit
		for _, k := range n.kids {
			out = append(out, k.dnf(neg, max)...)
			if len(out) > max {
				return out[:max]
			}
		}
		return out
	default: // AND (o NOT OR): producto
		out := [][]lit{{}}
		for _, k := range n.kids {
			var next [][]lit
			for _, a := range out {
				for _, b := range k.dnf(neg, max) {
					next = append(next, append(append([]lit{}, a...), b...))
					if len(next) > max {
						break
					}
				}
			}
			out = next
			if len(out) == 0 {
				return nil
			}
		}
		return out
	}
}

// ruleTree arma el árbol de la condición de una regla (con AND, OR o la expresión mixta).
func ruleTree(r natural.Rule) *node {
	if r.Expr != "" {
		return parseExpr(r.Expr)
	}
	op := "AND"
	if r.Logic == "OR" || r.Kind == "VALUE" {
		op = "OR"
	}
	n := &node{op: op}
	for i := range r.Comparisons {
		n.kids = append(n.kids, &node{op: "LIT", idx: i})
	}
	return n
}

// satisfy busca valores para que se cumpla el término: para cada campo, un candidato que cumpla
// todas sus comparaciones del término (respetando el orden, así una comparación contra otro campo
// usa el valor ya elegido).
func (g *gen) satisfy(r natural.Rule, term []lit, base map[string]string) map[string]string {
	vals := copyMap(base)
	for pass := 0; pass < 2; pass++ { // dos pasadas: #A > #B con #B que cambia después
		for _, l := range term {
			c := r.Comparisons[l.idx]
			if c.Field == "" || c.Op == "?" || !g.inputs[c.Field] {
				return nil
			}
			if g.evalComp(c, vals) == triOf(l.want) {
				continue
			}
			found := false
			for _, cand := range g.relativeCandidates(c, vals) {
				old := vals[c.Field]
				vals[c.Field] = cand
				ok := true
				for _, o := range term { // que no rompa otra del mismo campo
					oc := r.Comparisons[o.idx]
					if oc.Field == c.Field && g.evalComp(oc, vals) == triOf(!o.want) {
						ok = false
						break
					}
				}
				if ok && g.evalComp(c, vals) == triOf(l.want) {
					found = true
					break
				}
				vals[c.Field] = old
			}
			if !found && pass == 1 {
				return nil
			}
		}
	}
	return vals
}

// relativeCandidates son los candidatos del campo más, si compara contra otro campo, el valor
// de ese campo en el caso y sus vecinos.
func (g *gen) relativeCandidates(c natural.Comparison, vals map[string]string) []string {
	out := g.candidates(c.Field)
	if c.ValueField == "" {
		return out
	}
	other, ok := vals[c.ValueField]
	if !ok {
		return out
	}
	f := g.fields[c.Field]
	extra := []string{other}
	if f != nil && isNumericFormat(f.Format) {
		if _, ok := new(big.Rat).SetString(orZero(other)); ok {
			extra = append(extra, neighbours(orZero(other), f.Decimals)...)
		}
	} else if f != nil && f.Format == "A" {
		extra = append(extra, other+"X", "")
		if other == "" {
			extra = append(extra, "A")
		}
	}
	seen := map[string]bool{}
	var res []string
	for _, v := range append(extra, out...) {
		if !seen[v] && fits(f, v) {
			seen[v] = true
			res = append(res, v)
		}
	}
	return res
}
