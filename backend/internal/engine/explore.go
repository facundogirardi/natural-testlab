package engine

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"natural-testlab/internal/jcl"
	"natural-testlab/internal/natural"
)

// ---------- árbol de llamadas ----------

// Graph es un diagrama de nodos y flechas, ya en niveles: el front lo dibuja en columnas (los que
// llaman a la izquierda, el programa en el centro, lo que usa a la derecha).
type Graph struct {
	Nodes     []GraphNode `json:"nodos"`
	Edges     []GraphEdge `json:"flechas"`
	Truncated bool        `json:"recortado,omitempty"` // había más: se cortó para que se pueda leer
}

// GraphNode es una caja del diagrama.
type GraphNode struct {
	ID       string `json:"id"`
	Label    string `json:"nombre"`
	Kind     string `json:"tipo"` // batch, online, subprograma, subrutina, no cargado, adabas, job, dataset, paso
	Level    int    `json:"nivel"`
	Root     bool   `json:"raiz,omitempty"`
	Loaded   bool   `json:"cargado,omitempty"`
	Detail   string `json:"detalle,omitempty"`
	Findings int    `json:"graves,omitempty"` // hallazgos de severidad alta
	Link     string `json:"enlace,omitempty"` // a dónde lleva el clic (ruta del front)
}

// GraphEdge es una flecha.
type GraphEdge struct {
	From  string `json:"de"`
	To    string `json:"a"`
	Kind  string `json:"tipo"` // CALLNAT, FETCH, PERFORM, lee, graba, crea, corre en...
	Lines []int  `json:"lineas,omitempty"`
}

const maxGraphNodes = 160

func isCall(kind string) bool {
	return kind == natural.RelCallnat || kind == natural.RelFetch || kind == natural.RelSubExt
}

func callLabel(kind string) string {
	switch kind {
	case natural.RelCallnat:
		return "CALLNAT"
	case natural.RelFetch:
		return "FETCH"
	case natural.RelSubExt:
		return "PERFORM"
	}
	return kind
}

func progLink(p string) string { return "#/p/" + p + "/mapa" }

