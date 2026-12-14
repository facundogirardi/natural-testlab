package engine

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"natural-testlab/internal/jcl"
	"natural-testlab/internal/natural"
	"natural-testlab/internal/store"
)

// La biblioteca compartida (<raíz>/biblioteca) guarda los objetos que usan muchos programas:
// data areas, mapas, copycodes, subrutinas externas, DDM y JCL. Un programa busca primero en su
// propia carpeta de fuentes y después en la biblioteca, así se carga una aplicación entera sin
// copiar cada data area en cada programa.

var (
	programExt = map[string]bool{".NSP": true, ".NSN": true}
	libraryExt = map[string]bool{".NSL": true, ".NSA": true, ".NSG": true, ".NSM": true, ".NSC": true, ".NSD": true, ".NSS": true, ".NSH": true}
)

// IsProgramFile dice si el archivo es un programa o subprograma (.NSP, .NSN), que se importa con
// sus casos; el resto de los fuentes de una biblioteca son objetos compartidos o JCL.
func IsProgramFile(name string) bool {
	return programExt[strings.ToUpper(filepath.Ext(name))]
}

func (e *Engine) libraryDir() string { return filepath.Join(e.Store.Root, "biblioteca") }

func (e *Engine) appDir(app string) string { return filepath.Join(e.libraryDir(), "aplicaciones", app) }

// typeDirs son las carpetas por tipo de objeto que arman NaturalONE y las exportaciones.
var typeDirs = map[string]bool{
	"programs": true, "subprograms": true, "subroutines": true, "maps": true, "copycodes": true, "helproutines": true,
	"local data areas": true, "global data areas": true, "parameter data areas": true, "data areas": true,
	"ddms": true, "ddm": true, "jcl": true, "cobol": true, "text": true, "texts": true, "functions": true,
	"classes": true, "dialogs": true, "adapters": true, "src": true, "nat": true, "natural": true,
}

// AppOf deduce la aplicación (la biblioteca Natural) de la ruta de un fuente: la carpeta que lo
// contiene, salteando las carpetas por tipo de objeto. APP/Local Data Areas/X.NSL → APP.
func AppOf(path string) string {
	dirs := strings.FieldsFunc(filepath.ToSlash(filepath.Dir(path)), func(r rune) bool { return r == '/' })
	for len(dirs) > 0 && typeDirs[strings.ToLower(dirs[len(dirs)-1])] {
		dirs = dirs[:len(dirs)-1]
	}
	if len(dirs) == 0 {
		return ""
	}
	app := strings.ToUpper(dirs[len(dirs)-1])
	if !store.ValidName(app) || app == "." {
		return ""
	}
	return app
}

// LibraryResult resume una carga de biblioteca.
type LibraryResult struct {
	Programs   []string          `json:"programas"`
	Objects    int               `json:"objetos"` // data areas, mapas, copycodes, DDM, subrutinas
	JCL        int               `json:"jcl"`
	Errors     map[string]string `json:"errores,omitempty"`
	Duplicates []string          `json:"repetidos,omitempty"` // el mismo nombre en dos carpetas: queda el último
	Ignored    int               `json:"ignorados,omitempty"`
}

