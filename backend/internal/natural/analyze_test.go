package natural

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func loadExample(t *testing.T, name string) *Analysis {
	t.Helper()
	dir := "../../../ejemplos/fuentes"
	src, err := os.ReadFile(filepath.Join(dir, name))
	if err != nil {
		t.Fatal(err)
	}
	return Analyze(name, string(src), func(area string) string {
		for _, ext := range []string{".NSL", ".NSA", ".NSG"} {
			if b, err := os.ReadFile(filepath.Join(dir, area+ext)); err == nil {
				return string(b)
			}
		}
		return ""
	})
}

func findRule(a *Analysis, text string) *Rule {
	for i := range a.Rules {
		if strings.Contains(a.Rules[i].Text, text) {
			return &a.Rules[i]
		}
	}
	return nil
}

func TestBatchCTAS0020(t *testing.T) {
	a := loadExample(t, "CTAS0020.NSP")
	if a.Kind != KindBatch || len(a.Warnings) != 0 {
		t.Fatalf("tipo=%s advertencias=%v", a.Kind, a.Warnings)
	}
	if len(a.WorkFilesIn) != 1 || a.WorkFilesIn[0].Number != 1 {
		t.Fatalf("entrada: %+v", a.WorkFilesIn)
	}
	in := a.WorkFilesIn[0]
	if strings.Join(in.Fields, ",") != "#CUENTA,#TIPO,#IMPORTE,#FECHA" || in.Bytes != 10+1+7+8 {
		t.Fatalf("registro de entrada: %+v", in)
	}
	if len(a.WorkFilesOut) != 2 || a.WorkFilesOut[0].Number != 2 || a.WorkFilesOut[1].Number != 3 {
		t.Fatalf("salidas: %+v", a.WorkFilesOut)
	}
	if f := a.Data.Lookup("#TOT-DEBITOS"); f == nil || f.Source != "CTAS020L" || f.Format != "P" || f.Length != 15 || f.Decimals != 2 {
		t.Fatalf("campo de la LDA: %+v", f)
	}
	r := findRule(a, "#TIPO NE 'D'")
	if r == nil || r.Source != "entrada" || r.Logic != "AND" || len(r.Comparisons) != 2 {
		t.Fatalf("regla de tipo: %+v", r)
	}
	if r.Comparisons[1] != (Comparison{Field: "#TIPO", Op: "!=", Value: "'C'"}) {
		t.Fatalf("comparación: %+v", r.Comparisons[1])
	}
	eff := strings.Join(r.Effects, " | ")
	if !strings.Contains(eff, "MOVE 'TIPO DE MOVIMIENTO INVALIDO'") || !strings.Contains(eff, "→ WRITE WORK FILE 3") || !strings.Contains(eff, "ESCAPE TOP") {
		t.Fatalf("efectos: %s", eff)
	}
	if r := findRule(a, "#IMPORTE <= 0"); r == nil || r.Comparisons[0].Op != "<=" || r.Comparisons[0].Value != "0" {
		t.Fatalf("importe: %+v", r)
	}
	if r := findRule(a, "#RECHAZADOS > 0"); r == nil || r.Source != "interno" || strings.Join(r.Effects, "") != "TERMINATE 8" {
		t.Fatalf("terminate: %+v", r)
	}
	vals := 0
	for _, r := range a.Rules {
		if r.Kind == "VALUE" && r.DecideField == "#TIPO" {
			vals++
		}
		if r.Kind == "NONE" && strings.Join(r.Values, ",") != "'D','C'" {
			t.Fatalf("NONE: %+v", r)
		}
	}
	if vals != 2 {
		t.Fatalf("VALUE: %d", vals)
	}
	if len(a.Reports) != 1 || a.Reports[0].Number != 1 {
		t.Fatalf("reportes: %+v", a.Reports)
	}
}