// CallTree arma el árbol de llamadas de un programa: quién lo llama (hasta up niveles), qué llama
// (hasta down niveles), los archivos Adabas que tocan y los jobs donde corre.
func (e *Engine) CallTree(prog string, up, down int, files bool) (*Graph, error) {
	prog = strings.ToUpper(prog)
	refs, err := e.AllRefs()
	if err != nil {
		return nil, err
	}
	byName := map[string]*Refs{}
	callers := map[string][]Caller{}
	for _, r := range refs {
		byName[r.Program] = r
		for _, u := range r.Uses {
			if isCall(u.Kind) && u.Name != r.Program {
				callers[u.Name] = append(callers[u.Name], Caller{Program: r.Program, Kind: u.Kind, Lines: u.Lines})
			}
		}
	}
	if byName[prog] == nil {
		return nil, os.ErrNotExist
	}
	g := &Graph{}
	seen := map[string]bool{}
	edges := map[string]bool{}
	addNode := func(id string, level int) bool {
		if seen[id] {
			return true
		}
		if len(g.Nodes) >= maxGraphNodes {
			g.Truncated = true
			return false
		}
		seen[id] = true
		n := GraphNode{ID: id, Label: id, Level: level, Root: id == prog}
		if r := byName[id]; r != nil {
			n.Kind, n.Loaded, n.Detail, n.Findings, n.Link = r.Kind, true, r.Comment, r.Findings[natural.SevHigh], progLink(id)
		} else {
			n.Kind = "no cargado"
		}
		g.Nodes = append(g.Nodes, n)
		return true
	}
	addEdge := func(from, to, kind string, lines []int) {
		k := from + ">" + to
		if edges[k] {
			return
		}
		edges[k] = true
		g.Edges = append(g.Edges, GraphEdge{From: from, To: to, Kind: kind, Lines: lines})
	}
	addNode(prog, 0)
	// hacia abajo: lo que llama
	frontier := []string{prog}
	for lvl := 1; lvl <= down && len(frontier) > 0; lvl++ {
		var next []string
		for _, p := range frontier {
			r := byName[p]
			if r == nil {
				continue
			}
			for _, u := range r.Uses {
				if !isCall(u.Kind) || u.Name == p {
					continue
				}
				fresh := !seen[u.Name]
				if !addNode(u.Name, lvl) {
					continue
				}
				addEdge(p, u.Name, callLabel(u.Kind), u.Lines)
				if fresh {
					next = append(next, u.Name)
				}
			}
		}
		frontier = next
	}
	// hacia arriba: quién lo llama
	frontier = []string{prog}
	for lvl := 1; lvl <= up && len(frontier) > 0; lvl++ {
		var next []string
		for _, p := range frontier {
			for _, c := range callers[p] {
				fresh := !seen[c.Program]
				if !addNode(c.Program, -lvl) {
					continue
				}
				addEdge(c.Program, p, callLabel(c.Kind), c.Lines)
				if fresh {
					next = append(next, c.Program)
				}
			}
		}
		frontier = next
	}
	// archivos Adabas de los programas de abajo (y del mismo programa)
	if files {
		for _, n := range slices.Clone(g.Nodes) {
			r := byName[n.ID]
			if r == nil || n.Level < 0 {
				continue
			}
			for _, f := range r.Files {
				id := "adabas:" + f.DDM
				if !seen[id] {
					if len(g.Nodes) >= maxGraphNodes {
						g.Truncated = true
						continue
					}
					seen[id] = true
					d := ""
					if f.File > 0 {
						d = fmt.Sprintf("file %d", f.File)
					}
					// al lado del primer programa que lo usa: la flecha no cruza otras columnas
					g.Nodes = append(g.Nodes, GraphNode{ID: id, Label: f.DDM, Kind: "adabas", Level: n.Level + 1, Detail: d, Link: "#/buscar/" + f.DDM})
				}
				kind := "lee"
				if writes(f.Ops) {
					kind = "graba"
				}
				addEdge(n.ID, id, kind, f.Lines)
			}
		}
	}
	// jobs donde corre el programa
	minLevel := 0
	for _, n := range g.Nodes {
		minLevel = min(minLevel, n.Level)
	}
	for _, s := range e.Jobs(prog) {
		id := "job:" + s.Job
		if !seen[id] {
			seen[id] = true
			g.Nodes = append(g.Nodes, GraphNode{ID: id, Label: s.Job, Kind: "job", Level: minLevel - 1, Detail: "paso " + s.Step, Link: "#/sistema/jobs/" + s.Job})
		}
		addEdge(id, prog, "corre en", nil)
	}
	return g, nil
}

func writes(ops []string) bool {
	for _, op := range ops {
		if op == "STORE" || op == "UPDATE" || op == "DELETE" {
			return true
		}
	}
	return false
}

// ---------- rastreo de un campo ----------

// FieldTrace es todo lo que se sabe de un campo: dónde está definido, qué hace cada sentencia con
// él y, si es de Adabas o de una data area, qué otros programas lo leen o lo graban.
type FieldTrace struct {
	Program string             `json:"programa"`
	Field   string             `json:"campo"`
	Format  string             `json:"formato,omitempty"`
	Section string             `json:"seccion,omitempty"`
	Area    string             `json:"data_area,omitempty"`
	View    string             `json:"vista,omitempty"`
	DDM     string             `json:"ddm,omitempty"`
	Comment string             `json:"comentario,omitempty"`
	Uses    []natural.FieldUse `json:"usos"`
	Flow    *Graph             `json:"flujo"`
	Others  []FieldElsewhere   `json:"otros_programas"`
	Summary map[string]int     `json:"resumen"`
	Calls   []string           `json:"pasa_a,omitempty"`
	Similar []string           `json:"parecidos,omitempty"` // si el campo no existe: los nombres más cercanos
	Fields  []string           `json:"campos,omitempty"`    // todos los campos del programa (para elegir)
}

