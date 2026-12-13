package runner

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestZoweRSE(t *testing.T) {
	cfg := DefaultZowe()
	cfg.HLQ, cfg.API = "TST.NTL", "rse"
	cfg.Commands = map[string][]string{"crear": {"rse", "create", "ps", "{ds}", "--lrecl", "{lrecl}"}}
	var calls []string
	fake := func(_ context.Context, name string, args ...string) ([]byte, error) {
		calls = append(calls, strings.Join(args, " "))
		switch {
		case args[1] == "submit":
			// la respuesta del plugin RSE viene envuelta y con otros nombres
			return []byte(`{"success":true,"data":{"apiResponse":{"jobId":"JOB04321","retCode":"CC 0000"}}}`), nil
		case args[1] == "list":
			return []byte(`{"data":{"apiResponse":{"items":[{"id":3,"ddName":"JESMSGLG"},{"id":101,"ddName":"CMPRINT"}]}}}`), nil
		case args[1] == "view":
			return []byte("SALIDA " + args[len(args)-1]), nil
		case args[1] == "download":
			for i, a := range args {
				if a == "--file" {
					_ = os.WriteFile(args[i+1], []byte{0xF1}, 0o644)
				}
			}
		}
		return nil, nil
	}
	z, err := NewZowe(cfg, OnlineConfig{}, fake)
	if err != nil {
		t.Fatal(err)
	}
	if z.Name() != "mainframe (Zowe RSE)" {
		t.Errorf("nombre: %s", z.Name())
	}
	dir := t.TempDir()
	in := filepath.Join(dir, "CMWKF01.bin")
	_ = os.WriteFile(in, []byte{0xF1, 0xF2}, 0o644)
	job := Job{Program: "PROG", CaseID: "C01", Kind: "batch", InputDir: dir, OutputDir: dir,
		Inputs:  []File{{DD: "CMWKF01", Path: in, LRECL: 2}},
		Outputs: []File{{DD: "CMWKF02", LRECL: 10}}}
	res, err := z.Run(context.Background(), job)
	if err != nil {
		t.Fatal(err)
	}
	if res.JobID != "JOB04321" || res.RC != 0 || res.Abend != "" {
		t.Fatalf("resultado: %+v", res)
	}
	if res.Outputs["CMPRINT"] == "" || res.Outputs["CMWKF02"] == "" {
		t.Fatalf("salidas: %v", res.Outputs)
	}
	all := strings.Join(calls, "\n")
	for _, want := range []string{"rse create ps TST.NTL.PROG.C01.CMWKF01 --lrecl 2", "rse upload file-to-data-set", "rse submit local-file", "rse view spool-file-by-id JOB04321 101"} {
		if !strings.Contains(all, want) {
			t.Errorf("falta %q en:\n%s", want, all)
		}
	}
	if strings.Contains(all, "zos-") {
		t.Error("con api rse no se usan comandos de z/OSMF")
	}
}

func TestParseSubmitTexto(t *testing.T) {
	id, rc := parseSubmit([]byte("Submitted job JOB00077 ... completed, return code CC 0008"))
	if id != "JOB00077" || rc != "CC 0008" {
		t.Fatalf("%q %q", id, rc)
	}
}
