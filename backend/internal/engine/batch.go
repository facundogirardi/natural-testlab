package engine

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"natural-testlab/internal/store"
)

// BatchResult es el resultado de un programa en una corrida de varios.
type BatchResult struct {
	Program string  `json:"programa"`
	RunID   string  `json:"corrida,omitempty"`
	Summary Summary `json:"resumen"`
	Adabas  string  `json:"adabas,omitempty"`
	Error   string  `json:"error,omitempty"` // no se pudo ejecutar (no existe, sin casos, cancelado...)
	Millis  int64   `json:"duracion_ms"`
}

// Status resume el resultado: "error" (no corrió), "fallo" (algún caso falló o dio error),
// "nuevo" (hay casos sin línea base) o "paso".
func (b BatchResult) Status() string {
	switch {
	case b.Error != "":
		return "error"
	case b.Summary.Failed > 0 || b.Summary.Errors > 0:
		return "fallo"
	case b.Summary.New > 0:
		return "nuevo"
	}
	return "paso"
}

// DefaultParallel es cuántos programas se corren a la vez si no se indica: en el mainframe cada
// caso es un job, así que se es más prudente para no llenar la cola.
func (e *Engine) DefaultParallel() int {
	if e.IsHost() {
		return 2
	}
	return 4
}

// MaxParallel limita la cantidad de programas simultáneos.
const MaxParallel = 32

// ProgramNames lista los programas cargados.
func (e *Engine) ProgramNames() ([]string, error) {
	return e.Store.Programs()
}

// RunMany ejecuta todos los casos de varios programas, hasta parallel a la vez. Programas
// distintos no se esperan entre sí. done (opcional) se llama cuando termina cada uno, en el
// orden en que terminan; el resultado vuelve en el orden pedido.
func (e *Engine) RunMany(ctx context.Context, progs []string, opt RunOptions, parallel int, done func(BatchResult)) ([]BatchResult, error) {
	if len(progs) == 0 {
		return nil, errors.New("no hay programas para ejecutar")
	}
	seen := map[string]bool{}
	var list []string
	for _, p := range progs {
		p = strings.ToUpper(strings.TrimSpace(p))
		if p == "" || seen[p] {
			continue
		}
		if !store.ValidName(p) {
			return nil, fmt.Errorf("nombre de programa inválido: %s", p)
		}
		seen[p] = true
		list = append(list, p)
	}
	if parallel <= 0 {
		parallel = e.DefaultParallel()
	}
	parallel = min(parallel, MaxParallel, len(list))

	out := make([]BatchResult, len(list))
	var mu sync.Mutex
	sem := make(chan struct{}, parallel)
	var wg sync.WaitGroup
	for i, p := range list {
		wg.Add(1)
		go func() {
			defer wg.Done()
			res := BatchResult{Program: p}
			acquired := false
			select {
			case sem <- struct{}{}:
				acquired = true
			case <-ctx.Done():
			}
			if !acquired || ctx.Err() != nil {
				res.Error = "cancelado"
			} else {
				start := time.Now()
				r, err := e.RunCasesWith(ctx, p, nil, opt)
				res.Millis = time.Since(start).Milliseconds()
				if err != nil {
					res.Error = err.Error()
				} else {
					res.RunID, res.Summary, res.Adabas = r.ID, r.Summary, r.Adabas
				}
			}
			if acquired {
				<-sem
			}
			out[i] = res
			if done != nil {
				mu.Lock()
				done(res)
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	return out, nil
}

// WorstStatus devuelve el código de salida de una corrida de varios programas: 2 si alguno no se
// pudo ejecutar, 1 si falló algún caso, 3 si hay casos nuevos sin línea base, 0 si todo pasó.
func WorstStatus(rs []BatchResult) int {
	code := 0
	for _, r := range rs {
		switch r.Status() {
		case "error":
			return 2
		case "fallo":
			code = 1
		case "nuevo":
			if code == 0 {
				code = 3
			}
		}
	}
	return code
}

// BatchTotals suma los resultados de todos los programas.
func BatchTotals(rs []BatchResult) (s Summary, byStatus map[string]int) {
	byStatus = map[string]int{}
	for _, r := range rs {
		byStatus[r.Status()]++
		s.Total += r.Summary.Total
		s.Passed += r.Summary.Passed
		s.Failed += r.Summary.Failed
		s.New += r.Summary.New
		s.Errors += r.Summary.Errors
		s.Skipped += r.Summary.Skipped
	}
	return s, byStatus
}

// SortByStatus ordena primero lo que hay que mirar: no corrió, falló, nuevos, pasó.
func SortByStatus(rs []BatchResult) {
	rank := map[string]int{"error": 0, "fallo": 1, "nuevo": 2, "paso": 3}
	sort.SliceStable(rs, func(i, j int) bool { return rank[rs[i].Status()] < rank[rs[j].Status()] })
}
