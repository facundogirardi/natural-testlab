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
