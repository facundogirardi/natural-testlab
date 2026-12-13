package engine

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPreparar(t *testing.T) {
	e := setup(t)
	p := importExample(t, e, "CTAS0020.NSP", "CTAS020L.NSL")
	e.Cfg.Zowe.JobCard = []string{"//{job} JOB (ACCT),'NTL',CLASS=A"}
	e.Cfg.Zowe.Library, e.Cfg.Zowe.NatBatch = "PRUEBAS", "NATBATCH"
	dir := t.TempDir()
	id := p.Cases[1].ID
	prep, err := e.Prepare("CTAS0020", dir, []string{id}, "MIHLQ.NTL")
	if err != nil {
		t.Fatal(err)
	}
	if len(prep) != 1 || prep[0].CaseID != id {
		t.Fatalf("casos preparados: %+v", prep)
	}
	jcl, err := os.ReadFile(filepath.Join(dir, id, "entradas", "JOB.jcl"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"PGM=NATBATCH", "DSN=MIHLQ.NTL.CTAS0020." + id + ".CMWKF01", "LOGON PRUEBAS", "CTAS0020"} {
		if !strings.Contains(string(jcl), want) {
			t.Errorf("el JCL no tiene %q:\n%s", want, jcl)
		}
	}
	bin, err := os.ReadFile(filepath.Join(dir, id, "entradas", "CMWKF01.bin"))
	if err != nil || len(bin) == 0 || strings.ContainsRune(string(bin), '\n') {
		t.Fatalf("la entrada debería estar en EBCDIC sin fin de línea (err %v, %d bytes)", err, len(bin))
	}
}
