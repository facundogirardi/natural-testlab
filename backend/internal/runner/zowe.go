package runner

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync/atomic"
	"text/template"
	"time"
)

// ZoweConfig ejecuta los casos en el mainframe con Zowe CLI (z/OSMF o el plugin RSE): sube las entradas a
// datasets, hace submit de un JCL con NATBATCH, espera y baja las salidas.
type ZoweConfig struct {
	Zowe       string              `json:"zowe"`              // ejecutable (por defecto "zowe")
	API        string              `json:"api"`               // zosmf (por defecto) | rse (plugin RSE API)
	Commands   map[string][]string `json:"comandos"`          // redefine operaciones (ver HostOps)
	Env        map[string]string   `json:"entorno"`           // variables para la CLI (p. ej. NO_PROXY)
	ExtraArgs  []string            `json:"args_extra"`        // p. ej. ["--zosmf-profile", "desa"]
	HLQ        string              `json:"hlq"`               // calificador de los datasets de prueba: USUARIO.NTL
	JobCard    []string            `json:"job_card"`          // líneas de la tarjeta JOB (el nombre del job se reemplaza en {job})
	JobName    string              `json:"job_nombre"`        // nombre del job: {caso} {prog} {n}; por defecto NTL{caso}. Si tu instalación exige el usuario: "MIUSR{n}"
	Steplib    []string            `json:"steplib"`           // librerías de carga de Natural
	NatBatch   string              `json:"natbatch"`          // programa del EXEC (NATBATCH, o el nucleus de la instalación)
	NatParm    string              `json:"parm"`              // PARM del EXEC (parámetros dinámicos de Natural)
	Library    string              `json:"libreria"`          // librería Natural donde está el programa (LOGON)
	SimLibrary string              `json:"libreria_simulada"` // librería de prueba donde se cataloga la copia de prueba (Adabas simulado y/o sondas de cobertura)
	CodePage   string              `json:"code_page"`         // cp037 por defecto
	Space      string              `json:"space"`             // SPACE de las salidas: (TRK,(15,15),RLSE)
	TimeoutSec int                 `json:"timeout_seg"`       // espera del job
}

// DefaultZowe es una configuración de ejemplo: hay que adaptarla a la instalación.
func DefaultZowe() ZoweConfig {
	return ZoweConfig{
		Zowe:     "zowe",
		HLQ:      "USUARIO.NTL",
		JobCard:  []string{"//{job} JOB (ACCT),'NTL PRUEBA',CLASS=A,MSGCLASS=X,NOTIFY=&SYSUID"},
		Steplib:  []string{"SAG.NAT.LOAD"},
		NatBatch: "NATBATCH",
		NatParm:  "IM=D,MADIO=0,MT=0,MAXCL=0",
		Library:  "PRUEBAS",
		CodePage: "cp037",
		Space:    "(TRK,(15,15),RLSE)",
	}
}

// Exec ejecuta un comando y devuelve la salida estándar. Se reemplaza en los tests.
type Exec func(ctx context.Context, name string, args ...string) ([]byte, error)

func execCmd(ctx context.Context, name string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return out, fmt.Errorf("%s %s: %w: %s", name, strings.Join(args[:min(3, len(args))], " "), err, strings.TrimSpace(stderr.String()))
	}
	return out, nil
}

// Zowe es el runner de mainframe.
type Zowe struct {
	cfg    ZoweConfig
	ops    map[string][]string
	online OnlineConfig
	exec   Exec
}

// NewZowe valida la configuración.
func NewZowe(cfg ZoweConfig, online OnlineConfig, ex Exec) (*Zowe, error) {
	if cfg.Zowe == "" {
		cfg.Zowe = "zowe"
	}
	if cfg.CodePage == "" {
		cfg.CodePage = "cp037"
	}
	if cfg.Space == "" {
		cfg.Space = "(TRK,(15,15),RLSE)"
	}
	if cfg.TimeoutSec == 0 {
		cfg.TimeoutSec = 600
	}
	switch {
	case cfg.HLQ == "" || cfg.HLQ == "USUARIO.NTL":
		return nil, errors.New("configurá zowe.hlq en ntl.json (calificador de los datasets de prueba)")
	case len(cfg.JobCard) == 0, cfg.Library == "", cfg.NatBatch == "":
		return nil, errors.New("configurá zowe.job_card, zowe.libreria y zowe.natbatch en ntl.json")
	}
	if cfg.API != "" && hostOps[cfg.API] == nil {
		return nil, fmt.Errorf("zowe.api %q desconocida: usá zosmf o rse", cfg.API)
	}
	return &Zowe{cfg: cfg, online: online, exec: ex, ops: HostOps(cfg)}, nil
}

func (z *Zowe) Name() string {
	if z.cfg.API == "rse" {
		return "mainframe (Zowe RSE)"
	}
	return "mainframe (Zowe z/OSMF)"
}
func (z *Zowe) Mode() string     { return "ebcdic" }
func (z *Zowe) CodePage() string { return z.cfg.CodePage }