// FieldElsewhere es otro programa que usa el mismo campo (de Adabas o de la misma data area).
type FieldElsewhere struct {
	Program string `json:"programa"`
	How     string `json:"como"` // graba, lee, busca por él, usa la data area
	Via     string `json:"via"`  // el DDM o la data area
}

// TraceField sigue un campo dentro del programa y en el resto del sistema.
func (e *Engine) TraceField(prog, field string) (*FieldTrace, error) {
	p, err := e.Load(prog)
	if err != nil {
		return nil, err
	}
	src, err := e.source(prog)
	if err != nil {
		return nil, err
	}
	field = strings.ToUpper(strings.TrimSpace(field))
	if i := strings.IndexByte(field, '('); i > 0 {
		field = field[:i]
	}
	t := &FieldTrace{Program: p.Name, Field: field, Summary: map[string]int{}, Others: []FieldElsewhere{}}
	for _, f := range p.Analysis.Data.All() {
		if !f.Redefine && !strings.HasPrefix(f.Name, "FILLER") {
			t.Fields = append(t.Fields, f.Name)
		}
	}
	sort.Strings(t.Fields)
	short := field
	if i := strings.LastIndexByte(field, '.'); i >= 0 {
		short = field[i+1:]
	}
	f := p.Analysis.Data.Lookup(field)
	if f == nil {
		f = p.Analysis.Data.Lookup(short)
	}
	if f != nil {
		t.Format, t.Section, t.Area, t.View, t.Comment = f.FormatString(), f.Section, f.Source, f.View, f.Comment
		for _, r := range p.Analysis.Data.Roots {
			if r.Name == f.View {
				t.DDM = r.DDM
			}
		}
	}
	t.Uses = natural.TraceField(src, short)
	if t.View != "" {
		// un campo de una vista recibe su valor en cada READ/FIND y se graba en cada STORE/UPDATE de
		// la vista, aunque la sentencia no lo nombre
		raw := strings.Split(strings.ReplaceAll(src, "\r\n", "\n"), "\n")
		have := map[int]bool{}
		for _, u := range t.Uses {
			have[u.Line] = true
		}
		for _, d := range p.Analysis.Adabas {
			same := d.View == t.View || d.View == "" && d.DDM == t.DDM
			if !same || have[d.Line] || d.Line < 1 || d.Line > len(raw) {
				continue
			}
			what := ""
			switch d.Statement {
			case "READ", "FIND", "GET":
				what = natural.TrAdabasR
			case "STORE", "UPDATE":
				what = natural.TrAdabasW
			default:
				continue
			}
			t.Uses = append(t.Uses, natural.FieldUse{Line: d.Line, What: what, Code: strings.TrimSpace(raw[d.Line-1]), Other: t.View})
		}
		sort.SliceStable(t.Uses, func(i, j int) bool { return t.Uses[i].Line < t.Uses[j].Line })
	}
	if f == nil && len(t.Uses) == 0 {
		for _, n := range t.Fields {
			if strings.Contains(n, strings.Trim(short, "#Ñ")) {
				t.Similar = append(t.Similar, n)
			}
		}
		if len(t.Similar) > 20 {
			t.Similar = t.Similar[:20]
		}
	}
	for _, u := range t.Uses {
		t.Summary[u.What]++
		if u.What == natural.TrCall && u.Other != "" {
			t.Calls = appendUniq(t.Calls, u.Other)
		}
	}
	// el campo en otros programas
	refs, err := e.AllRefs()
	if err != nil {
		return nil, err
	}
	for _, r := range refs {
		if r.Program == p.Name {
			continue
		}
		if t.DDM != "" {
			for _, fu := range r.Files {
				if fu.DDM != t.DDM {
					continue
				}
				switch {
				case contains(fu.Keys, short):
					t.Others = append(t.Others, FieldElsewhere{Program: r.Program, How: "busca por él", Via: t.DDM})
				case contains(fu.Fields, short) && writes(fu.Ops):
					t.Others = append(t.Others, FieldElsewhere{Program: r.Program, How: "graba", Via: t.DDM})
				case contains(fu.Fields, short):
					t.Others = append(t.Others, FieldElsewhere{Program: r.Program, How: "lee", Via: t.DDM})
				}
			}
		}
		if t.Area != "" {
			for _, u := range r.Uses {
				if u.Kind == natural.RelDataArea && u.Name == t.Area {
					t.Others = append(t.Others, FieldElsewhere{Program: r.Program, How: "usa la data area", Via: t.Area})
				}
			}
		}
	}
	t.Flow = fieldFlow(t)
	return t, nil
}

