package doc

import (
	"fmt"
	"regexp"
	"strings"
)

// Los reportes llevan los diagramas como bloques Mermaid ("flowchart LR"): GitHub y la mayoría de
// los visores de Markdown los dibujan. Para el HTML/PDF el testlab los dibuja él mismo en SVG (sin
// depender de nada externo) y para Word los pasa a una lista de relaciones.

var (
	mmNodeRe = regexp.MustCompile(`^\s*([A-Za-z0-9_]+)\s*(\[\(|\[|\(\[|\{)"(.*)"(\)\]|\]|\]\)|\})\s*$`)
	mmEdgeRe = regexp.MustCompile(`^\s*([A-Za-z0-9_]+)\s*-->\s*(?:\|"?([^|"]*)"?\|)?\s*([A-Za-z0-9_]+)\s*$`)
	mmStyle  = regexp.MustCompile(`^\s*class\s+([A-Za-z0-9_,]+)\s+([a-z]+)\s*$`)
)

// IsDiagram dice si un bloque de código es un diagrama Mermaid de los que arma el testlab.
func IsDiagram(code string) bool {
	return strings.HasPrefix(strings.TrimSpace(code), "flowchart LR")
}

type mmNode struct {
	id, label, shape, class string
	rank, row               int
}

type mmEdge struct{ from, to, label string }

func parseDiagram(code string) ([]*mmNode, []mmEdge) {
	var nodes []*mmNode
	byID := map[string]*mmNode{}
	var edges []mmEdge
	for _, l := range strings.Split(code, "\n") {
		if m := mmNodeRe.FindStringSubmatch(l); m != nil {
			n := &mmNode{id: m[1], label: strings.ReplaceAll(m[3], "#quot;", `"`), shape: m[2]}
			byID[n.id] = n
			nodes = append(nodes, n)
			continue
		}
		if m := mmEdgeRe.FindStringSubmatch(l); m != nil {
			edges = append(edges, mmEdge{m[1], m[3], m[2]})
			continue
		}
		if m := mmStyle.FindStringSubmatch(l); m != nil {
			for _, id := range strings.Split(m[1], ",") {
				if n := byID[id]; n != nil {
					n.class = m[2]
				}
			}
		}
	}
	// rango: camino más largo desde los que no reciben flechas (el grafo no tiene ciclos)
	for range nodes {
		changed := false
		for _, e := range edges {
			a, b := byID[e.from], byID[e.to]
			if a != nil && b != nil && b.rank < a.rank+1 {
				b.rank, changed = a.rank+1, true
			}
		}
		if !changed {
			break
		}
	}
	return nodes, edges
}

// DiagramList pasa el diagrama a renglones "A → B (etiqueta)" (para Word).
func DiagramList(code string) []string {
	nodes, edges := parseDiagram(code)
	label := map[string]string{}
	for _, n := range nodes {
		label[n.id] = n.label
	}
	var out []string
	for _, e := range edges {
		s := label[e.from] + " → " + label[e.to]
		if e.label != "" {
			s += " (" + e.label + ")"
		}
		out = append(out, s)
	}
	return out
}

var diagramColors = map[string][2]string{
	"main":   {"#e8edfd", "#3b5bdb"},
	"input":  {"#eaf0fd", "#2453c7"},
	"output": {"#e6f5ec", "#2f9e5b"},
	"db":     {"#e6f5ec", "#2f9e5b"},
	"job":    {"#f1ebfd", "#7c4dcc"},
	"call":   {"#ffffff", "#3b5bdb"},
	"":       {"#ffffff", "#8b94a6"},
}

