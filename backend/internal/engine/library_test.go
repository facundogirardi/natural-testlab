package engine

import (
	"os"
	"path/filepath"
	"testing"
)

const testDDM = `DB: 000 FILE: 045  - CLIENTES                         DEFAULT SEQUENCE:
T L DB Name                              F Leng  S D Remark
- - -- --------------------------------  - ----  - - ------------------------
  1 AA NRO-CLIENTE                       N  8.0  N D NUMERO DE CLIENTE
  1 AB NOMBRE                            A   40  N
  1 AC TIPO-DOC                          A    4  N
  1 AD NRO-DOC                           N 11.0  N
  1 AE ESTADO                            A    1  N
  1 AF LIMITE-CRED                       P 11.2  N
`

const testJCL = `//CTASJOB  JOB CLASS=A
//PASO10   EXEC PGM=NATBATCH
//CMWKF01  DD DSN=CTAS.MOVIM.DIA,DISP=SHR
//CMSYNIN  DD *
LOGON CTAS
CTAS0020
FIN
/*
`

const testMenu = `* MENU0001 - Menú de clientes
DEFINE DATA LOCAL
1 #OPC (A1)
END-DEFINE
INPUT #OPC
IF #OPC = 'C'
  FETCH 'CLIM0100'
END-IF
END
`

func TestBiblioteca(t *testing.T) {
	e, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	read := func(n string) []byte {
		b, err := os.ReadFile(filepath.Join("../../../ejemplos/fuentes", n))
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	res, err := e.ImportLibrary(map[string][]byte{
		"APP/Programs/CTAS0020.NSP":         read("CTAS0020.NSP"),
		"APP/Programs/CLIM0100.NSP":         read("CLIM0100.NSP"),
		"APP/Programs/MENU0001.NSP":         []byte(testMenu),
		"APP/Local Data Areas/CTAS020L.NSL": read("CTAS020L.NSL"),
		"SYSTEM/DDMs/CLIENTES.NSD":          []byte(testDDM),
		"APP/JCL/CTASJOB.jcl":               []byte(testJCL),
		"APP/notas.txt":                     []byte("x"),
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Programs) != 3 || res.Objects != 2 || res.JCL != 1 || res.Ignored != 1 || res.Errors != nil {
		t.Fatalf("resultado: %+v", res)
	}
	p, err := e.Load("CTAS0020")
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Analysis.Data.Missing) != 0 {
		t.Fatalf("la LDA tiene que salir de la biblioteca: %v", p.Analysis.Data.Missing)
	}
	c, _ := e.Load("CLIM0100")
	if d := c.Analysis.DDMs["CLIENTES"]; d == nil || d.File != 45 {
		t.Fatalf("DDM desde la biblioteca: %+v", c.Analysis.DDMs)
	}
	if jobs := e.Jobs("CTAS0020"); len(jobs) != 1 || jobs[0].Job != "CTASJOB" || jobs[0].WorkFile(1) != "CTAS.MOVIM.DIA" {
		t.Fatalf("jobs: %+v", jobs)
	}
	u, err := e.Usages("CLIM0100")
	if err != nil || len(u.CalledBy) != 1 || u.CalledBy[0].Program != "MENU0001" {
		t.Fatalf("usos de CLIM0100: %+v %v", u, err)
	}
	hits, _ := e.Search("nro-cliente")
	if len(hits) != 1 || hits[0].Program != "CLIM0100" || hits[0].How != "busca por el campo" {
		t.Fatalf("búsqueda por campo: %+v", hits)
	}
	if hits, _ := e.Search("45"); len(hits) != 1 || hits[0].How != "archivo Adabas" {
		t.Fatalf("búsqueda por número de file: %+v", hits)
	}
	s, err := e.System()
	if err != nil || s.Programs != 3 || s.WithJobs != 1 || len(s.Files) != 1 || len(s.Files[0].Writers) != 1 {
		t.Fatalf("sistema: %+v %v", s, err)
	}

	// descartar un hallazgo: no se cuenta y se puede restaurar
	f := p.Analysis.Review.Findings[0]
	before := p.Analysis.Review.Counts[f.Severity]
	p2, err := e.DismissFinding("CTAS0020", f.Key, "Ana", "es así a propósito")
	if err != nil {
		t.Fatal(err)
	}
	if d := p2.Analysis.Review.Findings[0].Dismissed; d == nil || d.By != "Ana" || p2.Analysis.Review.Counts[f.Severity] != before-1 {
		t.Fatalf("descarte: %+v %v", d, p2.Analysis.Review.Counts)
	}
	p3, _ := e.DismissFinding("CTAS0020", f.Key, "", "")
	if p3.Analysis.Review.Findings[0].Dismissed != nil || p3.Analysis.Review.Counts[f.Severity] != before {
		t.Fatal("restaurar el hallazgo")
	}
	if _, err := e.DismissFinding("CTAS0020", "../x", "Ana", ""); err == nil {
		t.Fatal("clave inválida")
	}
}

// Dos aplicaciones con una LDA del mismo nombre y distinto contenido: cada programa usa la de su
// aplicación, como Natural con su biblioteca.
func TestAreasPorAplicacion(t *testing.T) {
	e, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	prog := func(field string) []byte {
		return []byte("DEFINE DATA LOCAL USING COMUNL\nEND-DEFINE\nINPUT " + field + "\nWRITE " + field + "\nEND\n")
	}
	if _, err := e.ImportLibrary(map[string][]byte{
		"AAA/Programs/PROGA.NSP":          prog("#CAMPO-A"),
		"AAA/Local Data Areas/COMUNL.NSL": []byte("DEFINE DATA LOCAL\n1 #CAMPO-A (A3)\nEND-DEFINE\n"),
		"BBB/Programs/PROGB.NSP":          prog("#CAMPO-B"),
		"BBB/Local Data Areas/COMUNL.NSL": []byte("DEFINE DATA LOCAL\n1 #CAMPO-B (N5)\nEND-DEFINE\n"),
	}); err != nil {
		t.Fatal(err)
	}
	for prog, want := range map[string]string{"PROGA": "#CAMPO-A", "PROGB": "#CAMPO-B"} {
		p, err := e.Load(prog)
		if err != nil {
			t.Fatal(err)
		}
		if f := p.Analysis.Data.Lookup(want); f == nil || f.Name == "" {
			t.Fatalf("%s: %s tiene que salir de la LDA de su aplicación", prog, want)
		}
		if p.App == "" {
			t.Fatalf("%s: falta la aplicación", prog)
		}
	}
	if got := AppOf("CTP/Local Data Areas/X.NSL"); got != "CTP" {
		t.Fatalf("AppOf: %q", got)
	}
}