// fieldFlow arma el diagrama del campo: de dónde le llega el valor (izquierda), el campo (centro)
// y a dónde va (derecha), con los otros programas que comparten el dato.
func fieldFlow(t *FieldTrace) *Graph {
	g := &Graph{}
	center := "campo:" + t.Field
	g.Nodes = append(g.Nodes, GraphNode{ID: center, Label: t.Field, Kind: "campo", Root: true, Detail: strings.TrimSpace(t.Format + " " + t.Section)})
	type bucket struct {
		what  string
		level int
		kind  string
	}
	buckets := []bucket{
		{natural.TrInput, -1, "entrada"}, {natural.TrWorkIn, -1, "entrada"}, {natural.TrAdabasR, -1, "adabas"}, {natural.TrAssign, -1, "asignacion"},
		{natural.TrCompare, 1, "condicion"}, {natural.TrKey, 1, "adabas"}, {natural.TrSource, 1, "asignacion"}, {natural.TrReport, 1, "salida"},
		{natural.TrWorkOut, 1, "salida"}, {natural.TrAdabasW, 1, "adabas"}, {natural.TrCall, 1, "llamada"}, {natural.TrReset, -1, "asignacion"},
	}
	for _, b := range buckets {
		var lines []int
		for _, u := range t.Uses {
			if u.What == b.what {
				lines = append(lines, u.Line)
			}
		}
		if len(lines) == 0 {
			continue
		}
		id := "uso:" + b.what
		detail := fmt.Sprintf("%d vez", len(lines))
		if len(lines) > 1 {
			detail = fmt.Sprintf("%d veces", len(lines))
		}
		g.Nodes = append(g.Nodes, GraphNode{ID: id, Label: b.what, Kind: b.kind, Level: b.level, Detail: detail})
		if b.level < 0 {
			g.Edges = append(g.Edges, GraphEdge{From: id, To: center, Kind: "", Lines: lines})
		} else {
			g.Edges = append(g.Edges, GraphEdge{From: center, To: id, Kind: "", Lines: lines})
		}
	}
	if t.DDM != "" {
		id := "adabas:" + t.DDM
		g.Nodes = append(g.Nodes, GraphNode{ID: id, Label: t.DDM, Kind: "adabas", Level: 2, Detail: "archivo Adabas", Link: "#/buscar/" + t.DDM})
		g.Edges = append(g.Edges, GraphEdge{From: center, To: id, Kind: "vista " + t.View})
	}
	n := 0
	for _, o := range t.Others {
		if o.How == "usa la data area" {
			continue
		}
		if n++; n > 25 {
			g.Truncated = true
			break
		}
		id := "prog:" + o.Program
		lvl := 3
		from, to := "adabas:"+o.Via, id
		if o.How == "graba" {
			lvl = -3
			from, to = id, "adabas:"+o.Via
		}
		g.Nodes = append(g.Nodes, GraphNode{ID: id, Label: o.Program, Kind: "programa", Level: lvl, Loaded: true, Link: progLink(o.Program)})
		g.Edges = append(g.Edges, GraphEdge{From: from, To: to, Kind: o.How})
	}
	return g
}

