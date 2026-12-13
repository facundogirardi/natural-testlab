package casegen

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"natural-testlab/internal/natural"
)

func analyze(t *testing.T, name string) *natural.Analysis {
	t.Helper()
	dir := "../../../ejemplos/fuentes"
	src, err := os.ReadFile(filepath.Join(dir, name))
	if err != nil {
		t.Fatal(err)
	}
	return natural.Analyze(name, string(src), func(area string) string {
		b, _ := os.ReadFile(filepath.Join(dir, area+".NSL"))
		return string(b)
	})
}

func byTitle(cases []Case, s string) *Case {
	for i := range cases {
		if strings.Contains(cases[i].Title, s) {
			return &cases[i]
		}
	}
	return nil
}

func TestCasosBatch(t *testing.T) {
	cases := Generate(analyze(t, "CTAS0020.NSP"))
	for _, c := range cases {
		t.Logf("%s [%s] %s", c.ID, c.Kind, c.Title)
	}
	nom := byTitle(cases, "camino normal")
	if nom == nil {
		t.Fatal("falta el caso nominal")
	}
	rec := nom.WorkFiles[1][0]
	if rec["#CUENTA"] == "" || (rec["#TIPO"] != "D" && rec["#TIPO"] != "C") || rec["#IMPORTE"] == "0" {
		t.Fatalf("el nominal no es válido: %v", rec)
	}
	if len(nom.Expect.NotTexts) < 3 {
		t.Fatalf("el nominal debería excluir los mensajes de rechazo: %v", nom.Expect.NotTexts)
	}

	tipo := byTitle(cases, "#TIPO = ")
	if tipo == nil || tipo.WorkFiles[1][0]["#TIPO"] == "D" || tipo.WorkFiles[1][0]["#TIPO"] == "C" {
		t.Fatalf("caso de tipo inválido: %+v", tipo)
	}
	if strings.Join(tipo.Expect.Texts, "") != "TIPO DE MOVIMIENTO INVALIDO" || tipo.Expect.MinRecords[3] != 1 {
		t.Fatalf("esperado del tipo inválido: %+v", tipo.Expect)
	}

	lim := byTitle(cases, "Límite de la regla")
	if lim == nil {
		t.Fatal("faltan casos límite")
	}
	var importeLim, autorizLim bool
	for _, c := range cases {
		if c.Kind == "limite" && c.WorkFiles[1][0]["#IMPORTE"] == "0.01" {
			importeLim = true
		}
		if c.Kind == "limite" && c.WorkFiles[1][0]["#IMPORTE"] == "1000000" {
			autorizLim = true
		}
	}
	if !importeLim || !autorizLim {
		t.Fatalf("límites de importe: 0.01=%v 1000000=%v", importeLim, autorizLim)
	}
	if aut := byTitle(cases, "#IMPORTE = 1000000.01"); aut == nil || strings.Join(aut.Expect.Texts, "") != "REQUIERE AUTORIZACION" {
		t.Fatalf("importe alto: %+v", aut)
	}
	if byTitle(cases, "vacío") == nil || byTitle(cases, "Lote completo") == nil || byTitle(cases, "todos los registros rechazados") == nil {
		t.Fatal("faltan los casos de archivo vacío / lote")
	}
}

func TestCasosOnline(t *testing.T) {
	cases := Generate(analyze(t, "CLIM0100.NSP"))
	for _, c := range cases {
		t.Logf("%s [%s] %s %v", c.ID, c.Kind, c.Title, c.Expect.Texts)
	}
	nom := byTitle(cases, "camino normal")
	if nom == nil || len(nom.Screens) != 2 || nom.Screens[1][KeyField] != "PF3" {
		t.Fatalf("nominal: %+v", nom)
	}
	s := nom.Screens[0]
	if s["#NRO-CLIENTE"] == "0" || s["#OPCION"] != "C" {
		t.Fatalf("pantalla nominal: %v", s)
	}
	if byTitle(cases, "Salir con PF3") == nil {
		t.Fatal("falta el caso de PF3")
	}
	cero := byTitle(cases, "#NRO-CLIENTE = 0")
	if cero == nil || strings.Join(cero.Expect.Texts, "") != "INGRESE EL NUMERO DE CLIENTE" {
		t.Fatalf("cliente 0: %+v", cero)
	}
	op := byTitle(cases, "Validación R")
	if op == nil {
		t.Fatal("faltan validaciones")
	}
	var opcion *Case
	for i := range cases {
		if strings.Contains(strings.Join(cases[i].Expect.Texts, ""), "OPCION INVALIDA") {
			opcion = &cases[i]
		}
	}
	if opcion == nil || opcion.Screens[0]["#OPCION"] == "C" || opcion.Screens[0]["#OPCION"] == "B" {
		t.Fatalf("opción inválida: %+v", opcion)
	}
	norec := byTitle(cases, "Registro inexistente en CLIENTES")
	if norec == nil || norec.Screens[0]["#NRO-CLIENTE"] != "99999999" || len(norec.Preconditions) != 1 {
		t.Fatalf("norec: %+v", norec)
	}
	baja := byTitle(cases, "ESTADO = 'B'")
	if baja == nil || baja.Pending == "" {
		t.Fatalf("dato de Adabas: %+v", baja)
	}
}
