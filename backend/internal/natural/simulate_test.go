package natural

import (
	"os"
	"strings"
	"testing"
)

func TestSimularUpdate(t *testing.T) {
	src, err := os.ReadFile("../../../ejemplos/fuentes/CLIM0100.NSP")
	if err != nil {
		t.Fatal(err)
	}
	a := Analyze("CLIM0100.NSP", string(src), nil)
	w := a.Writes()
	if len(w) != 1 || w[0].Statement != "UPDATE" || w[0].View != "CLIENTES" || w[0].DDM != "CLIENTES" {
		t.Fatalf("escrituras: %+v", w)
	}
	out, ok, err := Simulate(string(src), a, 32)
	if err != nil || !ok {
		t.Fatalf("ok=%v err=%v", ok, err)
	}
	for _, want := range []string{
		"*NTL       UPDATE",
		"1 #NTL-LINEA (A250)",
		"COMPRESS NUMERIC 'UPDATE' #NTL-OPN 'CLIENTES' 'NRO-CLIENTE'",
		"CLIENTES.LIMITE-CRED INTO #NTL-LINEA WITH ALL DELIMITERS ';'",
		"WRITE WORK FILE 32 #NTL-LINEA",
		"      END TRANSACTION",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("falta %q en:\n%s", want, out)
		}
	}
	if strings.Contains(out, "LOCAL\n1 #NTL") {
		t.Error("DEFINE DATA LOCAL ya es local en línea: no hace falta otro LOCAL")
	}
	// el fuente simulado ya no graba
	b := Analyze("CLIM0100.NSP", out, nil)
	if len(b.Writes()) != 0 {
		t.Fatalf("el fuente simulado todavía graba: %+v", b.Writes())
	}
	if _, _, err := Simulate(string(src), a, 0); err != nil {
		t.Fatal(err)
	}
}

const altaSrc = `DEFINE DATA LOCAL USING CTASL
LOCAL
1 MOV VIEW OF MOVIMIENTOS
  2 CUENTA (N10)
  2 IMPORTE (P13.2)
  2 DETALLE (A20/1:3)
1 CLI VIEW OF CLIENTES
  2 NRO (N8)
END-DEFINE
READ WORK FILE 1 #REG
  R1. FIND CLI WITH NRO = #NRO
    DELETE (R1.)
  END-FIND
  MOVE #CUENTA TO CUENTA
  STORE MOV
  IF #X = 1 STORE MOV
END-WORK
END
`

func TestSimularStoreDelete(t *testing.T) {
	a := Analyze("ALTA.NSP", altaSrc, nil)
	w := a.Writes()
	if len(w) != 3 || w[0].Statement != "DELETE" || w[0].View != "CLI" || w[1].View != "MOV" {
		t.Fatalf("escrituras: %+v", w)
	}
	_, _, err := Simulate(altaSrc, a, 32)
	if err == nil || !strings.Contains(err.Error(), "comparte la línea") {
		t.Fatalf("esperaba error por el STORE en la línea del IF, fue %v", err)
	}
	src := strings.Replace(altaSrc, "  IF #X = 1 STORE MOV\n", "", 1)
	a = Analyze("ALTA.NSP", src, nil)
	out, ok, err := Simulate(src, a, 32)
	if err != nil || !ok {
		t.Fatal(err)
	}
	for _, want := range []string{"  2 NRO (N8)\n1 #NTL-LINEA", "'DELETE' #NTL-OPN 'CLI' 'NRO'", "  CLI.NRO INTO", "MOV.DETALLE(*) INTO", "*NTL   STORE MOV"} {
		if !strings.Contains(out, want) {
			t.Errorf("falta %q en:\n%s", want, out)
		}
	}
}

func TestSimularConSoloDataArea(t *testing.T) {
	src := "DEFINE DATA LOCAL USING CLIL\nEND-DEFINE\nFIND CLI WITH NRO = 1\n  UPDATE\nEND-FIND\nEND\n"
	load := func(string) string { return "1 CLI VIEW OF CLIENTES\n  2 NRO (N8)\n" }
	a := Analyze("X.NSP", src, load)
	out, ok, err := Simulate(src, a, 32)
	if err != nil || !ok {
		t.Fatal(err)
	}
	if !strings.Contains(out, "CLIL\nLOCAL\n1 #NTL-LINEA") {
		t.Errorf("con LOCAL USING hace falta abrir un LOCAL propio:\n%s", out)
	}
}
