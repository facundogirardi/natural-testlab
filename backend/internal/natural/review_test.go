package natural

import (
	"strings"
	"testing"
)

// revi0001 tiene errores a propósito: cada uno tiene que aparecer en la revisión.
const revi0001 = `* REVI0001 - Programa de prueba con errores a proposito
DEFINE DATA LOCAL
1 EMPLEADOS VIEW OF EMPLEADOS
  2 LEGAJO (N6)
  2 SUELDO (P9.2)
1 SECTORES VIEW OF SECTORES
  2 SECTOR (A4)
  2 DESCRIPCION (A30)
1 #REG
  2 #LEGAJO   (N6)
  2 #CODIGO   (A2)
  2 #CANTIDAD (N3)
  2 #INDICE   (N2)
  2 #DIVISOR  (N3)
1 #TABLA (A10/1:12)
1 #SIN-USO (A5)
1 #CONSTANTE (N3) INIT <100>
1 #NUNCA-ASIGNADA (N5)
1 #SOLO-ASIGNADA (N5)
1 #CORTO (A3)
1 #CHICO (N2)
1 #TOTAL (N3)
1 #PROMEDIO (N7.2)
END-DEFINE
READ WORK FILE 1 #REG
  IF #CODIGO = 'XYZ'
    ESCAPE TOP
  END-IF
  IF #CODIGO NE 'A' OR #CODIGO NE 'B'
    WRITE 'SIEMPRE'
  END-IF
  IF #CODIGO NE 'A' AND #CODIGO NE 'B'
    ESCAPE TOP
    MOVE 1 TO #SOLO-ASIGNADA
  END-IF
  IF #CODIGO = 'C'
    WRITE 'NUNCA'
  END-IF
  IF #CANTIDAD > 10 AND #CANTIDAD < 5
    WRITE 'CONTRADICCION'
  END-IF
  IF #CHICO > 500
    WRITE 'NO ENTRA'
  END-IF
  COMPUTE #PROMEDIO = #TOTAL / #DIVISOR
  MOVE #TABLA(#INDICE) TO #CORTO
  MOVE 'DEMASIADO LARGO' TO #CORTO
  MOVE #NUNCA-ASIGNADA TO #TOTAL
  ADD #CANTIDAD TO #CHICO
  FIND EMPLEADOS WITH LEGAJO = #LEGAJO
    MOVE #CONSTANTE TO SUELDO
    UPDATE
  END-FIND
  IF #LEGAJO = 0
    ESCAPE TOP
  END-IF
  FIND SECTORES WITH SECTOR = #CODIGO
    WRITE #CORTO #CHICO #TOTAL #PROMEDIO #NO-EXISTE
  END-FIND
  DECIDE ON FIRST VALUE OF #CODIGO
    VALUE 'A'
      IGNORE
    VALUE 'A'
      IGNORE
    NONE
      IGNORE
  END-DECIDE
END-WORK
DEFINE SUBROUTINE NADIE
  WRITE 'NADA'
END-SUBROUTINE
END
`

func hasFinding(r *Review, cat, field, text string) bool {
	for _, f := range r.Findings {
		if f.Category == cat && (field == "" || strings.Contains(f.Field, field)) && strings.Contains(f.Message, text) {
			return true
		}
	}
	return false
}

