package report

import (
	"fmt"
	"io"
	"slices"
	"strings"
	"time"

	"natural-testlab/internal/natural"
)

// AnalysisMarkdown escribe el análisis completo de un programa, sin corridas: qué hace, con qué
// se relaciona, la revisión del código y los campos de entrada sin validación completa. Sirve
// para revisar un programa antes de probarlo (o sin probarlo).
func AnalysisMarkdown(w io.Writer, a *natural.Analysis, generated time.Time) error {
	var b strings.Builder
	fmt.Fprintf(&b, "# Análisis de %s (%s)\n\n", a.Program, a.Kind)
	fmt.Fprintf(&b, "- **Tipo:** %s: %s\n", a.Kind, a.KindReason)
	fmt.Fprintf(&b, "- **Líneas:** %d · **reglas (decisiones):** %d · **campos de entrada:** %d\n", a.Lines, len(a.Rules), len(a.Fields))
	if a.Review != nil {
		fmt.Fprintf(&b, "- **Hallazgos de la revisión:** %s\n", countsLine(a.Review))
	}
	b.WriteString("\n")
	reviewSections(&b, a, 2)
	if len(a.Rules) > 0 {
		b.WriteString("## Reglas del programa\n\n| Regla | Línea | Sobre | Condición | Qué provoca |\n|---|---:|---|---|---|\n")
		for _, r := range a.Rules {
			eff := make([]string, 0, len(r.Effects))
			for _, e := range r.Effects {
				eff = append(eff, strings.TrimSpace(e))
			}
			fmt.Fprintf(&b, "| %s | %d | %s | `%s` | %s |\n", r.ID, r.Line, r.Source, strings.ReplaceAll(cell(r.Text), "`", "ˋ"), cell(strings.Join(eff, " · ")))
		}
		b.WriteString("\n")
	}
	if len(a.Warnings) > 0 {
		b.WriteString("## Advertencias del análisis\n\n")
		for _, w := range a.Warnings {
			fmt.Fprintf(&b, "- ⚠ %s\n", w)
		}
		b.WriteString("\n")
	}
	fmt.Fprintf(&b, "_Generado el %s por natural-testlab a partir del fuente: es un análisis estático; cada hallazgo indica la línea para revisarlo en el código._\n", generated.Format("02/01/2006 15:04:05"))
	_, err := io.WriteString(w, b.String())
	return err
}

func countsLine(r *natural.Review) string {
	total := 0
	var parts []string
	for _, s := range natural.Severities {
		total += r.Counts[s]
		if r.Counts[s] > 0 {
			parts = append(parts, fmt.Sprintf("%s %d", s, r.Counts[s]))
		}
	}
	if total == 0 {
		return "ninguno"
	}
	return fmt.Sprintf("%d (%s)", total, strings.Join(parts, " · "))
}

var sevLabel = map[string]string{
	natural.SevHigh: "🔴 alta",
	natural.SevMed:  "🟠 media",
	natural.SevLow:  "🟡 baja",
	natural.SevInfo: "⚪ info",
}

