package runner

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func testZowe(t *testing.T, calls *[]string) *Zowe {
	t.Helper()
	cfg := DefaultZowe()
	cfg.HLQ = "TST.NTL"
	fake := func(_ context.Context, name string, args ...string) ([]byte, error) {
		*calls = append(*calls, strings.Join(args, " "))
		switch {
		case len(args) > 2 && args[0] == "zos-jobs" && args[1] == "submit":
			return []byte(`{"data":{"jobid":"JOB01234","retcode":"CC 0004"}}`), nil
		case len(args) > 2 && args[1] == "list":
			return []byte(`{"data":[{"id":2,"ddname":"JESMSGLG"},{"id":102,"ddname":"CMPRINT"},{"id":103,"ddname":"CMPRT01"},{"id":104,"ddname":"SYSOUT"}]}`), nil
		case len(args) > 2 && args[1] == "view":
			return []byte("LINEA DE " + args[len(args)-1] + "\n"), nil
		case len(args) > 2 && args[1] == "download":
			for i, a := range args {
				if a == "--file" {
					os.WriteFile(args[i+1], []byte{0xF1}, 0o644)
				}
			}
		}
		return nil, nil
	}
	z, err := NewZowe(cfg, OnlineConfig{}, fake)
	if err != nil {
		t.Fatal(err)
	}
	return z
}

func TestZoweBatch(t *testing.T) {
	var calls []string
	z := testZowe(t, &calls)
	dir := t.TempDir()
	in, out := filepath.Join(dir, "in"), filepath.Join(dir, "out")
	os.MkdirAll(in, 0o755)
	os.MkdirAll(out, 0o755)
	wf := filepath.Join(in, "CMWKF01.bin")
	os.WriteFile(wf, []byte{0xC1}, 0o644)
	job := Job{Program: "CTAS0020", CaseID: "C01", Kind: "batch", InputDir: in, OutputDir: out,
		Inputs:  []File{{DD: "CMWKF01", Path: wf, LRECL: 26}},
		Outputs: []File{{DD: "CMWKF02", LRECL: 25}}, Reports: []int{1}}
	res, err := z.Run(context.Background(), job)
	if err != nil {
		t.Fatal(err)
	}
	if res.RC != 4 || res.JobID != "JOB01234" {
		t.Fatalf("%+v", res)
	}
	if res.Outputs["CMPRINT"] == "" || res.Outputs["CMPRT01"] == "" || res.Outputs["CMWKF02"] == "" || res.Outputs["SYSOUT"] != "" {
		t.Fatalf("salidas: %v", res.Outputs)
	}
	all := strings.Join(calls, "\n")
	for _, want := range []string{
		"zos-files create data-set-sequential TST.NTL.CTAS0020.C01.CMWKF01 --record-format FB --record-length 26",
		"zos-files upload file-to-data-set " + wf + " TST.NTL.CTAS0020.C01.CMWKF01 --binary",
		"zos-files delete data-set TST.NTL.CTAS0020.C01.CMWKF02 --for-sure",
		"zos-files download data-set TST.NTL.CTAS0020.C01.CMWKF02 --binary",
	} {
		if !strings.Contains(all, want) {
			t.Errorf("falta la llamada: %s\n%s", want, all)
		}
	}
	jcl, _ := os.ReadFile(filepath.Join(in, "JOB.jcl"))
	for _, want := range []string{"//NTLC01 JOB", "EXEC PGM=NATBATCH", "//CMWKF01  DD DISP=SHR,DSN=TST.NTL.CTAS0020.C01.CMWKF01",
		"//CMWKF02  DD DSN=TST.NTL.CTAS0020.C01.CMWKF02,DISP=(NEW,CATLG,DELETE)", "DCB=(RECFM=FB,LRECL=25)", "//CMPRT01  DD SYSOUT=*",
		"LOGON PRUEBAS\nCTAS0020\nFIN"} {
		if !strings.Contains(string(jcl), want) {
			t.Errorf("JCL sin %q:\n%s", want, jcl)
		}
	}
	for i, l := range strings.Split(string(jcl), "\n") {
		if len(l) > 72 && strings.HasPrefix(l, "//") {
			t.Errorf("línea %d de JCL pasa la columna 72: %q", i+1, l)
		}
	}
}

