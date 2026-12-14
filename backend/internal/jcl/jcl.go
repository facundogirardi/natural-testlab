// Package jcl lee los JCL para saber en qué job y en qué paso corre cada programa Natural batch y
// con qué datasets (work files y reportes). Solo lee: no interpreta procedimientos ni símbolos.
package jcl

import (
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// Step es un paso que ejecuta Natural en batch.
type Step struct {
	Job      string            `json:"job"`
	File     string            `json:"archivo"` // nombre del miembro JCL
	Step     string            `json:"paso"`
	Pgm      string            `json:"pgm"`                  // NATBATCH, NATBT601...
	Library  string            `json:"biblioteca"`           // LOGON
	Programs []string          `json:"programas"`            // lo que ejecuta (en orden)
	DDs      map[string]string `json:"dds,omitempty"`        // CMWKF01 → dataset, CMPRT01 → SYSOUT=...
	Comment  string            `json:"comentario,omitempty"` // comentarios //* justo antes del paso
}

// WorkFile devuelve el dataset del work file n (CMWKFnn), si el paso lo define.
func (s Step) WorkFile(n int) string {
	return s.DDs["CMWKF"+pad2(n)]
}

func pad2(n int) string {
	s := strconv.Itoa(n)
	if len(s) < 2 {
		s = "0" + s
	}
	return s
}

var (
	jobRe   = regexp.MustCompile(`^//(\S+)\s+JOB\b`)
	stepRe  = regexp.MustCompile(`^//(\S*)\s+EXEC\s+(?:PGM=)?([A-Z0-9#@$]+)`)
	ddRe    = regexp.MustCompile(`^//(\S+)\s+DD\b\s*(.*)$`)
	dsnRe   = regexp.MustCompile(`DSN(?:AME)?=([^,\s]+)`)
	sysoRe  = regexp.MustCompile(`SYSOUT=([^,\s]+|\([^)]*\))`)
	ddnRe   = regexp.MustCompile(`DDNAME=([A-Z0-9#@$]+)`)
	nameRe  = regexp.MustCompile(`^[A-Z#@$][A-Z0-9#@$-]{0,7}$`)
	logonRe = regexp.MustCompile(`^LOGON\s+([A-Z0-9#@$-]+)`)
)

type rawStep struct {
	step    Step
	inline  map[string][]string // DD → datos en línea
	ddname  map[string]string   // CMSYNIN DD DDNAME=SYSIN
	natural bool
}

// Parse lee un JCL y devuelve los pasos que ejecutan Natural. known dice si un nombre es un
// programa conocido (para distinguir los programas de los datos que lee el programa por CMSYNIN).
func Parse(file, src string, known func(string) bool) []Step {
	var job string
	var steps []*rawStep
	var cur *rawStep
	var inlineDD string
	var comments []string
	lines := strings.Split(strings.ReplaceAll(src, "\r\n", "\n"), "\n")
	for _, raw := range lines {
		line := strings.TrimRight(raw, " \t\r")
		if len(line) > 72 {
			line = strings.TrimRight(line[:72], " ") // columnas 73-80: numeración
		}
		up := strings.ToUpper(line)
		if inlineDD != "" {
			if strings.HasPrefix(up, "//") || strings.HasPrefix(up, "/*") {
				inlineDD = ""
			} else {
				cur.inline[inlineDD] = append(cur.inline[inlineDD], strings.TrimSpace(up))
				continue
			}
		}
		switch {
		case strings.HasPrefix(up, "//*"):
			if c := strings.Trim(strings.TrimSpace(up[3:]), "-=*. "); c != "" {
				comments = append(comments, c)
			}
			continue
		case !strings.HasPrefix(up, "//"):
			continue
		}
		if m := jobRe.FindStringSubmatch(up); m != nil {
			job = m[1]
			comments = nil
			continue
		}
		if m := stepRe.FindStringSubmatch(up); m != nil {
			cur = &rawStep{step: Step{Job: job, File: file, Step: m[1], Pgm: m[2], DDs: map[string]string{}}, inline: map[string][]string{}, ddname: map[string]string{}}
			cur.natural = strings.HasPrefix(m[2], "NAT")
			if len(comments) > 0 {
				cur.step.Comment = strings.Join(comments, " · ")
			}
			comments = nil
			steps = append(steps, cur)
			continue
		}
		if cur == nil {
			continue
		}
		if m := ddRe.FindStringSubmatch(up); m != nil {
			dd, rest := m[1], m[2]
			switch {
			case strings.HasPrefix(rest, "*") || strings.HasPrefix(rest, "DATA"):
				inlineDD = dd
				cur.inline[dd] = nil
			case ddnRe.MatchString(rest):
				cur.ddname[dd] = ddnRe.FindStringSubmatch(rest)[1]
			case dsnRe.MatchString(rest):
				cur.step.DDs[dd] = dsnRe.FindStringSubmatch(rest)[1]
			case sysoRe.MatchString(rest):
				cur.step.DDs[dd] = "SYSOUT=" + sysoRe.FindStringSubmatch(rest)[1]
			}
			if strings.HasPrefix(dd, "CMWKF") || dd == "CMSYNIN" || dd == "CMOBJIN" {
				cur.natural = true
			}
		}
	}
	var out []Step
	for _, s := range steps {
		if !s.natural {
			continue
		}
		data := s.inline["CMSYNIN"]
		if d, ok := s.ddname["CMSYNIN"]; ok {
			data = s.inline[d]
		}
		if data == nil {
			data = s.inline["SYSIN"]
		}
		s.step.Library, s.step.Programs = programs(data, known)
		if len(s.step.Programs) == 0 {
			continue
		}
		out = append(out, s.step)
	}
	return out
}

// programs: después de LOGON biblioteca, la primera línea es el programa; las siguientes son datos
// del programa (INPUT por CMSYNIN) salvo que sean nombres de programas conocidos.
func programs(data []string, known func(string) bool) (string, []string) {
	lib := ""
	var out []string
	afterLogon := false
	for _, l := range data {
		if strings.HasPrefix(l, "%%") || l == "" {
			continue
		}
		if m := logonRe.FindStringSubmatch(l); m != nil {
			lib, afterLogon = m[1], true
			continue
		}
		first := strings.Fields(strings.ReplaceAll(l, ",", " "))
		if len(first) == 0 {
			continue
		}
		name := first[0]
		if name == "FIN" || name == "EXECUTE" && len(first) > 1 {
			if name == "EXECUTE" {
				name = first[1]
			} else {
				continue
			}
		}
		if !nameRe.MatchString(name) || strings.Contains(l, "=") {
			afterLogon = false
			continue
		}
		if afterLogon || known != nil && known(name) {
			out = append(out, name)
		}
		afterLogon = false
	}
	return lib, out
}

// Index es, por programa, los pasos de JCL que lo ejecutan.
type Index map[string][]Step

// Build arma el índice con todos los JCL (nombre → fuente).
func Build(files map[string]string, known func(string) bool) Index {
	idx := Index{}
	names := make([]string, 0, len(files))
	for n := range files {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		for _, s := range Parse(n, files[n], known) {
			for _, p := range s.Programs {
				idx[p] = append(idx[p], s)
			}
		}
	}
	return idx
}
