package natural

import (
	"fmt"
	"regexp"
	"strings"
)

// CaptureLRECL es el largo de los registros del work file de captura.
const CaptureLRECL = 250

// CaptureColumns son las columnas de cada registro capturado: una fila por campo de la vista.
var CaptureColumns = []string{"operación", "nro", "vista", "campo", "valor"}

// Simulate devuelve una copia del fuente en la que cada STORE, UPDATE y DELETE se reemplaza por
// la escritura de lo que se habría grabado en el work file wf, de modo que la prueba no toca
// Adabas. Cada campo de la vista va en un registro "OPERACION;NRO;VISTA;CAMPO;VALOR" (alfa de
// CaptureLRECL). Las sentencias originales quedan comentadas con "*NTL ". Si el programa no graba,
// devuelve el fuente sin cambios y ok=false.
func Simulate(src string, a *Analysis, wf int) (out string, ok bool, err error) {
	writes := a.Writes()
	if len(writes) == 0 {
		return src, false, nil
	}
	for _, w := range a.WorkFilesIn {
		if w.Number == wf {
			return "", false, fmt.Errorf("el programa ya usa el work file %d: configurá otro en adabas.work_file_simulacion", wf)
		}
	}
	for _, w := range a.WorkFilesOut {
		if w.Number == wf {
			return "", false, fmt.Errorf("el programa ya usa el work file %d: configurá otro en adabas.work_file_simulacion", wf)
		}
	}
	eol := "\n"
	if strings.Contains(src, "\r\n") {
		eol = "\r\n"
	}
	lines := strings.Split(strings.ReplaceAll(src, "\r\n", "\n"), "\n")
	numbered := false
	for _, l := range lines {
		if strings.TrimSpace(l) != "" && !strings.HasPrefix(l, "*") {
			numbered = seqNumRe.MatchString(l)
			break
		}
	}
	if numbered { // fuente con numeración de líneas: se quita, el catalogador la vuelve a poner
		for i, l := range lines {
			if seqNumRe.MatchString(l) {
				lines[i] = l[5:]
			}
		}
	}

	endDefine, lastInlineLocal := -1, false
	for i, l := range lines {
		up := strings.ToUpper(strings.TrimSpace(stripComment(l)))
		switch {
		case up == "END-DEFINE":
			endDefine = i
		case endDefine < 0 && (up == "LOCAL" || up == "DEFINE DATA LOCAL"):
			lastInlineLocal = true
		case endDefine < 0 && (strings.HasPrefix(up, "LOCAL USING") || strings.HasPrefix(up, "DEFINE DATA") ||
			strings.HasPrefix(up, "PARAMETER") || strings.HasPrefix(up, "GLOBAL") || strings.HasPrefix(up, "INDEPENDENT")):
			lastInlineLocal = false
		}
		if endDefine >= 0 {
			break
		}
	}
	if endDefine < 0 {
		return "", false, fmt.Errorf("el programa no tiene DEFINE DATA (modo reporte): no se puede simular Adabas; corré el caso con escritura real o pasalo a modo estructurado")
	}

	replace := map[int][]string{} // índice de la primera línea → bloque nuevo
	skip := map[int]bool{}
	for _, w := range writes {
		first, last := w.Line-1, max(w.LastLine, w.Line)-1
		if first < 0 || last >= len(lines) {
			return "", false, fmt.Errorf("línea %d fuera del fuente", w.Line)
		}
		toks := tokenize(upperCode(stripComment(lines[first])))
		if len(toks) > 1 && labelRe.MatchString(toks[0]) {
			toks = toks[1:]
		}
		if len(toks) == 0 || toks[0] != w.Statement {
			return "", false, fmt.Errorf("línea %d: el %s comparte la línea con otra sentencia; pasalo a una línea propia para poder simularlo", w.Line, w.Statement)
		}
		if w.View == "" {
			return "", false, fmt.Errorf("línea %d: no se pudo saber sobre qué vista hace el %s", w.Line, w.Statement)
		}
		view := a.Data.Lookup(w.View)
		if view == nil {
			return "", false, fmt.Errorf("línea %d: la vista %s no está en el DEFINE DATA", w.Line, w.View)
		}
		indent := lines[first][:len(lines[first])-len(strings.TrimLeft(lines[first], " \t"))]
		block := []string{}
		for i := first; i <= last; i++ {
			block = append(block, "*NTL "+lines[i])
			skip[i] = true
		}
		block = append(block,
			fmt.Sprintf("%s/* NTL: %s de %s SIMULADO (no graba en Adabas)", indent, w.Statement, w.View),
			indent+"ADD 1 TO #NTL-OPN")
		for _, f := range viewFields(view) {
			block = append(block,
				fmt.Sprintf("%sCOMPRESS NUMERIC '%s' #NTL-OPN '%s' '%s'", indent, w.Statement, w.View, f.label),
				fmt.Sprintf("%s  %s INTO #NTL-LINEA WITH ALL DELIMITERS ';'", indent, f.ref),
				fmt.Sprintf("%sWRITE WORK FILE %d #NTL-LINEA", indent, wf))
		}
		replace[first] = block
	}

	decl := []string{"1 #NTL-LINEA (A" + fmt.Sprint(CaptureLRECL) + ")  /* NTL: captura de Adabas simulado", "1 #NTL-OPN   (N7)"}
	if !lastInlineLocal {
		decl = append([]string{"LOCAL"}, decl...)
	}
	var res []string
	for i, l := range lines {
		if i == endDefine {
			res = append(res, decl...)
		}
		if b, ok := replace[i]; ok {
			res = append(res, b...)
		}
		if !skip[i] {
			res = append(res, l)
		}
	}
	return strings.Join(res, eol), true, nil
}

type viewRef struct{ label, ref string }

var nonNameRe = regexp.MustCompile(`[^\p{Lu}0-9#@$&_\-]`)

// viewFields devuelve los campos elementales de la vista, calificados con el nombre de la vista
// (VISTA.CAMPO) y con (*) si tienen ocurrencias propias o de un grupo.
func viewFields(view *Field) []viewRef {
	var out []viewRef
	var walk func(f *Field, arr bool)
	walk = func(f *Field, arr bool) {
		arr = arr || f.Occurs > 0
		if f.Redefine {
			return
		}
		if !f.IsGroup() {
			ref := view.Name + "." + f.Name
			if arr {
				ref += "(*)"
			}
			out = append(out, viewRef{label: nonNameRe.ReplaceAllString(f.Name, ""), ref: ref})
			return
		}
		for _, c := range f.Children {
			walk(c, arr)
		}
	}
	for _, c := range view.Children {
		walk(c, false)
	}
	return out
}