func TestZoweOnlineYAbend(t *testing.T) {
	z := testZowe(t, new([]string))
	job := Job{Program: "CLIM0100", CaseID: "C03"}
	jcl, err := z.JCL(job, []string{"0,DNI,C", "%KPF3"})
	if err != nil || !strings.Contains(jcl, "//CMOBJIN  DD *\n0,DNI,C\n%KPF3\n/*") {
		t.Fatalf("%v\n%s", err, jcl)
	}
	if _, err := z.JCL(job, []string{"//MAL"}); err == nil {
		t.Fatal("una línea que empieza con // rompe el JCL")
	}
	if _, err := NewZowe(DefaultZowe(), OnlineConfig{}, nil); err == nil {
		t.Fatal("con el HLQ de ejemplo debería pedir configurarlo")
	}
	if ccRe.FindStringSubmatch("CC 0008")[1] != "0008" || abendRe.FindStringSubmatch("ABEND S0C7")[1] != "S0C7" {
		t.Fatal("retcode")
	}
}

func TestNombreDeJob(t *testing.T) {
	cfg := DefaultZowe()
	cfg.HLQ = "TST.NTL"
	for _, c := range []struct{ tmpl, want string }{
		{"", "NTLC01"},
		{"MIUSR{n}", "MIUSR"},
		{"x{prog}", "XCTAS002"},
		{"{caso}{N}", "C01"},
	} {
		cfg.JobName = c.tmpl
		z, err := NewZowe(cfg, OnlineConfig{}, nil)
		if err != nil {
			t.Fatal(err)
		}
		got := z.JobName(Job{CaseID: "C01", Program: "CTAS0020"})
		if !strings.HasPrefix(got, c.want) || len(got) > 8 {
			t.Errorf("%q: %q", c.tmpl, got)
		}
	}
	cfg.JobName = "MIUSR{n}"
	z, _ := NewZowe(cfg, OnlineConfig{}, nil)
	if a, b := z.JobName(Job{CaseID: "C01"}), z.JobName(Job{CaseID: "C01"}); a == b {
		t.Errorf("{n} tiene que rotar: %s %s", a, b)
	}
}

func TestVerificarHost(t *testing.T) {
	cfg := DefaultZowe()
	if cs := CheckHost(context.Background(), cfg, OnlineConfig{}, nil, false, t.TempDir()); len(cs) != 1 || cs[0].OK {
		t.Fatalf("sin configurar: %+v", cs)
	}
	cfg.HLQ = "TST.NTL"
	var calls []string
	ex := func(_ context.Context, name string, args ...string) ([]byte, error) {
		calls = append(calls, strings.Join(args, " "))
		switch {
		case args[0] == "--version":
			return []byte("8.1.0\n"), nil
		case strings.Contains(strings.Join(args, " "), "list data-set SAG.NAT.LOAD"):
			return []byte("SAG.NAT.LOAD\n"), nil
		case args[0] == "zos-jobs":
			return []byte(`{"jobid":"JOB01234","retcode":"CC 0000"}`), nil
		}
		return []byte(""), nil
	}
	cs := CheckHost(context.Background(), cfg, OnlineConfig{}, ex, true, t.TempDir())
	for _, c := range cs {
		if !c.OK && !c.Skip {
			t.Fatalf("todo debería estar OK: %+v", cs)
		}
	}
	if !strings.Contains(strings.Join(calls, "\n"), "zos-files list data-set TST.NTL.*") {
		t.Fatalf("tiene que listar el HLQ (solo lectura): %v", calls)
	}
}
