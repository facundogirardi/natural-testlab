// Package runner ejecuta un caso de prueba: en el mainframe (Zowe CLI + NATBATCH) o con un
// comando local (un programa migrado a Go, o un simulador).
package runner

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// Config es la configuración de ejecución (archivo ntl.json en la raíz de trabajo).
type Config struct {
	Runner  string        `json:"runner"` // comando | zowe
	Command CommandConfig `json:"comando"`
	Zowe    ZoweConfig    `json:"zowe"`
	Online  OnlineConfig  `json:"online"`
	Adabas  AdabasConfig  `json:"adabas"`
	// Coverage: cobertura medida con la copia instrumentada del programa.
	Coverage CoverageConfig `json:"cobertura"`
	// Masks son expresiones regulares de lo que cambia en cada corrida (fecha, hora, número de
	// página, JOBID): se reemplazan antes de comparar los reportes con la línea base.
	Masks []string `json:"mascaras"`
}

// AdabasConfig dice cómo se prueban los programas que graban en Adabas. Por defecto los STORE,
// UPDATE y DELETE se simulan: se corre una copia del programa que, en lugar de grabar, deja lo que
// habría grabado en un work file. Solo los casos marcados "escribir en Adabas" graban de verdad.
type AdabasConfig struct {
	Mode     string `json:"modo"`                 // simulado (por defecto) | real: si las pruebas graban en Adabas
	WorkFile int    `json:"work_file_simulacion"` // work file de captura, por defecto 32
}

// CoverageConfig dice si se mide la cobertura real: cada caso corre una copia del programa con
// una sonda en cada regla (IF, WHEN, VALUE...) que graba el id de la regla en un work file. Con
// eso se sabe qué reglas ejecutó de verdad el programa. Activado por defecto.
type CoverageConfig struct {
	Measure  *bool `json:"medir,omitempty"` // por defecto true
	WorkFile int   `json:"work_file"`       // work file de las sondas, por defecto 31
}

// On dice si se mide la cobertura.
func (c CoverageConfig) On() bool { return c.Measure == nil || *c.Measure }

// OnlineConfig dice cómo se alimentan los INPUT cuando un online corre en batch (CMOBJIN).
type OnlineConfig struct {
	Delimiter string `json:"delimitador"`   // separador de campos (parámetro ID de Natural), por defecto ","
	KeyPrefix string `json:"prefijo_tecla"` // comando de terminal para simular una tecla, por defecto "%K"
}

// CommandConfig ejecuta un programa local.
type CommandConfig struct {
	// Args es el comando y sus argumentos. Se reemplazan {programa}, {caso}, {entrada} y {salida}.
	// No pasa por un shell.
	Args       []string `json:"args"`
	Dir        string   `json:"dir,omitempty"`
	TimeoutSec int      `json:"timeout_seg,omitempty"`
}

// DefaultConfig es la configuración inicial (el comando se reemplaza por el simulador de
// ejemplo si se lo encuentra; ver engine.LoadConfig).
func DefaultConfig() Config {
	return Config{
		Runner:   "comando",
		Command:  CommandConfig{Args: []string{"./mi-programa", "{programa}"}, TimeoutSec: 120},
		Zowe:     DefaultZowe(),
		Online:   OnlineConfig{Delimiter: ",", KeyPrefix: "%K"},
		Adabas:   AdabasConfig{Mode: "simulado", WorkFile: 32},
		Coverage: CoverageConfig{WorkFile: 31},
		Masks: []string{
			`\b\d{2}/\d{2}/\d{2,4}\b`,  // fechas dd/mm/aa
			`\b\d{2}:\d{2}(:\d{2})?\b`, // horas
			`\bPAGE\s+\d+\b`,           // número de página
			`\b(JOB|J)\d{5,7}\b`,       // JOBID
		},
	}
}

// File es un archivo de entrada o salida del caso.
type File struct {
	DD    string `json:"dd"`              // CMWKF01, CMPRT01, CMPRINT, CMOBJIN...
	Path  string `json:"ruta,omitempty"`  // local
	LRECL int    `json:"lrecl,omitempty"` // para crear los datasets de salida
	What  string `json:"que"`             // descripción: "work file 2 (#APLICADO)"
}

// Job es un caso listo para ejecutar: las entradas ya están en InputDir.
type Job struct {
	Program   string
	CaseID    string
	Kind      string // batch | online | subprograma
	InputDir  string
	OutputDir string
	Inputs    []File
	Outputs   []File // salidas esperadas (para pedirlas o asignar los datasets)
	Reports   []int  // números de reporte (0 = CMPRINT)
	// Adabas es "simulado" (corre la copia sin STORE/UPDATE/DELETE de Source), "real" (graba en
	// Adabas) o "" (el programa no graba).
	Adabas string
	// Source es la copia de prueba del programa (Adabas simulado y/o sondas de cobertura), que se
	// cataloga en la librería de prueba; vacío = corre el programa original.
	Source     string
	CaptureWF  int // work file donde la copia simulada deja lo que habría grabado
	CoverageWF int // work file donde las sondas dejan las reglas ejecutadas (0 = sin sondas)
}