func (z *Zowe) zowe(ctx context.Context, args ...string) ([]byte, error) {
	return z.exec(ctx, z.cfg.Zowe, append(args, z.cfg.ExtraArgs...)...)
}

// DSN arma el nombre del dataset de un archivo del caso: HLQ.PROG.CASO.DD (calificadores ≤ 8).
func (z *Zowe) DSN(job Job, dd string) string {
	q := func(s string) string {
		s = strings.ToUpper(regexp.MustCompile(`[^A-Z0-9#@$]`).ReplaceAllString(strings.ToUpper(s), ""))
		if s == "" || s[0] >= '0' && s[0] <= '9' {
			s = "X" + s
		}
		return s[:min(8, len(s))]
	}
	return fmt.Sprintf("%s.%s.%s.%s", z.cfg.HLQ, q(job.Program), q(job.CaseID), q(dd))
}

var jobSeq atomic.Uint32

// JobName arma el nombre del job con la plantilla zowe.job_nombre: {caso} (C01), {prog} (el
// programa) y {n} (un carácter que rota, 0-9 A-Z, para que jobs simultáneos no se llamen igual
// y JES no los ponga en fila). Máximo 8 caracteres.
func (z *Zowe) JobName(job Job) string {
	t := z.cfg.JobName
	if t == "" {
		t = "NTL{caso}"
	}
	const digits = "0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZ"
	name := strings.NewReplacer("{caso}", job.CaseID, "{prog}", job.Program, "{n}", string(digits[int(jobSeq.Add(1)-1)%36])).Replace(strings.NewReplacer("{CASO}", "{caso}", "{PROG}", "{prog}", "{N}", "{n}").Replace(t))
	name = regexp.MustCompile(`[^A-Z0-9#@$]`).ReplaceAllString(strings.ToUpper(name), "")
	if name == "" || name[0] >= '0' && name[0] <= '9' {
		name = "N" + name
	}
	return name[:min(8, len(name))]
}

// JCL genera el JCL del caso.
func (z *Zowe) JCL(job Job, screenLines []string) (string, error) {
	var syn bytes.Buffer
	t := template.Must(template.New("jcl").Parse(jclTemplate))
	jobName := z.JobName(job)
	var card []string
	for _, l := range z.cfg.JobCard {
		card = append(card, strings.ReplaceAll(l, "{job}", jobName))
	}
	type dd struct{ Name, DSN, DCB string }
	var ins, outs []dd
	for _, f := range job.Inputs {
		if f.DD == "CMOBJIN" {
			continue
		}
		ins = append(ins, dd{Name: f.DD, DSN: z.DSN(job, f.DD)})
	}
	for _, f := range job.Outputs {
		if strings.HasPrefix(f.DD, "CMWKF") {
			outs = append(outs, dd{Name: f.DD, DSN: z.DSN(job, f.DD), DCB: fmt.Sprintf("(RECFM=FB,LRECL=%d)", max(f.LRECL, 1))})
		}
	}
	var reports []string
	for _, n := range job.Reports {
		if n > 0 {
			reports = append(reports, fmt.Sprintf("CMPRT%02d", n))
		}
	}
	for _, l := range screenLines {
		if strings.HasPrefix(l, "//") || strings.HasPrefix(l, "/*") || len(l) > 80 {
			return "", fmt.Errorf("línea de entrada de pantalla inválida para JCL (empieza con // o /*, o pasa 80 columnas): %q", l)
		}
	}
	lib := z.cfg.Library
	if job.Source != "" || job.Adabas == "simulado" {
		if z.cfg.SimLibrary == "" {
			return "", fmt.Errorf("la prueba corre una copia del programa (Adabas simulado y/o sondas de cobertura): configurá zowe.libreria_simulada (librería de prueba) y catalogá ahí la copia que deja ntl preparar")
		}
		lib = z.cfg.SimLibrary
	}
	err := t.Execute(&syn, map[string]any{
		"Card": card, "Pgm": z.cfg.NatBatch, "Parm": z.cfg.NatParm, "Steplib": z.cfg.Steplib,
		"Inputs": ins, "Outputs": outs, "Reports": reports, "Space": z.cfg.Space,
		"Screen": screenLines, "Library": lib, "Program": job.Program,
	})
	return syn.String(), err
}

const jclTemplate = `{{range .Card}}{{.}}
{{end}}//NTL      EXEC PGM={{.Pgm}},REGION=0M,
//         PARM='{{.Parm}}'
{{range $i, $s := .Steplib}}{{if eq $i 0}}//STEPLIB  DD DISP=SHR,DSN={{$s}}{{else}}//         DD DISP=SHR,DSN={{$s}}{{end}}
{{end}}//CMPRINT  DD SYSOUT=*
{{range .Reports}}//{{printf "%-8s" .}} DD SYSOUT=*
{{end}}{{range .Inputs}}//{{printf "%-8s" .Name}} DD DISP=SHR,DSN={{.DSN}}
{{end}}{{range .Outputs}}//{{printf "%-8s" .Name}} DD DSN={{.DSN}},DISP=(NEW,CATLG,DELETE),
//            SPACE={{$.Space}},DCB={{.DCB}}
{{end}}{{if .Screen}}//CMOBJIN  DD *
{{range .Screen}}{{.}}
{{end}}/*
{{end}}//CMSYNIN  DD *
LOGON {{.Library}}
{{.Program}}
FIN
/*
`

