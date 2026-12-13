// Package codec arma y lee registros de work files a partir de los campos del DEFINE DATA.
//
// Dos modos:
//   - texto: un registro por línea, cada campo en ancho fijo "display" (los numéricos como dígitos
//     zoned con el signo sobrepunzado en el último dígito, sin punto decimal). Es el formato que usa
//     el runner local (programas migrados, simuladores) y el que se muestra en el reporte.
//   - ebcdic: el registro binario tal cual lo lee/escribe Natural en el mainframe (A en EBCDIC,
//     N zoned, P empaquetado, I binario), concatenado sin separadores (RECFM=FB).
package codec

import (
	"bytes"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"math/big"
	"strconv"
	"strings"

	"natural-testlab/internal/ebcdic"
	"natural-testlab/internal/natural"
	"natural-testlab/internal/numeric"
)

// Modos de codificación.
const (
	Text   = "texto"
	EBCDIC = "ebcdic"
)

// Codec codifica registros de una lista de campos elementales.
type Codec struct {
	Fields   []*natural.Field
	Refs     []string // nombre de cada campo en el registro (calificado si se repite); vacío = el del campo
	Mode     string
	CodePage string // solo en modo ebcdic (cp037 por defecto)
}

// Width es el ancho de un campo en el modo del codec.
func (c Codec) Width(f *natural.Field) int {
	if c.Mode == EBCDIC {
		return f.Bytes()
	}
	switch f.Format {
	case "A":
		return f.Length
	case "N", "P":
		return f.Length + f.Decimals
	case "I":
		return map[int]int{1: 3, 2: 5, 4: 10}[f.Length]
	case "B":
		return f.Length * 2
	case "D":
		return 8 // AAAAMMDD
	case "T":
		return 14 // AAAAMMDDHHMMSS
	case "L":
		return 1
	}
	return f.Bytes()
}

// RecordLen es el largo del registro.
func (c Codec) RecordLen() int {
	n := 0
	for _, f := range c.Fields {
		n += c.Width(f) * max(1, f.Occurs)
	}
	return n
}

// Names devuelve los nombres de los campos, desplegando las ocurrencias: #T(1), #T(2)...
func (c Codec) Names() []string {
	var out []string
	for _, s := range c.slots() {
		out = append(out, s.name)
	}
	return out
}

type slot struct {
	name string
	f    *natural.Field
}

func (c Codec) slots() []slot {
	var out []slot
	for i, f := range c.Fields {
		name := f.Name
		if i < len(c.Refs) && c.Refs[i] != "" {
			name = c.Refs[i]
		}
		if f.Occurs > 1 {
			for i := 1; i <= f.Occurs; i++ {
				out = append(out, slot{fmt.Sprintf("%s(%d)", name, i), f})
			}
			continue
		}
		out = append(out, slot{name, f})
	}
	return out
}

// Encode arma un registro. Los campos que no vienen en values quedan en blanco o en cero.
func (c Codec) Encode(values map[string]string) ([]byte, error) {
	var buf bytes.Buffer
	for _, s := range c.slots() {
		b, err := c.encodeField(s.f, values[s.name])
		if err != nil {
			return nil, fmt.Errorf("%s: %w", s.name, err)
		}
		buf.Write(b)
	}
	return buf.Bytes(), nil
}

// Decode lee un registro y devuelve el valor de cada campo (en el orden de Names).
func (c Codec) Decode(rec []byte) ([]string, error) {
	var out []string
	pos := 0
	for _, s := range c.slots() {
		w := c.Width(s.f)
		chunk := make([]byte, w)
		pad := byte(' ')
		if c.Mode == EBCDIC {
			pad = 0x40
		}
		for i := range chunk {
			chunk[i] = pad
		}
		if pos < len(rec) {
			copy(chunk, rec[pos:min(pos+w, len(rec))])
		}
		pos += w
		out = append(out, c.decodeField(s.f, chunk))
	}
	return out, nil
}

// EncodeFile arma el archivo completo: en texto, una línea por registro; en EBCDIC, concatenado.
func (c Codec) EncodeFile(records []map[string]string) ([]byte, error) {
	var buf bytes.Buffer
	for i, r := range records {
		b, err := c.Encode(r)
		if err != nil {
			return nil, fmt.Errorf("registro %d: %w", i+1, err)
		}
		buf.Write(b)
		if c.Mode != EBCDIC {
			buf.WriteByte('\n')
		}
	}
	return buf.Bytes(), nil
}

