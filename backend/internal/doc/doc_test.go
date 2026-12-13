package doc

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"io"
	"strings"
	"testing"
	"time"
)

const sample = "# Documento — X\n\n> **Borrador** generado\n\n## 1. Reglas\n\n- **R1** (línea 3) — Si `#A` está en blanco → rechaza. _Solo aplica dentro de R2._\n  - anidado\n1. Paso uno\n2. Paso dos\n\n| Campo | Formato |\n|---|---|\n| `#A` | A10 \\| x |\n\n```\nDEFINE DATA\n```\n\n---\n\nTexto con <tags> & \"comillas\".\n"

func TestParseInline(t *testing.T) {
	bs := Parse(sample)
	kinds := []string{}
	for _, b := range bs {
		kinds = append(kinds, b.Kind)
	}
	if got := strings.Join(kinds, ","); got != "h,quote,h,li,li,ol,ol,table,code,hr,p" {
		t.Fatalf("bloques: %s", got)
	}
	if bs[7].Rows[1][1] != "A10 | x" || bs[4].Level != 1 {
		t.Fatalf("tabla o sangría: %+v %+v", bs[7].Rows, bs[4])
	}
	runs := Inline("Si `#A` está **en blanco** _ojo_ y #R_MOTIVO [x](y)")
	var b strings.Builder
	for _, r := range runs {
		switch {
		case r.Code:
			b.WriteString("[c:" + r.Text + "]")
		case r.Bold:
			b.WriteString("[b:" + r.Text + "]")
		case r.Italic:
			b.WriteString("[i:" + r.Text + "]")
		default:
			b.WriteString(r.Text)
		}
	}
	if got := b.String(); got != "Si [c:#A] está [b:en blanco] [i:ojo] y #R_MOTIVO x" {
		t.Fatalf("en línea: %s", got)
	}
}

func TestDOCX(t *testing.T) {
	var buf bytes.Buffer
	if err := DOCX(&buf, sample, time.Date(2026, 12, 13, 0, 0, 0, 0, time.UTC)); err != nil {
		t.Fatal(err)
	}
	z, err := zip.NewReader(bytes.NewReader(buf.Bytes()), int64(buf.Len()))
	if err != nil {
		t.Fatal(err)
	}
	found := map[string]bool{}
	for _, f := range z.File {
		found[f.Name] = true
		rc, _ := f.Open()
		data, _ := io.ReadAll(rc)
		rc.Close()
		// cada parte tiene que ser XML bien formado
		d := xml.NewDecoder(bytes.NewReader(data))
		for {
			if _, err := d.Token(); err == io.EOF {
				break
			} else if err != nil {
				t.Fatalf("%s no es XML válido: %v", f.Name, err)
			}
		}
		if f.Name == "word/document.xml" && (!strings.Contains(string(data), "Heading2") || !strings.Contains(string(data), "&lt;tags&gt; &amp;") || !strings.Contains(string(data), "<w:tbl>")) {
			t.Fatalf("document.xml incompleto")
		}
	}
	for _, n := range []string{"[Content_Types].xml", "_rels/.rels", "word/document.xml", "word/styles.xml"} {
		if !found[n] {
			t.Fatalf("falta %s", n)
		}
	}
}

func TestHTML(t *testing.T) {
	var buf bytes.Buffer
	if err := HTML(&buf, sample); err != nil {
		t.Fatal(err)
	}
	s := buf.String()
	for _, want := range []string{"<title>Documento — X</title>", "<h2>1. Reglas</h2>", "<code>#A</code>", "<th>Campo</th>", "&lt;tags&gt; &amp;", "window.print()", "<ol><li>Paso uno</li>"} {
		if !strings.Contains(s, want) {
			t.Fatalf("falta %q en:\n%s", want, s)
		}
	}
}
