package engine

import (
	"context"
	"fmt"
	"strings"
	"testing"
)

func TestVerificarPrecondiciones(t *testing.T) {
	e := setup(t)
	importExample(t, e, "CLIM0100.NSP")
	src, checks, err := e.VerifierPlan("CLIM0100", nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"STORE", "UPDATE", "DELETE", "END TRANSACTION"} {
		if strings.Contains(src, bad) {
			t.Fatalf("el programa de verificación no puede grabar (%s):\n%s", bad, src)
		}
	}
	if !strings.Contains(src, "FIND NUMBER") || len(checks) < 2 {
		t.Fatalf("chequeos: %+v\n%s", checks, src)
	}
	v, err := e.VerifyPreconditions(context.Background(), "CLIM0100", nil, RunOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if v.Error != "" {
		t.Fatalf("verificación: %s", v.Error)
	}
	ok := map[string]bool{}
	for _, r := range v.Results {
		if r.Count == nil {
			t.Errorf("chequeo %d sin resultado", r.N)
			continue
		}
		ok[r.Check.Value+fmt.Sprint(r.Check.Exists)] = r.OK
	}
	// 12345 está en la base simulada; 99999999 no (caso de registro inexistente): ambos se cumplen.
	// 1001 (caso de límite) no está: la verificación lo detecta antes de correr.
	if !ok["12345true"] || !ok["99999999false"] {
		t.Errorf("chequeos que se cumplen: %v", ok)
	}
	if v, found := ok["1001true"]; !found || v {
		t.Errorf("falta detectar que 1001 no existe: %v", ok)
	}
	if last, _ := e.LastVerification("CLIM0100"); last == nil || len(last.Results) != len(v.Results) {
		t.Errorf("no quedó guardada la verificación")
	}
}
