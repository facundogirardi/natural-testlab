package natural

import (
	"strings"
	"testing"
)

const ddmClientes = `DB: 000 FILE: 045  - CLIENTES                         DEFAULT SEQUENCE:
TYPE: ADABAS
T L DB Name                              F Leng  S D Remark
- - -- --------------------------------  - ----  - - ------------------------
*      MAESTRO DE CLIENTES
  1 AA NRO-CLIENTE                       N  8.0  N D NUMERO DE CLIENTE
  1 AB NOMBRE                            A   40  N   APELLIDO Y NOMBRE
  1 AC ESTADO                            A    1  N   A=ACTIVO B=BAJA
       HD=EST
  1 AD LIMITE-CRED                       P 11.2  N
`

func TestParseDDM(t *testing.T) {
	d := ParseDDM("CLIENTES", ddmClientes)
	if d.File != 45 || len(d.Fields) != 4 {
		t.Fatalf("DDM: %+v", d)
	}
	f, ok := d.Field("AA")
	if !ok || f.Name != "NRO-CLIENTE" || f.Format != "N" || f.Length != 8 || !f.IsKey() || f.Remark != "NUMERO DE CLIENTE" {
		t.Fatalf("NRO-CLIENTE: %+v", f)
	}
	if f, _ := d.Field("LIMITE-CRED"); f.Format != "P" || f.Length != 11 || f.Decimals != 2 || f.IsKey() {
		t.Fatalf("LIMITE-CRED: %+v", f)
	}
}

func TestDDMEnElAnalisis(t *testing.T) {
	src := `DEFINE DATA LOCAL
1 CLI VIEW OF CLIENTES
  2 NRO-CLIENTE
  2 NOMBRE (A30)
  2 ESTADO (A1)
1 #NRO (N8)
END-DEFINE
INPUT #NRO
FIND CLI WITH NRO-CLIENTE = #NRO
  WRITE NOMBRE ESTADO
END-FIND
FIND CLI WITH ESTADO = 'B'
  WRITE NOMBRE
END-FIND
END
`
	load := func(n string) string {
		if n == "DDM:CLIENTES" {
			return ddmClientes
		}
		return ""
	}
	a := Analyze("X.NSP", src, load)
	if f := a.Data.Lookup("NRO-CLIENTE"); f.Format != "N" || f.Length != 8 {
		t.Fatalf("el formato tiene que salir del DDM: %+v", f)
	}
	if d := a.DDMs["CLIENTES"]; d == nil || d.File != 45 {
		t.Fatalf("DDMs: %+v", a.DDMs)
	}
	var notKey, format bool
	for _, f := range a.Review.Findings {
		if f.Key == "" {
			t.Fatalf("hallazgo sin clave: %+v", f)
		}
		notKey = notKey || f.Field == "ESTADO" && strings.Contains(f.Message, "no es descriptor")
		format = format || f.Field == "NOMBRE" && strings.Contains(f.Message, "A30") && strings.Contains(f.Message, "A40")
	}
	if !notKey || !format {
		t.Fatalf("faltan hallazgos del DDM (descriptor %v, formato %v): %+v", notKey, format, a.Review.Findings)
	}
	// sin el DDM: aviso, sin hallazgos de descriptor
	b := Analyze("X.NSP", src, nil)
	if !strings.Contains(strings.Join(b.Warnings, " "), "DDM CLIENTES") {
		t.Fatalf("falta el aviso del DDM: %v", b.Warnings)
	}
}

func TestClaveDeHallazgoEstable(t *testing.T) {
	f := Finding{Category: CatRuntime, Field: "#X", Message: "Divide por #X (línea 10)"}
	g := f
	g.Message = "Divide por #X (línea 250)"
	if FindingKey(f) != FindingKey(g) || FindingKey(f) == FindingKey(Finding{Category: CatRuntime, Field: "#Y", Message: f.Message}) {
		t.Fatal("la clave tiene que ignorar los números y distinguir el campo")
	}
}

func TestCampoCalificadoConLaVista(t *testing.T) {
	d := ParseDDM("CLIENTES", ddmClientes)
	for _, n := range []string{"CLI.NRO-CLIENTE", "NRO-CLIENTE(1)", "CLI.ESTADO"} {
		if _, ok := d.Field(n); !ok {
			t.Errorf("%s tiene que encontrarse en el DDM", n)
		}
	}
}
