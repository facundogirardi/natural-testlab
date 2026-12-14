package doc

import (
	"strings"
	"testing"
)

func TestDiagrama(t *testing.T) {
	code := "flowchart LR\nn1[\"CTAS0030 · batch\"]\nn2[(\"work file 1\")]\nn3[\"CLIN0010\"]\nn2 -->|lee| n1\nn1 -->|CALLNAT| n3\nclass n1 main\n"
	if !IsDiagram(code) {
		t.Fatal("tiene que reconocerse como diagrama")
	}
	svg := DiagramSVG(code)
	for _, want := range []string{"<svg", "CTAS0030 · batch", "work file 1", ">lee<", ">CALLNAT<"} {
		if !strings.Contains(svg, want) {
			t.Errorf("falta %q en el SVG", want)
		}
	}
	if l := DiagramList(code); len(l) != 2 || l[0] != "work file 1 → CTAS0030 · batch (lee)" {
		t.Errorf("lista: %q", l)
	}
}
