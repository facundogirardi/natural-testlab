package casegen

import (
	"testing"

	"natural-testlab/internal/codec"
	"natural-testlab/internal/natural"
)

// Los casos se tienen que poder armar en texto y en EBCDIC: binarios comparados con decimales,
// fechas D/T y nombres repetidos entre una vista y el registro.
func TestFormatosArmables(t *testing.T) {
	src := `DEFINE DATA LOCAL
1 VTAB VIEW OF TABLAS
  2 CLAVE
  2 PERIODO
1 #REG (A20)
1 REDEFINE #REG
  2 #COD (B2)
  2 PERIODO (A4)
  2 #ALTA (D)
  2 #HORA (T)
END-DEFINE
READ WORK FILE 1 #REG
  IF #COD = 17760 OR = 34144
    WRITE 'TRANSACCION ESPECIAL'
  END-IF
  IF PERIODO = '2026'
    WRITE 'PERIODO ACTUAL'
  END-IF
END-WORK
END
`
	a := natural.Analyze("FMT.NSP", src, nil)
	if f := a.Data.Lookup("PERIODO"); f == nil || f.Format != "A" {
		t.Fatalf("PERIODO sin calificar es el del registro: %+v", f)
	}
	if f := a.Data.Lookup("VTAB.PERIODO"); f == nil || f.View != "VTAB" {
		t.Errorf("VTAB.PERIODO es el de la vista: %+v", f)
	}
	cases := Generate(a)
	saw := false
	for _, c := range cases {
		for _, wf := range a.WorkFilesIn {
			var fields []*natural.Field
			for _, n := range wf.Fields {
				fields = append(fields, a.Data.Lookup(n))
			}
			for _, mode := range []string{codec.Text, codec.EBCDIC} {
				if _, err := (codec.Codec{Fields: fields, Refs: wf.Fields, Mode: mode, CodePage: "cp037"}).EncodeFile(c.WorkFiles[wf.Number]); err != nil {
					t.Errorf("%s %s (%s): %v", c.ID, c.Title, mode, err)
				}
			}
			for _, r := range c.WorkFiles[wf.Number] {
				if r["#COD"] == "H'4560'" {
					saw = true
				}
			}
		}
	}
	if !saw {
		t.Error("falta un caso con #COD = 17760 (H'4560')")
	}
}

func TestTeclasDeFuncion(t *testing.T) {
	src := `DEFINE DATA LOCAL
1 #CLAVE (A5)
END-DEFINE
REPEAT
  INPUT #CLAVE
  DECIDE ON FIRST VALUE OF *PF-KEY
    VALUE 'PF3'
      ESCAPE BOTTOM
    VALUE 'PF5'
      WRITE 'REFRESCAR'
    VALUE 'ENTR'
      WRITE 'PROCESAR'
    NONE
      REINPUT 'TECLA INVALIDA'
  END-DECIDE
END-REPEAT
END
`
	a := natural.Analyze("TEC.NSP", src, nil)
	if a.Kind != natural.KindOnline {
		t.Fatalf("tipo %s", a.Kind)
	}
	cases := Generate(a)
	cv := Measure(a, cases, nil)
	if cv.RulesCovered != cv.Rules {
		t.Errorf("reglas de teclas sin cubrir: %+v", cv)
	}
	keys := map[string]bool{}
	for _, c := range cases {
		for _, s := range c.Screens {
			keys[s[KeyField]] = true
		}
	}
	for _, k := range []string{"ENTER", "PF3", "PF5", "PF24"} {
		if !keys[k] {
			t.Errorf("falta un caso con %s: %v", k, keys)
		}
	}
}

func TestLogicaMixtaYEntreCampos(t *testing.T) {
	src := `DEFINE DATA LOCAL
1 #REG
  2 #TIPO (A2)
  2 #MON (N3)
  2 #DESDE (N8)
  2 #HASTA (N8)
  2 #A (N2)
  2 #B (N2)
  2 #C (N2)
END-DEFINE
READ WORK FILE 1 #REG
  IF #DESDE > #HASTA
    WRITE 'RANGO INVERTIDO'
  END-IF
  IF (#TIPO = 'CV' OR = 'RC') AND #MON < 100
    WRITE 'MONEDA LOCAL'
  END-IF
  IF #A = 1 AND #B = 2 AND #C = 3
    WRITE 'COMBINACION'
  END-IF
END-WORK
END
`
	a := natural.Analyze("MIX.NSP", src, nil)
	cases := Generate(a)
	cv := Measure(a, cases, nil)
	if cv.RulesCovered != cv.Rules {
		for _, r := range a.Rules {
			t.Logf("%s %s logic=%s expr=%q %+v", r.ID, r.Text, r.Logic, r.Expr, r.Comparisons)
		}
		t.Fatalf("reglas sin cubrir: %+v", cv)
	}
	for _, c := range cases {
		if c.RuleID == "" || c.Pending != "" {
			continue
		}
		var rule natural.Rule
		for _, r := range a.Rules {
			if r.ID == c.RuleID {
				rule = r
			}
		}
		g := &gen{a: a, inputs: a.InputFields(), fields: map[string]*natural.Field{}}
		for n := range g.inputs {
			g.fields[n] = a.Data.Lookup(n)
		}
		vals := c.WorkFiles[1][0]
		fires, ok := g.ruleFires(rule, vals)
		if c.Kind == "regla" && (!ok || !fires) {
			t.Errorf("%s %s: la regla no se cumple con %v", c.ID, c.Title, vals)
		}
	}
}