// ---------- búsqueda global ----------

// GlobalResult es la búsqueda de todo: programas, objetos, campos, textos, jobs y datasets.
type GlobalResult struct {
	Query    string       `json:"consulta"`
	Programs []ProgHit    `json:"programas"`
	Uses     []Hit        `json:"usos"`
	Fields   []FieldHit   `json:"campos"`
	Texts    []TextHit    `json:"textos"`
	Jobs     []JobSummary `json:"jobs"`
	Datasets []DSSummary  `json:"datasets"`
	More     bool         `json:"hay_mas,omitempty"`
}

// ProgHit es un programa cuyo nombre o comentario coincide.
type ProgHit struct {
	Program string `json:"programa"`
	Kind    string `json:"tipo"`
	App     string `json:"aplicacion,omitempty"`
	Comment string `json:"comentario,omitempty"`
}

// FieldHit es un campo de Adabas que coincide, con cuántos programas lo usan.
type FieldHit struct {
	DDM      string   `json:"ddm"`
	Field    string   `json:"campo"`
	Programs []string `json:"programas"`
}

// TextHit es un literal del programa (un mensaje, un título) que contiene lo buscado.
type TextHit struct {
	Program string `json:"programa"`
	Text    string `json:"texto"`
}

const maxPerGroup = 60

// GlobalSearch busca q en todo lo cargado. Los nombres se comparan por "contiene"; el impacto
// (quién usa exactamente este objeto) sale de Search.
func (e *Engine) GlobalSearch(q string) (*GlobalResult, error) {
	q = strings.TrimSpace(q)
	up := strings.ToUpper(q)
	res := &GlobalResult{Query: q, Programs: []ProgHit{}, Uses: []Hit{}, Fields: []FieldHit{}, Texts: []TextHit{}, Jobs: []JobSummary{}, Datasets: []DSSummary{}}
	if len([]rune(up)) < 2 {
		return res, nil
	}
	refs, err := e.AllRefs()
	if err != nil {
		return nil, err
	}
	if res.Uses, err = e.Search(up); err != nil {
		return nil, err
	}
	fields := map[string]*FieldHit{}
	var fieldOrder []string
	for _, r := range refs {
		if strings.Contains(r.Program, up) || strings.Contains(strings.ToUpper(r.Comment), up) {
			if len(res.Programs) < maxPerGroup {
				res.Programs = append(res.Programs, ProgHit{Program: r.Program, Kind: r.Kind, App: r.App, Comment: r.Comment})
			} else {
				res.More = true
			}
		}
		for _, f := range r.Files {
			for _, name := range f.Fields {
				if !strings.Contains(name, up) {
					continue
				}
				k := f.DDM + "." + name
				fh := fields[k]
				if fh == nil {
					fh = &FieldHit{DDM: f.DDM, Field: name}
					fields[k] = fh
					fieldOrder = append(fieldOrder, k)
				}
				fh.Programs = appendUniq(fh.Programs, r.Program)
			}
		}
		for _, txt := range r.Texts {
			if strings.Contains(strings.ToUpper(txt), up) {
				if len(res.Texts) < maxPerGroup*2 {
					res.Texts = append(res.Texts, TextHit{Program: r.Program, Text: txt})
				} else {
					res.More = true
				}
			}
		}
	}
	sort.Slice(res.Programs, func(i, j int) bool {
		// primero los que empiezan con lo buscado
		a, b := strings.HasPrefix(res.Programs[i].Program, up), strings.HasPrefix(res.Programs[j].Program, up)
		if a != b {
			return a
		}
		return res.Programs[i].Program < res.Programs[j].Program
	})
	for _, k := range fieldOrder {
		res.Fields = append(res.Fields, *fields[k])
	}
	sort.SliceStable(res.Fields, func(i, j int) bool { return len(res.Fields[i].Programs) > len(res.Fields[j].Programs) })
	if len(res.Fields) > maxPerGroup {
		res.Fields, res.More = res.Fields[:maxPerGroup], true
	}
	jobs, err := e.JobList()
	if err != nil {
		return nil, err
	}
	for _, j := range jobs {
		if strings.Contains(j.Job, up) || strings.Contains(j.File, up) || strings.Contains(strings.ToUpper(j.Comment), up) {
			res.Jobs = append(res.Jobs, j)
		}
	}
	if len(res.Jobs) > maxPerGroup {
		res.Jobs, res.More = res.Jobs[:maxPerGroup], true
	}
	ds, err := e.Datasets(up)
	if err != nil {
		return nil, err
	}
	res.Datasets = ds
	if len(res.Datasets) > maxPerGroup {
		res.Datasets, res.More = res.Datasets[:maxPerGroup], true
	}
	return res, nil
}

