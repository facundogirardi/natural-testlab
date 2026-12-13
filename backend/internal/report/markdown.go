package report

import (
	"fmt"
	"io"
	"sort"
	"strconv"
	"strings"

	"natural-testlab/internal/compare"
	"natural-testlab/internal/engine"
)

// maxRowsMD es la cantidad de registros por archivo que se muestran en el reporte Markdown.
const maxRowsMD = 50

// Markdown escribe el reporte de una corrida en Markdown (se lee en el repositorio, en un PR o
// en cualquier visor, y se puede versionar junto a la evidencia de la prueba).
func Markdown(w io.Writer, e *engine.Engine, prog, runID string) error {
	return markdown(w, e, prog, runID, "", nil)
}

// MarkdownWithEvidence es el reporte con links a la evidencia (ver Evidence), que está en la
// carpeta base relativa al reporte ("" = la misma carpeta).
func MarkdownWithEvidence(w io.Writer, e *engine.Engine, prog, runID, base string, files []EvidenceFile) error {
	return markdown(w, e, prog, runID, base, evidenceLinks(files))
}

func markdown(w io.Writer, e *engine.Engine, prog, runID, base string, links map[string][2]string) error {
	linkFor := func(caseID, sub string) func(string) string {
		return func(dd string) string {
			l, ok := links[caseID+"/"+sub+"/"+dd]
			if !ok {
				return ""
			}
			var s []string
			if l[0] != "" {
				s = append(s, fmt.Sprintf("[archivo](%s)", mdPath(base, l[0])))
			}
			if l[1] != "" {
				s = append(s, fmt.Sprintf("[CSV](%s)", mdPath(base, l[1])))
			}
			return " · " + strings.Join(s, " · ")
		}
	}
	v, err := build(e, prog, runID)
	if err != nil {
		return err
	}
	var b strings.Builder
	p, run, a := v.Program, v.Run, v.Program.Analysis
	fmt.Fprintf(&b, "# Prueba %s (%s)\n\n", p.Name, a.Kind)
	fmt.Fprintf(&b, "- **Corrida:** `%s` · %s\n", run.ID, run.Started.Format("02/01/2006 15:04:05"))
	env := run.Mode
	if run.CodePage != "" {
		env += ", " + run.CodePage
	}
	fmt.Fprintf(&b, "- **Entorno:** %s (%s)\n", run.Runner, env)
	switch run.Adabas {
	case "simulado":
		b.WriteString("- **Adabas:** simulado (parámetro de la corrida): los STORE/UPDATE/DELETE no grabaron\n")
	case "real":
		b.WriteString("- **Adabas:** ⚠ **REAL** (parámetro de la corrida): los STORE/UPDATE/DELETE grabaron en la base\n")
	}
	if links != nil {
		dir := base
		if dir == "" {
			dir = "."
		}
		fmt.Fprintf(&b, "- **Evidencia:** [%s/](%s/): por caso, las entradas y las salidas tal como las grabó el programa, y cada work file en CSV\n", dir, mdPath(dir, ""))
	}
	fmt.Fprintf(&b, "- **Fuente (SHA-256):** `%s`\n\n", run.SourceHash)

	s := run.Summary
	b.WriteString("| Casos | ✔ Pasaron | ✖ Fallaron | ✖ Error | ● Nuevos | – Omitidos |\n|---:|---:|---:|---:|---:|---:|\n")
	fmt.Fprintf(&b, "| %d | %d | %d | %d | %d | %d |\n\n", s.Total, s.Passed, s.Failed, s.Errors, s.New, s.Skipped)

	if a.Review != nil {
		fmt.Fprintf(&b, "> **Qué hace el programa:** %s\n\n", a.Review.Summary)
	}

	b.WriteString("## Qué se analizó\n\n")
	fmt.Fprintf(&b, "- **Tipo:** %s: %s\n", a.Kind, a.KindReason)
	for _, wf := range a.WorkFilesIn {
		fmt.Fprintf(&b, "- **Entrada:** work file %d (LRECL %d): %s\n", wf.Number, wf.Bytes, strings.Join(wf.Fields, ", "))
	}
	for _, sc := range a.Screens {
		m := ""
		if sc.Map != "" {
			m = "mapa " + sc.Map + ": "
		}
		fmt.Fprintf(&b, "- **Pantalla:** %s%s\n", m, strings.Join(sc.Fields, ", "))
	}
	seen := map[int]bool{}
	for _, wf := range a.WorkFilesOut {
		if !seen[wf.Number] {
			seen[wf.Number] = true
			fmt.Fprintf(&b, "- **Salida:** work file %d (LRECL %d)\n", wf.Number, wf.Bytes)
		}
	}
	for _, r := range a.Reports {
		fmt.Fprintf(&b, "- **Reporte:** %d\n", r.Number)
	}
	for _, d := range a.Adabas {
		desc := ""
		if d.Descriptor != "" {
			desc = " por " + d.Descriptor
		}
		fmt.Fprintf(&b, "- **Adabas:** %s %s%s (línea %d)\n", d.Statement, d.DDM, desc, d.Line)
	}
	fmt.Fprintf(&b, "- **Reglas encontradas:** %d\n", len(a.Rules))
	if a.Review != nil {
		fmt.Fprintf(&b, "- **Hallazgos de la revisión del código:** %s ([ver](#revisión-del-código))\n", countsLine(a.Review))
	}
	if len(a.Warnings) > 0 {
		b.WriteString("\n**Advertencias:**\n\n")
		for _, w := range a.Warnings {
			fmt.Fprintf(&b, "- ⚠ %s\n", w)
		}
	}

	if a.Review != nil {
		b.WriteString("\n## Análisis del programa\n\n")
		b.WriteString("Además de las pruebas, el testlab revisa el fuente: con qué se relaciona, variables sin uso o sin valor, validaciones que se contradicen o repiten, incongruencias de formato, código que no se ejecuta y riesgos con Adabas.\n\n")
		var rb strings.Builder
		reviewSections(&rb, a, 3)
		// el resumen ya está arriba: se saltea la primera sección
		s := rb.String()
		if i := strings.Index(s, "### Relaciones"); i >= 0 {
			s = s[i:]
		}
		b.WriteString(s)
	}

	cv := v.Coverage
	b.WriteString("\n## Cobertura\n\n")
	fmt.Fprintf(&b, "- **Total:** %d%% (reglas con caso listo + campos de entrada validados o probados con datos inválidos)\n", cv.Percent)
	fmt.Fprintf(&b, "- **Reglas:** %d de %d con al menos un caso listo para correr", cv.RulesCovered, cv.Rules)
	if cv.RunRulesTotal > 0 {
		fmt.Fprintf(&b, "; %d ejercitadas en esta corrida", cv.RunRules)
	}
	b.WriteString("\n")
	if len(cv.RulesPending) > 0 {
		fmt.Fprintf(&b, "- **Reglas con casos por completar:** %s\n", strings.Join(cv.RulesPending, ", "))
	}
	if len(cv.RulesUncovered) > 0 {
		fmt.Fprintf(&b, "- **Reglas sin casos:** %s\n", strings.Join(cv.RulesUncovered, ", "))
	}
	if len(cv.RulesInternal) > 0 {
		fmt.Fprintf(&b, "- **Reglas internas** (dependen de datos que calcula el programa: acumulados, marcas, CALLNAT, variables de sistema; se verifican con la corrida): %s\n", strings.Join(cv.RulesInternal, ", "))
		fmt.Fprintf(&b, "- **Cobertura de lo que se controla desde la entrada:** %d%%\n", cv.PercentInput)
	}
	fmt.Fprintf(&b, "- **Campos de entrada:** %d, %d sin riesgo (validados o que el programa solo copia)\n", cv.Fields, cv.FieldsSafe)
	if len(cv.FieldsUntested) > 0 {
		fmt.Fprintf(&b, "- **Campos sin validar y sin caso de robustez:** %s\n", strings.Join(cv.FieldsUntested, ", "))
	}
	measured(&b, run.Coverage)
	if risk := a.Unvalidated(); len(risk) > 0 && a.Review == nil { // con revisión, la tabla está en «Análisis del programa»
		b.WriteString("\n**Campos que el programa no valida** (se prueban con casos de robustez):\n\n| Campo | Formato | Origen | Riesgo |\n|---|---|---|---|\n")
		for _, f := range risk {
			fmt.Fprintf(&b, "| `%s` | %s | %s | %s |\n", f.Field, f.Format, cell(f.Origin), cell(f.Risk))
		}
	}

	b.WriteString("\n## Resumen de casos\n\n| Caso | Qué prueba | Resultado | RC | Verificaciones |\n|---|---|---|---|---|\n")
	for _, c := range v.Cases {
		r := c.Result
		rc := "—"
		if r.Status != engine.Skipped {
			rc = fmt.Sprint(r.RC)
			if r.Abend != "" {
				rc += " " + r.Abend
			}
		}
		ok := 0
		for _, ch := range r.Checks {
			if ch.OK {
				ok++
			}
		}
		title := r.Title
		if r.Adabas == "real" {
			title += " · **graba en Adabas**"
		}
		fmt.Fprintf(&b, "| [%s](#%s) | %s | %s %s | %s | %d/%d |\n", r.CaseID, strings.ToLower(r.CaseID), cell(title), icon(r.Status), r.Status, rc, ok, len(r.Checks))
	}

	b.WriteString("\n## Detalle por caso\n")
	for _, c := range v.Cases {
		r := c.Result
		fmt.Fprintf(&b, "\n### %s\n\n**%s** · %s %s", r.CaseID, r.Title, icon(r.Status), r.Status)
		if r.Baseline != "" {
			fmt.Fprintf(&b, " · comparado con la línea base de la corrida `%s`", r.Baseline)
		}
		b.WriteString("\n\n")
		if c.Case.Purpose != "" {
			fmt.Fprintf(&b, "**Qué prueba:** %s\n\n", c.Case.Purpose)
		}
		switch r.Adabas {
		case "simulado":
			b.WriteString("**Adabas:** simulado. Los STORE/UPDATE/DELETE no se grabaron; lo que se habría grabado está en la salida «Adabas SIMULADO».\n\n")
		case "real":
			fmt.Fprintf(&b, "> **⚠ Este caso GRABÓ en Adabas de verdad.** Motivo: %s\n\n", c.Case.AdabasReason)
		}
		list(&b, "Precondiciones", c.Case.Preconditions)
		if r.Error != "" {
			fmt.Fprintf(&b, "> **✖ %s**\n\n", r.Error)
		}
		list(&b, "A verificar por el usuario", c.Case.Expect.Notes)
		if c.Files != nil {
			b.WriteString("#### Entradas\n\n")
			outputs(&b, c.Files.Inputs, "Vacíos", linkFor(r.CaseID, "entradas"))
			b.WriteString("#### Salidas\n\n")
			outputs(&b, c.Files.Outputs, "Sin registros", linkFor(r.CaseID, "salidas"))
		}
		if len(r.Checks) > 0 {
			b.WriteString("#### Verificaciones\n\n")
			for _, ch := range r.Checks {
				mark := "✔"
				if !ch.OK {
					mark = "✖"
				}
				fmt.Fprintf(&b, "- %s %s", mark, ch.What)
				if !ch.OK && ch.Detail != "" {
					fmt.Fprintf(&b, " (%s)", ch.Detail)
				}
				b.WriteString("\n")
			}
			b.WriteString("\n")
		}
		if len(r.Diffs) > 0 {
			b.WriteString("#### Comparación con la línea base\n\n")
			for _, d := range r.Diffs {
				diff(&b, d)
			}
		}
	}

	b.WriteString("\n")
	fmt.Fprintf(&b, "_Generado el %s por natural-testlab. Las entradas, las salidas y el log de cada caso están en el paquete ZIP de la corrida._\n",
		v.Generated.Format("02/01/2006 15:04:05"))
	_, err = io.WriteString(w, b.String())
	return err
}

