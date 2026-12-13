package casegen

import (
	"math/big"
	"sort"
	"strings"

	"natural-testlab/internal/codec"
	"natural-testlab/internal/natural"
)

// fold vuelca en el campo que llega en el registro los valores de sus redefiniciones: si un caso
// pone #FECHA (N8) = 20261332 y en el work file viene #FECHA-A (A8) redefinido por #FECHA, el
// registro tiene que llevar "20261332" en #FECHA-A. Una redefinición se aplica si el caso la
// cambió respecto del camino normal, o si el campo original quedó como en el camino normal.
func (g *gen) fold(vals map[string]string) map[string]string {
	if len(g.aliases) == 0 {
		return vals
	}
	out := copyMap(vals)
	byBase := map[string][]string{}
	for al, info := range g.aliases {
		if _, ok := vals[al]; ok {
			byBase[info.Base] = append(byBase[info.Base], al)
		}
	}
	for base, als := range byBase {
		bf := g.fields[base]
		if bf == nil || (bf.Format != "A" && !(bf.Format == "N" && bf.Decimals == 0)) {
			continue
		}
		text, ok := asText(bf, vals[base])
		if !ok {
			continue
		}
		changed := func(al string) bool { return vals[al] != g.nominal[al] }
		// primero las que siguen el camino normal, al final las que el caso cambió
		sort.SliceStable(als, func(i, j int) bool {
			ci, cj := changed(als[i]), changed(als[j])
			if ci != cj {
				return !ci
			}
			return g.aliases[als[i]].Offset < g.aliases[als[j]].Offset || g.aliases[als[i]].Offset == g.aliases[als[j]].Offset && als[i] < als[j]
		})
		b := []byte(text)
		applied := false
		for _, al := range als {
			if !changed(al) { // el camino normal ya es coherente (consistentNominal)
				continue
			}
			info := g.aliases[al]
			t, ok := asText(info.Field, vals[al])
			if !ok || info.Offset+len(t) > len(b) {
				continue
			}
			copy(b[info.Offset:], t)
			applied = true
		}
		if !applied {
			continue
		}
		s := string(b)
		if bf.Format == "N" && strings.Trim(s, "0123456789") != "" {
			s = codec.RawPrefix + s
		} else if bf.Format == "A" {
			s = strings.TrimRight(s, " ")
		}
		out[base] = s
	}
	return out
}

// asText es el valor como lo graba el registro en formato texto (A: con blancos a la derecha;
// N: zonado sin signo ni punto). ok es false si no se sabe representar.
func asText(f *natural.Field, v string) (string, bool) {
	if f == nil {
		return "", false
	}
	if rest, raw := strings.CutPrefix(v, codec.RawPrefix); raw {
		w := f.Bytes()
		return (rest + strings.Repeat(" ", w))[:w], true
	}
	switch f.Format {
	case "A":
		return (v + strings.Repeat(" ", f.Length))[:f.Length], true
	case "N":
		w := f.Length + f.Decimals
		if strings.TrimSpace(v) == "" {
			return strings.Repeat("0", w), true
		}
		r, ok := new(big.Rat).SetString(strings.TrimSpace(v))
		if !ok || r.Sign() < 0 {
			return "", false
		}
		r.Mul(r, new(big.Rat).SetInt(new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(f.Decimals)), nil)))
		if !r.IsInt() {
			return "", false
		}
		s := r.Num().String()
		if len(s) > w {
			return "", false
		}
		return strings.Repeat("0", w-len(s)) + s, true
	}
	return "", false
}

// consistentNominal deja el camino normal coherente entre cada campo y sus redefiniciones.
func (g *gen) consistentNominal() {
	ruled, byValue := map[string]bool{}, map[string]bool{}
	for _, r := range g.a.Rules {
		ruled[r.DecideField], byValue[r.DecideField] = true, true
		for _, c := range r.Comparisons {
			ruled[c.Field] = true
			if !strings.HasPrefix(c.Op, "IS") && !strings.Contains(c.Op, "MASK") {
				byValue[c.Field] = true
			}
		}
	}
	byBase := map[string][]string{}
	for al, info := range g.aliases {
		byBase[info.Base] = append(byBase[info.Base], al)
	}
	for base, als := range byBase {
		bf := g.fields[base]
		if bf == nil || (bf.Format != "A" && !(bf.Format == "N" && bf.Decimals == 0)) {
			continue
		}
		// las parciales primero: la redefinición completa (la que suele tener el MASK) queda al final
		sort.Slice(als, func(i, j int) bool {
			wi, wj := g.aliases[als[i]].Field.Bytes(), g.aliases[als[j]].Field.Bytes()
			if wi != wj {
				return wi < wj
			}
			if g.aliases[als[i]].Offset != g.aliases[als[j]].Offset {
				return g.aliases[als[i]].Offset < g.aliases[als[j]].Offset
			}
			return als[i] < als[j]
		})
		text, ok := asText(bf, g.nominal[base])
		if !ok {
			continue
		}
		// si las reglas miran el valor del campo, manda el campo; si solo controlan su forma (IS, MASK)
		// o no lo miran, el campo se arma con las redefiniciones que miran las reglas
		if !byValue[base] {
			b := []byte(text)
			for _, al := range als {
				if !ruled[al] {
					continue
				}
				info := g.aliases[al]
				if t, ok := asText(info.Field, g.nominal[al]); ok && info.Offset+len(t) <= len(b) {
					copy(b[info.Offset:], t)
				}
			}
			text = string(b)
			if bf.Format == "A" {
				g.nominal[base] = strings.TrimRight(text, " ")
			} else if strings.Trim(text, "0123456789") == "" {
				g.nominal[base] = text
			}
		}
		for _, al := range als { // y todas las redefiniciones salen del campo
			info := g.aliases[al]
			w := info.Field.Bytes()
			if info.Offset+w > len(text) {
				continue
			}
			if v, ok := fromText(info.Field, text[info.Offset:info.Offset+w]); ok {
				g.nominal[al] = v
			}
		}
	}
}

// fromText es la inversa de asText: el valor de un campo a partir de sus bytes en texto.
func fromText(f *natural.Field, s string) (string, bool) {
	switch f.Format {
	case "A":
		return strings.TrimRight(s, " "), true
	case "N":
		if strings.Trim(s, "0123456789") != "" {
			return "", false
		}
		r, _ := new(big.Rat).SetString(s)
		r.Quo(r, new(big.Rat).SetInt(new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(f.Decimals)), nil)))
		return r.FloatString(f.Decimals), true
	}
	return "", false
}
