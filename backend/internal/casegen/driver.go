package casegen

import (
	"fmt"
	"strings"

	"natural-testlab/internal/natural"
)

// Driver genera el fuente de un programa conductor para probar un subprograma: lee los
// parámetros de entrada del work file 1, hace el CALLNAT y graba los parámetros (ya
// modificados por el subprograma) en el work file 2. Se cataloga en la librería de prueba y el
// caso se ejecuta como batch.
func Driver(a *natural.Analysis) string {
	var b strings.Builder
	name := "NTLD" + a.Program
	if len(name) > 8 {
		name = name[:8]
	}
	fmt.Fprintf(&b, "* %s - conductor generado por natural-testlab para probar %s\n", name, a.Program)
	b.WriteString("* Work file 1: parámetros de entrada, un registro por caso.\n")
	b.WriteString("* Work file 2: parámetros después del CALLNAT.\n")
	b.WriteString("DEFINE DATA LOCAL\n1 #PARMS\n")
	var names []string
	for _, p := range a.Parameters {
		f := a.Data.Lookup(p)
		if f == nil {
			continue
		}
		dim := ""
		if f.Occurs > 1 {
			dim = fmt.Sprintf("/1:%d", f.Occurs)
		}
		fmt.Fprintf(&b, "  2 %-32s (%s%s)\n", f.Name, f.FormatString(), dim)
		names = append(names, f.Name)
	}
	b.WriteString("END-DEFINE\n*\nREAD WORK FILE 1 #PARMS\n")
	fmt.Fprintf(&b, "  CALLNAT '%s'", a.Program)
	for i, n := range names {
		if i%3 == 0 {
			b.WriteString("\n   ")
		}
		b.WriteString(" " + n)
	}
	b.WriteString("\n  WRITE WORK FILE 2 #PARMS\nEND-WORK\nEND\n")
	return b.String()
}
