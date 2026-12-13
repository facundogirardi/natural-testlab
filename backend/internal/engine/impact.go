package engine

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"time"

	"natural-testlab/internal/casegen"
	"natural-testlab/internal/natural"
)

// Impact describe qué cambió al volver a importar el fuente de un programa: reglas y campos
// nuevos, quitados o modificados, y qué casos y líneas base hay que revisar.
type Impact struct {
	At            time.Time    `json:"fecha"`
	PrevHash      string       `json:"fuente_anterior"`
	NewHash       string       `json:"fuente_nueva"`
	RulesAdded    []RuleChange `json:"reglas_nuevas,omitempty"`
	RulesRemoved  []RuleChange `json:"reglas_quitadas,omitempty"`
	RulesChanged  []RuleChange `json:"reglas_modificadas,omitempty"`
	FieldsAdded   []string     `json:"campos_nuevos,omitempty"`
	FieldsRemoved []string     `json:"campos_quitados,omitempty"`
	FieldsChanged []string     `json:"campos_modificados,omitempty"` // "#X: N7 → N9"
	LayoutChanged []string     `json:"registros_modificados,omitempty"`
	CasesAdded    []string     `json:"casos_nuevos,omitempty"`
	CasesRemoved  []string     `json:"casos_quitados,omitempty"`
	CasesReview   []string     `json:"casos_a_revisar,omitempty"`    // manuales o editados que tocan algo que cambió
	BaselineStale []string     `json:"lineas_base_viejas,omitempty"` // casos con línea base cuya definición cambió
}

// RuleChange es una regla en el diff: Before/After son los textos (vacíos si no existía).
type RuleChange struct {
	ID     string `json:"id"`
	Line   int    `json:"linea"`
	Before string `json:"antes,omitempty"`
	After  string `json:"despues,omitempty"`
}

// Empty dice si no cambió nada relevante para las pruebas.
func (i *Impact) Empty() bool {
	return len(i.RulesAdded)+len(i.RulesRemoved)+len(i.RulesChanged)+len(i.FieldsAdded)+len(i.FieldsRemoved)+
		len(i.FieldsChanged)+len(i.LayoutChanged)+len(i.CasesAdded)+len(i.CasesRemoved)+len(i.CasesReview)+len(i.BaselineStale) == 0
}

func ruleKey(r natural.Rule) string {
	return r.Kind + " " + strings.ToUpper(strings.Join(strings.Fields(r.Text), " "))
}