// DiagramSVG dibuja el diagrama en columnas, como en la web.
func DiagramSVG(code string) string {
	nodes, edges := parseDiagram(code)
	if len(nodes) == 0 {
		return ""
	}
	const w, h, gx, gy, pad = 180, 44, 130, 12, 12
	cols := map[int][]*mmNode{}
	maxRank, tallest := 0, 0
	for _, n := range nodes {
		n.row = len(cols[n.rank])
		cols[n.rank] = append(cols[n.rank], n)
		maxRank = max(maxRank, n.rank)
		tallest = max(tallest, len(cols[n.rank]))
	}
	height := pad*2 + tallest*(h+gy) - gy
	width := pad*2 + (maxRank+1)*w + maxRank*gx
	pos := map[string][2]int{}
	for r, c := range cols {
		top := pad + (tallest-len(c))*(h+gy)/2
		for i, n := range c {
			pos[n.id] = [2]int{pad + r*(w+gx), top + i*(h+gy)}
		}
	}
	var b strings.Builder
	fmt.Fprintf(&b, `<svg xmlns="http://www.w3.org/2000/svg" class="diagram" width="%d" height="%d" viewBox="0 0 %d %d" font-family="Segoe UI, Arial, sans-serif">`, width, height, width, height)
	b.WriteString(`<defs><marker id="ah" viewBox="0 0 10 10" refX="9" refY="5" markerWidth="7" markerHeight="7" orient="auto"><path d="M0,0 L10,5 L0,10 z" fill="#5d6779"/></marker></defs>`)
	for _, e := range edges {
		a, ok1 := pos[e.from]
		c, ok2 := pos[e.to]
		if !ok1 || !ok2 {
			continue
		}
		x1, y1, x2, y2 := a[0]+w, a[1]+h/2, c[0]-2, c[1]+h/2
		dx := (x2 - x1) / 2
		color := "#b6bfcf"
		if strings.Contains(e.label, "graba") {
			color = "#d9534f"
		}
		fmt.Fprintf(&b, `<path d="M%d,%d C%d,%d %d,%d %d,%d" fill="none" stroke="%s" stroke-width="1.5" marker-end="url(#ah)"/>`, x1, y1, x1+dx, y1, x2-dx, y2, x2, y2, color)
		if e.label != "" {
			fmt.Fprintf(&b, `<text x="%d" y="%d" text-anchor="middle" font-size="10" fill="#5d6779" stroke="#fff" stroke-width="3" paint-order="stroke">%s</text>`, (x1+x2)/2, (y1+y2)/2-4, escXML(e.label))
		}
	}
	for _, n := range nodes {
		p := pos[n.id]
		col := diagramColors[n.class]
		rx := 8
		if n.shape == "[(" {
			rx = 16
		}
		width := 1.4
		if n.class == "main" {
			width = 2.4
		}
		fmt.Fprintf(&b, `<g transform="translate(%d,%d)"><rect width="%d" height="%d" rx="%d" fill="%s" stroke="%s" stroke-width="%.1f"/>`, p[0], p[1], w, h, rx, col[0], col[1], width)
		lines := wrap(n.label, 26, 2)
		for i, l := range lines {
			y := h/2 + 4 + (i*2-len(lines)+1)*7
			weight := "600"
			if i > 0 {
				weight = "400"
			}
			fmt.Fprintf(&b, `<text x="%d" y="%d" text-anchor="middle" font-size="11.5" font-weight="%s" fill="#172033">%s</text>`, w/2, y, weight, escXML(l))
		}
		b.WriteString(`</g>`)
	}
	b.WriteString(`</svg>`)
	return b.String()
}

func wrap(s string, n, maxLines int) []string {
	var out []string
	cur := ""
	for _, word := range strings.Fields(s) {
		if cur != "" && len([]rune(cur))+1+len([]rune(word)) > n {
			out = append(out, cur)
			cur = word
		} else if cur == "" {
			cur = word
		} else {
			cur += " " + word
		}
	}
	if cur != "" {
		out = append(out, cur)
	}
	if len(out) > maxLines {
		out = out[:maxLines]
		r := []rune(out[maxLines-1])
		if len(r) > n-1 {
			r = r[:n-1]
		}
		out[maxLines-1] = string(r) + "…"
	}
	return out
}

func escXML(s string) string {
	return strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;").Replace(s)
}
