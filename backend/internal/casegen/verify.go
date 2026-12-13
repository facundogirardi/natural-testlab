package casegen

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// DBCheck es una precondición de Adabas verificable: en DDM, cuántos registros hay con
// Descriptor = Value. Exists dice si el caso necesita que exista (true) o que no exista (false).
type DBCheck struct {
	DDM        string `json:"ddm"`
	Descriptor string `json:"descriptor"`
	Value      string `json:"valor"`
	Alpha      bool   `json:"alfanumerico,omitempty"` // el valor va entre comillas
	Exists     bool   `json:"debe_existir"`
}

func (c DBCheck) String() string {
	op := "debe existir"
	if !c.Exists {
		op = "NO debe existir"
	}
	return fmt.Sprintf("%s %s = %s (%s)", c.DDM, c.Descriptor, c.Value, op)
}

// VerifyWorkFile es el work file donde el programa de verificación deja un registro por chequeo:
// número de chequeo (N4) y cantidad de registros encontrados (N10).
const VerifyWorkFile = 1

var nameRe = regexp.MustCompile(`^[A-Z#@$][A-Z0-9#@$_-]*$`)

// VerifierSource genera un programa Natural de solo lectura que cuenta, con FIND NUMBER, los
// registros de cada chequeo. No tiene STORE/UPDATE/DELETE ni END TRANSACTION: no toca la base.
func VerifierSource(name string, checks []DBCheck) (string, error) {
	if len(checks) == 0 {
		return "", fmt.Errorf("no hay precondiciones de Adabas para verificar")
	}
	if len(checks) > 9999 {
		return "", fmt.Errorf("demasiados chequeos (%d)", len(checks))
	}
	views := map[string]string{} // DDM → vista
	descs := map[string][]string{}
	var order []string
	for _, c := range checks {
		ddm, d := strings.ToUpper(c.DDM), strings.ToUpper(c.Descriptor)
		if !nameRe.MatchString(ddm) || !nameRe.MatchString(d) {
			return "", fmt.Errorf("nombre inválido en el chequeo %s", c)
		}
		if _, ok := views[ddm]; !ok {
			views[ddm] = fmt.Sprintf("V%02d", len(views)+1)
			order = append(order, ddm)
		}
		if !contains(descs[ddm], d) {
			descs[ddm] = append(descs[ddm], d)
		}
	}
	var b strings.Builder
	fmt.Fprintf(&b, "* %s: verificación de precondiciones de Adabas (natural-testlab)\n", name)
	b.WriteString("* SOLO LECTURA: cuenta registros con FIND NUMBER. No graba en Adabas.\n")
	fmt.Fprintf(&b, "* Salida: work file %d, un registro por chequeo: nro (N4) + cantidad (N10).\n", VerifyWorkFile)
	b.WriteString("DEFINE DATA LOCAL\n")
	for _, ddm := range order {
		fmt.Fprintf(&b, "1 %s VIEW OF %s\n", views[ddm], ddm)
		for _, d := range descs[ddm] {
			fmt.Fprintf(&b, "  2 %s\n", d)
		}
	}
	b.WriteString("1 #NTL-REG\n  2 #NTL-CHK (N4)\n  2 #NTL-CANT (N10)\nEND-DEFINE\n*\n")
	for i, c := range checks {
		ddm := strings.ToUpper(c.DDM)
		fmt.Fprintf(&b, "* %d: %s\n", i+1, c)
		fmt.Fprintf(&b, "F%d. FIND NUMBER %s WITH %s = %s\n", i+1, views[ddm], strings.ToUpper(c.Descriptor), literal(c))
		fmt.Fprintf(&b, "#NTL-CHK := %d\n#NTL-CANT := *NUMBER(F%d.)\nWRITE WORK FILE %d #NTL-REG\n", i+1, i+1, VerifyWorkFile)
	}
	b.WriteString("END\n")
	return b.String(), nil
}

func literal(c DBCheck) string {
	if !c.Alpha {
		if _, err := strconv.ParseFloat(c.Value, 64); err == nil {
			return c.Value
		}
	}
	return "'" + strings.ReplaceAll(c.Value, "'", "''") + "'"
}

func contains(xs []string, s string) bool {
	for _, x := range xs {
		if x == s {
			return true
		}
	}
	return false
}

// ParseVerifier lee la salida del programa de verificación: chequeo → cantidad de registros.
func ParseVerifier(out string) (map[int]int64, error) {
	res := map[int]int64{}
	for _, l := range strings.Split(strings.ReplaceAll(out, "\r\n", "\n"), "\n") {
		if strings.TrimSpace(l) == "" {
			continue
		}
		if len(l) < 14 {
			return nil, fmt.Errorf("registro corto en la salida de la verificación: %q", l)
		}
		n, err1 := strconv.Atoi(strings.TrimSpace(l[:4]))
		cnt, err2 := strconv.ParseInt(strings.TrimSpace(l[4:14]), 10, 64)
		if err1 != nil || err2 != nil {
			return nil, fmt.Errorf("registro inválido en la salida de la verificación: %q", l)
		}
		res[n] = cnt
	}
	return res, nil
}