// DecodeFile lee el archivo completo.
func (c Codec) DecodeFile(data []byte) ([][]string, error) {
	var out [][]string
	if c.Mode == EBCDIC {
		n := c.RecordLen()
		if n == 0 {
			return nil, fmt.Errorf("largo de registro 0")
		}
		if len(data)%n != 0 {
			return nil, fmt.Errorf("el archivo tiene %d bytes, que no es múltiplo del LRECL %d", len(data), n)
		}
		for i := 0; i < len(data); i += n {
			v, _ := c.Decode(data[i : i+n])
			out = append(out, v)
		}
		return out, nil
	}
	for _, line := range strings.Split(strings.ReplaceAll(string(data), "\r\n", "\n"), "\n") {
		if line == "" {
			continue
		}
		v, _ := c.Decode([]byte(line))
		out = append(out, v)
	}
	return out, nil
}

// RawPrefix marca un valor que se graba tal cual, sin importar el formato del campo: sirve para
// probar datos inválidos (letras o blancos en un numérico). "@CRUDO:" solo = todo blancos.
const RawPrefix = "@CRUDO:"

func (c Codec) encodeField(f *natural.Field, v string) ([]byte, error) {
	w := c.Width(f)
	if rest, ok := strings.CutPrefix(v, RawPrefix); ok {
		if len(rest) > w {
			rest = rest[:w]
		}
		s := rest + strings.Repeat(" ", w-len(rest))
		if c.Mode == EBCDIC {
			return ebcdic.Encode(s, c.CodePage)
		}
		return []byte(s), nil
	}
	switch f.Format {
	case "A":
		if len([]rune(v)) > f.Length {
			return nil, fmt.Errorf("%q tiene más de %d caracteres", v, f.Length)
		}
		s := v + strings.Repeat(" ", f.Length-len([]rune(v)))
		if c.Mode == EBCDIC {
			return ebcdic.Encode(s, c.CodePage)
		}
		return []byte(s), nil
	case "N", "P", "I", "D", "T":
		if v == "" {
			v = "0"
		}
		if f.Format == "D" || f.Format == "T" {
			if c.Mode == EBCDIC {
				return encodeNaturalDateTime(v, f.Format)
			}
			digits := strings.TrimSpace(v)
			if len(digits) > w || strings.Trim(digits, "0123456789") != "" {
				return nil, fmt.Errorf("fecha/hora %q: usá AAAAMMDD", v)
			}
			return []byte(strings.Repeat("0", w-len(digits)) + digits), nil
		}
		digits := f.Length + f.Decimals
		if f.Format == "I" {
			digits = w
		}
		neg, all, err := normalize(v, digits, f.Decimals)
		if err != nil {
			return nil, err
		}
		if c.Mode == EBCDIC {
			switch f.Format {
			case "P":
				return numeric.EncodePacked(v, digits, f.Decimals, true)
			case "N":
				return zonedEBCDIC(all, digits, neg), nil
			case "I":
				n, ok := new(big.Int).SetString(all, 10)
				if !ok {
					n = big.NewInt(0)
				}
				if neg {
					n.Neg(n)
				}
				return intBytes(n, f.Length)
			}
		}
		return zonedText(all, w, neg), nil
	case "B":
		h, err := BinaryHex(v, f.Length)
		if err != nil {
			return nil, err
		}
		b, _ := hex.DecodeString(h)
		if c.Mode == EBCDIC {
			return b, nil
		}
		return []byte(strings.ToUpper(hex.EncodeToString(b))), nil
	case "L":
		t := strings.EqualFold(v, "TRUE") || v == "X" || v == "1"
		if c.Mode == EBCDIC { // Natural: TRUE = X'02', FALSE = X'00'
			if t {
				return []byte{0x02}, nil
			}
			return []byte{0x00}, nil
		}
		if t {
			return []byte("X"), nil
		}
		return []byte(" "), nil
	}
	return nil, fmt.Errorf("formato %s no soportado", f.Format)
}