// ---------- jobs y datasets ----------

// JobSummary es un job en la lista.
type JobSummary struct {
	Job      string   `json:"job"`
	File     string   `json:"archivo"`
	Comment  string   `json:"comentario,omitempty"`
	Steps    int      `json:"pasos"`
	Programs []string `json:"programas"`
	Datasets int      `json:"datasets"`
}

// DSSummary es un dataset en la lista: cuántos pasos lo graban y cuántos lo leen.
type DSSummary struct {
	DSN     string `json:"dsn"`
	Writers int    `json:"graban"`
	Readers int    `json:"leen"`
	GDG     bool   `json:"gdg,omitempty"`
}

// DSUse es un paso que usa un dataset.
type DSUse struct {
	Job      string   `json:"job"`
	Step     string   `json:"paso"`
	Pgm      string   `json:"pgm"`
	Programs []string `json:"programas,omitempty"`
	DD       string   `json:"dd"`
	Disp     string   `json:"disp,omitempty"`
	Gen      string   `json:"generacion,omitempty"`
	Role     string   `json:"rol"`
}

// DatasetInfo es quién crea o graba un dataset y quién lo lee, con el diagrama.
type DatasetInfo struct {
	DSN     string  `json:"dsn"`
	Writers []DSUse `json:"graban"`
	Readers []DSUse `json:"leen"`
	Flow    *Graph  `json:"flujo"`
}

type jobCache struct {
	jobs []jcl.Job
	ds   map[string]*DatasetInfo
}

// allJobs lee y cachea todos los JCL cargados, con los roles de los work files corregidos según lo
// que hace el programa (un CMWKF con DISP=OLD que el programa graba es "actualiza", no "lee").
func (e *Engine) allJobs() (*jobCache, error) {
	refs, err := e.AllRefs()
	if err != nil {
		return nil, err
	}
	e.sys.mu.Lock()
	defer e.sys.mu.Unlock()
	if e.sys.jobs != nil {
		return e.sys.jobs, nil
	}
	byName := map[string]*Refs{}
	for _, r := range refs {
		byName[r.Program] = r
	}
	dir := filepath.Join(e.libraryDir(), "jcl")
	entries, err := os.ReadDir(dir)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	files := map[string]string{}
	for _, en := range entries {
		if en.IsDir() || !strings.HasSuffix(en.Name(), ".JCL") {
			continue
		}
		b, err := os.ReadFile(filepath.Join(dir, en.Name()))
		if err != nil {
			return nil, err
		}
		files[strings.TrimSuffix(en.Name(), ".JCL")] = string(b)
	}
	c := &jobCache{jobs: jcl.Jobs(files, func(n string) bool { return byName[n] != nil }), ds: map[string]*DatasetInfo{}}
	for ji := range c.jobs {
		j := &c.jobs[ji]
		for si := range j.Steps {
			s := &j.Steps[si]
			for di := range s.DDs {
				d := &s.DDs[di]
				if d.DSN == "" {
					continue
				}
				if s.Natural && strings.HasPrefix(d.Name, "CMWKF") && d.Role == jcl.RoleRead {
					n := 0
					fmt.Sscanf(strings.TrimPrefix(d.Name, "CMWKF"), "%d", &n)
					for _, p := range s.Programs {
						if r := byName[p]; r != nil && slices.Contains(r.WorkOut, n) {
							d.Role = jcl.RoleUpdate
						}
					}
				}
				if d.Temp {
					continue // vive solo dentro del job: se ve en el diagrama del job
				}
				info := c.ds[d.DSN]
				if info == nil {
					info = &DatasetInfo{DSN: d.DSN, Writers: []DSUse{}, Readers: []DSUse{}}
					c.ds[d.DSN] = info
				}
				u := DSUse{Job: j.Name, Step: s.Name, Pgm: s.Pgm, Programs: s.Programs, DD: d.Name, Disp: d.Disp, Gen: d.Gen, Role: d.Role}
				if d.Writes() {
					info.Writers = append(info.Writers, u)
				} else {
					info.Readers = append(info.Readers, u)
				}
			}
		}
	}
	e.sys.jobs = c
	return c, nil
}

