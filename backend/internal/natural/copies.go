package natural

import "strings"

// readOnly son las sentencias en las que un campo solo se lee.
var readOnly = toSet("IF WHEN DECIDE VALUE WRITE DISPLAY PRINT ACCEPT REJECT NEWPAGE SKIP")

// followCopies reconoce los campos internos que son copia de un campo de entrada: todo lo que se
// les asigna en el programa es ese campo (MOVE #ENT-IMP TO #IMP, #IMP := #ENT-IMP) y en el resto
// de las sentencias solo se leen. Las reglas sobre la copia que están después de la asignación se
// prueban cambiando el campo de entrada: la comparación pasa a ser sobre él y Via guarda el nombre
// del fuente. (Si la regla está antes, como en un corte de control, la copia es del registro
// anterior y no se sigue.)
func (a *Analysis) followCopies(sts []stmt) {
	inputs := a.InputFields()
	src := map[string]string{} // destino → único origen
	last := map[string]int{}   // destino → línea de la última asignación
	bad := map[string]bool{}
	set := func(dst, s string, line int) {
		if old, ok := src[dst]; ok && old != s {
			bad[dst] = true
		}
		src[dst] = s
		last[dst] = max(last[dst], line)
	}
	for _, s := range sts {
		t := s.Toks
		if len(t) == 0 {
			continue
		}
		switch {
		case t[0] == "MOVE" && len(t) >= 4 && t[2] == "TO" && !strings.HasPrefix(t[1], "'") && !isNumber(t[1]):
			for _, d := range t[3:] {
				if d == "(" || d == ")" || strings.HasPrefix(d, "'") || isNumber(d) {
					continue
				}
				set(d, t[1], s.Line)
			}
			if strings.Contains(strings.Join(t[3:], " "), "(") {
				for _, d := range t[3:] {
					bad[d] = true // destinos con índice: no se sigue
				}
			}
			continue
		case len(t) == 3 && t[1] == ":=" && !strings.HasPrefix(t[2], "'") && !isNumber(t[2]):
			set(t[0], t[2], s.Line)
			continue
		case readOnly[t[0]]:
			continue
		}
		// en el resto, lo que la sentencia puede cambiar (ADD, COMPUTE, CALLNAT, INPUT, MOVE de
		// constantes o con EDITED/ROUNDED/BY NAME…)
		for _, tok := range written(t) {
			bad[tok] = true
		}
	}
	copyOf := map[string]string{}
	for dst, s := range src {
		if bad[dst] || inputs[dst] || dst == s {
			continue
		}
		df, sf := a.Data.Lookup(dst), a.Data.Lookup(s)
		if df == nil || sf == nil || df.View != "" || df.Occurs > 1 || sf.Occurs > 1 || !sameShape(df, sf) {
			continue
		}
		copyOf[dst] = s
	}
	// cadenas: #B := #A y #A := #ENT → #B es copia de #ENT (después de ambas asignaciones)
	resolve := func(f string, line int) (string, bool) {
		for range 10 {
			s, ok := copyOf[f]
			if !ok {
				return f, inputs[f]
			}
			if last[f] >= line {
				return f, false
			}
			f = s
		}
		return f, false
	}
	for i := range a.Rules {
		r := &a.Rules[i]
		for j := range r.Comparisons {
			c := &r.Comparisons[j]
			in, ok := resolve(c.Field, r.Line)
			if !ok || in == c.Field {
				continue
			}
			other := c.ValueField
			if o, ok := resolve(other, r.Line); ok {
				other = o
			}
			if other == in {
				continue // #ANT = #ACTUAL: compararía el campo consigo mismo
			}
			c.Via, c.Field, c.ValueField = c.Field, in, other
		}
		if in, ok := resolve(r.DecideField, r.Line); ok && in != r.DecideField {
			r.DecideField = in
		}
	}
}

// sameShape dice si copiar s en d conserva el valor: mismo formato (o ambos numéricos) con los
// mismos decimales y d al menos tan largo como s.
func sameShape(d, s *Field) bool {
	numeric := func(f string) bool { return f == "N" || f == "P" || f == "I" }
	if d.Format != s.Format && !(numeric(d.Format) && numeric(s.Format)) || d.Decimals != s.Decimals {
		return false
	}
	return d.Length >= s.Length
}

// dbRead son accesos a Adabas: cambian los campos de la vista, no los demás que aparecen.
var dbRead = toSet("FIND HISTOGRAM GET STORE UPDATE DELETE")

// written devuelve los tokens que la sentencia puede modificar. Si no la conoce, todos.
func written(t []string) []string {
	after := func(words ...string) []string {
		for i, tok := range t {
			for _, w := range words {
				if tok == w {
					return t[i+1:]
				}
			}
		}
		return nil
	}
	switch {
	case dbRead[t[0]] || t[0] == "READ" && len(t) > 1 && t[1] != "WORK":
		return nil
	case t[0] == "ADD" || t[0] == "SUBTRACT" || t[0] == "MULTIPLY" || t[0] == "DIVIDE":
		if g := after("GIVING"); g != nil {
			return g
		}
		return after("TO", "FROM", "BY", "INTO")
	case t[0] == "COMPUTE" || t[0] == "ASSIGN":
		for i, tok := range t {
			if tok == "=" || tok == ":=" {
				return t[1:i]
			}
		}
	case len(t) > 1 && t[1] == ":=":
		return t[:1]
	case len(t) > 2 && t[1] == "(" && slicesIndex(t, ":=") > 0: // #A(1) := ...
		return t[:slicesIndex(t, ":=")]
	case t[0] == "MOVE":
		if to := after("TO"); to != nil {
			return to
		}
	}
	return t
}

func slicesIndex(t []string, s string) int {
	for i, x := range t {
		if x == s {
			return i
		}
	}
	return -1
}