func TestOnlineCLIM0100(t *testing.T) {
	a := loadExample(t, "CLIM0100.NSP")
	if a.Kind != KindOnline {
		t.Fatalf("tipo=%s", a.Kind)
	}
	if len(a.Screens) != 1 || a.Screens[0].Map != "CLIM010M" || strings.Join(a.Screens[0].Fields, ",") != "#NRO-CLIENTE,#TIPO-DOC,#OPCION" {
		t.Fatalf("pantalla: %+v", a.Screens)
	}
	r := findRule(a, "#NRO-CLIENTE = 0")
	if r == nil || strings.Join(r.Effects, "") != "REINPUT 'INGRESE EL NUMERO DE CLIENTE'" {
		t.Fatalf("reinput: %+v", r)
	}
	if r := findRule(a, "NO RECORDS"); r == nil || r.Source != "adabas" || r.Effects[0] != "REINPUT 'CLIENTE INEXISTENTE'" {
		t.Fatalf("norec: %+v", r)
	}
	if r := findRule(a, "ESTADO = 'B'"); r == nil || r.Source != "adabas" {
		t.Fatalf("estado: %+v", r)
	}
	// el IF anidado dentro de VALUE 'B'
	if r := findRule(a, "#NRO-CLIENTE < 1000"); r == nil || r.Comparisons[0].Value != "1000" {
		t.Fatalf("anidado: %+v", r)
	}
	if r := findRule(a, "#OPCION = 'B'"); r == nil || !strings.Contains(strings.Join(r.Effects, "|"), "UPDATE (Adabas)") || strings.Contains(strings.Join(r.Effects, "|"), "CONSULTA OK") {
		t.Fatalf("el ELSE no debería entrar en los efectos: %+v", r)
	}
	var find *DBAccess
	for i := range a.Adabas {
		if a.Adabas[i].Statement == "FIND" {
			find = &a.Adabas[i]
		}
	}
	if find == nil || find.DDM != "CLIENTES" || find.Descriptor != "NRO-CLIENTE" || find.Value != "#NRO-CLIENTE" {
		t.Fatalf("FIND: %+v", find)
	}
}

func TestSoloAdabasCTAS0010(t *testing.T) {
	a := loadExample(t, "CTAS0010.NSP")
	if a.Kind != KindBatch || len(a.WorkFilesIn) != 0 {
		t.Fatalf("%+v", a)
	}
	if len(a.Adabas) != 1 || a.Adabas[0].Statement != "READ" || a.Adabas[0].Descriptor != "SUCURSAL" {
		t.Fatalf("adabas: %+v", a.Adabas)
	}
	if r := findRule(a, "SALDO < 0"); r == nil || r.Source != "adabas" {
		t.Fatalf("regla: %+v", r)
	}
}

func TestDataAreaFaltante(t *testing.T) {
	a := Analyze("X.NSP", "DEFINE DATA LOCAL USING NOESTA\nLOCAL\n1 #A (A1)\nEND-DEFINE\nWRITE #A\nEND\n", nil)
	if len(a.Warnings) == 0 || !strings.Contains(a.Warnings[0], "NOESTA") {
		t.Fatalf("%v", a.Warnings)
	}
}

func TestFormatos(t *testing.T) {
	src := `DEFINE DATA LOCAL
1 #G
  2 #A (A10)
  2 #N (N7.2)
  2 #P (P9)
  2 #I (I4)
  2 #D (D)
  2 #L (L)
  2 #T (A5/1:3)
1 #R REDEFINE #G
  2 #X (A1)
END-DEFINE
END`
	a := Analyze("F.NSP", src, nil)
	g := a.Data.Lookup("#G")
	if g == nil || g.Bytes() != 10+9+5+4+4+1+15 {
		t.Fatalf("bytes del grupo: %d", g.Bytes())
	}
	if a.Data.Lookup("#T").Occurs != 3 || a.Data.Lookup("#N").FormatString() != "N7.2" {
		t.Fatal("ocurrencias o formato")
	}
}