func TestReviewErroresAProposito(t *testing.T) {
	a := Analyze("REVI0001.NSP", revi0001, nil)
	r := a.Review
	if r == nil {
		t.Fatal("sin revisión")
	}
	want := []struct{ cat, field, text string }{
		{CatFormat, "#CODIGO", "'XYZ', que tiene 3 caracteres"},
		{CatContradict, "#CODIGO", "siempre se cumple"},
		{CatDead, "", "MOVE 1 TO #SOLO-ASIGNADA"},
		{CatCross, "#CODIGO", "nunca se cumple"},
		{CatContradict, "", "se contradicen"},
		{CatFormat, "#CHICO", "500, que no entra"},
		{CatRuntime, "#DIVISOR", "NAT1302"},
		{CatRuntime, "#INDICE", "NAT1316"},
		{CatTruncate, "#CORTO", "se graba cortado"},
		{CatTruncate, "#CORTO", "se corta"},
		{CatTruncate, "#TOTAL", "menos enteros"},
		{CatTruncate, "#CHICO", "acumulador"},
		{CatNoValue, "#NUNCA-ASIGNADA", "nunca se le asigna"},
		{CatWriteOnly, "#SOLO-ASIGNADA", "nunca se lee"},
		{CatUnused, "#SIN-USO", "no se usa"},
		{CatUnused, "DESCRIPCION", "no se usa"},
		{CatOrder, "#LEGAJO", "antes de validarse"},
		{CatAdabas, "", "no hace END TRANSACTION"},
		{CatAdabas, "", "sin END TRANSACTION en el loop"},
		{CatCross, "#CODIGO", "se repite"},
		{CatSubroutine, "NADIE", "nadie la llama"},
		{CatNoValue, "#NO-EXISTE", "no está definida"},
	}
	for _, w := range want {
		if !hasFinding(r, w.cat, w.field, w.text) {
			t.Errorf("falta el hallazgo [%s] %s: %q", w.cat, w.field, w.text)
		}
	}
	if t.Failed() {
		for _, f := range r.Findings {
			t.Logf("%-5s %-28s L%-3d %-16s %s", f.Severity, f.Category, f.Line, f.Field, f.Message)
		}
	}
	// lo que está bien no se marca
	for _, f := range r.Findings {
		if f.Field == "#CONSTANTE" || f.Field == "SUELDO" || f.Field == "EMPLEADOS.SUELDO" {
			t.Errorf("hallazgo de más: %+v", f)
		}
	}
	if r.Counts[SevHigh] == 0 || !strings.Contains(r.Summary, "REVI0001 es un programa batch") {
		t.Fatalf("resumen: %q %v", r.Summary, r.Counts)
	}
}

func TestReviewEjemplos(t *testing.T) {
	a := loadExample(t, "CTAS0020.NSP")
	r := a.Review
	if !hasFinding(r, CatCross, "#TIPO", "la rama NONE") {
		t.Errorf("CTAS0020: falta el NONE inalcanzable: %+v", r.Findings)
	}
	if !hasFinding(r, CatUnused, "#FECHA", "no lo usa") {
		t.Errorf("CTAS0020: falta #FECHA sin uso: %+v", r.Findings)
	}
	if !strings.Contains(r.Summary, "Aplica los movimientos del día") || !strings.Contains(r.Summary, "la subrutina interna RECHAZAR") {
		t.Errorf("CTAS0020: resumen %q", r.Summary)
	}
	var sub *Relation
	for i := range r.Relations {
		if r.Relations[i].Kind == RelSubInt {
			sub = &r.Relations[i]
		}
	}
	if sub == nil || sub.Name != "RECHAZAR" || len(sub.Lines) != 3 || sub.Note != "" {
		t.Errorf("CTAS0020: relación con la subrutina: %+v", sub)
	}
	for _, f := range r.Findings {
		if f.Category == CatNoValue || f.Category == CatWriteOnly || f.Category == CatDead {
			t.Errorf("CTAS0020: falso positivo %+v", f)
		}
	}

	a = loadExample(t, "CLIM0100.NSP")
	if !hasFinding(a.Review, CatCross, "#TIPO-DOC", "no se usa") {
		t.Errorf("CLIM0100: %+v", a.Review.Findings)
	}
	if !strings.Contains(a.Review.Summary, "CLIENTES (busca por NRO-CLIENTE y actualiza)") {
		t.Errorf("CLIM0100: resumen %q", a.Review.Summary)
	}

	a = loadExample(t, "CTAS0010.NSP")
	if len(a.Review.Findings) != 0 {
		t.Errorf("CTAS0010 no tiene problemas: %+v", a.Review.Findings)
	}
}

func TestReviewInitYConst(t *testing.T) {
	src := "DEFINE DATA LOCAL\n1 #A (N3) INIT <5>\n1 #B (A3)\n  CONST <'XYZ'>\n1 #C (N3)\nEND-DEFINE\n#C := #A + 1\nWRITE #B #C\nEND\n"
	a := Analyze("X.NSP", src, nil)
	if !a.Data.Lookup("#A").Init || !a.Data.Lookup("#B").Init || a.Data.Lookup("#C").Init {
		t.Fatalf("INIT/CONST: %+v", a.Data.Roots)
	}
	if len(a.Review.Findings) != 0 {
		t.Fatalf("no debería haber hallazgos: %+v", a.Review.Findings)
	}
}

