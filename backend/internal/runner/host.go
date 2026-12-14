package runner

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// Operaciones contra el host. Cada una es una plantilla de argumentos de la Zowe CLI con
// {ds} {file} {lrecl} {jcl} {jobid} {id}; se pueden redefinir en zowe.comandos de ntl.json si la
// versión del plugin de la instalación usa otras opciones.
var hostOps = map[string]map[string][]string{
	"zosmf": {
		"borrar":    {"zos-files", "delete", "data-set", "{ds}", "--for-sure"},
		"crear":     {"zos-files", "create", "data-set-sequential", "{ds}", "--record-format", "FB", "--record-length", "{lrecl}", "--size", "15TRK"},
		"subir":     {"zos-files", "upload", "file-to-data-set", "{file}", "{ds}", "--binary"},
		"submit":    {"zos-jobs", "submit", "local-file", "{jcl}", "--wait-for-output", "--response-format-json"},
		"spool":     {"zos-jobs", "list", "spool-files-by-jobid", "{jobid}", "--response-format-json"},
		"ver_spool": {"zos-jobs", "view", "spool-file-by-id", "{jobid}", "{id}"},
		"bajar":     {"zos-files", "download", "data-set", "{ds}", "--binary", "--file", "{file}"},
		"listar":    {"zos-files", "list", "data-set", "{ds}"},
	},
	// Plugin RSE API (rse-api-for-zowe-cli), con el alias "rse".
	"rse": {
		"borrar":    {"rse", "delete", "data-set", "{ds}"},
		"crear":     {"rse", "create", "data-set-sequential", "{ds}", "--record-format", "FB", "--record-length", "{lrecl}"},
		"subir":     {"rse", "upload", "file-to-data-set", "{file}", "{ds}", "--binary"},
		"submit":    {"rse", "submit", "local-file", "{jcl}", "--wait-for-output", "--rfj"},
		"spool":     {"rse", "list", "spool-files-by-jobid", "{jobid}", "--rfj"},
		"ver_spool": {"rse", "view", "spool-file-by-id", "{jobid}", "{id}"},
		"bajar":     {"rse", "download", "data-set", "{ds}", "--binary", "--file", "{file}"},
		"listar":    {"rse", "list", "data-set", "{ds}"},
	},
}

// HostOps devuelve las operaciones efectivas (las de la API con lo redefinido en la configuración).
func HostOps(cfg ZoweConfig) map[string][]string {
	api := cfg.API
	if api == "" {
		api = "zosmf"
	}
	out := map[string][]string{}
	for k, v := range hostOps[api] {
		out[k] = v
	}
	for k, v := range cfg.Commands {
		out[k] = v
	}
	return out
}

// op ejecuta una operación con sus variables.
func (z *Zowe) op(ctx context.Context, name string, vars map[string]string) ([]byte, error) {
	tmpl, ok := z.ops[name]
	if !ok {
		return nil, fmt.Errorf("operación de host %q sin definir", name)
	}
	args := make([]string, len(tmpl))
	for i, a := range tmpl {
		for k, v := range vars {
			a = strings.ReplaceAll(a, "{"+k+"}", v)
		}
		args[i] = a
	}
	return z.zowe(ctx, args...)
}

// execWithEnv ejecuta con variables de entorno extra (p. ej. NO_PROXY para el host).
func execWithEnv(env map[string]string) Exec {
	if len(env) == 0 {
		return execCmd
	}
	keys := make([]string, 0, len(env))
	for k := range env {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return func(ctx context.Context, name string, args ...string) ([]byte, error) {
		cmd := exec.CommandContext(ctx, name, args...)
		cmd.Env = os.Environ()
		for _, k := range keys {
			cmd.Env = append(cmd.Env, k+"="+env[k])
		}
		var stderr strings.Builder
		cmd.Stderr = &stderr
		out, err := cmd.Output()
		if err != nil {
			return out, fmt.Errorf("%s %s: %w: %s", name, strings.Join(args[:min(3, len(args))], " "), err, strings.TrimSpace(stderr.String()))
		}
		return out, nil
	}
}

// --- respuestas JSON (z/OSMF y RSE tienen estructuras distintas: se busca por nombre) ---

func findString(v any, keys ...string) string {
	switch x := v.(type) {
	case map[string]any:
		for _, k := range keys {
			for mk, mv := range x {
				if strings.EqualFold(mk, k) {
					switch s := mv.(type) {
					case string:
						if s != "" {
							return s
						}
					case float64:
						return strconv.FormatFloat(s, 'f', -1, 64)
					}
				}
			}
		}
		for _, mv := range x {
			if s := findString(mv, keys...); s != "" {
				return s
			}
		}
	case []any:
		for _, e := range x {
			if s := findString(e, keys...); s != "" {
				return s
			}
		}
	}
	return ""
}

type spoolFile struct {
	ID     string
	DDName string
}

// findSpool busca la lista de archivos del spool (objetos con ddname e id).
func findSpool(v any) []spoolFile {
	var out []spoolFile
	var walk func(v any)
	walk = func(v any) {
		switch x := v.(type) {
		case map[string]any:
			dd := ""
			for k, mv := range x {
				if strings.EqualFold(k, "ddname") || strings.EqualFold(k, "ddName") {
					dd, _ = mv.(string)
				}
			}
			if dd != "" {
				if id := findString(map[string]any{"x": x["id"]}, "x"); id != "" {
					out = append(out, spoolFile{ID: id, DDName: strings.ToUpper(dd)})
					return
				}
			}
			for _, mv := range x {
				walk(mv)
			}
		case []any:
			for _, e := range x {
				walk(e)
			}
		}
	}
	walk(v)
	return out
}

var jobIDRe = regexp.MustCompile(`\b(JOB|J)\d{5,7}\b`)

// parseSubmit saca el JOBID y el código de retorno de la respuesta del submit (JSON, o texto
// si la versión del plugin no devuelve JSON).
func parseSubmit(out []byte) (jobID, retcode string) {
	var v any
	if json.Unmarshal(out, &v) == nil {
		jobID = findString(v, "jobid", "jobId")
		retcode = findString(v, "retcode", "retCode", "returnCode")
	}
	txt := strings.ToUpper(string(out))
	if jobID == "" {
		jobID = jobIDRe.FindString(txt)
	}
	if retcode == "" {
		switch {
		case ccRe.MatchString(txt):
			retcode = ccRe.FindString(txt)
		case abendRe.MatchString(txt):
			retcode = abendRe.FindString(txt)
		case strings.Contains(txt, "JCL ERROR"):
			retcode = "JCL ERROR"
		}
	}
	return jobID, strings.ToUpper(retcode)
}
