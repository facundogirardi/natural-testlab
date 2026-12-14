package jcl

import (
	"regexp"
	"sort"
	"strings"
)

// Job es un JCL completo: todos sus pasos (no solo los de Natural) con los datasets que usa cada
// uno. Con esto se arma la cadena de un job y quién crea y quién lee cada dataset.
type Job struct {
	Name    string    `json:"job"`
	File    string    `json:"archivo"`
	Comment string    `json:"comentario,omitempty"`
	Steps   []JobStep `json:"pasos"`
}

// JobStep es un paso: un programa (PGM=) o un procedimiento catalogado (PROC).
type JobStep struct {
	Name     string   `json:"paso"`
	Pgm      string   `json:"pgm"`
	Proc     bool     `json:"proc,omitempty"`
	Cond     string   `json:"cond,omitempty"`
	Natural  bool     `json:"natural,omitempty"`
	Library  string   `json:"biblioteca,omitempty"`
	Programs []string `json:"programas,omitempty"` // programas Natural que ejecuta
	Comment  string   `json:"comentario,omitempty"`
	DDs      []DD     `json:"dds"`
}

// DD es una tarjeta DD con dataset, SYSOUT o datos en línea.
type DD struct {
	Name   string `json:"dd"`
	DSN    string `json:"dsn,omitempty"`
	Gen    string `json:"generacion,omitempty"` // GDG: +1 (crea una generación nueva), 0 (la última)...
	Disp   string `json:"disp,omitempty"`       // NEW, OLD, SHR, MOD
	Sysout string `json:"sysout,omitempty"`
	Inline bool   `json:"en_linea,omitempty"`
	Dummy  bool   `json:"dummy,omitempty"`
	Temp   bool   `json:"temporal,omitempty"` // &&TEMP: vive solo durante el job
	Concat bool   `json:"concatenado,omitempty"`
	Role   string `json:"rol,omitempty"` // crea, agrega, actualiza, lee (lo completa quien conoce el programa)
}

// Roles de un dataset en un paso.
const (
	RoleCreate = "crea"
	RoleAppend = "agrega"
	RoleUpdate = "actualiza"
	RoleRead   = "lee"
)

// Writes dice si el paso deja datos en el dataset.
func (d DD) Writes() bool {
	return d.Role == RoleCreate || d.Role == RoleAppend || d.Role == RoleUpdate
}

var (
	stmtRe = regexp.MustCompile(`^//([A-Z0-9#@$.]*)\s+([A-Z]+)\b\s*(.*)$`)
	genRe  = regexp.MustCompile(`^(.*)\(([+-]?\d+)\)$`)
)

// splitOperands separa "PGM=X,PARM='A,B',COND=(4,LT)" respetando paréntesis y comillas, y corta
// donde empieza el comentario (el primer blanco fuera de comillas).
func splitOperands(s string) []string {
	var out []string
	depth, quote, start := 0, false, 0
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c == '\'':
			quote = !quote
		case quote:
		case c == '(':
			depth++
		case c == ')' && depth > 0:
			depth--
		case c == ',' && depth == 0:
			out = append(out, s[start:i])
			start = i + 1
		case c == ' ' && depth == 0:
			return append(out, s[start:i])
		}
	}
	return append(out, s[start:])
}

func keyword(ops []string, k string) (string, bool) {
	for _, o := range ops {
		if strings.HasPrefix(o, k+"=") {
			return o[len(k)+1:], true
		}
	}
	return "", false
}

func dispStatus(v string) string {
	v = strings.Trim(v, "()")
	first := strings.SplitN(v, ",", 2)[0]
	switch first {
	case "NEW", "OLD", "SHR", "MOD":
		return first
	}
	return "NEW" // DISP=(,CATLG): el estado por omisión es NEW
}