func (c Codec) decodeField(f *natural.Field, b []byte) string {
	raw := func() string { return "x'" + strings.ToUpper(hex.EncodeToString(b)) + "'" }
	switch f.Format {
	case "A":
		if c.Mode == EBCDIC {
			s, err := ebcdic.Decode(b, c.CodePage)
			if err != nil {
				return raw()
			}
			return strings.TrimRight(s, " ")
		}
		return strings.TrimRight(string(b), " ")
	case "N", "I", "P":
		var v string
		var err error
		switch {
		case c.Mode == EBCDIC && f.Format == "P":
			v, err = numeric.DecodePacked(b, f.Decimals)
		case c.Mode == EBCDIC && f.Format == "I":
			v, err = numeric.DecodeBinary(b, true, 0)
			if len(b) == 1 {
				v, err = fmt.Sprint(int8(b[0])), nil
			}
		default:
			v, err = numeric.DecodeZoned(b, f.Decimals, c.Mode == EBCDIC)
		}
		if err != nil {
			return raw()
		}
		return v
	case "B":
		if c.Mode == EBCDIC {
			return strings.ToUpper(hex.EncodeToString(b))
		}
		return string(b)
	case "L":
		if c.Mode == EBCDIC {
			if len(b) == 1 && b[0] != 0 {
				return "X"
			}
			return ""
		}
		return strings.TrimRight(string(b), " ")
	case "D", "T":
		if c.Mode == EBCDIC {
			v, err := numeric.DecodePacked(b, 0)
			n, err2 := strconv.ParseInt(v, 10, 64)
			if err != nil || err2 != nil {
				return raw()
			}
			return fromNaturalDateTime(n, f.Format)
		}
		return strings.TrimRight(string(b), " ")
	default:
		if c.Mode == EBCDIC {
			return raw()
		}
		return strings.TrimRight(string(b), " ")
	}
}

// normalize valida el número y devuelve los dígitos (sin punto, con la escala aplicada).
func normalize(value string, digits, scale int) (neg bool, all string, err error) {
	v := strings.TrimSpace(strings.ReplaceAll(value, ",", "."))
	if strings.HasPrefix(v, "-") {
		neg, v = true, v[1:]
	} else {
		v = strings.TrimPrefix(v, "+")
	}
	ip, frac, _ := strings.Cut(v, ".")
	if ip == "" && frac == "" || strings.Trim(ip+frac, "0123456789") != "" {
		return false, "", fmt.Errorf("%q no es un número", value)
	}
	if len(frac) > scale {
		if strings.Trim(frac[scale:], "0") != "" {
			return false, "", fmt.Errorf("%q tiene más de %d decimales", value, scale)
		}
		frac = frac[:scale]
	}
	frac += strings.Repeat("0", scale-len(frac))
	all = strings.TrimLeft(ip+frac, "0")
	if len(all) > digits {
		return false, "", fmt.Errorf("%q no entra en %d dígitos", value, digits)
	}
	if all == "" {
		neg = false
	}
	return neg, strings.Repeat("0", digits-len(all)) + all, nil
}

// zonedText: dígitos ASCII con el signo negativo sobrepunzado en el último ( } J-R ).
func zonedText(all string, w int, neg bool) []byte {
	b := []byte(strings.Repeat("0", w-len(all)) + all)
	if neg {
		last := b[len(b)-1]
		if last == '0' {
			b[len(b)-1] = '}'
		} else {
			b[len(b)-1] = 'J' + (last - '1')
		}
	}
	return b
}

func zonedEBCDIC(all string, digits int, neg bool) []byte {
	b := make([]byte, digits)
	for i := range b {
		b[i] = 0xF0 | (all[i] - '0')
	}
	if neg {
		b[len(b)-1] = 0xD0 | (b[len(b)-1] & 0x0F)
	}
	return b
}

func intBytes(n *big.Int, size int) ([]byte, error) {
	switch size {
	case 1:
		if !n.IsInt64() || n.Int64() < -128 || n.Int64() > 127 {
			return nil, fmt.Errorf("%s no entra en I1", n)
		}
		return []byte{byte(int8(n.Int64()))}, nil
	case 2:
		if !n.IsInt64() || n.Int64() < -32768 || n.Int64() > 32767 {
			return nil, fmt.Errorf("%s no entra en I2", n)
		}
		b := make([]byte, 2)
		binary.BigEndian.PutUint16(b, uint16(int16(n.Int64())))
		return b, nil
	case 4:
		if !n.IsInt64() || n.Int64() < -2147483648 || n.Int64() > 2147483647 {
			return nil, fmt.Errorf("%s no entra en I4", n)
		}
		b := make([]byte, 4)
		binary.BigEndian.PutUint32(b, uint32(int32(n.Int64())))
		return b, nil
	}
	return nil, fmt.Errorf("I%d no soportado", size)
}
