package report

import (
	"fmt"
	"strings"

	"natural-testlab/internal/natural"
)

// contextDiagram arma el diagrama de contexto del programa como un bloque Mermaid: a la izquierda
// lo que lo dispara y lo que recibe (jobs, quién lo llama, pantallas, work files, lo que lee de
// Adabas), en el centro el programa y a la derecha lo que produce y lo que llama.
func contextDiagram(a *natural.Analysis, callers, jobs []string) string {
	var b strings.Builder
	b.WriteString("```mermaid\nflowchart LR\n")
	b.WriteString("classDef main fill:#e8edfd,stroke:#3b5bdb,stroke-width:2px\nclassDef input fill:#eaf0fd,stroke:#2453c7\nclassDef output fill:#e6f5ec,stroke:#2f9e5b\nclassDef db fill:#e6f5ec,stroke:#2f9e5b\nclassDef job fill:#f1ebfd,stroke:#7c4dcc\nclassDef call fill:#ffffff,stroke:#3b5bdb\n")
	classes := map[string][]string{}
	n := 0
	node := func(label, shape, class string) string {
		n++
		id := fmt.Sprintf("n%d", n)
		label = strings.ReplaceAll(label, `"`, "#quot;")
		switch shape {
		case "db":
			fmt.Fprintf(&b, "%s[(\"%s\")]\n", id, label)
		default:
			fmt.Fprintf(&b, "%s[\"%s\"]\n", id, label)
		}
		classes[class] = append(classes[class], id)
		return id
	}
	var edges []string
	edge := func(from, to, label string) {
		if label == "" {
			edges = append(edges, fmt.Sprintf("%s --> %s", from, to))
		} else {
			edges = append(edges, fmt.Sprintf("%s -->|%s| %s", from, label, to))
		}
	}
	main := node(fmt.Sprintf("%s · %s", a.Program, a.Kind), "", "main")
	capList := func(xs []string, max int) ([]string, int) {
		if len(xs) > max {
			return xs[:max], len(xs) - max
		}
		return xs, 0
	}
	js, more := capList(jobs, 4)
	for _, j := range js {
		edge(node("job "+j, "", "job"), main, "ejecuta")
	}
	if more > 0 {
		edge(node(fmt.Sprintf("+%d jobs más", more), "", "job"), main, "")
	}
	cs, more := capList(callers, 6)
	for _, c := range cs {
		edge(node(c, "", "call"), main, "lo llama")
	}
	if more > 0 {
		edge(node(fmt.Sprintf("+%d programas más", more), "", "call"), main, "lo llaman")
	}
	if len(a.Parameters) > 0 && len(callers) == 0 {
		edge(node(fmt.Sprintf("parámetros (%d)", len(a.Parameters)), "", "input"), main, "recibe")
	}
	screens := 0
	for _, s := range a.Screens {
		screens++
		if screens > 3 {
			break
		}
		label := "pantalla (INPUT)"
		if s.Map != "" {
			label = "mapa " + s.Map
		}
		edge(node(label, "", "input"), main, "ingresa")
	}
	seenWF := map[int]bool{}
	for _, wf := range a.WorkFilesIn {
		if !seenWF[wf.Number] {
			seenWF[wf.Number] = true
			edge(node(fmt.Sprintf("work file %d", wf.Number), "db", "input"), main, "lee")
		}
	}
	reads, writes := map[string]bool{}, map[string]bool{}
	var rOrder, wOrder []string
	viewDDM := map[string]string{}
	if a.Data != nil {
		for _, r := range a.Data.Roots {
			if r.DDM != "" {
				viewDDM[r.Name] = r.DDM
			}
		}
	}
	for _, d := range a.Adabas {
		name := d.DDM
		if name == "" {
			name = viewDDM[d.View]
		}
		if name == "" {
			name = d.View
		}
		if name == "" {
			continue
		}
		switch d.Statement {
		case "STORE", "UPDATE", "DELETE":
			if !writes[name] {
				writes[name] = true
				wOrder = append(wOrder, name)
			}
		default:
			if !reads[name] {
				reads[name] = true
				rOrder = append(rOrder, name)
			}
		}
	}
	for _, name := range rOrder {
		if !writes[name] {
			edge(node("Adabas "+name, "db", "db"), main, "lee")
		}
	}
	seenWF = map[int]bool{}
	for _, wf := range a.WorkFilesOut {
		if !seenWF[wf.Number] {
			seenWF[wf.Number] = true
			edge(main, node(fmt.Sprintf("work file %d", wf.Number), "db", "output"), "graba")
		}
	}
	for _, r := range a.Reports {
		label := fmt.Sprintf("reporte %d", r.Number)
		if r.Number == 0 {
			label = "listado (CMPRINT)"
		}
		edge(main, node(label, "", "output"), "imprime")
	}
	for _, name := range wOrder {
		label := "graba"
		if reads[name] {
			label = "lee y graba"
		}
		edge(main, node("Adabas "+name, "db", "db"), label)
	}
	called := map[string]bool{}
	for _, c := range a.Calls {
		if (c.Kind == "CALLNAT" || c.Kind == "FETCH" || c.Kind == "PERFORM" && !isInternal(a, c.Name)) && !called[c.Name] && len(called) < 8 {
			called[c.Name] = true
			edge(main, node(c.Name, "", "call"), c.Kind)
		}
	}
	for _, e := range edges {
		b.WriteString(e + "\n")
	}
	for _, c := range []string{"main", "input", "output", "db", "job", "call"} {
		if ids := classes[c]; len(ids) > 0 {
			fmt.Fprintf(&b, "class %s %s\n", strings.Join(ids, ","), c)
		}
	}
	b.WriteString("```\n\n")
	return b.String()
}

func isInternal(a *natural.Analysis, name string) bool {
	for _, s := range a.Subroutines {
		if s == name {
			return true
		}
	}
	return false
}
