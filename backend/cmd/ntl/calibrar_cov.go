package main

import (
	"fmt"
	"regexp"
	"sort"
	"strings"

	"natural-testlab/internal/casegen"
	"natural-testlab/internal/codec"
	"natural-testlab/internal/natural"
)

// coverageStats junta, para calibrar, la cobertura de los casos generados y los errores al armar
// sus entradas (los mismos que daría una corrida o ntl preparar).
type coverageStats struct {
	programs, full, encoded, encodeFail   int
	rules, rulesCovered, fields, fieldsOK int
	internal, inputFull                   int
	buckets                               [5]int // <25, <50, <75, <100, 100
	encodeErrs, pending, uncovered        map[string]int
	pendingRules                          map[string]int
	examples                              map[string]string
	worst                                 []progCoverage
}

type progCoverage struct {
	name    string
	percent int
	missing int
}

func newCoverageStats() *coverageStats {
	return &coverageStats{encodeErrs: map[string]int{}, pending: map[string]int{}, uncovered: map[string]int{},
		pendingRules: map[string]int{}, examples: map[string]string{}}
}

var (
	identRe  = regexp.MustCompile(`[#Ñ@&][\wÑ#@&.-]*|\b[A-Z][A-Z0-9]*(?:[-._][A-Z0-9]+)+\b|'[^']*'|"[^"]*"`)
	numberRe = regexp.MustCompile(`\d+`)
)

// groupKey quita nombres de campos, literales y números para agrupar mensajes parecidos.
func groupKey(s string) string {
	k := numberRe.ReplaceAllString(identRe.ReplaceAllString(s, "X"), "N")
	if len([]rune(k)) > 110 {
		k = string([]rune(k)[:110]) + "…"
	}
	return k
}

func (s *coverageStats) note(m map[string]int, key, example string) {
	m[key]++
	if _, ok := s.examples[key]; !ok {
		s.examples[key] = example
	}
}

func (s *coverageStats) add(a *natural.Analysis, cases []casegen.Case) {
	s.programs++
	cv := casegen.Measure(a, cases, nil)
	s.rules += cv.Rules
	s.rulesCovered += cv.RulesCovered
	s.fields += cv.Fields
	s.fieldsOK += cv.Fields - len(cv.FieldsUntested)
	s.internal += len(cv.RulesInternal)
	if cv.PercentInput == 100 {
		s.inputFull++
	}
	switch p := cv.Percent; {
	case p == 100:
		s.buckets[4]++
		s.full++
	case p >= 75:
		s.buckets[3]++
	case p >= 50:
		s.buckets[2]++
	case p >= 25:
		s.buckets[1]++
	default:
		s.buckets[0]++
	}
	s.worst = append(s.worst, progCoverage{a.Program, cv.Percent, len(cv.RulesUncovered) + len(cv.RulesPending)})
	byID := map[string]natural.Rule{}
	for _, r := range a.Rules {
		byID[r.ID] = r
	}
	for _, id := range cv.RulesUncovered {
		r := byID[id]
		s.note(s.uncovered, r.Kind+" sobre "+r.Source, fmt.Sprintf("%s línea %d: %s", a.Program, r.Line, r.Text))
	}
	for _, id := range cv.RulesPending {
		r := byID[id]
		s.note(s.pendingRules, r.Kind+" sobre "+r.Source, fmt.Sprintf("%s línea %d: %s", a.Program, r.Line, r.Text))
	}
	failed := false
	for _, c := range cases {
		if c.Pending != "" {
			s.note(s.pending, groupKey(c.Pending), a.Program+" "+c.ID+": "+c.Pending)
			continue
		}
		for _, wf := range a.WorkFilesIn {
			var fields []*natural.Field
			var err error
			for _, name := range wf.Fields {
				f := a.Data.Lookup(name)
				if f == nil {
					err = fmt.Errorf("campo %s desconocido", name)
					break
				}
				fields = append(fields, f)
			}
			for _, mode := range []string{codec.Text, codec.EBCDIC} {
				if err != nil {
					break
				}
				_, err = codec.Codec{Fields: fields, Refs: wf.Fields, Mode: mode, CodePage: "cp037"}.EncodeFile(c.WorkFiles[wf.Number])
				if err != nil {
					err = fmt.Errorf("%s, work file %d: %w", mode, wf.Number, err)
				}
			}
			if err != nil {
				s.note(s.encodeErrs, groupKey(err.Error()), a.Program+" "+c.ID+": "+err.Error())
				failed = true
				break
			}
		}
	}
	if failed {
		s.encodeFail++
	} else {
		s.encoded++
	}
}

func (s *coverageStats) print(verbose bool) {
	pct := func(n, d int) string {
		if d == 0 {
			return "—"
		}
		return fmt.Sprintf("%d%%", n*100/d)
	}
	fmt.Printf("\nCobertura de los casos generados:\n")
	fmt.Printf("  Reglas cubiertas:              %d de %d (%s)\n", s.rulesCovered, s.rules, pct(s.rulesCovered, s.rules))
	fmt.Printf("  Sin las internas:              %d de %d (%s); internas: %d\n", s.rulesCovered, s.rules-s.internal, pct(s.rulesCovered, s.rules-s.internal), s.internal)
	fmt.Printf("  Campos validados o probados:   %d de %d (%s)\n", s.fieldsOK, s.fields, pct(s.fieldsOK, s.fields))
	fmt.Printf("  Programas al 100%%:             %d de %d (%s)\n", s.full, s.programs, pct(s.full, s.programs))
	fmt.Printf("  Al 100%% sin las internas:      %d de %d (%s)\n", s.inputFull, s.programs, pct(s.inputFull, s.programs))
	fmt.Printf("  Distribución: <25%%: %d · 25-49%%: %d · 50-74%%: %d · 75-99%%: %d · 100%%: %d\n",
		s.buckets[0], s.buckets[1], s.buckets[2], s.buckets[3], s.buckets[4])
	fmt.Printf("  Programas con entradas armables: %d de %d (%d con error)\n", s.encoded, s.programs, s.encodeFail)
	s.top("Errores al armar las entradas", s.encodeErrs, verbose)
	s.top("Reglas sin ningún caso (tipo sobre origen)", s.uncovered, verbose)
	s.top("Reglas solo con casos a completar", s.pendingRules, verbose)
	s.top("Por qué quedan casos a completar", s.pending, verbose)
	if verbose {
		sort.Slice(s.worst, func(i, j int) bool {
			if s.worst[i].percent != s.worst[j].percent {
				return s.worst[i].percent < s.worst[j].percent
			}
			return s.worst[i].missing > s.worst[j].missing
		})
		fmt.Printf("\nProgramas con menor cobertura:\n")
		for i, w := range s.worst {
			if i == 15 {
				break
			}
			fmt.Printf("  %3d%%  %-10s %d reglas sin cubrir\n", w.percent, w.name, w.missing)
		}
	}
}

func (s *coverageStats) top(title string, m map[string]int, verbose bool) {
	if len(m) == 0 {
		return
	}
	fmt.Printf("\n%s:\n", title)
	for i, k := range sortedByCount(m) {
		if i == 15 {
			fmt.Printf("  … y %d más\n", len(m)-15)
			break
		}
		fmt.Printf("  %6d  %s\n", m[k], strings.TrimSpace(k))
		if ex, ok := s.examples[k]; ok && verbose {
			fmt.Printf("          p. ej. %s\n", ex)
		}
	}
}
