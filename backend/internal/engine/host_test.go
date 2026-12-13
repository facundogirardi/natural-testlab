package engine

import (
	"context"
	"errors"
	"strings"
	"testing"

	"natural-testlab/internal/runner"
)

func TestHostConfirmacionYCorte(t *testing.T) {
	e := setup(t)
	importExample(t, e, "CTAS0020.NSP", "CTAS020L.NSL")
	cfg := runner.DefaultZowe()
	cfg.HLQ, cfg.API = "TST.NTL", "rse"
	calls := 0
	fail := func(_ context.Context, _ string, args ...string) ([]byte, error) {
		calls++
		if args[1] == "create" {
			return nil, errors.New("403 Forbidden")
		}
		return nil, nil
	}
	z, err := runner.NewZowe(cfg, runner.OnlineConfig{}, fail)
	if err != nil {
		t.Fatal(err)
	}
	e.Runner = z

	if _, err := e.RunCases(context.Background(), "CTAS0020", nil); err == nil || !strings.Contains(err.Error(), "confirmá") {
		t.Fatalf("sin confirmar no tiene que tocar el host: %v", err)
	}
	if calls != 0 {
		t.Fatalf("se llamó al host %d veces sin confirmar", calls)
	}
	run, err := e.RunCasesWith(context.Background(), "CTAS0020", nil, RunOptions{HostConfirmed: true})
	if err != nil {
		t.Fatal(err)
	}
	var errs, skipped int
	for _, r := range run.Results {
		switch r.Status {
		case Error:
			errs++
		case Skipped:
			skipped++
		}
	}
	// el caso vacío no sube archivos (falla en el submit vacío o pasa); lo importante: tras el
	// primer error de comunicación, el resto no se ejecuta
	if errs != 1 || skipped < len(run.Results)-2 {
		t.Fatalf("errores %d, omitidos %d de %d", errs, skipped, len(run.Results))
	}
}
