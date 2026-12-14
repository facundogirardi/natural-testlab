package natural

import "testing"

func TestRastrearCampo(t *testing.T) {
	src := `DEFINE DATA LOCAL
1 CLI VIEW OF CLIENTES
  2 NRO-CLIENTE
  2 SALDO (P9.2)
1 #NRO (N8)
1 #TOTAL (P11.2)
END-DEFINE
INPUT #NRO
IF #NRO = 0
  REINPUT 'FALTA EL NUMERO DE CLIENTE'
END-IF
FIND CLI WITH NRO-CLIENTE = #NRO
  ADD SALDO TO #TOTAL
  MOVE #TOTAL TO CLI.SALDO
  UPDATE
END-FIND
WRITE WORK FILE 1 #NRO #TOTAL
DISPLAY #TOTAL
CALLNAT 'CLIN0010' #TOTAL
END
`
	want := map[int]string{6: TrDefine, 13: TrAssign, 14: TrSource, 17: TrWorkOut, 18: TrReport, 19: TrCall}
	got := map[int]string{}
	for _, u := range TraceField(src, "#TOTAL") {
		got[u.Line] = u.What
	}
	for l, w := range want {
		if got[l] != w {
			t.Errorf("línea %d: %q, se esperaba %q (todo: %v)", l, got[l], w, got)
		}
	}
	nro := map[int]string{}
	for _, u := range TraceField(src, "#NRO") {
		nro[u.Line] = u.What
	}
	if nro[8] != TrInput || nro[9] != TrCompare || nro[12] != TrKey {
		t.Errorf("#NRO: %v", nro)
	}
	saldo := TraceField(src, "SALDO")
	if len(saldo) < 3 || saldo[len(saldo)-1].What != TrAssign {
		t.Errorf("SALDO (calificado CLI.SALDO): %+v", saldo)
	}
	if l := Literals(src, 10); len(l) != 2 || l[0] != "FALTA EL NUMERO DE CLIENTE" || l[1] != "CLIN0010" {
		t.Errorf("literales: %q", l)
	}
}
