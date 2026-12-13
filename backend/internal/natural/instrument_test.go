package natural

import (
	"fmt"
	"strings"
	"testing"
)

const instrSrc = `DEFINE DATA LOCAL
1 #REG (A20)
1 REDEFINE #REG
  2 #TIPO (A1)
  2 #IMPORTE (N7)
  2 #COD (A2)
1 #TOTAL (N9)
1 CLI VIEW OF CLIENTES
  2 NRO (N8)
END-DEFINE
READ WORK FILE 1 #REG
  ACCEPT IF #TIPO = 'A' OR = 'B'
  IF #IMPORTE > 1000
    ADD #IMPORTE TO #TOTAL
  ELSE
    IF #IMPORTE = 0 ESCAPE TOP
    END-IF
  END-IF
  IF #COD = 'XX' MOVE 0 TO #TOTAL
  END-IF
  IF #COD = 'ZZ' IGNORE END-IF
  DECIDE FOR FIRST CONDITION
    WHEN #TIPO = 'A'
      WRITE 'TIPO A'
    WHEN #IMPORTE > 50
      AND #COD = 'AB'
      WRITE 'GRANDE'
    WHEN NONE
      IGNORE
  END-DECIDE
  DECIDE ON FIRST VALUE OF #COD
    VALUE '01', '02'
      WRITE 'UNO O DOS'
    NONE IGNORE
  END-DECIDE
  FIND CLI WITH NRO = #IMPORTE
    IF NO RECORDS FOUND
      WRITE 'NO EXISTE'
    END-NOREC
  END-FIND
END-WORK
END
`

func TestInstrumentar(t *testing.T) {
	a := Analyze("PRUEBA.NSP", instrSrc, nil)
	out, pr, err := Instrument(instrSrc, a, 31)
	if err != nil {
		t.Fatal(err)
	}
	byText := map[string]string{}
	for _, r := range a.Rules {
		byText[r.Text] = r.ID
	}
	id := func(prefix string) string {
		for txt, id := range byText {
			if strings.HasPrefix(txt, prefix) {
				return id
			}
		}
		t.Fatalf("no hay regla %q en %v", prefix, byText)
		return ""
	}
	lines := strings.Split(out, "\n")
	// around devuelve la línea anterior y la siguiente a la sonda de la regla (sin otras sondas)
	around := func(rule string) (string, string) {
		for i, l := range lines {
			if strings.Contains(l, "MOVE '"+rule+"' TO #NTL-COB") {
				if !strings.Contains(lines[i+1], "WRITE WORK FILE 31 #NTL-COB") {
					t.Errorf("%s: falta el WRITE de la sonda", rule)
				}
				prev, next := "", ""
				for k := i - 1; k >= 0 && prev == ""; k-- {
					if !strings.Contains(lines[k], "#NTL-COB") {
						prev = strings.TrimSpace(lines[k])
					}
				}
				for k := i + 2; k < len(lines) && next == ""; k++ {
					if !strings.Contains(lines[k], "#NTL-COB") {
						next = strings.TrimSpace(lines[k])
					}
				}
				return prev, next
			}
		}
		t.Errorf("%s: sin sonda", rule)
		return "", ""
	}
	// la sonda queda al principio de la rama: entre la condición y la primera sentencia
	cases := map[string][2]string{
		"IF #IMPORTE > 1000":        {"IF #IMPORTE > 1000", "ADD #IMPORTE TO #TOTAL"},
		"IF #IMPORTE = 0":           {"IF #IMPORTE = 0", "ESCAPE TOP"},
		"IF #COD = 'XX'":            {"IF #COD = 'XX'", "MOVE 0 TO #TOTAL"},
		"IF #COD = 'ZZ'":            {"IF #COD = 'ZZ'", "IGNORE END-IF"},
		"WHEN #TIPO = 'A'":          {"WHEN #TIPO = 'A'", "WRITE 'TIPO A'"},
		"WHEN #IMPORTE > 50":        {"AND #COD = 'AB'", "WRITE 'GRANDE'"},
		"DECIDE ON #COD VALUE '01'": {"VALUE '01', '02'", "WRITE 'UNO O DOS'"},
		"DECIDE ON #COD NONE":       {"NONE", "IGNORE"},
		"IF NO RECORDS FOUND":       {"IF NO RECORDS FOUND", "WRITE 'NO EXISTE'"},
	}
	for prefix, want := range cases {
		if p, n := around(id(prefix)); p != want[0] || n != want[1] {
			t.Errorf("%s: la sonda tenía que quedar entre %q y %q; quedó entre %q y %q", prefix, want[0], want[1], p, n)
		}
	}
	// la de ACCEPT va antes, con la misma condición
	acc := id("ACCEPT")
	if !strings.Contains(out, "  IF #TIPO = 'A' OR = 'B'\n    MOVE '"+acc+"' TO #NTL-COB") {
		t.Errorf("ACCEPT sin su sonda:\n%s", out)
	}
	if len(pr.Unmeasurable) != 0 {
		t.Errorf("todas las reglas tienen que llevar sonda: %v", pr.Unmeasurable)
	}
	if len(pr.Rules)+len(pr.Unmeasurable) != len(a.Rules) {
		t.Errorf("reglas %d, con sonda %d, sin sonda %d", len(a.Rules), len(pr.Rules), len(pr.Unmeasurable))
	}
	if !strings.Contains(out, "1 #NTL-COB (A8)") || strings.Contains(out, "LOCAL\n1 #NTL-COB") {
		t.Errorf("declaración de #NTL-COB:\n%s", out)
	}
	// la copia se sigue analizando igual: mismas reglas (más el IF de la sonda del ACCEPT)
	b := Analyze("PRUEBA.NSP", out, nil)
	if len(b.Rules) != len(a.Rules)+1 {
		t.Errorf("la copia tiene %d reglas, el original %d", len(b.Rules), len(a.Rules))
	}
	nums := func(x *Analysis) map[int]bool {
		m := map[int]bool{}
		for _, w := range x.WorkFilesOut {
			m[w.Number] = true
		}
		return m
	}
	if n, m := nums(b), nums(a); len(n) != len(m)+1 || !n[31] {
		t.Errorf("la copia tendría que agregar solo el work file 31: %v", n)
	}
}

