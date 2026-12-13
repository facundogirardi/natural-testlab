package codec

import (
	"testing"

	"natural-testlab/internal/natural"
)

func TestFechaHoraNatural(t *testing.T) {
	// 01.01.2000: 2000 años de 365 días + 485 bisiestos (0, 4, …, 1996 sin 100, 200, 300, 500, …)
	if n, err := naturalDateTime("20000101", "D"); err != nil || n != "730485" {
		t.Fatalf("D 20000101 = %s %v", n, err)
	}
	if n, _ := naturalDateTime("20000101000001", "T"); n != "631139040010" {
		t.Errorf("T = %s", n)
	}
	for _, tc := range []struct{ f, v string }{{"D", "20261201"}, {"T", "20261201153045"}, {"D", ""}} {
		fld := &natural.Field{Name: "#X", Format: tc.f}
		c := Codec{Fields: []*natural.Field{fld}, Mode: EBCDIC, CodePage: "cp037"}
		b, err := c.Encode(map[string]string{"#X": tc.v})
		if err != nil {
			t.Fatalf("%s %q: %v", tc.f, tc.v, err)
		}
		if len(b) != fld.Bytes() {
			t.Errorf("%s: %d bytes", tc.f, len(b))
		}
		row, err := c.Decode(b)
		if err != nil || row[0] != tc.v {
			t.Errorf("%s %q → %q %v", tc.f, tc.v, row, err)
		}
	}
}

func TestBinarioDecimal(t *testing.T) {
	for v, want := range map[string]string{"17760": "H'4560'", "34144": "H'8560'", "-1": "H'FFFF'"} {
		if got, ok := DecimalToBinary(v, 2); !ok || got != want {
			t.Errorf("%s → %s %v", v, got, ok)
		}
	}
	if _, ok := DecimalToBinary("70000", 2); ok {
		t.Error("70000 no entra en B2")
	}
	fld := &natural.Field{Name: "#B", Format: "B", Length: 2}
	c := Codec{Fields: []*natural.Field{fld}, Mode: Text}
	for v, want := range map[string]string{"H'4560'": "4560", "4560": "4560", "F": "000F", "": "0000"} {
		b, err := c.Encode(map[string]string{"#B": v})
		if err != nil || string(b) != want {
			t.Errorf("%q → %q %v", v, b, err)
		}
	}
}