func TestAsignacionDespuesDeWorkFile(t *testing.T) {
	src := "DEFINE DATA LOCAL\n1 #LINEA (A80)\n1 #CONT (N5)\n1 #TAB (N3/5)\nEND-DEFINE\n" +
		"WRITE WORK FILE 3 #LINEA\n#CONT := 0\n#TAB(2) := 1\nEND\n"
	a := Analyze("ASIG.NSP", src, nil)
	if len(a.Warnings) > 0 {
		t.Fatalf("la asignación no es parte del WRITE WORK FILE: %v", a.Warnings)
	}
	if len(a.WorkFilesOut) != 1 || len(a.WorkFilesOut[0].Fields) != 1 {
		t.Fatalf("work file: %+v", a.WorkFilesOut)
	}
}

func TestValuesYBatchConParametro(t *testing.T) {
	src := "DEFINE DATA LOCAL\n1 #FECHA (A8)\n1 #PER (N1)\n1 #LINEA (A80)\nEND-DEFINE\n" +
		"INPUT #FECHA\nIF #FECHA = ' '\n  TERMINATE 8\nEND-IF\n" +
		"DECIDE ON FIRST VALUE OF #PER\n  VALUES 1\n    WRITE WORK FILE 1 #LINEA\n  VALUES 2\n    WRITE WORK FILE 2 #LINEA\n  NONE IGNORE\nEND-DECIDE\nEND\n"
	a := Analyze("PARAM.NSP", src, nil)
	if a.Kind != KindBatch {
		t.Errorf("INPUT sin mapa que graba work files es batch: %s (%s)", a.Kind, a.KindReason)
	}
	if len(a.Warnings) > 0 {
		t.Errorf("VALUES es un VALUE del DECIDE: %v", a.Warnings)
	}
	n := 0
	for _, r := range a.Rules {
		if r.Kind == "VALUE" {
			n++
		}
	}
	if n != 2 {
		t.Errorf("se esperaban 2 VALUE: %+v", a.Rules)
	}
}

func TestComaDecimal(t *testing.T) {
	if got := tokenize("IF #IMP GT 999999999999,99"); got[len(got)-1] != "999999999999.99" {
		t.Errorf("coma decimal: %q", got)
	}
	if got := tokenize("#T(1,2) := 0"); len(got) < 4 || got[2] != "1" || got[3] != "2" {
		t.Errorf("subíndices: %q", got)
	}
}

func TestCamposDelMapa(t *testing.T) {
	src := "DEFINE DATA LOCAL\n1 #CTA (N5)\n1 #NOMBRE (A20)\n1 #MSG (A60)\nEND-DEFINE\n" +
		"INPUT WITH TEXT #MSG USING MAP 'PANT01M'\nIF #CTA = 0\n  REINPUT 'CUENTA OBLIGATORIA' MARK *#CTA\nEND-IF\nEND\n"
	mapa := "* mapa\nDEFINE DATA PARAMETER\n1 #CTA (N05,0)\n1 #NOMBRE (A020)\n1  #CV-CTA (C)\nEND-DEFINE\n"
	a := Analyze("PANT01P.NSP", src, func(n string) string {
		if n == "PANT01M" {
			return mapa
		}
		return ""
	})
	if len(a.Screens) != 1 || strings.Join(a.Screens[0].Fields, ",") != "#CTA,#NOMBRE" {
		t.Fatalf("campos del mapa: %+v", a.Screens)
	}
	if len(a.Warnings) > 0 {
		t.Errorf("advertencias: %v", a.Warnings)
	}
}

func TestArrayLimiteVariable(t *testing.T) {
	src := "DEFINE DATA LOCAL\n1 #T\n  2 #CLAVES (A6/*)  /* tabla\n  2 #CANT (N3)\nEND-DEFINE\nEND\n"
	a := Analyze("ARR.NSP", src, nil)
	if len(a.Data.Warnings)+len(a.Warnings) > 0 {
		t.Errorf("(A6/*) no es un comentario: %v %v", a.Data.Warnings, a.Warnings)
	}
	if f := a.Data.Lookup("#CANT"); f == nil {
		t.Errorf("no está #CANT")
	}
}