func TestInstrumentarModoReporte(t *testing.T) {
	src := `DEFINE DATA LOCAL
1 #A (N2)
END-DEFINE
READ WORK FILE 1 #A
  IF #A = 1
    DO
      WRITE 'UNO'
    DOEND
  IF #A = 2 DO
      WRITE 'DOS'
    DOEND
  IF #A = 3
    WRITE 'TRES'
  ACCEPT IF #A > 0
LOOP
END
`
	a := Analyze("REPO.NSP", src, nil)
	out, pr, err := Instrument(src, a, 31)
	if err != nil {
		t.Fatal(err)
	}
	if len(pr.Rules) != 4 || len(pr.Unmeasurable) != 0 {
		t.Fatalf("con sonda %v, sin sonda %v\n%s", pr.Rules, pr.Unmeasurable, out)
	}
	for _, want := range []string{
		"    DO\n      MOVE 'R1' TO #NTL-COB",
		"  IF #A = 2 DO\n      MOVE 'R2' TO #NTL-COB",
		"  IF #A > 0\n    DO\n    MOVE 'R4' TO #NTL-COB  /* NTL: cobertura\n    WRITE WORK FILE 31 #NTL-COB\n    DOEND\n  ACCEPT IF #A > 0",
		// IF sin DO en modo reporte: se arma el DO ... DOEND alrededor de su sentencia
		"  IF #A = 3\n    DO\n    MOVE 'R3' TO #NTL-COB  /* NTL: cobertura\n    WRITE WORK FILE 31 #NTL-COB\n    WRITE 'TRES'\n    DOEND\n",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("falta %q en:\n%s", want, out)
		}
	}
	// sin DEFINE DATA: la variable se define con RESET antes de la primera sentencia
	viejo := "READ WORK FILE 1 #A (N2)\n  IF #A = 1 DO\n    WRITE 'UNO'\n  DOEND\nLOOP\nEND\n"
	out, pr, err = Instrument(viejo, Analyze("VIEJO.NSP", viejo, nil), 31)
	if err != nil || len(pr.Rules) != 1 || !strings.HasPrefix(out, "RESET #NTL-COB (A8)") {
		t.Errorf("sin DEFINE DATA (err %v, %+v):\n%s", err, pr, out)
	}
}