// JobList devuelve todos los jobs cargados.
func (e *Engine) JobList() ([]JobSummary, error) {
	c, err := e.allJobs()
	if err != nil {
		return nil, err
	}
	out := make([]JobSummary, 0, len(c.jobs))
	for _, j := range c.jobs {
		s := JobSummary{Job: j.Name, File: j.File, Comment: j.Comment, Steps: len(j.Steps), Programs: []string{}}
		ds := map[string]bool{}
		for _, st := range j.Steps {
			for _, p := range st.Programs {
				s.Programs = appendUniq(s.Programs, p)
			}
			for _, d := range st.DDs {
				if d.DSN != "" && !d.Temp {
					ds[d.DSN] = true
				}
			}
		}
		s.Datasets = len(ds)
		out = append(out, s)
	}
	return out, nil
}

// JobDetail es un job con su diagrama.
type JobDetail struct {
	jcl.Job
	Flow *Graph `json:"flujo"`
}

// Job devuelve un job con todos sus pasos y el diagrama: los pasos en orden, de cada paso a la
// izquierda lo que lee y a la derecha lo que crea o graba.
func (e *Engine) Job(name string) (*JobDetail, error) {
	c, err := e.allJobs()
	if err != nil {
		return nil, err
	}
	name = strings.ToUpper(name)
	for _, j := range c.jobs {
		if j.Name == name {
			return &JobDetail{Job: j, Flow: jobFlow(j, c)}, nil
		}
	}
	return nil, os.ErrNotExist
}

func jobFlow(j jcl.Job, c *jobCache) *Graph {
	g := &Graph{}
	seen := map[string]bool{}
	for i, s := range j.Steps {
		id := "paso:" + s.Name + fmt.Sprint(i)
		label := s.Name
		if label == "" {
			label = fmt.Sprintf("paso %d", i+1)
		}
		detail := s.Pgm
		if s.Proc {
			detail = "PROC " + s.Pgm
		}
		if len(s.Programs) > 0 {
			detail = s.Pgm + " → " + strings.Join(s.Programs, ", ")
		}
		link := ""
		if len(s.Programs) > 0 {
			link = progLink(s.Programs[0])
		}
		g.Nodes = append(g.Nodes, GraphNode{ID: id, Label: label, Kind: "paso", Level: 0, Detail: detail, Link: link, Loaded: len(s.Programs) > 0})
		if i > 0 {
			prev := "paso:" + j.Steps[i-1].Name + fmt.Sprint(i-1)
			k := "después"
			if s.Cond != "" {
				k = "COND=" + s.Cond
			}
			g.Edges = append(g.Edges, GraphEdge{From: prev, To: id, Kind: k})
		}
		for _, d := range s.DDs {
			if d.DSN == "" {
				continue
			}
			dsID := "ds:" + d.DSN
			if !seen[dsID] {
				seen[dsID] = true
				lvl := -1
				if d.Writes() {
					lvl = 1
				}
				detail := d.Name + " · " + d.Disp
				if d.Gen != "" {
					detail += " · generación " + d.Gen
				}
				kind := "dataset"
				if d.Temp {
					kind = "temporal"
				}
				link := ""
				if !d.Temp {
					link = "#/sistema/datasets/" + d.DSN
					if info := c.ds[d.DSN]; info != nil {
						detail += fmt.Sprintf(" · %d graban, %d leen", len(info.Writers), len(info.Readers))
					}
				}
				g.Nodes = append(g.Nodes, GraphNode{ID: dsID, Label: d.DSN, Kind: kind, Level: lvl, Detail: detail, Link: link})
			}
			if d.Writes() {
				g.Edges = append(g.Edges, GraphEdge{From: id, To: dsID, Kind: d.Role})
			} else {
				g.Edges = append(g.Edges, GraphEdge{From: dsID, To: id, Kind: d.Role})
			}
		}
	}
	return g
}

