package natural

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// DDM es la definición de un archivo Adabas para Natural (el .NSD exportado): número de archivo
// y, por cada campo, nombre corto, nombre largo, formato, si es descriptor y la observación.
type DDM struct {
	Name   string     `json:"nombre"`
	DBID   int        `json:"db,omitempty"`
	File   int        `json:"file,omitempty"`
	Fields []DDMField `json:"campos,omitempty"`
}

// DDMField es un campo del DDM.
type DDMField struct {
	Level      int    `json:"nivel"`
	Short      string `json:"corto"`
	Name       string `json:"nombre"`
	Type       string `json:"tipo,omitempty"` // M (múltiple), P (grupo periódico), G (grupo)
	Format     string `json:"formato,omitempty"`
	Length     int    `json:"largo,omitempty"`
	Decimals   int    `json:"decimales,omitempty"`
	Descriptor string `json:"descriptor,omitempty"` // D descriptor · U único · S superdescriptor · P fonético · H hiperdescriptor · N no descriptor
	Remark     string `json:"observacion,omitempty"`
}

// IsKey dice si se puede buscar por el campo (FIND, READ BY, HISTOGRAM).
func (f DDMField) IsKey() bool {
	return f.Descriptor != "" && f.Descriptor != "N"
}

// Field busca un campo por nombre largo o corto.
func (d *DDM) Field(name string) (DDMField, bool) {
	name = strings.ToUpper(name)
	// calificado con la vista (VISTA.CAMPO) y con índice de múltiple o periódico (CAMPO(1))
	if i := strings.LastIndexByte(name, '.'); i >= 0 {
		name = name[i+1:]
	}
	if i := strings.IndexByte(name, '('); i > 0 {
		name = strings.TrimSpace(name[:i])
	}
	for _, f := range d.Fields {
		if f.Name == name || f.Short == name {
			return f, true
		}
	}
	return DDMField{}, false
}

var (
	ddmHeadRe = regexp.MustCompile(`DB:\s*(\d+)\s+FILE:\s*(\d+)\s*-\s*(\S+)`)
	ddmLenRe  = regexp.MustCompile(`^(\d+)(?:\.(\d+))?$`)
)

// ParseDDM lee un DDM exportado. Las columnas se ubican con la línea de títulos
// ("T L DB Name F Leng S D Remark"), que es como lo exporta Natural.
func ParseDDM(name, src string) *DDM {
	d := &DDM{Name: strings.ToUpper(name)}
	cols := map[string]int{}
	for _, raw := range strings.Split(strings.ReplaceAll(src, "\r\n", "\n"), "\n") {
		line := strings.TrimRight(raw, " \t\r")
		if m := ddmHeadRe.FindStringSubmatch(line); m != nil && d.File == 0 {
			d.DBID, _ = strconv.Atoi(m[1])
			d.File, _ = strconv.Atoi(m[2])
			if d.Name == "" {
				d.Name = m[3]
			}
			continue
		}
		if strings.HasPrefix(line, "T L DB Name") {
			for _, c := range []string{"T", "L", "DB", "Name", "F", "Leng", "S", "D", "Remark"} {
				if i := colIndex(line, c); i >= 0 {
					cols[c] = i
				}
			}
			continue
		}
		if len(cols) < 8 || strings.HasPrefix(strings.TrimSpace(line), "*") || strings.HasPrefix(line, "-") {
			continue
		}
		at := func(c string, w int) string {
			i, ok := cols[c]
			if !ok || i >= len(line) {
				return ""
			}
			end := i + w
			if end > len(line) || w <= 0 {
				end = len(line)
			}
			return strings.TrimSpace(line[i:end])
		}
		lvl, err := strconv.Atoi(at("L", 1))
		short := at("DB", 2)
		if err != nil || len(short) != 2 {
			continue // continuación (HD=, comentarios de superdescriptores)
		}
		f := DDMField{
			Level:      lvl,
			Short:      strings.ToUpper(short),
			Name:       strings.ToUpper(at("Name", cols["F"]-cols["Name"])),
			Type:       at("T", 1),
			Format:     at("F", 1),
			Descriptor: at("D", 1),
			Remark:     at("Remark", 0),
		}
		if m := ddmLenRe.FindStringSubmatch(at("Leng", cols["S"]-cols["Leng"])); m != nil {
			f.Length, _ = strconv.Atoi(m[1])
			f.Decimals, _ = strconv.Atoi(m[2])
		}
		if f.Name != "" {
			d.Fields = append(d.Fields, f)
		}
	}
	return d
}

// colIndex ubica un título de columna como palabra (no dentro de otra).
func colIndex(line, word string) int {
	for i := 0; i+len(word) <= len(line); i++ {
		if line[i:i+len(word)] != word {
			continue
		}
		before := i == 0 || line[i-1] == ' '
		after := i+len(word) == len(line) || line[i+len(word)] == ' '
		if before && after {
			return i
		}
	}
	return -1
}

// ddmPrefix es como se piden los DDM al cargador: "DDM:CLIENTES".
const ddmPrefix = "DDM:"