func TestCopiaSimuladaEInstrumentada(t *testing.T) {
	src := "DEFINE DATA LOCAL\n1 CLI VIEW OF CLIENTES\n  2 NRO (N8)\n1 #N (N8)\nEND-DEFINE\nREAD WORK FILE 1 #N\n  IF #N > 0\n    CLI.NRO := #N\n    STORE CLI\n  END-IF\nEND-WORK\nEND\n"
	a := Analyze("ALTA.NSP", src, nil)
	out, pr, err := TestCopy(src, a, CopyOptions{SimulateWF: 32, CoverageWF: 31})
	if err != nil {
		t.Fatal(err)
	}
	if len(pr.Rules) != 1 || !strings.Contains(out, "*NTL     STORE CLI") || !strings.Contains(out, "MOVE 'R1' TO #NTL-COB") {
		t.Fatalf("%+v\n%s", pr, out)
	}
	if n := strings.Count(out, "LOCAL"); n != 1 {
		t.Errorf("LOCAL aparece %d veces", n)
	}
	if _, _, err := TestCopy(src, a, CopyOptions{SimulateWF: 31, CoverageWF: 1}); err == nil {
		t.Error("el work file 1 ya lo usa el programa: tenía que fallar")
	}
	if got := ParseCoverage("R1      \nR3\r\nR1\n\n"); strings.Join(got, ",") != "R1,R3" {
		t.Errorf("ParseCoverage: %v", got)
	}
}

// Las referencias a una sentencia por número de línea (*ISN(nnnn), CAMPO (nnnn)) se llevan a
// la nueva posición de la sentencia en la copia.
func TestRenumeraReferencias(t *testing.T) {
	src := "DEFINE DATA LOCAL\n1 CLI VIEW OF CLIENTES\n  2 NRO (N8)\n1 #A (N8)\n1 #T (N8/1:2)\nEND-DEFINE\nREAD WORK FILE 1 #A\n  IF #A > 0\n    IGNORE\n  END-IF\n  FIND CLI WITH NRO = #A\n    IF NRO (0011) = 5\n      WRITE *ISN(0011) 'X(0011)' #T(0011)\n    END-IF\n  END-FIND\nEND-WORK\nEND\n"
	a := Analyze("REF.NSP", src, nil)
	out, _, err := Instrument(src, a, 31)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(out, "\n")
	find := -1
	for i, l := range lines {
		if strings.HasPrefix(strings.TrimSpace(l), "FIND CLI") {
			find = i + 1
		}
	}
	ref := fmt.Sprintf("(%04d)", find)
	if find == 11 || !strings.Contains(out, "IF NRO "+ref+" = 5") || !strings.Contains(out, "WRITE *ISN"+ref+" 'X(0011)'") {
		t.Errorf("FIND en la línea %d, referencias sin renumerar:\n%s", find, out)
	}
}

