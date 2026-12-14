package engine

import (
	"os"
	"path/filepath"
	"testing"
)

func TestExplorar(t *testing.T) {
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
	if _, err := e.ImportLibrary(map[string][]byte{
		"APP/Programs/CTAS0020.NSP":         read("CTAS0020.NSP"),
		"APP/Programs/CLIM0100.NSP":         read("CLIM0100.NSP"),
		"APP/Programs/MENU0001.NSP":         []byte(testMenu),
		"APP/Local Data Areas/CTAS020L.NSL": read("CTAS020L.NSL"),
		"SYSTEM/DDMs/CLIENTES.NSD":          []byte(testDDM),
		"APP/JCL/CTASJOB.jcl":               []byte(testJCL),
	}); err != nil {
		t.Fatal(err)
	}

	g, err := e.CallTree("CLIM0100", 2, 3, true)
	if err != nil {
		t.Fatal(err)
	}
	kinds := map[string]string{}
	for _, n := range g.Nodes {
		kinds[n.ID] = n.Kind
	}
	if kinds["MENU0001"] == "" || kinds["adabas:CLIENTES"] != "adabas" {
		t.Fatalf("árbol: %+v", g.Nodes)
	}
	if g2, _ := e.CallTree("CTAS0020", 1, 1, false); g2 == nil || !hasNode(g2, "job:CTASJOB") {
		t.Fatalf("el job tiene que aparecer en el árbol: %+v", g2)
	}

	tr, err := e.TraceField("CLIM0100", "NRO-CLIENTE")
	if err != nil {
		t.Fatal(err)
	}
	if tr.DDM != "CLIENTES" || len(tr.Uses) == 0 || tr.Flow == nil {
		t.Fatalf("rastreo: %+v", tr)
	}

	res, err := e.GlobalSearch("clim")
	if err != nil || len(res.Programs) != 1 || res.Programs[0].Program != "CLIM0100" {
		t.Fatalf("búsqueda global: %+v %v", res, err)
	}
	if res, _ := e.GlobalSearch("MOVIM"); len(res.Datasets) != 1 {
		t.Fatalf("búsqueda de dataset: %+v", res)
	}
	j, err := e.Job("CTASJOB")
	if err != nil || len(j.Steps) != 1 || !hasNode(j.Flow, "ds:CTAS.MOVIM.DIA") {
		t.Fatalf("job: %+v %v", j, err)
	}
	ds, err := e.Dataset("CTAS.MOVIM.DIA")
	if err != nil || len(ds.Readers)+len(ds.Writers) != 1 {
		t.Fatalf("dataset: %+v %v", ds, err)
	}
}

func hasNode(g *Graph, id string) bool {
	for _, n := range g.Nodes {
		if n.ID == id {
			return true
		}
	}
	return false
}
