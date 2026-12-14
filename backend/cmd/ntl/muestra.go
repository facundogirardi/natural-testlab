package main

import (
	"encoding/csv"
	"fmt"
	"io"
	"math/rand/v2"
	"os"
	"sort"
	"strconv"
	"strings"
)

// Muestreo de hallazgos para medir la precisión de la revisión del código: ntl calibrar arma una
// planilla con hallazgos al azar (programa, línea, código y mensaje), alguien que conoce los
// programas marca en la columna "real" si es un problema de verdad, y ntl calibrar -verificar
// calcula la precisión por categoría. Así se sabe qué tan confiables son los hallazgos y cuáles
// hay que ajustar.

type sampleRow struct {
	prog, sev, cat, field, msg, code string
	line                             int
}

type sampler struct {
	n, seen int
	sev     map[string]bool
	rows    []sampleRow
	rnd     *rand.Rand
}

func newSampler(n int, sevs string, seed uint64) *sampler {
	s := &sampler{n: n, sev: map[string]bool{}, rnd: rand.New(rand.NewPCG(seed, 7))}
	for _, x := range strings.Split(sevs, ",") {
		s.sev[strings.TrimSpace(x)] = true
	}
	return s
}

// add usa muestreo de reservorio: cada hallazgo tiene la misma chance sin guardarlos todos.
func (s *sampler) add(r sampleRow) {
	if s == nil || !s.sev[r.sev] {
		return
	}
	s.seen++
	if len(s.rows) < s.n {
		s.rows = append(s.rows, r)
		return
	}
	if j := s.rnd.IntN(s.seen); j < s.n {
		s.rows[j] = r
	}
}

var sampleHeader = []string{"programa", "linea", "severidad", "categoria", "campo", "hallazgo", "codigo", "real (si/no)", "comentario"}

func (s *sampler) write(path string) error {
	sort.Slice(s.rows, func(i, j int) bool {
		if s.rows[i].cat != s.rows[j].cat {
			return s.rows[i].cat < s.rows[j].cat
		}
		return s.rows[i].prog < s.rows[j].prog
	})
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()
	f.WriteString("\ufeff") // para que Excel lo abra en UTF-8
	w := csv.NewWriter(f)
	w.Comma = ';' // Excel en castellano separa con punto y coma
	w.Write(sampleHeader)
	for _, r := range s.rows {
		line := ""
		if r.line > 0 {
			line = strconv.Itoa(r.line)
		}
		w.Write([]string{r.prog, line, r.sev, r.cat, r.field, r.msg, r.code, "", ""})
	}
	w.Flush()
	return w.Error()
}

// verificar lee una planilla marcada y muestra la precisión por categoría.
func verificar(path string) (int, error) {
	f, err := os.Open(path)
	if err != nil {
		return 2, err
	}
	defer f.Close()
	b, err := io.ReadAll(f)
	if err != nil {
		return 2, err
	}
	text := strings.TrimPrefix(string(b), "\ufeff")
	r := csv.NewReader(strings.NewReader(text))
	r.Comma = ';'
	if !strings.Contains(strings.SplitN(text, "\n", 2)[0], ";") {
		r = csv.NewReader(strings.NewReader(text)) // guardada con comas
	}
	r.FieldsPerRecord = -1
	recs, err := r.ReadAll()
	if err != nil {
		return 2, err
	}
	if len(recs) < 2 {
		return 2, fmt.Errorf("%s no tiene filas", path)
	}
	col := map[string]int{}
	for i, h := range recs[0] {
		col[strings.ToLower(strings.TrimSpace(h))] = i
	}
	ci, okC := col["categoria"]
	ri, okR := col["real (si/no)"]
	si, okS := col["severidad"]
	if !okC || !okR || !okS {
		return 2, fmt.Errorf("faltan las columnas categoria, severidad o \"real (si/no)\"")
	}
	type acc struct{ yes, no int }
	by := map[string]*acc{}
	var order []string
	total, pending := acc{}, 0
	for _, rec := range recs[1:] {
		if len(rec) <= ri || len(rec) <= ci || len(rec) <= si {
			continue
		}
		k := rec[si] + " · " + rec[ci]
		a := by[k]
		if a == nil {
			a = &acc{}
			by[k] = a
			order = append(order, k)
		}
		switch strings.ToLower(strings.TrimSpace(rec[ri])) {
		case "si", "sí", "s", "x", "1", "real":
			a.yes++
			total.yes++
		case "no", "n", "0":
			a.no++
			total.no++
		default:
			pending++
		}
	}
	sort.Strings(order)
	fmt.Printf("%-48s %6s %6s %10s\n", "Categoría", "reales", "falsos", "precisión")
	for _, k := range order {
		a := by[k]
		if a.yes+a.no == 0 {
			continue
		}
		fmt.Printf("%-48s %6d %6d %9d%%\n", k, a.yes, a.no, a.yes*100/(a.yes+a.no))
	}
	if total.yes+total.no > 0 {
		fmt.Printf("%-48s %6d %6d %9d%%\n", "TOTAL", total.yes, total.no, total.yes*100/(total.yes+total.no))
	}
	if pending > 0 {
		fmt.Printf("\nSin marcar: %d (poné si o no en la columna \"real (si/no)\").\n", pending)
	}
	fmt.Println("\nLas categorías con precisión baja son las que hay que ajustar en el analizador: mandá los falsos con su comentario.")
	return 0, nil
}