// ImportLibrary carga una aplicación entera: los objetos compartidos van a la biblioteca y cada
// programa (.NSP, .NSN) se importa por separado (análisis y casos). Los JCL se indexan para saber
// en qué job corre cada programa.
func (e *Engine) ImportLibrary(files map[string][]byte) (*LibraryResult, error) {
	defer e.Store.Lock(" biblioteca")() // dos cargas de biblioteca a la vez no se pisan el índice de JCL
	res := &LibraryResult{Errors: map[string]string{}}
	seen := map[string]bool{}
	var progs []string
	progData := map[string][]byte{}
	progApp := map[string]string{}
	for path, data := range files {
		base := strings.ToUpper(filepath.Base(strings.ReplaceAll(path, `\`, "/")))
		ext := filepath.Ext(base)
		name := strings.TrimSuffix(base, ext)
		if !store.ValidName(name) {
			res.Ignored++
			continue
		}
		if seen[base] {
			res.Duplicates = append(res.Duplicates, base)
		}
		seen[base] = true
		switch {
		case programExt[ext]:
			if _, ok := progData[base]; !ok {
				progs = append(progs, base)
			}
			progData[base] = data
			progApp[base] = AppOf(path)
		case libraryExt[ext]:
			if err := store.WriteFile(filepath.Join(e.libraryDir(), base), data); err != nil {
				return nil, err
			}
			// el mismo nombre puede tener otro contenido en otra aplicación: se guarda también
			// en la de la aplicación, que es la que se busca primero
			if app := AppOf(path); app != "" {
				if err := store.WriteFile(filepath.Join(e.appDir(app), base), data); err != nil {
					return nil, err
				}
			}
			res.Objects++
		case ext == ".JCL" || ext == ".JOB" || ext == ".CNTL":
			if err := store.WriteFile(filepath.Join(e.libraryDir(), "jcl", name+".JCL"), data); err != nil {
				return nil, err
			}
			res.JCL++
		default:
			res.Ignored++
		}
	}
	sort.Strings(progs)
	for _, base := range progs {
		p, err := e.ImportApp(map[string][]byte{base: progData[base]}, progApp[base])
		if err != nil {
			res.Errors[base] = err.Error()
			continue
		}
		res.Programs = append(res.Programs, p.Name)
	}
	if res.JCL > 0 || len(res.Programs) > 0 {
		if err := e.rebuildJCLIndex(); err != nil {
			return nil, err
		}
	}
	e.invalidateSystem()
	sort.Strings(res.Duplicates)
	if len(res.Errors) == 0 {
		res.Errors = nil
	}
	return res, nil
}

// loader resuelve data areas, mapas, copycodes y DDM ("DDM:NOMBRE"): primero en la carpeta del
// programa, después en la biblioteca.
func (e *Engine) loader(dir, app string) natural.AreaLoader {
	dirs := []string{dir}
	if app != "" && store.ValidName(app) {
		dirs = append(dirs, e.appDir(app))
	}
	dirs = append(dirs, e.libraryDir())
	return func(area string) string {
		exts := areaExt
		if strings.HasPrefix(area, "DDM:") {
			area, exts = strings.TrimPrefix(area, "DDM:"), []string{".NSD"}
		}
		area = strings.ToUpper(area)
		if !store.ValidName(area) {
			return ""
		}
		for _, d := range dirs {
			for _, ext := range exts {
				if b, err := os.ReadFile(filepath.Join(d, area+ext)); err == nil {
					return string(b)
				}
			}
		}
		return ""
	}
}

// ---------- JCL ----------

func (e *Engine) rebuildJCLIndex() error {
	dir := filepath.Join(e.libraryDir(), "jcl")
	entries, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	files := map[string]string{}
	for _, en := range entries {
		if en.IsDir() || !strings.HasSuffix(en.Name(), ".JCL") {
			continue
		}
		b, err := os.ReadFile(filepath.Join(dir, en.Name()))
		if err != nil {
			return err
		}
		files[strings.TrimSuffix(en.Name(), ".JCL")] = string(b)
	}
	progs, _ := e.Store.Programs()
	known := map[string]bool{}
	for _, p := range progs {
		known[p] = true
	}
	idx := jcl.Build(files, func(n string) bool { return known[n] })
	return writeJSONFile(filepath.Join(e.libraryDir(), "jcl-indice.json"), idx)
}

// Jobs devuelve los pasos de JCL que ejecutan el programa.
func (e *Engine) Jobs(prog string) []jcl.Step {
	var idx jcl.Index
	if err := readJSONFile(filepath.Join(e.libraryDir(), "jcl-indice.json"), &idx); err != nil {
		return nil
	}
	return idx[prog]
}

// ---------- referencias entre programas (vista del sistema) ----------

// Refs es lo que un programa usa de otros objetos, en chico: con esto se arma la vista del
// sistema sin leer el análisis completo de miles de programas.
type Refs struct {
	Version  int            `json:"version,omitempty"`
	Program  string         `json:"programa"`
	Kind     string         `json:"tipo"`
	App      string         `json:"aplicacion,omitempty"`
	Texts    []string       `json:"textos,omitempty"`       // literales: mensajes, títulos (para la búsqueda)
	WorkIn   []int          `json:"work_entrada,omitempty"` // work files que lee
	WorkOut  []int          `json:"work_salida,omitempty"`  // work files que graba
	Comment  string         `json:"comentario,omitempty"`
	Uses     []Use          `json:"usa"`
	Files    []FileUse      `json:"archivos,omitempty"`
	Findings map[string]int `json:"hallazgos,omitempty"`
}

// Use es un objeto que el programa usa: subprograma, programa, subrutina externa, data area,
// mapa o copycode.
type Use struct {
	Kind  string `json:"tipo"`
	Name  string `json:"nombre"`
	Lines []int  `json:"lineas,omitempty"`
}

// FileUse es el uso de un archivo Adabas.
type FileUse struct {
	DDM    string   `json:"ddm"`
	File   int      `json:"file,omitempty"`
	Ops    []string `json:"operaciones"`      // READ, FIND, STORE...
	Keys   []string `json:"claves,omitempty"` // descriptores por los que busca
	Fields []string `json:"campos,omitempty"` // campos que declara en la vista
	Lines  []int    `json:"lineas,omitempty"`
}

// refsVersion cambia cuando Refs suma datos: las referencias anteriores se vuelven a armar.
const refsVersion = 2

func refsOf(a *natural.Analysis, src, app string) *Refs {
	r := &Refs{Version: refsVersion, Program: a.Program, Kind: a.Kind, App: app, Texts: natural.Literals(src, 300)}
	for _, w := range a.WorkFilesIn {
		r.WorkIn = appendUniqInt(r.WorkIn, w.Number)
	}
	for _, w := range a.WorkFilesOut {
		r.WorkOut = appendUniqInt(r.WorkOut, w.Number)
	}
	if a.Review != nil {
		if len(a.Review.Comment) > 0 {
			r.Comment = a.Review.Comment[0]
		}
		r.Findings = map[string]int{}
		for k, v := range a.Review.Counts {
			r.Findings[k] = v
		}
		for _, rel := range a.Review.Relations {
			switch rel.Kind {
			case natural.RelCallnat, natural.RelFetch, natural.RelSubExt, natural.RelDataArea, natural.RelMap, natural.RelCopycode:
				r.Uses = append(r.Uses, Use{Kind: rel.Kind, Name: rel.Name, Lines: rel.Lines})
			}
		}
	}
	byDDM := map[string]*FileUse{}
	var order []string
	viewDDM := map[string]string{}
	for _, v := range a.Data.Roots {
		if v.DDM != "" {
			viewDDM[v.Name] = v.DDM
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
		if name == "" { // END TRANSACTION, BACKOUT: no son de un archivo
			continue
		}
		f := byDDM[name]
		if f == nil {
			f = &FileUse{DDM: name}
			if dd := a.DDMs[name]; dd != nil {
				f.File = dd.File
			}
			byDDM[name] = f
			order = append(order, name)
		}
		f.Ops = appendUniq(f.Ops, d.Statement)
		if d.Descriptor != "" {
			f.Keys = appendUniq(f.Keys, d.Descriptor)
		}
		f.Lines = append(f.Lines, d.Line)
	}
	for _, v := range a.Data.Roots {
		f := byDDM[v.DDM]
		if v.DDM == "" || f == nil {
			continue
		}
		for _, c := range v.Children {
			f.Fields = appendUniq(f.Fields, c.Name)
		}
	}
	for _, n := range order {
		r.Files = append(r.Files, *byDDM[n])
	}
	return r
}

func appendUniqInt(xs []int, x int) []int {
	if slices.Contains(xs, x) {
		return xs
	}
	return append(xs, x)
}

func appendUniq(xs []string, x string) []string {
	for _, y := range xs {
		if y == x {
			return xs
		}
	}
	return append(xs, x)
}

// systemCache guarda las referencias de todos los programas en memoria.
type systemCache struct {
	mu   sync.Mutex
	refs []*Refs
	at   time.Time
	jobs *jobCache
}

func (e *Engine) invalidateSystem() {
	e.sys.mu.Lock()
	e.sys.refs = nil
	e.sys.jobs = nil
	e.sys.mu.Unlock()
}

// AllRefs devuelve las referencias de todos los programas (se arma una vez y se guarda).
func (e *Engine) AllRefs() ([]*Refs, error) {
	e.sys.mu.Lock()
	defer e.sys.mu.Unlock()
	if e.sys.refs != nil {
		return e.sys.refs, nil
	}
	progs, err := e.Store.Programs()
	if err != nil {
		return nil, err
	}
	out := make([]*Refs, 0, len(progs))
	for _, p := range progs {
		var r Refs
		if err := e.Store.ReadJSON(p, &r, "referencias.json"); err == nil && r.Program != "" && r.Version == refsVersion {
			out = append(out, &r)
			continue
		}
		// programas importados antes de que existiera referencias.json
		prog, err := e.Load(p)
		if err != nil || prog.Analysis == nil {
			continue
		}
		src, _ := e.source(p)
		ref := refsOf(prog.Analysis, src, prog.App)
		_ = e.Store.WriteJSON(p, ref, "referencias.json")
		out = append(out, ref)
	}
	e.sys.refs, e.sys.at = out, e.Now()
	return out, nil
}

// Usage es quién usa un programa y dónde corre.
type Usage struct {
	CalledBy []Caller   `json:"llamado_por"`
	Jobs     []jcl.Step `json:"jobs"`
}

// Caller es un programa que usa a otro.
type Caller struct {
	Program string `json:"programa"`
	Kind    string `json:"tipo"` // cómo lo usa: CALLNAT, FETCH, PERFORM, USING...
	Lines   []int  `json:"lineas,omitempty"`
}

// Usages dice qué programas cargados usan el objeto (programa, subprograma, subrutina, data
// area, mapa o copycode) y en qué jobs corre.
func (e *Engine) Usages(name string) (*Usage, error) {
	refs, err := e.AllRefs()
	if err != nil {
		return nil, err
	}
	u := &Usage{CalledBy: []Caller{}, Jobs: e.Jobs(name)}
	for _, r := range refs {
		for _, x := range r.Uses {
			if x.Name == name && r.Program != name {
				u.CalledBy = append(u.CalledBy, Caller{Program: r.Program, Kind: x.Kind, Lines: x.Lines})
			}
		}
	}
	if u.Jobs == nil {
		u.Jobs = []jcl.Step{}
	}
	return u, nil
}

// Hit es un resultado de la búsqueda de impacto.
type Hit struct {
	Program string `json:"programa"`
	How     string `json:"como"`
	Detail  string `json:"detalle,omitempty"`
	Lines   []int  `json:"lineas,omitempty"`
}

// Search busca quién usa un objeto: programa, subprograma, subrutina, data area, mapa, copycode,
// archivo Adabas (DDM o número de file) o campo de Adabas. Es la base del análisis de impacto:
// "si cambio esto, ¿qué programas toco?".
func (e *Engine) Search(q string) ([]Hit, error) {
	q = strings.ToUpper(strings.TrimSpace(q))
	if q == "" {
		return []Hit{}, nil
	}
	refs, err := e.AllRefs()
	if err != nil {
		return nil, err
	}
	hits := []Hit{}
	for _, r := range refs {
		for _, x := range r.Uses {
			if x.Name == q {
				hits = append(hits, Hit{Program: r.Program, How: x.Kind, Lines: x.Lines})
			}
		}
		for _, f := range r.Files {
			switch {
			case f.DDM == q || f.File > 0 && fmt.Sprint(f.File) == strings.TrimLeft(q, "0"):
				hits = append(hits, Hit{Program: r.Program, How: "archivo Adabas", Detail: fmt.Sprintf("%s: %s", f.DDM, strings.Join(f.Ops, ", ")), Lines: f.Lines})
			case contains(f.Keys, q):
				hits = append(hits, Hit{Program: r.Program, How: "busca por el campo", Detail: fmt.Sprintf("%s (%s)", f.DDM, strings.Join(f.Ops, ", ")), Lines: f.Lines})
			case contains(f.Fields, q):
				hits = append(hits, Hit{Program: r.Program, How: "usa el campo", Detail: "vista de " + f.DDM + ": " + strings.Join(f.Ops, ", "), Lines: f.Lines})
			}
		}
	}
	for _, s := range e.Jobs(q) {
		hits = append(hits, Hit{Program: q, How: "corre en el job", Detail: fmt.Sprintf("%s, paso %s (%s)", s.Job, s.Step, s.File)})
	}
	sort.SliceStable(hits, func(i, j int) bool { return hits[i].Program < hits[j].Program })
	return hits, nil
}

func contains(xs []string, x string) bool {
	for _, y := range xs {
		if y == x {
			return true
		}
	}
	return false
}

// SystemSummary es el resumen de todo lo cargado.
type SystemSummary struct {
	Programs  int            `json:"programas"`
	ByKind    map[string]int `json:"por_tipo"`
	Files     []FileSummary  `json:"archivos"`
	Called    []CalledObject `json:"mas_usados"`
	Missing   []CalledObject `json:"no_cargados"` // se llaman pero no están cargados
	Findings  map[string]int `json:"hallazgos"`
	WithJobs  int            `json:"con_job"`
	Generated time.Time      `json:"generado"`
}

// FileSummary: qué programas leen y graban un archivo Adabas.
type FileSummary struct {
	DDM     string   `json:"ddm"`
	File    int      `json:"file,omitempty"`
	Readers []string `json:"leen"`
	Writers []string `json:"graban"`
}

// CalledObject: un subprograma, programa o subrutina y cuántos programas lo usan.
type CalledObject struct {
	Name  string   `json:"nombre"`
	Kind  string   `json:"tipo"`
	Count int      `json:"usos"`
	By    []string `json:"usado_por,omitempty"`
}

// System resume la aplicación cargada: archivos Adabas y quién los lee o graba, los objetos más
// usados y los que se llaman pero no están cargados.
func (e *Engine) System() (*SystemSummary, error) {
	refs, err := e.AllRefs()
	if err != nil {
		return nil, err
	}
	s := &SystemSummary{Programs: len(refs), ByKind: map[string]int{}, Findings: map[string]int{}, Files: []FileSummary{}, Called: []CalledObject{}, Missing: []CalledObject{}, Generated: e.sys.at}
	files := map[string]*FileSummary{}
	called := map[string]*CalledObject{}
	loaded := map[string]bool{}
	for _, r := range refs {
		loaded[r.Program] = true
	}
	var idx jcl.Index
	_ = readJSONFile(filepath.Join(e.libraryDir(), "jcl-indice.json"), &idx)
	for _, r := range refs {
		s.ByKind[r.Kind]++
		for k, v := range r.Findings {
			s.Findings[k] += v
		}
		if len(idx[r.Program]) > 0 {
			s.WithJobs++
		}
		for _, f := range r.Files {
			fs := files[f.DDM]
			if fs == nil {
				fs = &FileSummary{DDM: f.DDM, File: f.File}
				files[f.DDM] = fs
			}
			if fs.File == 0 {
				fs.File = f.File
			}
			write := false
			for _, op := range f.Ops {
				write = write || op == "STORE" || op == "UPDATE" || op == "DELETE"
			}
			if write {
				fs.Writers = append(fs.Writers, r.Program)
			} else {
				fs.Readers = append(fs.Readers, r.Program)
			}
		}
		for _, u := range r.Uses {
			switch u.Kind {
			case natural.RelCallnat, natural.RelFetch, natural.RelSubExt:
			default:
				continue
			}
			c := called[u.Name]
			if c == nil {
				c = &CalledObject{Name: u.Name, Kind: u.Kind}
				called[u.Name] = c
			}
			c.Count++
			if len(c.By) < 50 {
				c.By = append(c.By, r.Program)
			}
		}
	}
	for _, f := range files {
		if f.Readers == nil {
			f.Readers = []string{}
		}
		if f.Writers == nil {
			f.Writers = []string{}
		}
		s.Files = append(s.Files, *f)
	}
	sort.Slice(s.Files, func(i, j int) bool {
		a, b := len(s.Files[i].Readers)+len(s.Files[i].Writers), len(s.Files[j].Readers)+len(s.Files[j].Writers)
		if a != b {
			return a > b
		}
		return s.Files[i].DDM < s.Files[j].DDM
	})
	for _, c := range called {
		if !loaded[c.Name] && c.Kind != natural.RelSubExt {
			s.Missing = append(s.Missing, *c)
		}
		s.Called = append(s.Called, *c)
	}
	byCount := func(xs []CalledObject) {
		sort.Slice(xs, func(i, j int) bool {
			if xs[i].Count != xs[j].Count {
				return xs[i].Count > xs[j].Count
			}
			return xs[i].Name < xs[j].Name
		})
	}
	byCount(s.Called)
	byCount(s.Missing)
	if len(s.Called) > 50 {
		s.Called = s.Called[:50]
	}
	if len(s.Missing) > 100 {
		s.Missing = s.Missing[:100]
	}
	return s, nil
}

// ---------- hallazgos descartados ----------

// DismissFinding marca un hallazgo como "no es un problema" (o lo restaura, con by == "").
func (e *Engine) DismissFinding(prog, key, by, reason string) (*Program, error) {
	if err := e.dismiss(prog, key, by, reason); err != nil {
		return nil, err
	}
	return e.Load(prog)
}

func (e *Engine) dismiss(prog, key, by, reason string) error {
	defer e.Store.Lock(prog)()
	if !e.Store.Exists(prog) {
		return os.ErrNotExist
	}
	if !store.ValidName(strings.ToUpper(key)) {
		return errors.New("clave de hallazgo inválida")
	}
	d := map[string]natural.Dismissal{}
	_ = e.Store.ReadJSON(prog, &d, "descartes.json")
	if by == "" {
		delete(d, key)
	} else {
		d[key] = natural.Dismissal{By: by, Reason: reason, At: e.Now()}
	}
	if err := e.Store.WriteJSON(prog, d, "descartes.json"); err != nil {
		return err
	}
	e.invalidateSystem()
	return nil
}

// markDismissed marca los hallazgos descartados y recalcula los totales sin ellos.
func (e *Engine) markDismissed(p *Program) {
	if p.Analysis == nil || p.Analysis.Review == nil {
		return
	}
	d := map[string]natural.Dismissal{}
	_ = e.Store.ReadJSON(p.Name, &d, "descartes.json")
	r := p.Analysis.Review
	r.Counts = map[string]int{}
	for i := range r.Findings {
		f := &r.Findings[i]
		if f.Key == "" {
			f.Key = natural.FindingKey(*f)
		}
		f.Dismissed = nil
		if x, ok := d[f.Key]; ok {
			x := x
			f.Dismissed = &x
			continue
		}
		r.Counts[f.Severity]++
	}
}

func writeJSONFile(path string, v any) error {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	return store.WriteFile(path, append(b, '\n'))
}

func readJSONFile(path string, v any) error {
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	return json.Unmarshal(b, v)
}