// loadDDMs carga los DDM de las vistas y completa el formato de los campos de la vista que no lo
// declaran (se hace antes de analizar las reglas, para que los campos tengan formato).
func (a *Analysis) loadDDMs() {
	if a.Data == nil {
		return
	}
	full := map[string]*DDM{}
	a.ddmFull = full
	for _, v := range a.Data.Roots {
		if v.DDM == "" {
			continue
		}
		d, ok := full[v.DDM]
		if !ok {
			src := a.load(ddmPrefix + v.DDM)
			if src == "" {
				full[v.DDM] = nil
				continue
			}
			d = ParseDDM(v.DDM, src)
			full[v.DDM] = d
		}
		if d == nil {
			continue
		}
		var walk func([]*Field)
		walk = func(fs []*Field) {
			for _, f := range fs {
				if df, ok := d.Field(f.Name); ok && f.Format == "" && len(f.Children) == 0 && df.Format != "" {
					f.Format, f.Length, f.Decimals = df.Format, df.Length, df.Decimals
				}
				walk(f.Children)
			}
		}
		walk(v.Children)
	}
	for name, d := range full {
		if d == nil {
			a.Warnings = append(a.Warnings, fmt.Sprintf("No se cargó el DDM %s: no se pueden controlar sus descriptores ni sus formatos. Subí el .NSD.", name))
		}
	}
}

// condenseDDMs guarda, por DDM, el número de archivo y los campos que usa el programa (los de
// las vistas y los descriptores por los que busca).
func (a *Analysis) condenseDDMs() {
	for name, d := range a.ddmFull {
		if d == nil {
			continue
		}
		if a.DDMs == nil {
			a.DDMs = map[string]*DDM{}
		}
		// solo los campos que declara alguna vista o por los que busca
		used := map[string]bool{}
		for _, v := range a.Data.Roots {
			if v.DDM != name {
				continue
			}
			var walk func([]*Field)
			walk = func(fs []*Field) {
				for _, f := range fs {
					used[f.Name] = true
					walk(f.Children)
				}
			}
			walk(v.Children)
		}
		for _, acc := range a.Adabas {
			if acc.DDM == name && acc.Descriptor != "" {
				used[strings.ToUpper(acc.Descriptor)] = true
			}
		}
		c := &DDM{Name: d.Name, DBID: d.DBID, File: d.File}
		for _, f := range d.Fields {
			if used[f.Name] || used[f.Short] {
				c.Fields = append(c.Fields, f)
			}
		}
		a.DDMs[name] = c
	}
}

// ddmChecks controla los accesos a Adabas contra el DDM: buscar por un campo que no es
// descriptor (Adabas responde 61) o que no existe, y formatos de la vista distintos del DDM.
func (rv *reviewer) ddmChecks() {
	a := rv.a
	if len(a.ddmFull) == 0 && len(a.DDMs) == 0 {
		return
	}
	for _, acc := range a.Adabas {
		d := a.ddmOf(acc)
		if d == nil || acc.Descriptor == "" || acc.Descriptor == "ISN" {
			continue
		}
		switch acc.Statement {
		case "FIND", "READ", "HISTOGRAM":
		default:
			continue
		}
		f, ok := a.fullDDMField(d, acc.Descriptor)
		switch {
		case !ok:
			rv.add(Finding{Severity: SevHigh, Category: CatAdabas, Line: acc.Line, Field: acc.Descriptor,
				Message: fmt.Sprintf("%s por %s, que no está en el DDM %s (file %d): no compila o busca otro campo.", acc.Statement, acc.Descriptor, d.Name, d.File),
				Hint:    "Revisar el nombre del campo contra el DDM."})
		case !f.IsKey():
			rv.add(Finding{Severity: SevHigh, Category: CatAdabas, Line: acc.Line, Field: acc.Descriptor,
				Message: fmt.Sprintf("%s por %s, que en el DDM %s (file %d) no es descriptor: Adabas responde 61 y el programa cancela (NAT3061).", acc.Statement, acc.Descriptor, d.Name, d.File),
				Hint:    "Buscar por un descriptor del archivo, o leer secuencial (READ PHYSICAL) y filtrar con ACCEPT/REJECT."})
		}
	}
	for _, v := range a.Data.Roots {
		d := a.ddmOf(DBAccess{DDM: v.DDM})
		if v.DDM == "" || d == nil {
			continue
		}
		var walk func([]*Field)
		walk = func(fs []*Field) {
			for _, f := range fs {
				walk(f.Children)
				df, ok := d.Field(f.Name)
				if !ok || f.Format == "" || df.Format == "" || len(f.Children) > 0 {
					continue
				}
				if f.Format != df.Format || f.Length != df.Length || f.Decimals != df.Decimals {
					rv.add(Finding{Severity: SevMed, Category: CatFormat, Field: f.Name,
						Message: fmt.Sprintf("En la vista %s, %s está definido como %s y en el DDM %s es %s: el dato se convierte al leer y grabar (puede truncarse o dar error).",
							v.Name, f.Name, fmtField(f.Format, f.Length, f.Decimals), d.Name, fmtField(df.Format, df.Length, df.Decimals)),
						Hint: "Usar en la vista el mismo formato que el DDM, o no declararlo (lo toma del DDM)."})
				}
			}
		}
		walk(v.Children)
	}
}

func (a *Analysis) ddmOf(acc DBAccess) *DDM {
	name := acc.DDM
	for _, v := range a.Data.Roots {
		if name == "" && v.Name == acc.View {
			name = v.DDM
		}
	}
	if d := a.ddmFull[name]; d != nil {
		return d
	}
	return a.DDMs[name]
}

// fullDDMField busca el campo en el DDM condensado (que guarda los campos usados, incluidos
// los descriptores por los que se busca).
func (a *Analysis) fullDDMField(d *DDM, name string) (DDMField, bool) {
	if full := a.ddmFull[d.Name]; full != nil {
		return full.Field(name)
	}
	return d.Field(name)
}

func fmtField(format string, length, dec int) string {
	s := format + strconv.Itoa(length)
	if dec > 0 {
		s += "." + strconv.Itoa(dec)
	}
	return s
}
