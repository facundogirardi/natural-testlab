// Package compare compara las salidas de una corrida con la línea base aprobada y verifica lo
// esperado de cada caso.
package compare

import (
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
)

// Output es una salida ya decodificada: un work file (filas y columnas) o un texto (reporte).
type Output struct {
	DD      string     `json:"dd"`
	What    string     `json:"que"`
	Kind    string     `json:"tipo"` // workfile | reporte | log
	Columns []string   `json:"columnas,omitempty"`
	Rows    [][]string `json:"filas,omitempty"`
	Text    string     `json:"texto,omitempty"`
	Error   string     `json:"error,omitempty"`
}

// Records devuelve la cantidad de registros (o líneas).
func (o Output) Records() int {
	if o.Kind == "workfile" {
		return len(o.Rows)
	}
	if o.Text == "" {
		return 0
	}
	return strings.Count(strings.TrimRight(o.Text, "\n"), "\n") + 1
}

// FieldChange es un campo distinto en un registro.
type FieldChange struct {
	Record int    `json:"registro"`
	Field  string `json:"campo"`
	Before string `json:"antes"`
	After  string `json:"despues"`
}

// LineChange es una línea distinta en un reporte.
type LineChange struct {
	Op   string `json:"op"` // - (solo en la línea base) | + (solo en esta corrida)
	Line int    `json:"linea"`
	Text string `json:"texto"`
}

// FileDiff es la comparación de una salida con la de la línea base.
type FileDiff struct {
	DD          string        `json:"dd"`
	What        string        `json:"que"`
	Equal       bool          `json:"igual"`
	Missing     string        `json:"falta,omitempty"` // "linea-base" | "corrida"
	BaseRecords int           `json:"registros_linea_base"`
	Records     int           `json:"registros"`
	Fields      []FieldChange `json:"campos,omitempty"`
	Lines       []LineChange  `json:"lineas,omitempty"`
	Truncated   bool          `json:"recortado,omitempty"`
}

const maxChanges = 200

// Files compara las salidas (por DD) con las de la línea base.
func Files(base, cur []Output, masks []*regexp.Regexp) []FileDiff {
	byDD := map[string]Output{}
	for _, o := range base {
		byDD[o.DD] = o
	}
	seen := map[string]bool{}
	var out []FileDiff
	for _, c := range cur {
		if c.Kind == "log" {
			continue
		}
		seen[c.DD] = true
		b, ok := byDD[c.DD]
		if !ok {
			out = append(out, FileDiff{DD: c.DD, What: c.What, Missing: "linea-base", Records: c.Records()})
			continue
		}
		if c.Kind == "workfile" {
			out = append(out, workFile(b, c))
		} else {
			out = append(out, text(b, c, masks))
		}
	}
	for _, b := range base {
		if b.Kind != "log" && !seen[b.DD] {
			out = append(out, FileDiff{DD: b.DD, What: b.What, Missing: "corrida", BaseRecords: b.Records()})
		}
	}
	return out
}

func workFile(b, c Output) FileDiff {
	d := FileDiff{DD: c.DD, What: c.What, BaseRecords: len(b.Rows), Records: len(c.Rows)}
	n := max(len(b.Rows), len(c.Rows))
	for i := 0; i < n; i++ {
		var rb, rc []string
		if i < len(b.Rows) {
			rb = b.Rows[i]
		}
		if i < len(c.Rows) {
			rc = c.Rows[i]
		}
		for j, col := range c.Columns {
			vb, vc := cell(rb, j), cell(rc, j)
			if rb == nil {
				vb = "(no existe)"
			}
			if rc == nil {
				vc = "(no existe)"
			}
			if vb != vc {
				if len(d.Fields) >= maxChanges {
					d.Truncated = true
					break
				}
				d.Fields = append(d.Fields, FieldChange{Record: i + 1, Field: col, Before: vb, After: vc})
			}
		}
	}
	d.Equal = len(d.Fields) == 0 && !d.Truncated
	return d
}

func cell(row []string, i int) string {
	if i < len(row) {
		return row[i]
	}
	return ""
}

// Mask reemplaza lo variable (fechas, horas, páginas) para comparar reportes.
func Mask(s string, masks []*regexp.Regexp) string {
	for _, m := range masks {
		s = m.ReplaceAllString(s, "«»")
	}
	return s
}

// CompileMasks compila las máscaras de la configuración.
func CompileMasks(exprs []string) ([]*regexp.Regexp, error) {
	var out []*regexp.Regexp
	for _, e := range exprs {
		re, err := regexp.Compile(e)
		if err != nil {
			return nil, fmt.Errorf("máscara %q inválida: %w", e, err)
		}
		out = append(out, re)
	}
	return out, nil
}

