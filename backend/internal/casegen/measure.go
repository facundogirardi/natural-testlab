package casegen

import (
	"slices"

	"natural-testlab/internal/natural"
)

// Coverage mide cuánto del programa cubren los casos: reglas con al menos un caso listo para
// correr (sin pendientes) y campos de entrada validados o probados con datos inválidos.
type Coverage struct {
	Rules          int      `json:"reglas"`
	RulesCovered   int      `json:"reglas_cubiertas"`
	RulesPending   []string `json:"reglas_pendientes,omitempty"`  // solo tienen casos por completar
	RulesUncovered []string `json:"reglas_sin_casos,omitempty"`   // ningún caso las ejercita
	RulesInternal  []string `json:"reglas_internas,omitempty"`    // dependen de datos que calcula el programa: se verifican en la corrida
	Fields         int      `json:"campos"`                       // campos de entrada
	FieldsSafe     int      `json:"campos_sin_riesgo"`            // validados, o que el programa solo copia
	FieldsRisk     []string `json:"campos_sin_validar,omitempty"` // el programa no los valida bien
	FieldsUntested []string `json:"campos_sin_probar,omitempty"`  // sin validar y sin caso de robustez
	Percent        int      `json:"porcentaje"`                   // (reglas cubiertas + campos sin riesgo o probados) / total
	PercentInput   int      `json:"porcentaje_entrada"`           // lo mismo sin las reglas internas: lo que se controla desde la entrada
	RunRules       int      `json:"reglas_ejecutadas,omitempty"`  // en una corrida: reglas con un caso que corrió
	RunRulesTotal  int      `json:"reglas_en_corrida,omitempty"`
}

// Measure calcula la cobertura de los casos sobre el análisis. ran, si no es nil, dice qué casos
// corrieron en una corrida (por ID) para medir también las reglas ejercitadas en ella.
func Measure(a *natural.Analysis, cases []Case, ran map[string]bool) Coverage {
	var c Coverage
	ready, pending, executed := map[string]bool{}, map[string]bool{}, map[string]bool{}
	robust := map[string]bool{}
	for _, x := range cases {
		if x.Field != "" && x.Pending == "" {
			robust[x.Field] = true
		}
		if x.RuleID == "" {
			continue
		}
		if x.Pending != "" {
			pending[x.RuleID] = true
		} else {
			ready[x.RuleID] = true
		}
		if ran[x.ID] {
			executed[x.RuleID] = true
		}
	}
	c.Rules = len(a.Rules)
	for _, r := range a.Rules {
		switch {
		case ready[r.ID]:
			c.RulesCovered++
		case pending[r.ID]:
			c.RulesPending = append(c.RulesPending, r.ID)
		case r.Source == "interno":
			c.RulesInternal = append(c.RulesInternal, r.ID)
		default:
			c.RulesUncovered = append(c.RulesUncovered, r.ID)
		}
		if executed[r.ID] {
			c.RunRules++
		}
	}
	if ran != nil {
		c.RunRulesTotal = c.Rules
	}
	ok := c.RulesCovered
	for _, f := range a.Fields {
		c.Fields++
		if f.Risk == "" {
			c.FieldsSafe++
			ok++
			continue
		}
		c.FieldsRisk = append(c.FieldsRisk, f.Field)
		if robust[f.Field] {
			ok++
		} else if !slices.Contains(c.FieldsUntested, f.Field) {
			c.FieldsUntested = append(c.FieldsUntested, f.Field)
		}
	}
	c.Percent, c.PercentInput = 100, 100
	if total := c.Rules + c.Fields; total > 0 {
		c.Percent = ok * 100 / total
	}
	if total := c.Rules - len(c.RulesInternal) + c.Fields; total > 0 {
		c.PercentInput = ok * 100 / total
	}
	return c
}
