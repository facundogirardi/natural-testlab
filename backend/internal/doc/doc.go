// Package doc convierte los documentos que arma el testlab (Markdown) a Word (.docx) y a una
// página HTML imprimible (de donde se guarda como PDF). Entiende el Markdown que generan los
// reportes: títulos, párrafos, listas, tablas, citas, bloques de código y énfasis.
package doc

import (
	"regexp"
	"strings"
)

// Block es un bloque del documento.
type Block struct {
	Kind  string     // h, p, li, ol, quote, code, table, hr
	Level int        // título: 1-4 · lista: sangría (0, 1...)
	Num   string     // lista numerada: "3."
	Text  string     // texto con marcas en línea
	Rows  [][]string // tabla: la primera fila es el encabezado
}

var (
	olRe     = regexp.MustCompile(`^(\s*)(\d+\.)\s+(.*)$`)
	ulRe     = regexp.MustCompile(`^(\s*)[-*]\s+(.*)$`)
	tagRe    = regexp.MustCompile(`</?(details|summary)[^>]*>`)
	summaryR = regexp.MustCompile(`<summary>(.*?)</summary>`)
)

// Parse lee el Markdown en bloques.
func Parse(md string) []Block {
	var out []Block
	lines := strings.Split(strings.ReplaceAll(md, "\r\n", "\n"), "\n")
	var para []string
	flush := func() {
		if len(para) > 0 {
			out = append(out, Block{Kind: "p", Text: strings.Join(para, " ")})
			para = nil
		}
	}
	for i := 0; i < len(lines); i++ {
		l := lines[i]
		t := strings.TrimSpace(l)
		if m := summaryR.FindStringSubmatch(t); m != nil {
			flush()
			out = append(out, Block{Kind: "p", Text: "**" + strings.TrimSpace(tagRe.ReplaceAllString(m[1], "")) + "**"})
			continue
		}
		if tagRe.MatchString(t) && strings.TrimSpace(tagRe.ReplaceAllString(t, "")) == "" {
			flush()
			continue
		}
		switch {
		case t == "":
			flush()
		case strings.HasPrefix(t, "```"):
			flush()
			var code []string
			for i++; i < len(lines) && !strings.HasPrefix(strings.TrimSpace(lines[i]), "```"); i++ {
				code = append(code, lines[i])
			}
			out = append(out, Block{Kind: "code", Text: strings.Join(code, "\n")})
		case strings.HasPrefix(t, "#"):
			flush()
			n := len(t) - len(strings.TrimLeft(t, "#"))
			if n > 4 {
				n = 4
			}
			out = append(out, Block{Kind: "h", Level: n, Text: strings.TrimSpace(strings.TrimLeft(t, "#"))})
		case t == "---" || t == "***":
			flush()
			out = append(out, Block{Kind: "hr"})
		case strings.HasPrefix(t, ">"):
			flush()
			out = append(out, Block{Kind: "quote", Text: strings.TrimSpace(strings.TrimPrefix(t, ">"))})
		case strings.HasPrefix(t, "|"):
			flush()
			var rows [][]string
			for ; i < len(lines) && strings.HasPrefix(strings.TrimSpace(lines[i]), "|"); i++ {
				cells := splitRow(strings.TrimSpace(lines[i]))
				if isSeparator(cells) {
					continue
				}
				rows = append(rows, cells)
			}
			i--
			out = append(out, Block{Kind: "table", Rows: rows})
		case olRe.MatchString(l):
			flush()
			m := olRe.FindStringSubmatch(l)
			out = append(out, Block{Kind: "ol", Level: len(m[1]) / 2, Num: m[2], Text: m[3]})
		case ulRe.MatchString(l):
			flush()
			m := ulRe.FindStringSubmatch(l)
			out = append(out, Block{Kind: "li", Level: len(m[1]) / 2, Text: m[2]})
		default:
			para = append(para, t)
		}
	}
	flush()
	return out
}

func splitRow(s string) []string {
	s = strings.TrimSuffix(strings.TrimPrefix(s, "|"), "|")
	var cells []string
	var cur strings.Builder
	for i := 0; i < len(s); i++ {
		switch {
		case s[i] == '\\' && i+1 < len(s) && s[i+1] == '|':
			cur.WriteByte('|')
			i++
		case s[i] == '|':
			cells = append(cells, strings.TrimSpace(cur.String()))
			cur.Reset()
		default:
			cur.WriteByte(s[i])
		}
	}
	return append(cells, strings.TrimSpace(cur.String()))
}

func isSeparator(cells []string) bool {
	for _, c := range cells {
		if strings.Trim(c, "-: ") != "" {
			return false
		}
	}
	return len(cells) > 0
}

// Run es un tramo de texto con un mismo formato.
type Run struct {
	Text               string
	Bold, Italic, Code bool
}

var linkRe = regexp.MustCompile(`\[([^\]]+)\]\([^)]*\)`)

// Inline separa las marcas en línea: **negrita**, _cursiva_, `código` y [enlaces](…) (queda el texto).
func Inline(s string) []Run {
	s = linkRe.ReplaceAllString(s, "$1")
	var out []Run
	var cur strings.Builder
	bold, italic := false, false
	emit := func(code bool) {
		if cur.Len() > 0 {
			out = append(out, Run{Text: cur.String(), Bold: bold, Italic: italic, Code: code})
			cur.Reset()
		}
	}
	r := []rune(s)
	for i := 0; i < len(r); i++ {
		switch {
		case r[i] == '`':
			end := indexRune(r, '`', i+1)
			if end < 0 {
				cur.WriteRune(r[i])
				continue
			}
			emit(false)
			cur.WriteString(string(r[i+1 : end]))
			emit(true)
			i = end
		case r[i] == '*' && i+1 < len(r) && r[i+1] == '*':
			emit(false)
			bold = !bold
			i++
		case r[i] == '_' && (italic && (i+1 == len(r) || !isWord(r[i+1])) || !italic && (i == 0 || !isWord(r[i-1])) && i+1 < len(r) && r[i+1] != ' ' && indexRune(r, '_', i+1) > 0):
			emit(false)
			italic = !italic
		case r[i] == '\\' && i+1 < len(r):
			cur.WriteRune(r[i+1])
			i++
		default:
			cur.WriteRune(r[i])
		}
	}
	emit(false)
	return out
}

func indexRune(r []rune, c rune, from int) int {
	for i := from; i < len(r); i++ {
		if r[i] == c {
			return i
		}
	}
	return -1
}

func isWord(c rune) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c > 127
}

// Title es el primer título del documento.
func Title(blocks []Block) string {
	for _, b := range blocks {
		if b.Kind == "h" {
			var s strings.Builder
			for _, r := range Inline(b.Text) {
				s.WriteString(r.Text)
			}
			return s.String()
		}
	}
	return "Documento"
}