// measured escribe la cobertura medida con las sondas de la copia instrumentada.
func measured(b *strings.Builder, m *engine.MeasuredCoverage) {
	if m == nil {
		return
	}
	b.WriteString("\n### Cobertura medida (lo que ejecutó el programa)\n\n")
	if m.Cases == 0 {
		b.WriteString("- **Sin medir:** ningún caso devolvió el work file de las sondas; la corrida no usó la copia instrumentada (o el entorno no la ejecuta). El porcentaje de arriba es el estimado a partir del fuente.\n")
		return
	}
	fmt.Fprintf(b, "- **Reglas ejecutadas:** %d de %d con sonda (**%d%%**), %d%% de todas las reglas · medido en %d caso(s)\n",
		len(m.Executed), m.Probed, m.Percent, m.PercentAll, m.Cases)
	if len(m.NotExecuted) > 0 {
		fmt.Fprintf(b, "- **Reglas que ningún caso ejecutó:** %s\n", strings.Join(m.NotExecuted, ", "))
	}
	if len(m.Unmeasurable) > 0 {
		ids := make([]string, 0, len(m.Unmeasurable))
		for id := range m.Unmeasurable {
			ids = append(ids, id)
		}
		sort.Slice(ids, func(i, j int) bool { return ruleNum(ids[i]) < ruleNum(ids[j]) })
		b.WriteString("- **Reglas sin sonda** (no se pudo medir sin cambiar el programa):\n")
		for _, id := range ids {
			fmt.Fprintf(b, "  - %s: %s\n", id, m.Unmeasurable[id])
		}
	}
}

