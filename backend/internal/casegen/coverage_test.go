package casegen

import (
	"strings"
	"testing"

	"natural-testlab/internal/natural"
)

func TestMascara(t *testing.T) {
	for _, tc := range []struct {
		mask, v string
		want    bool
	}{
		{"YYYYMMDD", "20261215", true},
		{"YYYYMMDD", "20261315", false},
		{"YYYYMMDD", "20260431", false},
		{"YYYYMMDD", "20240229", true},
		{"DD/MM/YYYY", "15/06/2026", true},
		{"DD/MM/YYYY", "15-06-2026", false},
		{"'AB'N", "AB7", true},
		{"'AB'N", "AC7", false},
		{"NN*", "12XYZ", true},
		{"A", "9", false},
	} {
		toks, ok := parseMask("(" + tc.mask + ")")
		if !ok {
			t.Fatalf("no se pudo leer la máscara %s", tc.mask)
		}
		if got, _ := maskMatch(toks, tc.v); got != tc.want {
			t.Errorf("MASK (%s) con %q = %v, se esperaba %v", tc.mask, tc.v, got, tc.want)
		}
	}
}

const validaSrc = `DEFINE DATA LOCAL
1 #REG
  2 #FECHA (N8)
  2 #COD   (A3)
  2 #MONTO (N5)
END-DEFINE
READ WORK FILE 1 #REG
  IF #FECHA NE MASK (YYYYMMDD)
    WRITE 'FECHA INVALIDA'
    ESCAPE TOP
  END-IF
  IF #COD NE MASK ('AB'N)
    WRITE 'CODIGO INVALIDO'
    ESCAPE TOP
  END-IF
  IF #MONTO > 100 AND #MONTO < 500
    WRITE 'MONTO MEDIO'
  END-IF
  WRITE WORK FILE 2 #REG
END-WORK
END
`

func TestCoberturaCompleta(t *testing.T) {
	a := natural.Analyze("VALIDA.NSP", validaSrc, nil)
	cases := Generate(a)
	var titles []string
	for _, c := range cases {
		if c.Pending != "" {
			t.Errorf("%s quedó pendiente: %s", c.ID, c.Pending)
		}
		titles = append(titles, c.Title)
	}
	all := strings.Join(titles, "\n")
	for _, want := range []string{
		"mes 13", "día 32", "fecha inexistente (31 de abril)", // cada forma de romper la fecha
		"texto fijo distinto de 'AB'", // literal de la máscara
		// AND: cada condición en falso con la otra en verdadero (100 y 500), y los dos lados de cada límite
		"#MONTO = 100 (no se tiene que cumplir)", "Regla R3: #MONTO = 101",
		"#MONTO = 499 (se tiene que cumplir)", "#MONTO = 500 (no se tiene que cumplir)",
	} {
		if !strings.Contains(all, want) {
			t.Errorf("falta un caso con %q en:\n%s", want, all)
		}
	}
	// lo esperado sigue a la regla: la fecha con mes 13 tiene que dar FECHA INVALIDA
	for _, c := range cases {
		if strings.Contains(c.Title, "mes 13") && strings.Join(c.Expect.Texts, "") != "FECHA INVALIDA" {
			t.Errorf("%s: esperado %+v", c.Title, c.Expect)
		}
	}
}

func TestCondicionPorSeparado(t *testing.T) {
	src := "DEFINE DATA LOCAL\n1 #REG\n  2 #TIPO (A1)\n  2 #SUC (A3)\nEND-DEFINE\nREAD WORK FILE 1 #REG\n" +
		"  IF #TIPO = 'X' AND #SUC = 'ABC'\n    WRITE 'COMBINACION PROHIBIDA'\n    ESCAPE TOP\n  END-IF\n  WRITE WORK FILE 2 #REG\nEND-WORK\nEND\n"
	var titles []string
	for _, c := range Generate(natural.Analyze("COMB.NSP", src, nil)) {
		titles = append(titles, c.Title)
	}
	all := strings.Join(titles, "\n")
	for _, want := range []string{"sin la condición 1 (#TIPO = 'X')", "sin la condición 2 (#SUC = 'ABC')"} {
		if !strings.Contains(all, want) {
			t.Errorf("falta %q en:\n%s", want, all)
		}
	}
}

const sinValidarSrc = `DEFINE DATA LOCAL
1 #REG
  2 #CUENTA (A10)
  2 #FECHA  (N8)
  2 #MONTO  (N7.2)
  2 #DESC   (A20)
  2 #OTRO   (A5)
1 #TOTAL (P11.2)
1 #F-SAL (N8)
1 V VIEW OF CLIENTES
  2 NOMBRE
END-DEFINE
READ WORK FILE 1 #REG
  IF #CUENTA = ' '
    WRITE 'CUENTA VACIA'
    ESCAPE TOP
  END-IF
  ADD #MONTO TO #TOTAL
  MOVE #FECHA TO #F-SAL
  FIND V WITH NOMBRE = #DESC
  END-FIND
END-WORK
WRITE #TOTAL
END
`