// reviewSections escribe "Qué hace el programa", "Relaciones", "Revisión del código" y "Campos de
// entrada sin validación completa" con títulos del nivel indicado.
func reviewSections(b *strings.Builder, a *natural.Analysis, level int) {
	h := strings.Repeat("#", level)
	r := a.Review
	if r == nil {
		return
	}
	fmt.Fprintf(b, "%s Qué hace el programa\n\n%s\n\n", h, r.Summary)
	if len(r.Comment) > 1 {
		b.WriteString("Comentario del fuente:\n\n")
		for _, c := range r.Comment {
			fmt.Fprintf(b, "> %s  \n", c)
		}
		b.WriteString("\n")
	}

	fmt.Fprintf(b, "%s Diagrama de contexto\n\n", h)
	b.WriteString(contextDiagram(a, nil, nil))

	fmt.Fprintf(b, "%s Relaciones\n\n", h)
	if len(r.Relations) == 0 {
		b.WriteString("_No usa data areas, subrutinas, otros objetos, archivos Adabas ni work files._\n\n")
	} else {
		b.WriteString("| Tipo | Objeto | Detalle | Líneas |\n|---|---|---|---|\n")
		for _, rel := range r.Relations {
			det := rel.Detail
			if rel.Note != "" {
				det = strings.TrimPrefix(det+" · ⚠ "+rel.Note, " · ")
			}
			fmt.Fprintf(b, "| %s | `%s` | %s | %s |\n", rel.Kind, rel.Name, cell(det), lines(rel.Lines))
		}
		b.WriteString("\n")
	}

	fmt.Fprintf(b, "%s Revisión del código\n\n", h)
	fmt.Fprintf(b, "Hallazgos: **%s**", countsLine(r))
	if r.Variables > 0 {
		fmt.Fprintf(b, " · %d variables revisadas", r.Variables)
	}
	b.WriteString(".\n\n")
	active, dismissed := activeFindings(r)
	if len(active) == 0 {
		b.WriteString("_No se encontraron variables sin uso, validaciones cruzadas, incongruencias ni código inalcanzable._\n\n")
	} else {
		var main, info []natural.Finding
		for _, f := range active {
			if f.Severity == natural.SevInfo {
				info = append(info, f)
			} else {
				main = append(main, f)
			}
		}
		findingsTable(b, main)
		if len(info) > 0 {
			fmt.Fprintf(b, "<details><summary>%d hallazgo(s) informativos</summary>\n\n", len(info))
			findingsTable(b, info)
			b.WriteString("</details>\n\n")
		}
		cats := map[string]int{}
		var order []string
		for _, f := range active {
			if cats[f.Category] == 0 {
				order = append(order, f.Category)
			}
			cats[f.Category]++
		}
		slices.SortStableFunc(order, func(x, y string) int { return cats[y] - cats[x] })
		var parts []string
		for _, c := range order {
			parts = append(parts, fmt.Sprintf("%s: %d", c, cats[c]))
		}
		fmt.Fprintf(b, "_Por categoría: %s._\n\n", strings.Join(parts, " · "))
	}
	if len(dismissed) > 0 {
		fmt.Fprintf(b, "<details><summary>%d hallazgo(s) descartados (no son un problema)</summary>\n\n| Hallazgo | Descartado por | Motivo |\n|---|---|---|\n", len(dismissed))
		for _, f := range dismissed {
			fmt.Fprintf(b, "| %s: %s | %s (%s) | %s |\n", f.Category, cell(f.Message), f.Dismissed.By, f.Dismissed.At.Format("02/01/2006"), cell(f.Dismissed.Reason))
		}
		b.WriteString("\n</details>\n\n")
	}

	var weak []natural.FieldCheck
	for _, f := range a.Fields {
		if !f.Checked || f.Risk != "" || (f.Numeric || f.Date) && !f.Shape {
			weak = append(weak, f)
		}
	}
	fmt.Fprintf(b, "%s Campos de entrada sin validación completa\n\n", h)
	if len(weak) == 0 {
		if len(a.Fields) == 0 {
			b.WriteString("_El programa no recibe campos de entrada (work files, pantalla o parámetros)._\n\n")
		} else {
			fmt.Fprintf(b, "_Los %d campos de entrada se validan en valor y formato._\n\n", len(a.Fields))
		}
		return
	}
	fmt.Fprintf(b, "%d de %d campos de entrada no se validan del todo. Los marcados con riesgo pueden cancelar el programa o llegar mal a la base; el testlab genera casos de robustez para ellos.\n\n", len(weak), len(a.Fields))
	b.WriteString("| Campo | Formato | Viene de | Valida el valor | Valida el formato | Uso | Riesgo |\n|---|---|---|---|---|---|---|\n")
	for _, f := range weak {
		val := "no"
		if f.Checked {
			val = "sí (" + strings.Join(f.Rules, ", ") + ")"
		}
		shape := "no"
		if f.Shape {
			shape = "sí"
		}
		var use []string
		if len(f.Calc) > 0 {
			use = append(use, "cuentas (l. "+joinInts(f.Calc)+")")
		}
		if f.Key {
			use = append(use, "clave Adabas")
		}
		if f.Unused {
			use = append(use, "no lo usa")
		}
		risk := f.Risk
		if risk == "" {
			risk = "—"
		}
		fmt.Fprintf(b, "| `%s` | %s | %s | %s | %s | %s | %s |\n", f.Field, f.Format, cell(f.Origin), val, shape, cell(strings.Join(use, ", ")), cell(risk))
	}
	b.WriteString("\n")
}

// activeFindings separa los hallazgos vigentes de los que alguien descartó.
func activeFindings(r *natural.Review) (active, dismissed []natural.Finding) {
	for _, f := range r.Findings {
		if f.Dismissed != nil {
			dismissed = append(dismissed, f)
		} else {
			active = append(active, f)
		}
	}
	return active, dismissed
}

func findingsTable(b *strings.Builder, fs []natural.Finding) {
	b.WriteString("| Severidad | Línea | Categoría | Campo | Hallazgo | Sugerencia |\n|---|---:|---|---|---|---|\n")
	for _, f := range fs {
		line := "—"
		if f.Line > 0 {
			line = fmt.Sprint(f.Line)
		}
		field := ""
		if f.Field != "" {
			field = "`" + f.Field + "`"
		}
		fmt.Fprintf(b, "| %s | %s | %s | %s | %s | %s |\n", sevLabel[f.Severity], line, f.Category, field, cell(f.Message), cell(f.Hint))
	}
	b.WriteString("\n")
}

func lines(ls []int) string {
	if len(ls) == 0 {
		return "—"
	}
	if len(ls) > 8 {
		return joinInts(ls[:8]) + fmt.Sprintf(" y %d más", len(ls)-8)
	}
	return joinInts(ls)
}

func joinInts(n []int) string {
	s := make([]string, len(n))
	for i, v := range n {
		s[i] = fmt.Sprint(v)
	}
	return strings.Join(s, ", ")
}