// computeImpact compara el análisis y los casos anteriores con los nuevos.
func computeImpact(oldA, newA *natural.Analysis, oldCases, newCases []casegen.Case, baseline map[string]BaselineEntry) *Impact {
	im := &Impact{}

	// reglas: misma clase y mismo texto es la misma regla aunque se haya movido de línea
	oldKeys, newKeys := map[string]int{}, map[string]int{}
	for _, r := range oldA.Rules {
		oldKeys[ruleKey(r)]++
	}
	for _, r := range newA.Rules {
		newKeys[ruleKey(r)]++
	}
	var removed, added []natural.Rule
	for _, r := range oldA.Rules {
		if k := ruleKey(r); newKeys[k] > 0 {
			newKeys[k]--
		} else {
			removed = append(removed, r)
		}
	}
	for _, r := range newA.Rules {
		if k := ruleKey(r); oldKeys[k] > 0 {
			oldKeys[k]--
		} else {
			added = append(added, r)
		}
	}
	changedRules := map[string]bool{} // IDs viejos de reglas que ya no están igual
	addedByID := map[string]natural.Rule{}
	for _, r := range added {
		addedByID[r.ID] = r
	}
	for _, r := range removed {
		changedRules[r.ID] = true
		if n, ok := addedByID[r.ID]; ok { // misma posición, distinto texto: se modificó
			im.RulesChanged = append(im.RulesChanged, RuleChange{ID: r.ID, Line: n.Line, Before: r.Text, After: n.Text})
			delete(addedByID, r.ID)
			continue
		}
		im.RulesRemoved = append(im.RulesRemoved, RuleChange{ID: r.ID, Line: r.Line, Before: r.Text})
	}
	for _, r := range added {
		if _, ok := addedByID[r.ID]; ok {
			im.RulesAdded = append(im.RulesAdded, RuleChange{ID: r.ID, Line: r.Line, After: r.Text})
		}
	}

	// campos de entrada
	oldF, newF := map[string]string{}, map[string]string{}
	for _, f := range oldA.Fields {
		oldF[f.Field] = f.Format
	}
	for _, f := range newA.Fields {
		newF[f.Field] = f.Format
	}
	changedFields := map[string]bool{}
	for _, f := range oldA.Fields {
		nf, ok := newF[f.Field]
		switch {
		case !ok:
			im.FieldsRemoved = append(im.FieldsRemoved, f.Field)
			changedFields[f.Field] = true
		case nf != f.Format:
			im.FieldsChanged = append(im.FieldsChanged, fmt.Sprintf("%s: %s → %s", f.Field, f.Format, nf))
			changedFields[f.Field] = true
		}
	}
	for _, f := range newA.Fields {
		if _, ok := oldF[f.Field]; !ok {
			im.FieldsAdded = append(im.FieldsAdded, f.Field)
		}
	}
	oldWF := map[int]int{}
	for _, w := range oldA.WorkFilesIn {
		oldWF[w.Number] = w.Bytes
	}
	for _, w := range newA.WorkFilesIn {
		if b, ok := oldWF[w.Number]; ok && b != w.Bytes {
			im.LayoutChanged = append(im.LayoutChanged, fmt.Sprintf("work file %d: LRECL %d → %d", w.Number, b, w.Bytes))
		}
	}

	// casos generados: por título (los IDs se reasignan)
	oldTitles, newTitles := map[string]bool{}, map[string]bool{}
	for _, c := range oldCases {
		if c.Origin == "generado" {
			oldTitles[c.Title] = true
		}
	}
	for _, c := range newCases {
		if c.Origin == "generado" {
			newTitles[c.Title] = true
			if !oldTitles[c.Title] {
				im.CasesAdded = append(im.CasesAdded, c.ID+" "+c.Title)
			}
		}
	}
	for _, c := range oldCases {
		if c.Origin == "generado" && !newTitles[c.Title] {
			im.CasesRemoved = append(im.CasesRemoved, c.ID+" "+c.Title)
		}
	}

	// casos manuales o editados que dependen de algo que cambió
	for _, c := range newCases {
		if c.Origin == "generado" {
			continue
		}
		var why []string
		if c.RuleID != "" && changedRules[c.RuleID] {
			why = append(why, "la regla "+c.RuleID+" cambió")
		}
		for f := range usedFields(c) {
			if changedFields[f] {
				why = append(why, "el campo "+f+" cambió")
			}
		}
		if len(why) > 0 {
			im.CasesReview = append(im.CasesReview, fmt.Sprintf("%s %s (%s)", c.ID, c.Title, strings.Join(why, ", ")))
		}
	}

	// líneas base: el caso con ese ID ya no es el mismo (otro título u otras entradas)
	oldByID, newByID := map[string]casegen.Case{}, map[string]casegen.Case{}
	for _, c := range oldCases {
		oldByID[c.ID] = c
	}
	for _, c := range newCases {
		newByID[c.ID] = c
	}
	for id := range baseline {
		o, n := oldByID[id], newByID[id]
		if n.ID == "" {
			im.BaselineStale = append(im.BaselineStale, id+" (el caso ya no existe)")
		} else if o.Title != n.Title || inputsJSON(o) != inputsJSON(n) {
			im.BaselineStale = append(im.BaselineStale, fmt.Sprintf("%s (ahora: %s)", id, n.Title))
		} else if len(im.LayoutChanged) > 0 {
			im.BaselineStale = append(im.BaselineStale, id+" (cambió el registro de entrada)")
		}
	}
	slices.Sort(im.BaselineStale)
	return im
}

func usedFields(c casegen.Case) map[string]bool {
	out := map[string]bool{}
	for _, recs := range c.WorkFiles {
		for _, r := range recs {
			for k := range r {
				out[k] = true
			}
		}
	}
	for _, s := range c.Screens {
		for k := range s {
			out[k] = true
		}
	}
	for k := range c.Params {
		out[k] = true
	}
	return out
}

func inputsJSON(c casegen.Case) string {
	b, _ := json.Marshal([]any{c.WorkFiles, c.Screens, c.Params})
	return string(b)
}

// Impact devuelve el análisis de impacto de la última reimportación (nil si no hubo).
func (e *Engine) Impact(prog string) (*Impact, error) {
	var im Impact
	if err := e.Store.ReadJSON(prog, &im, "impacto.json"); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	return &im, nil
}
