package codec

import (
	"encoding/hex"
	"strings"
	"testing"

	"natural-testlab/internal/natural"
)

func fields() []*natural.Field {
	return []*natural.Field{
		{Name: "#CUENTA", Format: "A", Length: 10},
		{Name: "#IMPORTE", Format: "P", Length: 11, Decimals: 2},
		{Name: "#CANT", Format: "N", Length: 3},
		{Name: "#SUC", Format: "I", Length: 2},
	}
}

func TestRoundTrip(t *testing.T) {
	vals := map[string]string{"#CUENTA": "ABC123", "#IMPORTE": "-1520.75", "#CANT": "7", "#SUC": "-12"}
	for _, mode := range []string{Text, EBCDIC} {
		c := Codec{Fields: fields(), Mode: mode, CodePage: "cp037"}
		rec, err := c.Encode(vals)
		if err != nil {
			t.Fatal(mode, err)
		}
		if len(rec) != c.RecordLen() {
			t.Fatalf("%s: largo %d, quería %d", mode, len(rec), c.RecordLen())
		}
		got, _ := c.Decode(rec)
		if strings.Join(got, "|") != "ABC123|-1520.75|7|-12" {
			t.Fatalf("%s: %v", mode, got)
		}
	}
	c := Codec{Fields: fields(), Mode: EBCDIC}
	rec, _ := c.Encode(vals)
	if h := strings.ToUpper(hex.EncodeToString(rec[10:17])); h != "0000000152075D" {
		t.Fatalf("COMP-3: %s", h)
	}
	if len(rec) != 10+7+3+2 {
		t.Fatalf("LRECL: %d", len(rec))
	}
	text, _ := Codec{Fields: fields(), Mode: Text}.Encode(vals)
	if string(text[10:23]) != "00000015207N" && !strings.HasSuffix(string(text[10:23]), "15207N") {
		t.Fatalf("zoned texto: %q", text[10:23])
	}
}

func TestErrores(t *testing.T) {
	c := Codec{Fields: fields(), Mode: Text}
	if _, err := c.Encode(map[string]string{"#CUENTA": "DEMASIADO LARGO"}); err == nil {
		t.Fatal("A10 con 15 caracteres")
	}
	if _, err := c.Encode(map[string]string{"#IMPORTE": "1.234"}); err == nil {
		t.Fatal("3 decimales en P11.2")
	}
	if _, err := c.Encode(map[string]string{"#CANT": "ABC"}); err == nil {
		t.Fatal("no numérico")
	}
	if _, err := (Codec{Fields: fields(), Mode: EBCDIC}).DecodeFile(make([]byte, 5)); err == nil {
		t.Fatal("largo no múltiplo del LRECL")
	}
}