// text compara reportes línea por línea (LCS), ignorando lo enmascarado y los blancos finales.
func text(b, c Output, masks []*regexp.Regexp) FileDiff {
	d := FileDiff{DD: c.DD, What: c.What, BaseRecords: b.Records(), Records: c.Records()}
	la := lines(b.Text, masks)
	lb := lines(c.Text, masks)
	orig := strings.Split(strings.TrimRight(strings.ReplaceAll(c.Text, "\r\n", "\n"), "\n"), "\n")
	origBase := strings.Split(strings.TrimRight(strings.ReplaceAll(b.Text, "\r\n", "\n"), "\n"), "\n")
	if len(la)*len(lb) > 4_000_000 { // demasiado grande para LCS: posicional
		for i := 0; i < max(len(la), len(lb)) && len(d.Lines) < maxChanges; i++ {
			if i >= len(la) || i >= len(lb) || la[i] != lb[i] {
				if i < len(la) {
					d.Lines = append(d.Lines, LineChange{"-", i + 1, origBase[i]})
				}
				if i < len(lb) {
					d.Lines = append(d.Lines, LineChange{"+", i + 1, orig[i]})
				}
			}
		}
		d.Equal = len(d.Lines) == 0
		return d
	}
	// LCS clásico
	n, m := len(la), len(lb)
	dp := make([][]int32, n+1)
	for i := range dp {
		dp[i] = make([]int32, m+1)
	}
	for i := n - 1; i >= 0; i-- {
		for j := m - 1; j >= 0; j-- {
			if la[i] == lb[j] {
				dp[i][j] = dp[i+1][j+1] + 1
			} else {
				dp[i][j] = max(dp[i+1][j], dp[i][j+1])
			}
		}
	}
	i, j := 0, 0
	for i < n || j < m {
		if len(d.Lines) >= maxChanges {
			d.Truncated = true
			break
		}
		switch {
		case i < n && j < m && la[i] == lb[j]:
			i++
			j++
		case j < m && (i >= n || dp[i][j+1] >= dp[i+1][j]):
			d.Lines = append(d.Lines, LineChange{"+", j + 1, orig[j]})
			j++
		default:
			d.Lines = append(d.Lines, LineChange{"-", i + 1, origBase[i]})
			i++
		}
	}
	d.Equal = len(d.Lines) == 0 && !d.Truncated
	return d
}

func lines(s string, masks []*regexp.Regexp) []string {
	s = strings.TrimRight(strings.ReplaceAll(s, "\r\n", "\n"), "\n")
	if s == "" {
		return nil
	}
	ls := strings.Split(s, "\n")
	for i, l := range ls {
		ls[i] = strings.TrimRight(Mask(l, masks), " ")
	}
	return ls
}

// Check es una verificación de lo esperado.
type Check struct {
	What   string `json:"que"`
	OK     bool   `json:"ok"`
	Detail string `json:"detalle,omitempty"`
}

// Expectations son las verificaciones derivadas del fuente (ver casegen.Expect).
type Expectations struct {
	RC         *int
	Abend      string
	Texts      []string
	NotTexts   []string
	MinRecords map[int]int
	Records    map[int]int // cantidad exacta
}

// Verify aplica las verificaciones a las salidas.
func Verify(e Expectations, rc int, abend string, outs []Output) []Check {
	var checks []Check
	all := allText(outs)
	if abend != "" {
		checks = append(checks, Check{What: "Terminó sin abend", OK: false, Detail: "abend " + abend})
	}
	if e.RC != nil {
		checks = append(checks, Check{What: fmt.Sprintf("RC = %d", *e.RC), OK: abend == "" && rc == *e.RC, Detail: fmt.Sprintf("RC obtenido: %d", rc)})
	}
	for _, t := range e.Texts {
		ok := strings.Contains(all, strings.ToUpper(t))
		c := Check{What: fmt.Sprintf("Aparece %q", t), OK: ok}
		if !ok {
			c.Detail = "no está en ninguna salida"
		}
		checks = append(checks, c)
	}
	for _, t := range e.NotTexts {
		ok := !strings.Contains(all, strings.ToUpper(t))
		c := Check{What: fmt.Sprintf("No aparece %q", t), OK: ok}
		if !ok {
			c.Detail = "apareció en una salida"
		}
		checks = append(checks, c)
	}
	count := func(n int) int {
		dd := fmt.Sprintf("CMWKF%02d", n)
		for _, o := range outs {
			if o.DD == dd {
				return o.Records()
			}
		}
		return 0
	}
	for _, n := range slices.Sorted(maps.Keys(e.MinRecords)) {
		min, got := e.MinRecords[n], count(n)
		checks = append(checks, Check{What: fmt.Sprintf("El work file %d tiene al menos %d registro(s)", n, min), OK: got >= min, Detail: fmt.Sprintf("tiene %d", got)})
	}
	for _, n := range slices.Sorted(maps.Keys(e.Records)) {
		want, got := e.Records[n], count(n)
		checks = append(checks, Check{What: fmt.Sprintf("El work file %d tiene %d registro(s)", n, want), OK: got == want, Detail: fmt.Sprintf("tiene %d", got)})
	}
	return checks
}

func allText(outs []Output) string {
	var b strings.Builder
	for _, o := range outs {
		if o.Kind == "log" {
			continue
		}
		b.WriteString(o.Text)
		b.WriteByte('\n')
		for _, r := range o.Rows {
			b.WriteString(strings.Join(r, " "))
			b.WriteByte('\n')
		}
	}
	return strings.ToUpper(b.String())
}