func TestFillerX(t *testing.T) {
	src := "DEFINE DATA LOCAL\n1 #REG (A20)\n1 REDEFINE #REG\n  2 #COD (A2)\n  2 FILLER 15X\n  2 #TIPO (A3)\nEND-DEFINE\nREAD WORK FILE 1 #REG\nEND-WORK\nEND\n"
	a := Analyze("FIL.NSP", src, nil)
	if len(a.WorkFilesIn) != 1 || a.WorkFilesIn[0].Bytes != 20 {
		t.Fatalf("registro: %+v", a.WorkFilesIn)
	}
	if f := a.Data.Lookup("FILLER"); f == nil || f.Format != "A" || f.Length != 15 {
		t.Errorf("FILLER 15X: %+v", f)
	}
}

func TestFillerXParentesis(t *testing.T) {
	src := "DEFINE DATA LOCAL\n1 #REG (A10)\n1 REDEFINE #REG\n  2 #COD (A2)\n  2 FILLER (X5) /* relleno\n  2 #TIPO (A3)\nEND-DEFINE\nREAD WORK FILE 1 #REG\nEND-WORK\nEND\n"
	a := Analyze("FIL.NSP", src, nil)
	if f := a.Data.Lookup("FILLER"); f == nil || f.Format != "A" || f.Length != 5 {
		t.Errorf("FILLER (X5): %+v", f)
	}
}

func TestFillersYNombresRepetidos(t *testing.T) {
	src := "DEFINE DATA LOCAL\n1 #ENT\n  2 #COD (A2)\n  2 FILLER 3X\n  2 #IMP (N5)\n  2 FILLER 10X\n1 #SAL\n  2 #COD (A4)\nEND-DEFINE\nREAD WORK FILE 1 #ENT\nEND-WORK\nREAD WORK FILE 2 #SAL\nEND-WORK\nEND\n"
	a := Analyze("REP.NSP", src, nil)
	if len(a.WorkFilesIn) != 2 {
		t.Fatalf("work files: %+v", a.WorkFilesIn)
	}
	w1, w2 := a.WorkFilesIn[0], a.WorkFilesIn[1]
	if w1.Bytes != 20 || strings.Join(w1.Fields, ",") != "#COD,FILLER,#IMP,FILLER@2" {
		t.Errorf("registro 1: %d %v", w1.Bytes, w1.Fields)
	}
	if f := a.Data.Lookup("FILLER@2"); f == nil || f.Length != 10 {
		t.Errorf("segundo FILLER: %+v", f)
	}
	if w2.Bytes != 4 || len(w2.Fields) != 1 || w2.Fields[0] != "#SAL.#COD" {
		t.Fatalf("registro 2: %d %v", w2.Bytes, w2.Fields)
	}
	if f := a.Data.Lookup(w2.Fields[0]); f == nil || f.Length != 4 {
		t.Errorf("#SAL.#COD: %+v", f)
	}
}

func TestNegacionYLogicos(t *testing.T) {
	src := `DEFINE DATA LOCAL
1 #REG
  2 #TIPO (A1)
  2 #IMP (N5)
  2 #OK (L)
1 VCLI VIEW OF CLIENTES
  2 NUMERO
END-DEFINE
READ WORK FILE 1 #REG
  IF NOT (#TIPO = 'L' OR #TIPO = 'S')
    WRITE 'TIPO INVALIDO'
  END-IF
  IF #OK
    WRITE 'MARCADO'
  END-IF
  IF NOT #OK AND #IMP ¬ = 0
    WRITE 'SIN MARCA'
  END-IF
  FIND VCLI WITH NUMERO = #IMP
    IF NO
      WRITE 'NO EXISTE'
    END-NOREC
  END-FIND
END-WORK
END
`
	a := Analyze("NEG.NSP", src, nil)
	byLine := map[int]Rule{}
	for _, r := range a.Rules {
		byLine[r.Line] = r
	}
	r := byLine[10]
	if r.Logic != "AND" || len(r.Comparisons) != 2 || r.Comparisons[0].Op != "!=" || r.Comparisons[1].Op != "!=" {
		t.Errorf("NOT (A OR B) = no A y no B: %+v", r)
	}
	if r := byLine[13]; len(r.Comparisons) != 1 || r.Comparisons[0].Field != "#OK" || r.Comparisons[0].Value != "TRUE" {
		t.Errorf("IF #OK: %+v", r)
	}
	r = byLine[16]
	if len(r.Comparisons) != 2 || r.Comparisons[0].Value != "FALSE" || r.Comparisons[1].Op != "!=" || r.Source != "entrada" {
		t.Errorf("IF NOT #OK AND #IMP ¬= 0: %+v", r)
	}
	if r := byLine[20]; r.Kind != "NOREC" {
		t.Errorf("IF NO: %+v", r)
	}
}