func TestCamposSinValidar(t *testing.T) {
	a := natural.Analyze("SINVAL.NSP", sinValidarSrc, nil)
	risk := map[string]natural.FieldCheck{}
	for _, f := range a.Fields {
		risk[f.Field] = f
	}
	if f := risk["#CUENTA"]; !f.Checked {
		t.Errorf("#CUENTA tiene una regla: %+v", f)
	}
	if f := risk["#MONTO"]; f.Shape || len(f.Calc) == 0 || !strings.Contains(f.Risk, "cancela") {
		t.Errorf("#MONTO se suma sin validar: %+v", f)
	}
	if f := risk["#FECHA"]; !f.Date || f.Risk == "" {
		t.Errorf("#FECHA no tiene MASK: %+v", f)
	}
	if f := risk["#DESC"]; !f.Key || f.Risk == "" {
		t.Errorf("#DESC se busca en Adabas sin validar: %+v", f)
	}
	if f := risk["#OTRO"]; f.Risk != "" || !f.Unused {
		t.Errorf("#OTRO no se usa: no es un riesgo: %+v", f)
	}

	var rob []Case
	for _, c := range Generate(a) {
		if c.Kind == "robustez" {
			rob = append(rob, c)
		}
	}
	want := []string{"#MONTO: dato no numérico", "#FECHA: ", "#DESC: "}
	for _, w := range want {
		found := false
		for _, c := range rob {
			if strings.Contains(c.Title, "Campo sin validar "+w) {
				found = true
			}
		}
		if !found {
			t.Errorf("falta un caso de robustez para %q", w)
		}
	}
	for _, c := range rob {
		if strings.Contains(c.Title, "#OTRO") {
			t.Errorf("#OTRO no se usa, no lleva casos: %s", c.Title)
		}
		if strings.Contains(c.Title, "#CUENTA") && strings.Contains(c.Title, "no numérico") {
			t.Errorf("#CUENTA es alfanumérico, no lleva caso de letras: %s", c.Title)
		}
		if len(c.WorkFiles[1]) != 1 {
			t.Errorf("el caso de robustez lleva un solo registro: %s", c.Title)
		}
	}
}

func TestMedirCobertura(t *testing.T) {
	a := natural.Analyze("SINVAL.NSP", sinValidarSrc, nil)
	cases := Generate(a)
	c := Measure(a, cases, nil)
	if c.Rules != 1 || c.RulesCovered != 1 {
		t.Errorf("reglas: %+v", c)
	}
	if c.Fields != 5 || len(c.FieldsRisk) == 0 || len(c.FieldsUntested) != 0 || c.Percent != 100 {
		t.Errorf("campos: %+v", c)
	}
	// sin los casos de robustez, los campos sin validar quedan sin probar
	var sin []Case
	for _, x := range cases {
		if x.Kind != "robustez" {
			sin = append(sin, x)
		}
	}
	c = Measure(a, sin, map[string]bool{})
	if len(c.FieldsUntested) != len(c.FieldsRisk) || c.Percent >= 100 || c.RunRulesTotal != 1 || c.RunRules != 0 {
		t.Errorf("sin robustez: %+v", c)
	}
}

// Patrón habitual: el campo llega alfanumérico y se valida por un REDEFINE numérico; la fecha
// de proceso llega por INPUT (CMOBJIN) en un batch.
const redefSrc = `DEFINE DATA LOCAL
1 #FPROC (A8)
1 #REG
  2 #CTA (N5)
  2 #FEC-A (A8)
  2 REDEFINE #FEC-A
    3 #FEC (N8)
  2 #IMP-A (A10)
  2 REDEFINE #IMP-A
    3 #IMP (N8.2)
1 #TOT (P13.2)
END-DEFINE
INPUT #FPROC
IF #FPROC = ' '
  WRITE 'FALTA FECHA DE PROCESO'
  TERMINATE 8
END-IF
READ WORK FILE 1 #REG
  IF #FEC NE MASK (YYYYMMDD)
    WRITE 'FECHA INVALIDA' #CTA
    ESCAPE TOP
  END-IF
  ADD #IMP TO #TOT
END-WORK
END
`

func TestRedefineYParametroBatch(t *testing.T) {
	a := natural.Analyze("REDEF.NSP", redefSrc, nil)
	if a.Kind != natural.KindBatch {
		t.Fatalf("tipo: %s", a.Kind)
	}
	for _, r := range a.Rules {
		if strings.Contains(r.Text, "#FEC") && r.Source != "entrada" {
			t.Errorf("la regla sobre el REDEFINE de un campo de entrada es de entrada: %+v", r)
		}
	}
	risk := map[string]natural.FieldCheck{}
	for _, f := range a.Fields {
		risk[f.Field] = f
	}
	if f := risk["#FEC-A"]; !f.Shape || f.Risk != "" || len(f.Via) == 0 {
		t.Errorf("#FEC-A se valida con MASK por su REDEFINE: %+v", f)
	}
	if f := risk["#IMP-A"]; !f.Numeric || len(f.Calc) == 0 || f.Risk == "" {
		t.Errorf("#IMP-A se suma por su REDEFINE sin IS: %+v", f)
	}

	cases := Generate(a)
	var mes13, fproc, letras bool
	for _, c := range cases {
		recs := c.WorkFiles[1]
		if strings.Contains(c.Title, "#FEC") && len(recs) == 1 && strings.HasPrefix(recs[0]["#FEC-A"], "2026") && recs[0]["#FEC-A"][4:6] == "13" {
			mes13 = true // el mes 13 del MASK queda grabado en el campo que llega en el registro
		}
		if strings.Contains(c.Title, "#FPROC") && len(c.Screens) == 1 && strings.TrimSpace(c.Screens[0]["#FPROC"]) == "" {
			fproc = true // la regla sobre el parámetro cambia el parámetro
		}
		if c.Kind == "robustez" && strings.Contains(c.Title, "#IMP-A") {
			letras = true
		}
	}
	if !mes13 || !fproc || !letras {
		t.Errorf("mes 13 en #FEC-A: %v · #FPROC en blanco: %v · robustez #IMP-A: %v", mes13, fproc, letras)
		for _, c := range cases {
			t.Log(c.ID, c.Kind, c.Title, c.WorkFiles, c.Screens)
		}
	}
}
