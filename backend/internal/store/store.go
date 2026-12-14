// Package store guarda todo en carpetas, para que el registro de pruebas se pueda versionar
// con git y auditar sin la herramienta:
//
//	<raiz>/ntl.json                          configuración (runner, máscaras)
//	<raiz>/programas/<PROG>/fuente/           fuente y data areas
//	<raiz>/programas/<PROG>/analisis.json
//	<raiz>/programas/<PROG>/casos.json
//	<raiz>/programas/<PROG>/corridas/<ID>/    corrida.json, <CASO>/entradas, <CASO>/salidas
//	<raiz>/programas/<PROG>/linea-base/<CASO>/ salidas aprobadas
//	<raiz>/programas/<PROG>/linea-base.json   de qué corrida salió cada caso, quién y cuándo lo aprobó
//	<raiz>/programas/<PROG>/aprobaciones.json historial de quién fijó la línea base y cuándo
package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
)

// Store es la raíz de trabajo.
type Store struct {
	Root  string
	locks sync.Map // programa → *sync.Mutex: serializa las escrituras de cada programa
}

// Open abre (y crea) la carpeta de trabajo.
func Open(root string) (*Store, error) {
	abs, err := filepath.Abs(root) // los runners pueden cambiar de carpeta: siempre rutas absolutas
	if err != nil {
		return nil, err
	}
	root = abs
	if err := os.MkdirAll(filepath.Join(root, "programas"), 0o755); err != nil {
		return nil, err
	}
	return &Store{Root: root}, nil
}

var nameRe = regexp.MustCompile(`^[A-Z0-9#@$_-]{1,32}$`)

// ValidName valida un nombre de programa, caso o corrida (se usa como carpeta).
func ValidName(s string) bool { return nameRe.MatchString(s) }

// ProgramDir devuelve la carpeta del programa (valida el nombre para evitar rutas fuera de la raíz).
func (s *Store) ProgramDir(prog string) (string, error) {
	if !ValidName(prog) {
		return "", fmt.Errorf("nombre de programa inválido: %q", prog)
	}
	return filepath.Join(s.Root, "programas", prog), nil
}

// Path une partes debajo de la carpeta del programa, validando cada una.
func (s *Store) Path(prog string, parts ...string) (string, error) {
	dir, err := s.ProgramDir(prog)
	if err != nil {
		return "", err
	}
	for _, p := range parts {
		if p == "" || strings.Contains(p, "..") || strings.ContainsAny(p, `/\:`) {
			return "", fmt.Errorf("ruta inválida: %q", p)
		}
	}
	return filepath.Join(append([]string{dir}, parts...)...), nil
}

// Programs lista los programas cargados.
func (s *Store) Programs() ([]string, error) {
	entries, err := os.ReadDir(filepath.Join(s.Root, "programas"))
	if err != nil {
		return nil, err
	}
	var out []string
	for _, e := range entries {
		if e.IsDir() && ValidName(e.Name()) {
			out = append(out, e.Name())
		}
	}
	sort.Strings(out)
	return out, nil
}

// ReadJSON lee un JSON debajo del programa. Devuelve os.ErrNotExist si no está.
func (s *Store) ReadJSON(prog string, v any, parts ...string) error {
	p, err := s.Path(prog, parts...)
	if err != nil {
		return err
	}
	b, err := os.ReadFile(p)
	if err != nil {
		return err
	}
	return json.Unmarshal(b, v)
}

// WriteJSON escribe un JSON con sangría (legible en un diff de git), de forma atómica.
func (s *Store) WriteJSON(prog string, v any, parts ...string) error {
	p, err := s.Path(prog, parts...)
	if err != nil {
		return err
	}
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	return WriteFile(p, append(b, '\n'))
}

// WriteFile escribe un archivo creando las carpetas, de forma atómica.
func WriteFile(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// Lock serializa las operaciones de un programa que leen y escriben varios archivos (importar,
// correr, aprobar...). Programas distintos no se esperan entre sí: se pueden correr en paralelo.
func (s *Store) Lock(prog string) func() {
	m, _ := s.locks.LoadOrStore(strings.ToUpper(prog), &sync.Mutex{})
	mu := m.(*sync.Mutex)
	mu.Lock()
	return mu.Unlock
}

// Exists dice si el programa existe.
func (s *Store) Exists(prog string) bool {
	dir, err := s.ProgramDir(prog)
	if err != nil {
		return false
	}
	_, err = os.Stat(dir)
	return err == nil
}

// Runs lista los IDs de corridas del programa, la más nueva primero.
func (s *Store) Runs(prog string) ([]string, error) {
	dir, err := s.Path(prog, "corridas")
	if err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []string
	for _, e := range entries {
		if e.IsDir() && ValidName(e.Name()) {
			out = append(out, e.Name())
		}
	}
	sort.Sort(sort.Reverse(sort.StringSlice(out)))
	return out, nil
}

// CopyDir copia una carpeta (sin subcarpetas anidadas más allá de las que haya).
func CopyDir(src, dst string) error {
	return filepath.WalkDir(src, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(src, p)
		target := filepath.Join(dst, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		return WriteFile(target, b)
	})
}
