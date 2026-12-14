package runner

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// HostCheck es un punto de la verificación de la conexión con el mainframe.
type HostCheck struct {
	What   string `json:"que"`
	OK     bool   `json:"ok"`
	Detail string `json:"detalle,omitempty"`
	Hint   string `json:"sugerencia,omitempty"`
	Skip   bool   `json:"omitido,omitempty"`
}

// CheckHost verifica, sin ejecutar ningún programa, que todo esté listo para correr en el
// mainframe: la configuración, la Zowe CLI, el perfil (listando los datasets de prueba, solo
// lectura) y las librerías del STEPLIB. Con submitJob, además somete un job vacío (IEFBR14) para
// probar la tarjeta JOB, la clase y el submit: no ejecuta Natural ni toca datos.
func CheckHost(ctx context.Context, cfg ZoweConfig, online OnlineConfig, ex Exec, submitJob bool, tmpDir string) []HostCheck {
	if ex == nil {
		ex = execWithEnv(cfg.Env)
	}
	var out []HostCheck
	add := func(c HostCheck) { out = append(out, c) }

	z, err := NewZowe(cfg, online, ex)
	if err != nil {
		add(HostCheck{What: "Configuración (zowe en ntl.json)", Detail: err.Error(),
			Hint: "Completá hlq, job_card, steplib, natbatch y libreria en la sección zowe de ntl.json (ver el README: Ejecutar en el mainframe)."})
		return out
	}
	det := fmt.Sprintf("API %s · HLQ %s · librería %s", map[bool]string{true: "RSE", false: "z/OSMF"}[cfg.API == "rse"], cfg.HLQ, cfg.Library)
	if cfg.SimLibrary != "" {
		det += " · librería de prueba " + cfg.SimLibrary
	}
	add(HostCheck{What: "Configuración (zowe en ntl.json)", OK: true, Detail: det})
	if cfg.SimLibrary == "" {
		add(HostCheck{What: "Librería de prueba (libreria_simulada)", Skip: true,
			Detail: "Sin configurar: solo se pueden correr casos sin copia de prueba.",
			Hint:   "Las corridas usan una copia del programa (Adabas simulado y sondas de cobertura) que se cataloga en una librería de prueba: configurá zowe.libreria_simulada."})
	}

	short := func() (context.Context, context.CancelFunc) { return context.WithTimeout(ctx, 2*time.Minute) }

	c, cancel := short()
	v, err := ex(c, z.cfg.Zowe, "--version")
	cancel()
	if err != nil {
		add(HostCheck{What: "Zowe CLI", Detail: firstLine(err.Error()),
			Hint: "Instalala con  npm install -g @zowe/cli  (y para RSE:  zowe plugins install @ibm/rse-api-for-zowe-cli), o poné la ruta en zowe.zowe de ntl.json."})
		return out
	}
	add(HostCheck{What: "Zowe CLI", OK: true, Detail: "versión " + strings.TrimSpace(string(v))})

	c, cancel = short()
	_, err = z.op(c, "listar", map[string]string{"ds": cfg.HLQ + ".*"})
	cancel()
	if err != nil {
		add(HostCheck{What: "Conexión y perfil (lista " + cfg.HLQ + ".*)", Detail: firstLine(err.Error()),
			Hint: "Revisá el perfil de Zowe (zowe config list), usuario y clave, y que el host responda. Con varios perfiles, indicá cuál en zowe.args_extra (por ejemplo [\"--zosmf-profile\", \"desa\"])."})
		return out
	}
	add(HostCheck{What: "Conexión y perfil", OK: true, Detail: "se pudo listar " + cfg.HLQ + ".* (solo lectura)"})

	for _, lib := range cfg.Steplib {
		c, cancel = short()
		o, err := z.op(c, "listar", map[string]string{"ds": lib})
		cancel()
		switch {
		case err != nil:
			add(HostCheck{What: "STEPLIB " + lib, Detail: firstLine(err.Error())})
		case !strings.Contains(strings.ToUpper(string(o)), strings.ToUpper(lib)):
			add(HostCheck{What: "STEPLIB " + lib, Detail: "no existe o no tenés acceso", Hint: "Pedí el nombre de la librería de carga de Natural batch de tu instalación."})
		default:
			add(HostCheck{What: "STEPLIB " + lib, OK: true, Detail: "existe"})
		}
	}

	name := z.JobName(Job{CaseID: "C01", Program: "PRUEBA"})
	if !submitJob {
		add(HostCheck{What: "Submit de un job", Skip: true, Detail: "no se probó (los jobs se van a llamar como " + name + ")",
			Hint: "ntl host verificar -job somete un job vacío (IEFBR14) para probar la tarjeta JOB y la clase: no ejecuta Natural ni toca datos."})
		return out
	}
	var jcl strings.Builder
	for _, l := range cfg.JobCard {
		jcl.WriteString(strings.ReplaceAll(l, "{job}", name) + "\n")
	}
	jcl.WriteString("//PRUEBA   EXEC PGM=IEFBR14\n")
	path := filepath.Join(tmpDir, "ntl-verificar.jcl")
	if err := os.WriteFile(path, []byte(jcl.String()), 0o644); err != nil {
		add(HostCheck{What: "Submit de un job vacío (IEFBR14)", Detail: err.Error()})
		return out
	}
	c, cancel = context.WithTimeout(ctx, time.Duration(max(z.cfg.TimeoutSec, 60))*time.Second)
	o, err := z.op(c, "submit", map[string]string{"jcl": path})
	cancel()
	if err != nil {
		add(HostCheck{What: "Submit de un job vacío (IEFBR14)", Detail: firstLine(err.Error()), Hint: "Revisá la tarjeta JOB (zowe.job_card): cuenta, CLASS, MSGCLASS y el nombre del job (zowe.job_nombre)."})
		return out
	}
	jobID, rc := parseSubmit(o)
	ok := jobID != "" && ccRe.MatchString(rc) && ccRe.FindStringSubmatch(rc)[1] == "0000"
	c2 := HostCheck{What: "Submit de un job vacío (IEFBR14)", OK: ok, Detail: fmt.Sprintf("job %s %s: %s", name, jobID, rc)}
	if !ok {
		c2.Hint = "El job no terminó con CC 0000: mirá el spool (zowe zos-jobs view job-status-by-jobid " + jobID + ") y la tarjeta JOB."
	}
	add(c2)
	return out
}

func firstLine(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexByte(s, '\n'); i > 0 {
		s = s[:i]
	}
	if len(s) > 300 {
		s = s[:300] + "…"
	}
	return s
}