var ccRe = regexp.MustCompile(`CC\s+(\d+)`)
var abendRe = regexp.MustCompile(`ABEND\s+([SU]?[0-9A-F]{3,4})`)

// Run sube las entradas, borra las salidas viejas, hace submit, espera y baja las salidas.
func (z *Zowe) Run(ctx context.Context, job Job) (Result, error) {
	res := Result{Outputs: map[string]string{}}
	if job.Kind == "subprograma" {
		return res, errors.New("los subprogramas todavía no se ejecutan en el mainframe: catalogá el programa conductor del reporte y probalo como batch")
	}
	ctx, cancel := context.WithTimeout(ctx, time.Duration(z.cfg.TimeoutSec)*time.Second)
	defer cancel()
	var log strings.Builder

	var screen []string
	for _, f := range job.Inputs {
		if f.DD == "CMOBJIN" {
			b, err := os.ReadFile(f.Path)
			if err != nil {
				return res, err
			}
			screen = strings.Split(strings.TrimRight(string(b), "\n"), "\n")
			continue
		}
		ds := z.DSN(job, f.DD)
		_, _ = z.op(ctx, "borrar", map[string]string{"ds": ds}) // puede no existir
		if _, err := z.op(ctx, "crear", map[string]string{"ds": ds, "lrecl": strconv.Itoa(max(f.LRECL, 1))}); err != nil {
			return res, err
		}
		if _, err := z.op(ctx, "subir", map[string]string{"file": f.Path, "ds": ds}); err != nil {
			return res, err
		}
		fmt.Fprintf(&log, "subido %s → %s\n", filepath.Base(f.Path), ds)
	}
	for _, f := range job.Outputs {
		if strings.HasPrefix(f.DD, "CMWKF") {
			_, _ = z.op(ctx, "borrar", map[string]string{"ds": z.DSN(job, f.DD)})
		}
	}

	jcl, err := z.JCL(job, screen)
	if err != nil {
		return res, err
	}
	jclPath := filepath.Join(job.InputDir, "JOB.jcl")
	if err := os.WriteFile(jclPath, []byte(jcl), 0o644); err != nil {
		return res, err
	}
	out, err := z.op(ctx, "submit", map[string]string{"jcl": jclPath})
	if err != nil {
		return res, err
	}
	jobID, rc := parseSubmit(out)
	if jobID == "" {
		return res, fmt.Errorf("no se encontró el JOBID en la respuesta del submit: %.300s", out)
	}
	res.JobID = jobID
	switch {
	case ccRe.MatchString(rc):
		res.RC, _ = strconv.Atoi(ccRe.FindStringSubmatch(rc)[1])
	case abendRe.MatchString(rc):
		res.Abend, res.RC = abendRe.FindStringSubmatch(rc)[1], -1
	default:
		res.Abend, res.RC = rc, -1 // JCL ERROR, SEC ERROR, CANCELED...
	}
	fmt.Fprintf(&log, "job %s: %s\n", res.JobID, rc)

	// spool: CMPRINT, CMPRTnn y el log del job
	out, err = z.op(ctx, "spool", map[string]string{"jobid": res.JobID})
	if err == nil {
		var sp any
		_ = json.Unmarshal(out, &sp)
		for _, f := range findSpool(sp) {
			want := f.DDName == "CMPRINT" || strings.HasPrefix(f.DDName, "CMPRT") || f.DDName == "JESMSGLG" || f.DDName == "JESYSMSG"
			if !want {
				continue
			}
			txt, err := z.op(ctx, "ver_spool", map[string]string{"jobid": res.JobID, "id": f.ID})
			if err != nil {
				fmt.Fprintf(&log, "no se pudo bajar %s: %v\n", f.DDName, err)
				continue
			}
			p := filepath.Join(job.OutputDir, f.DDName+".txt")
			if err := os.WriteFile(p, txt, 0o644); err != nil {
				return res, err
			}
			res.Outputs[f.DDName] = p
		}
	}
	for _, f := range job.Outputs {
		if !strings.HasPrefix(f.DD, "CMWKF") {
			continue
		}
		p := filepath.Join(job.OutputDir, f.DD+".bin")
		if _, err := z.op(ctx, "bajar", map[string]string{"ds": z.DSN(job, f.DD), "file": p}); err != nil {
			fmt.Fprintf(&log, "no se pudo bajar %s (¿el paso no llegó a crearlo?): %v\n", f.DD, err)
			continue
		}
		res.Outputs[f.DD] = p
	}
	res.Log = log.String()
	return res, nil
}