// ParseJob lee un miembro JCL entero. known dice si un nombre es un programa Natural cargado (para
// separar en CMSYNIN los programas de los datos que leen).
func ParseJob(file, src string, known func(string) bool) []Job {
	type rawStatement struct {
		name, op, operands string
		inline             []string
		comments           []string
	}
	var stmts []*rawStatement
	var cur *rawStatement
	var comments []string
	inlineOpen := false
	cont := false
	for _, raw := range strings.Split(strings.ReplaceAll(src, "\r\n", "\n"), "\n") {
		line := strings.TrimRight(raw, " \t\r")
		if len(line) > 72 {
			line = strings.TrimRight(line[:72], " ")
		}
		up := strings.ToUpper(line)
		if inlineOpen {
			if strings.HasPrefix(up, "//") || strings.HasPrefix(up, "/*") {
				inlineOpen = false
				if strings.HasPrefix(up, "/*") {
					continue
				}
			} else {
				cur.inline = append(cur.inline, strings.TrimSpace(up))
				continue
			}
		}
		if strings.HasPrefix(up, "//*") {
			if c := strings.Trim(strings.TrimSpace(up[3:]), "-=*. "); c != "" {
				comments = append(comments, c)
			}
			continue
		}
		if !strings.HasPrefix(up, "//") {
			continue
		}
		body := strings.TrimSpace(up[2:])
		if cont && cur != nil && strings.HasPrefix(up, "// ") { // continuación: "//     DISP=SHR"
			ops := splitOperands(body)
			cur.operands += strings.Join(ops, ",")
			cont = strings.HasSuffix(strings.Join(ops, ","), ",")
			continue
		}
		m := stmtRe.FindStringSubmatch(up)
		if m == nil {
			continue
		}
		ops := splitOperands(strings.TrimSpace(m[3]))
		joined := strings.Join(ops, ",")
		cur = &rawStatement{name: m[1], op: m[2], operands: joined, comments: comments}
		comments = nil
		stmts = append(stmts, cur)
		cont = strings.HasSuffix(joined, ",")
		if m[2] == "DD" && (strings.HasPrefix(joined, "*") || strings.HasPrefix(joined, "DATA")) {
			inlineOpen = true
		}
	}

	var jobs []Job
	var job *Job
	var step *JobStep
	var stepInline map[string][]string
	var ddnames map[string]string
	finish := func() {
		if step == nil {
			return
		}
		data := stepInline["CMSYNIN"]
		if d, ok := ddnames["CMSYNIN"]; ok {
			data = stepInline[d]
		}
		if data == nil && step.Natural {
			data = stepInline["SYSIN"]
		}
		if step.Natural {
			step.Library, step.Programs = programs(data, known)
		}
		job.Steps = append(job.Steps, *step)
		step = nil
	}
	lastDD := ""
	for _, st := range stmts {
		switch st.op {
		case "JOB":
			if job != nil {
				finish()
				jobs = append(jobs, *job)
			}
			job = &Job{Name: st.name, File: file, Comment: strings.Join(st.comments, " · ")}
		case "EXEC":
			if job == nil {
				job = &Job{Name: file, File: file}
			}
			finish()
			ops := splitOperands(st.operands)
			step = &JobStep{Name: st.name, Comment: strings.Join(st.comments, " · "), DDs: []DD{}}
			stepInline, ddnames = map[string][]string{}, map[string]string{}
			if v, ok := keyword(ops, "PGM"); ok {
				step.Pgm = v
			} else if v, ok := keyword(ops, "PROC"); ok {
				step.Pgm, step.Proc = v, true
			} else if len(ops) > 0 {
				step.Pgm, step.Proc = ops[0], true
			}
			if v, ok := keyword(ops, "COND"); ok {
				step.Cond = v
			}
			step.Natural = strings.HasPrefix(step.Pgm, "NAT")
		case "DD":
			if step == nil {
				continue // JOBLIB, JCLLIB: antes del primer paso
			}
			name := st.name
			concat := false
			if name == "" {
				name, concat = lastDD, true
			}
			lastDD = name
			ops := splitOperands(st.operands)
			dd := DD{Name: name, Concat: concat}
			switch {
			case len(ops) > 0 && (ops[0] == "*" || ops[0] == "DATA"):
				dd.Inline = true
				stepInline[name] = st.inline
			case len(ops) > 0 && ops[0] == "DUMMY":
				dd.Dummy = true
			}
			if v, ok := keyword(ops, "DDNAME"); ok {
				ddnames[name] = v
			}
			if v, ok := keyword(ops, "DSN"); ok {
				dd.DSN = v
			} else if v, ok := keyword(ops, "DSNAME"); ok {
				dd.DSN = v
			}
			if v, ok := keyword(ops, "SYSOUT"); ok {
				dd.Sysout = v
			}
			if dd.DSN != "" {
				if g := genRe.FindStringSubmatch(dd.DSN); g != nil {
					dd.DSN, dd.Gen = g[1], g[2]
				}
				dd.Temp = strings.HasPrefix(dd.DSN, "&&")
				disp, ok := keyword(ops, "DISP")
				switch {
				case ok:
					dd.Disp = dispStatus(disp)
				case dd.Temp:
					dd.Disp = "NEW"
				default:
					dd.Disp = "NEW"
				}
				switch dd.Disp {
				case "NEW":
					dd.Role = RoleCreate
				case "MOD":
					dd.Role = RoleAppend
				default:
					dd.Role = RoleRead // OLD/SHR: se lee; si el programa lo graba, lo corrige quien lo sabe
				}
			}
			if strings.HasPrefix(name, "CMWKF") || name == "CMSYNIN" || name == "CMOBJIN" {
				step.Natural = true
			}
			step.DDs = append(step.DDs, dd)
		}
	}
	if job != nil {
		finish()
		jobs = append(jobs, *job)
	}
	return jobs
}

// Jobs lee todos los JCL (nombre → fuente).
func Jobs(files map[string]string, known func(string) bool) []Job {
	names := make([]string, 0, len(files))
	for n := range files {
		names = append(names, n)
	}
	sort.Strings(names)
	var out []Job
	for _, n := range names {
		out = append(out, ParseJob(n, files[n], known)...)
	}
	return out
}
