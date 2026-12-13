package codec

import (
	"encoding/hex"
	"fmt"
	"math/big"
	"strings"
)

// BinaryHex devuelve los bytes (en hexadecimal, n bytes) de un valor para un campo B de n bytes.
// Acepta la notación de Natural H'4560' y, por compatibilidad, el hexadecimal sin marcar.
func BinaryHex(v string, n int) (string, error) {
	s := strings.ReplaceAll(strings.TrimSpace(v), " ", "")
	if inner, ok := strings.CutPrefix(strings.ToUpper(s), "H'"); ok {
		s = strings.TrimSuffix(inner, "'")
	}
	if s == "" {
		return strings.Repeat("00", n), nil
	}
	b, err := hex.DecodeString(s)
	if err != nil && len(s)%2 == 1 {
		b, err = hex.DecodeString("0" + s)
	}
	if err != nil || len(b) > n {
		return "", fmt.Errorf("binario %q: se esperan hasta %d bytes en hexadecimal (H'..')", v, n)
	}
	return strings.ToUpper(hex.EncodeToString(append(make([]byte, n-len(b)), b...))), nil
}

// DecimalToBinary pasa una constante decimal de Natural (IF #B2 = 17760) a la notación H'..'
// con el largo del campo (complemento a dos si es negativa). ok = false si no es un entero o no entra.
func DecimalToBinary(v string, n int) (string, bool) {
	x, ok := new(big.Int).SetString(strings.TrimSpace(v), 10)
	if !ok || n <= 0 || n > 126 {
		return "", false
	}
	if x.Sign() < 0 { // complemento a dos
		x = new(big.Int).Add(x, new(big.Int).Lsh(big.NewInt(1), uint(8*n)))
		if x.Sign() < 0 {
			return "", false
		}
	}
	raw := x.Bytes()
	if len(raw) > n {
		return "", false
	}
	b := append(make([]byte, n-len(raw)), raw...)
	return "H'" + strings.ToUpper(hex.EncodeToString(b)) + "'", true
}
