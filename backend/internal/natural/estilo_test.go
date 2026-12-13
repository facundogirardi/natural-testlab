package natural

import (
	"strings"
	"testing"
)

// Fuente ficticio con el estilo de nombres con Ñ, REDEFINE estándar y DECIDE contra un vector calculado.
const repartoSrc = `DEFINE DATA LOCAL
01 ÑREG (A20)
01 REDEFINE ÑREG
  2 ÑR-CUENTA   (A10)
  2 ÑR-PERIODO  (N6)
  2 REDEFINE ÑR-PERIODO
    3 ÑR-ANIO   (N4)
    3 ÑR-MES    (N2)
  2 ÑR-TIPO     (A4)
1 ÑVEC (2)
  2 ÑV-PER      (N6)
1 ÑPARM         (N6)
END-DEFINE
INPUT ÑPARM
READ WORK FILE 1 ÑREG
  DECIDE ON FIRST VALUE OF ÑR-PERIODO
    VALUE ÑV-PER(1)
      WRITE WORK FILE 2 ÑREG
    VALUE ÑV-PER(2)
      WRITE WORK FILE 3 ÑREG
    NONE VALUE
      WRITE WORK FILE 4 ÑREG
  END-DECIDE
END-WORK
END
`

func TestEstiloEnie(t *testing.T) {
	a := Analyze("REPARTO", repartoSrc, nil)
	if a.Kind != KindBatch || !strings.Contains(a.KindReason, "parámetros") {
		t.Fatalf("un batch con INPUT sin mapa recibe parámetros: %s (%s)", a.Kind, a.KindReason)
	}
	if len(a.WorkFilesIn) != 1 || a.WorkFilesIn[0].Bytes != 20 ||
		strings.Join(a.WorkFilesIn[0].Fields, ",") != "ÑR-CUENTA,ÑR-PERIODO,ÑR-TIPO" {
		t.Fatalf("el registro se arma con los campos del REDEFINE: %+v", a.WorkFilesIn)
	}
	if len(a.Screens) != 1 || a.Screens[0].Fields[0] != "ÑPARM" {
		t.Fatalf("parámetro: %+v", a.Screens)
	}
	if f := a.Data.Lookup("ÑR-MES"); f == nil || f.Format != "N" {
		t.Fatal("los subcampos de un REDEFINE se tienen que poder buscar")
	}
	var vals []Rule
	for _, r := range a.Rules {
		if r.Kind == "VALUE" {
			vals = append(vals, r)
		}
	}
	if len(vals) != 2 || vals[0].Comparisons[0].ValueField != "ÑV-PER(1)" || vals[0].Comparisons[0].Value != "" || vals[0].Source != "entrada" {
		t.Fatalf("VALUE contra una variable: %+v", vals)
	}
}