// El comentario al final de la línea del DEFINE DATA describe el campo (va al documento funcional).
func TestComentarioDeCampos(t *testing.T) {
	src := "DEFINE DATA LOCAL\n1 #CTA (A10) /* numero de cuenta\n1 #TAB (A6/*) /* tabla dinamica */\n1 #X (N3)\nEND-DEFINE\nWRITE #CTA #TAB #X\nEND\n"
	a := Analyze("X.NSP", src, nil)
	if got := a.Data.Lookup("#CTA").Comment; got != "numero de cuenta" {
		t.Fatalf("comentario de #CTA: %q", got)
	}
	if got := a.Data.Lookup("#TAB"); got.Comment != "tabla dinamica" || got.Format != "A" {
		t.Fatalf("#TAB: %+v", got)
	}
	if got := a.Data.Lookup("#X").Comment; got != "" {
		t.Fatalf("#X sin comentario: %q", got)
	}
}

// Patrones de fuentes reales que daban falsos positivos.
func TestReviewSinFalsosPositivos(t *testing.T) {
	src := `DEFINE DATA LOCAL
1 CUENTAS VIEW OF CUENTAS
  2 NIVEL (N2)
  2 SALDO (P9.2)
01#FECHA (D)
1 #OP (N1)
1 #A (A9)
1 #T (A1/1:5)
1 #I (N1)
1 #J (N1)
1 #N (N3)
END-DEFINE
INPUT #OP #A #N
IF #OP NE 1 AND #OP NE 2 AND #OP NE 3
  REINPUT 'OPCION'
END-IF
DECIDE ON FIRST VALUE OF #OP
  VALUE 1
    IGNORE
  VALUE 2
    IGNORE
  ANY VALUE
    IF #OP = 1 WRITE 'UNO' END-IF
  NONE
    IGNORE
END-DECIDE
IF NIVEL = 30 OR NIVEL = 20
  READ CUENTAS BY NIVEL
    IF NIVEL = 40
      WRITE SALDO
    END-IF
  END-READ
END-IF
IF #N NE 900 AND (SUBSTR(#A,4,1) = '5' OR = '6')
  WRITE 'X'
END-IF
IF #T(#I) NE ' ' AND #T(#J) = ' '
  WRITE 'TABLA'
END-IF
MOVE 400000000 TO #A RESET #OP
MOVE *DATX TO #FECHA
WRITE #FECHA #I #J
END
`
	a := Analyze("FP.NSP", src, nil)
	for _, f := range a.Review.Findings {
		switch f.Category {
		case CatCross, CatContradict, CatFormat, CatTruncate:
			t.Errorf("falso positivo: %+v", f)
		case CatNoValue:
			if strings.Contains(f.Message, "no está definida") {
				t.Errorf("falso positivo: %+v", f)
			}
		}
	}
	if a.Data.Lookup("#FECHA") == nil {
		t.Fatal("01#FECHA sin blanco no se reconoció")
	}
	// la comparación con SUBSTR no se atribuye a #N
	for _, r := range a.Rules {
		for _, c := range r.Comparisons {
			if c.Field == "#N" && (c.Value == "'5'" || c.Value == "'6'") {
				t.Errorf("SUBSTR atribuido a #N: %+v", r)
			}
		}
	}
	// el IF dentro de ANY VALUE no está "dentro" de VALUE 2
	if r := findRule(a, "#OP = 1"); r == nil || r.Parent != "" {
		t.Errorf("ANY VALUE: %+v", r)
	}
}

func TestComentarioSinEncabezadoDeExportacion(t *testing.T) {
	src := "* >Natural Source Header 000000\n* :Mode S\n* :CP\n* :LineIncrement 10\n* <Natural Source Header\n* LISTADO DE MOVIMIENTOS DEL DIA\nDEFINE DATA LOCAL\n1 #A (A1)\nEND-DEFINE\nEND\n"
	got := headerComment(src)
	if len(got) != 1 || got[0] != "LISTADO DE MOVIMIENTOS DEL DIA" {
		t.Fatalf("comentario: %q", got)
	}
}