// Casos que aparecieron al calibrar con programas reales (acá con fuentes ficticios).
func TestCopiaCasosReales(t *testing.T) {
	src := `DEFINE DATA LOCAL
1 CLI VIEW OF CLIENTES
  2 NRO (N8)
1 #A (A4)
1 #B (A1)
1 #ISN (P10)
END-DEFINE
READ WORK FILE 1 #A #B
  IF #B = 'X' DECIDE ON FIRST VALUE OF #A
      VALUES 'PF16', 'PF4' MOVE 'PF4' TO #A
      VALUE 'ENTR'         IF #B EQ ' '
          MOVE 'X' TO #B
        END-IF
      NONE VALUES
        IGNORE
    END-DECIDE
  END-IF
  DECIDE ON FIRST VALUE OF #B
    VALUE 'A' IGNORE
    NONE
    VALUES
      IGNORE
  END-DECIDE
  CLI.NRO := 1
  STORE CLI
  #ISN := *ISN(0025)
END-WORK
END
`
	a := Analyze("REAL.NSP", src, nil)
	var texts []string
	for _, r := range a.Rules {
		texts = append(texts, r.Kind+": "+r.Text)
	}
	all := strings.Join(texts, "\n")
	for _, want := range []string{
		"VALUE: DECIDE ON #A VALUE 'PF16', 'PF4'\n", // el 'PF4' del MOVE no es un valor
		"IF: IF #B EQ ' '",                          // IF en la misma línea que el VALUE
		"VALUE: DECIDE ON #A VALUE 'ENTR'",          // DECIDE en la misma línea que el IF
	} {
		if !strings.Contains(all+"\n", want) {
			t.Errorf("falta la regla %q en:\n%s", want, all)
		}
	}
	cp, pr, err := TestCopy(src, a, CopyOptions{SimulateWF: 32, CoverageWF: 31})
	if err != nil {
		t.Fatal(err)
	}
	if len(pr.Unmeasurable) > 0 {
		t.Errorf("sin sonda: %v", pr.Unmeasurable)
	}
	if err := CheckCopy(src, cp, a, pr); err != nil {
		t.Errorf("%v\n%s", err, cp)
	}
	for _, want := range []string{
		"NONE VALUES\n", // la sonda no se mete entre NONE y VALUES
		"    NONE\n    VALUES\n      MOVE '",
		"#ISN := #NTL-OPN", // el ISN del STORE simulado
	} {
		if !strings.Contains(cp, want) {
			t.Errorf("falta %q en:\n%s", want, cp)
		}
	}
}

// Modo reporte: "DO IF ..." en la misma línea y "THEN IF ..." pegado a la línea anterior, con la
// condición en varias líneas y la acción después de THEN.
func TestCopiaModoReporteEncadenado(t *testing.T) {
	src := `DEFINE DATA LOCAL
1 #A (N2)
1 #B (A1)
1 #C (N2)
END-DEFINE
READ WORK FILE 1 #A #B
  IF #A = 6
    DO IF #B = ' ' RESET #C
    DOEND
  IF #A NE 0
     THEN IF #C = 38 AND (#A = 3
           OR #A = 0)
              THEN RESET #C
              ELSE ESCAPE TOP
LOOP
END
`
	a := Analyze("ENC.NSP", src, nil)
	if len(a.Rules) != 4 {
		t.Fatalf("reglas: %+v", a.Rules)
	}
	cp, pr, err := TestCopy(src, a, CopyOptions{CoverageWF: 31})
	if err != nil {
		t.Fatal(err)
	}
	if err := CheckCopy(src, cp, a, pr); err != nil {
		t.Errorf("%v\n%s", err, cp)
	}
	for _, want := range []string{
		// la sonda va después de THEN (no dentro de la condición), con su DO ... DOEND
		"           OR #A = 0)\n              THEN\n                DO\n                MOVE 'R4' TO #NTL-COB",
		"RESET #C\n              DOEND\n              ELSE ESCAPE TOP",
		"    DO\n      MOVE 'R1' TO #NTL-COB  /* NTL: cobertura\n      WRITE WORK FILE 31 #NTL-COB\n      IF #B = ' '\n      DO\n      MOVE 'R2'",
	} {
		if !strings.Contains(cp, want) {
			t.Errorf("falta %q en:\n%s", want, cp)
		}
	}
	// el IF cuya única sentencia es otro IF no lleva sonda (habría que cerrar su DO después del IF anidado)
	if len(pr.Rules) != 3 || pr.Unmeasurable["R3"] == "" {
		t.Errorf("%+v", pr)
	}
}