// Result es lo que devolvió la ejecución.
type Result struct {
	RC      int               `json:"rc"`
	Abend   string            `json:"abend,omitempty"`
	JobID   string            `json:"jobid,omitempty"`
	Outputs map[string]string `json:"-"` // DD → ruta local
	Log     string            `json:"-"`
}

// Runner ejecuta casos.
type Runner interface {
	Name() string
	// Mode es el formato de los work files: "texto" (local) o "ebcdic" (mainframe).
	Mode() string
	CodePage() string
	Run(ctx context.Context, job Job) (Result, error)
}

// New crea el runner de la configuración.
func New(cfg Config, root string) (Runner, error) {
	switch cfg.Runner {
	case "", "comando":
		if len(cfg.Command.Args) == 0 {
			return nil, errors.New("falta comando.args en ntl.json")
		}
		dir := cfg.Command.Dir
		if dir == "" {
			dir = root
		} else if !filepath.IsAbs(dir) {
			dir = filepath.Join(root, dir)
		}
		return &Command{cfg: cfg.Command, dir: dir}, nil
	case "zowe":
		return NewZowe(cfg.Zowe, cfg.Online, execWithEnv(cfg.Zowe.Env))
	}
	return nil, fmt.Errorf("runner %q desconocido (usar comando o zowe)", cfg.Runner)
}

// Command ejecuta un programa local con las entradas y salidas en carpetas.
//
// El programa recibe NTL_PROGRAMA, NTL_CASO, NTL_ENTRADA y NTL_SALIDA. Lee los archivos de
// NTL_ENTRADA (CMWKF01.txt, CMOBJIN.txt, PARAMETROS.txt) y deja los de salida en NTL_SALIDA
// (CMWKF02.txt, CMPRT01.txt, CMPRINT.txt). El código de salida es el RC. Si escribe un archivo
// ABEND con un código (S0C7, U4038...), se toma como abend.
type Command struct {
	cfg CommandConfig
	dir string
}

func (c *Command) Name() string     { return "comando local" }
func (c *Command) Mode() string     { return "texto" }
func (c *Command) CodePage() string { return "" }

func (c *Command) Run(ctx context.Context, job Job) (Result, error) {
	timeout := time.Duration(max(c.cfg.TimeoutSec, 1)) * time.Second
	if c.cfg.TimeoutSec == 0 {
		timeout = 2 * time.Minute
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	repl := strings.NewReplacer("{programa}", job.Program, "{caso}", job.CaseID, "{entrada}", job.InputDir, "{salida}", job.OutputDir)
	args := make([]string, len(c.cfg.Args))
	for i, a := range c.cfg.Args {
		args[i] = repl.Replace(a)
	}
	cmd := exec.CommandContext(ctx, args[0], args[1:]...)
	cmd.Dir = c.dir
	cmd.Env = append(os.Environ(),
		"NTL_PROGRAMA="+job.Program, "NTL_CASO="+job.CaseID,
		"NTL_ENTRADA="+job.InputDir, "NTL_SALIDA="+job.OutputDir, "NTL_TIPO="+job.Kind,
		"NTL_ADABAS="+job.Adabas, "NTL_FUENTE="+job.Source, fmt.Sprintf("NTL_ADABAS_WF=%d", job.CaptureWF), fmt.Sprintf("NTL_COBERTURA_WF=%d", job.CoverageWF))
	out, err := cmd.CombinedOutput()
	res := Result{Log: string(out), Outputs: map[string]string{}}
	var exitErr *exec.ExitError
	switch {
	case ctx.Err() == context.DeadlineExceeded:
		res.Abend = "TIMEOUT"
		res.RC = -1
	case errors.As(err, &exitErr):
		res.RC = exitErr.ExitCode()
	case err != nil:
		return res, fmt.Errorf("no se pudo ejecutar %s: %w", args[0], err)
	}
	if b, err := os.ReadFile(filepath.Join(job.OutputDir, "ABEND")); err == nil {
		res.Abend = strings.TrimSpace(string(b))
		_ = os.Remove(filepath.Join(job.OutputDir, "ABEND"))
	}
	entries, _ := os.ReadDir(job.OutputDir)
	for _, e := range entries {
		if !e.IsDir() {
			dd := strings.ToUpper(strings.TrimSuffix(e.Name(), filepath.Ext(e.Name())))
			res.Outputs[dd] = filepath.Join(job.OutputDir, e.Name())
		}
	}
	return res, nil
}
