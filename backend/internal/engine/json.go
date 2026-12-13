package engine

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"

	"natural-testlab/internal/runner"
)

func jsonIndent(v any) ([]byte, error) {
	b, err := json.MarshalIndent(v, "", "  ")
	return append(b, '\n'), err
}

func jsonUnmarshal(b []byte, v any) error { return json.Unmarshal(b, v) }

// withDefaults completa lo que falta en el archivo con los valores por defecto, sin pisar lo que
// el usuario definió (un "dir" vacío en el comando es válido: la raíz de trabajo).
func withDefaults(f, def runner.Config) runner.Config {
	if f.Runner == "" {
		f.Runner = def.Runner
	}
	if len(f.Command.Args) == 0 {
		f.Command = def.Command
	}
	if f.Zowe.Zowe == "" && f.Zowe.HLQ == "" {
		f.Zowe = def.Zowe
	}
	if f.Online.Delimiter == "" {
		f.Online.Delimiter = def.Online.Delimiter
	}
	if f.Online.KeyPrefix == "" {
		f.Online.KeyPrefix = def.Online.KeyPrefix
	}
	if f.Masks == nil {
		f.Masks = def.Masks
	}
	if f.Adabas.Mode == "" {
		f.Adabas.Mode = def.Adabas.Mode
	}
	if f.Adabas.WorkFile == 0 {
		f.Adabas.WorkFile = def.Adabas.WorkFile
	}
	if f.Coverage.WorkFile == 0 {
		f.Coverage.WorkFile = def.Coverage.WorkFile
	}
	return f
}

// demoCommand: la primera vez, si se encuentra el código del simulador de ejemplo (se está
// corriendo desde el repositorio), lo compila en <raíz>/bin y lo usa como runner. Se compila
// (en vez de "go run") porque "go run" no devuelve el código de salida del programa (el RC).
func demoCommand(def runner.CommandConfig, root string) runner.CommandConfig {
	// Simulador ya compilado (imagen Docker): no hace falta Go.
	if bin := os.Getenv("NTL_SIMULADOR"); bin != "" {
		return runner.CommandConfig{Args: []string{bin, "{programa}"}, TimeoutSec: 120}
	}
	for _, dir := range []string{".", "backend", "../backend"} {
		if _, err := os.Stat(filepath.Join(dir, "cmd", "ntl-sim", "main.go")); err != nil {
			continue
		}
		bin, err := filepath.Abs(filepath.Join(root, "bin", "ntl-sim"))
		if err != nil {
			break
		}
		if runtime.GOOS == "windows" {
			bin += ".exe"
		}
		cmd := exec.Command("go", "build", "-o", bin, "./cmd/ntl-sim")
		cmd.Dir = dir
		if err := cmd.Run(); err != nil {
			break
		}
		return runner.CommandConfig{Args: []string{bin, "{programa}"}, TimeoutSec: 120}
	}
	return def
}