func ruleNum(id string) int {
	n, _ := strconv.Atoi(strings.TrimPrefix(id, "R"))
	return n
}

func icon(s string) string {
	return map[string]string{engine.Passed: "✔", engine.Failed: "✖", engine.New: "●", engine.Error: "✖", engine.Skipped: "–"}[s]
}

func list(b *strings.Builder, title string, items []string) {
	if len(items) == 0 {
		return
	}
	fmt.Fprintf(b, "**%s:**\n\n", title)
	for _, it := range items {
		fmt.Fprintf(b, "- %s\n", it)
	}
	b.WriteString("\n")
}

func outputs(b *strings.Builder, outs []compare.Output, empty string, link func(dd string) string) {
	n := 0
	var vacios []string
	for _, o := range outs {
		if o.Kind == "log" {
			continue
		}
		n++
		if strings.HasSuffix(o.DD, "-SIMULADO") {
			b.WriteString("<details><summary>Fuente que se ejecutó: copia con Adabas simulado (STORE/UPDATE/DELETE comentados con *NTL)</summary>\n\n")
			fence(b, o.Text)
			b.WriteString("</details>\n\n")
			continue
		}
		if o.Kind == "workfile" && len(o.Rows) == 0 && o.Error == "" {
			vacios = append(vacios, o.DD)
			continue
		}
		fmt.Fprintf(b, "**%s** (%s): %d registro(s)", o.What, o.DD, o.Records())
		b.WriteString(link(o.DD))
		if o.Error != "" {
			fmt.Fprintf(b, " · %s", o.Error)
		}
		b.WriteString("\n\n")
		if o.Kind != "workfile" {
			fence(b, o.Text)
			continue
		}
		table(b, append([]string{"#"}, o.Columns...), o.Rows, true)
		if len(o.Rows) > maxRowsMD {
			fmt.Fprintf(b, "_… y %d registros más (ver el paquete ZIP)._\n\n", len(o.Rows)-maxRowsMD)
		}
	}
	if len(vacios) > 0 {
		fmt.Fprintf(b, "_%s: %s_\n\n", empty, strings.Join(vacios, ", "))
	}
	if n == 0 {
		b.WriteString("_Sin archivos._\n\n")
	}
}

