package codec

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"natural-testlab/internal/numeric"
)

// Natural guarda las fechas (D) como P6 con los días desde el 01.01.0000 (0 = sin fecha) y las
// horas (T) como P12 con las décimas de segundo desde el 01.01.0000 00:00:00.
var natEpoch = time.Date(0, 1, 1, 0, 0, 0, 0, time.UTC)

// naturalDateTime pasa AAAAMMDD (D) o AAAAMMDD[HHMMSS[d]] (T) al valor interno de Natural.
func naturalDateTime(v, format string) (string, error) {
	s := strings.TrimSpace(v)
	if s == "" || strings.Trim(s, "0") == "" {
		return "0", nil
	}
	if strings.Trim(s, "0123456789") != "" {
		return "", fmt.Errorf("fecha/hora %q: usá AAAAMMDD (o AAAAMMDDHHMMSS en formato T)", v)
	}
	layout := "20060102"
	tenths := 0
	if format == "T" {
		switch len(s) {
		case 8:
		case 14:
			layout = "20060102150405"
		case 15:
			layout = "20060102150405"
			tenths, _ = strconv.Atoi(s[14:])
			s = s[:14]
		default:
			return "", fmt.Errorf("hora %q: usá AAAAMMDDHHMMSS", v)
		}
	}
	t, err := time.Parse(layout, s)
	if err != nil {
		return "", fmt.Errorf("fecha/hora %q inválida", v)
	}
	secs := t.Unix() - natEpoch.Unix() // time.Duration no alcanza para 2000 años
	days := secs / 86400
	if format == "D" {
		return strconv.FormatInt(days, 10), nil
	}
	return strconv.FormatInt(secs*10+int64(tenths), 10), nil
}

// fromNaturalDateTime es la inversa: del valor interno a AAAAMMDD (D) o AAAAMMDDHHMMSS (T).
func fromNaturalDateTime(n int64, format string) string {
	if n == 0 {
		return ""
	}
	if format == "D" {
		return time.Unix(natEpoch.Unix()+n*86400, 0).UTC().Format("20060102")
	}
	days, rest := n/864000, n%864000
	return time.Unix(natEpoch.Unix()+days*86400+rest/10, 0).UTC().Format("20060102150405")
}

func encodeNaturalDateTime(v string, f string) ([]byte, error) {
	n, err := naturalDateTime(v, f)
	if err != nil {
		return nil, err
	}
	digits := 6
	if f == "T" {
		digits = 12
	}
	return numeric.EncodePacked(n, digits, 0, true)
}

// CheckDateTime dice si v se puede grabar en un campo D o T (AAAAMMDD, AAAAMMDDHHMMSS, en blanco o ceros).
func CheckDateTime(v, format string) error {
	_, err := naturalDateTime(v, format)
	return err
}