func TestCopiasDeEntrada(t *testing.T) {
	src := `DEFINE DATA LOCAL
1 #REG
  2 #COD (A3)
  2 #ENT-IMP (N7.2)
1 #IMP (N9.2)
1 #ANT-COD (A3)
1 #TOT (N9.2)
END-DEFINE
READ WORK FILE 1 #REG
  IF #ANT-COD NE #COD
    WRITE 'CORTE'
  END-IF
  MOVE #COD TO #ANT-COD
  MOVE #ENT-IMP TO #IMP
  IF #IMP > 1000
    WRITE 'IMPORTE ALTO'
  END-IF
  ADD #IMP TO #TOT
  IF #TOT > 50000
    WRITE 'TOPE'
  END-IF
END-WORK
END
`
	a := Analyze("COP.NSP", src, nil)
	by := map[int]Rule{}
	for _, r := range a.Rules {
		by[r.Line] = r
	}
	if r := by[15]; r.Source != "entrada" || r.Comparisons[0].Field != "#ENT-IMP" || r.Comparisons[0].Via != "#IMP" {
		t.Errorf("copia de la entrada: %+v", r)
	}
	if r := by[10]; r.Source != "interno" && r.Comparisons[0].Field != "#ANT-COD" {
		t.Errorf("corte de control (registro anterior) no es copia: %+v", r)
	}
	if r := by[19]; r.Source != "interno" {
		t.Errorf("acumulado no es copia: %+v", r)
	}
}

func TestValueRango(t *testing.T) {
	src := "DEFINE DATA LOCAL\n1 #OPC (N2)\nEND-DEFINE\nINPUT #OPC\nDECIDE ON FIRST VALUE OF #OPC\n  VALUES 1:2\n    WRITE 'ALTA'\n  VALUES 3\n    WRITE 'BAJA'\n  NONE\n    REINPUT 'OPCION INVALIDA'\nEND-DECIDE\nEND\n"
	a := Analyze("RNG.NSP", src, nil)
	r := a.Rules[0]
	if r.Kind != "VALUE" || len(r.Comparisons) != 1 || r.Comparisons[0].Op != "THRU" || r.Comparisons[0].Value != "1" || r.Comparisons[0].Thru != "2" {
		t.Errorf("VALUES 1:2: %+v", r)
	}
}

func TestDefineDataConDobleEspacio(t *testing.T) {
	a := Analyze("X.NSP", "DEFINE  DATA LOCAL\n1 #NRO (N5)\nEND-DEFINE\nINPUT #NRO\nWRITE #NRO\nEND\n", nil)
	if f := a.Data.Lookup("#NRO"); f == nil || f.Format != "N" {
		t.Fatalf("DEFINE  DATA con dos espacios: %+v", f)
	}
}

func TestVariasDefinicionesEnUnaLinea(t *testing.T) {
	src := "DEFINE DATA LOCAL\n01 #CUENTA (B10) 01 REDEFINE #CUENTA\n  02 #CTA  (P11)  02 #SUBCTA  (N4)\n1 #TXT (A10) INIT <'1 A'>\nEND-DEFINE\nMOVE 1 TO #SUBCTA\nWRITE #CTA #SUBCTA #TXT\nEND\n"
	a := Analyze("X.NSP", src, nil)
	for name, format := range map[string]string{"#CTA": "P", "#SUBCTA": "N", "#TXT": "A"} {
		if f := a.Data.Lookup(name); f == nil || f.Format != format {
			t.Errorf("%s: %+v", name, f)
		}
	}
	if f := a.Data.Lookup("#TXT"); f == nil || !f.Init {
		t.Errorf("#TXT con INIT: %+v", f)
	}
}