func table(b *strings.Builder, head []string, rows [][]string, number bool) {
	b.WriteString("|")
	for _, h := range head {
		b.WriteString(" " + cell(h) + " |")
	}
	b.WriteString("\n|" + strings.Repeat("---|", len(head)) + "\n")
	for i, r := range rows {
		if i == maxRowsMD {
			break
		}
		b.WriteString("|")
		if number {
			fmt.Fprintf(b, " %d |", i+1)
		}
		for _, c := range r {
			b.WriteString(" " + code(c) + " |")
		}
		b.WriteString("\n")
	}
	b.WriteString("\n")
}

func diff(b *strings.Builder, d compare.FileDiff) {
	switch {
	case d.Equal:
		fmt.Fprintf(b, "- ✔ %s: igual (%d registros)\n\n", d.What, d.Records)
		return
	case d.Missing == "linea-base":
		fmt.Fprintf(b, "- ✖ %s: salida nueva, no estaba en la línea base\n\n", d.What)
		return
	case d.Missing == "corrida":
		fmt.Fprintf(b, "- ✖ %s: estaba en la línea base y ahora no se generó\n\n", d.What)
		return
	}
	fmt.Fprintf(b, "- ✖ %s: distinto (línea base %d registros, ahora %d)\n\n", d.What, d.BaseRecords, d.Records)
	if len(d.Fields) > 0 {
		b.WriteString("| Registro | Campo | Línea base | Ahora |\n|---|---|---|---|\n")
		for _, f := range d.Fields {
			fmt.Fprintf(b, "| %d | %s | %s | %s |\n", f.Record, cell(f.Field), code(f.Before), code(f.After))
		}
		b.WriteString("\n")
	}
	if len(d.Lines) > 0 {
		var t strings.Builder
		for _, l := range d.Lines {
			fmt.Fprintf(&t, "%s %s\n", l.Op, l.Text)
		}
		b.WriteString("```diff\n" + strings.ReplaceAll(t.String(), "```", "ˋˋˋ") + "```\n\n")
	}
	if d.Truncated {
		b.WriteString("_Hay más diferencias (se muestran las primeras 200)._\n\n")
	}
}

// cell escapa el texto para una celda de tabla.
func cell(s string) string {
	return strings.NewReplacer("|", `\|`, "\r", "", "\n", " ").Replace(s)
}

// code muestra un valor de archivo tal cual (en código, con los blancos visibles) o "(blanco)".
func code(s string) string {
	if strings.TrimSpace(s) == "" {
		return "_(blanco)_"
	}
	s = strings.NewReplacer("|", `\|`, "\r", "", "\n", " ", "`", "ˋ").Replace(s)
	return "`" + s + "`"
}

func fence(b *strings.Builder, text string) {
	f := "```"
	for strings.Contains(text, f) {
		f += "`"
	}
	b.WriteString(f + "\n" + strings.TrimRight(text, "\n") + "\n" + f + "\n\n")
}

// mdPath arma un link relativo (con espacios escapados).
func mdPath(base, p string) string {
	if base != "" && p != "" {
		p = base + "/" + p
	} else if base != "" {
		p = base
	}
	return strings.ReplaceAll(strings.TrimSuffix(p, "/"), " ", "%20")
}