// Datasets lista los datasets que contienen q (todos si q es vacío).
func (e *Engine) Datasets(q string) ([]DSSummary, error) {
	c, err := e.allJobs()
	if err != nil {
		return nil, err
	}
	q = strings.ToUpper(strings.TrimSpace(q))
	out := []DSSummary{}
	for dsn, info := range c.ds {
		if q != "" && !strings.Contains(dsn, q) {
			continue
		}
		s := DSSummary{DSN: dsn, Writers: len(info.Writers), Readers: len(info.Readers)}
		for _, u := range append(slices.Clone(info.Writers), info.Readers...) {
			s.GDG = s.GDG || u.Gen != ""
		}
		out = append(out, s)
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i].Writers+out[i].Readers, out[j].Writers+out[j].Readers
		if a != b {
			return a > b
		}
		return out[i].DSN < out[j].DSN
	})
	return out, nil
}

// Dataset devuelve quién crea, graba y lee un dataset, con el diagrama: los pasos que lo dejan a
// la izquierda, el dataset en el centro, los que lo leen a la derecha.
func (e *Engine) Dataset(dsn string) (*DatasetInfo, error) {
	c, err := e.allJobs()
	if err != nil {
		return nil, err
	}
	info := c.ds[strings.ToUpper(dsn)]
	if info == nil {
		return nil, os.ErrNotExist
	}
	out := *info
	g := &Graph{}
	center := "ds:" + info.DSN
	g.Nodes = append(g.Nodes, GraphNode{ID: center, Label: info.DSN, Kind: "dataset", Root: true, Detail: fmt.Sprintf("%d graban · %d leen", len(info.Writers), len(info.Readers))})
	seen := map[string]bool{}
	add := func(u DSUse, level int) {
		id := "paso:" + u.Job + "." + u.Step
		if seen[id] {
			return
		}
		if len(g.Nodes) >= maxGraphNodes {
			g.Truncated = true
			return
		}
		seen[id] = true
		detail := u.Pgm
		if len(u.Programs) > 0 {
			detail = u.Pgm + " → " + strings.Join(u.Programs, ", ")
		}
		g.Nodes = append(g.Nodes, GraphNode{ID: id, Label: u.Job + " · " + u.Step, Kind: "paso", Level: level, Detail: detail, Link: "#/sistema/jobs/" + u.Job, Loaded: len(u.Programs) > 0})
		label := u.Role
		if u.Gen != "" {
			label += " (" + u.Gen + ")"
		}
		if level < 0 {
			g.Edges = append(g.Edges, GraphEdge{From: id, To: center, Kind: label})
		} else {
			g.Edges = append(g.Edges, GraphEdge{From: center, To: id, Kind: label})
		}
	}
	for _, u := range info.Writers {
		add(u, -1)
	}
	for _, u := range info.Readers {
		add(u, 1)
	}
	out.Flow = g
	return &out, nil
}
