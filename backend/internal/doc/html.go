package doc

import (
	"fmt"
	"html"
	"io"
	"strings"
)

// HTML escribe el documento como una página autocontenida, pensada para leer e imprimir (o
// guardar como PDF desde el navegador).
func HTML(w io.Writer, md string) error {
	blocks := Parse(md)
	var b strings.Builder
	fmt.Fprintf(&b, `<!DOCTYPE html>
<html lang="es"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1">
<title>%s</title><style>%s</style></head><body>
<div class="bar"><button onclick="window.print()">Imprimir / guardar como PDF</button></div>
<main>`, html.EscapeString(Title(blocks)), css)
	inList := ""
	closeList := func() {
		if inList != "" {
			b.WriteString("</" + inList + ">")
			inList = ""
		}
	}
	for _, bl := range blocks {
		if bl.Kind != "li" && bl.Kind != "ol" {
			closeList()
		}
		switch bl.Kind {
		case "h":
			fmt.Fprintf(&b, "<h%d>%s</h%d>", bl.Level, inlineHTML(bl.Text), bl.Level)
		case "p":
			b.WriteString("<p>" + inlineHTML(bl.Text) + "</p>")
		case "quote":
			b.WriteString("<blockquote>" + inlineHTML(bl.Text) + "</blockquote>")
		case "li", "ol":
			tag := "ul"
			if bl.Kind == "ol" {
				tag = "ol"
			}
			if inList != tag {
				closeList()
				b.WriteString("<" + tag + ">")
				inList = tag
			}
			cls := ""
			if bl.Level > 0 {
				cls = fmt.Sprintf(` class="l%d"`, bl.Level)
			}
			b.WriteString("<li" + cls + ">" + inlineHTML(bl.Text) + "</li>")
		case "code":
			if IsDiagram(bl.Text) {
				b.WriteString(`<div class="dg">` + DiagramSVG(bl.Text) + "</div>")
				break
			}
			b.WriteString("<pre>" + html.EscapeString(bl.Text) + "</pre>")
		case "hr":
			b.WriteString("<hr>")
		case "table":
			b.WriteString(`<div class="tw"><table>`)
			for i, row := range bl.Rows {
				tag := "td"
				if i == 0 {
					tag = "th"
					b.WriteString("<thead>")
				}
				b.WriteString("<tr>")
				for _, c := range row {
					b.WriteString("<" + tag + ">" + inlineHTML(c) + "</" + tag + ">")
				}
				b.WriteString("</tr>")
				if i == 0 {
					b.WriteString("</thead><tbody>")
				}
			}
			b.WriteString("</tbody></table></div>")
		}
	}
	closeList()
	b.WriteString("</main></body></html>\n")
	_, err := io.WriteString(w, b.String())
	return err
}

func inlineHTML(s string) string {
	var b strings.Builder
	for _, r := range Inline(s) {
		t := html.EscapeString(r.Text)
		if r.Code {
			t = "<code>" + t + "</code>"
		}
		if r.Italic {
			t = "<em>" + t + "</em>"
		}
		if r.Bold {
			t = "<strong>" + t + "</strong>"
		}
		b.WriteString(t)
	}
	return b.String()
}

const css = `
:root{color-scheme:light;font-family:"Segoe UI",system-ui,-apple-system,Roboto,sans-serif;color:#172033;line-height:1.55}
body{margin:0;background:#f5f6f8}
main{max-width:980px;margin:0 auto 3rem;background:#fff;padding:2.5rem 3rem;border:1px solid #e6e8ee;border-radius:14px}
.bar{max-width:980px;margin:1.25rem auto .75rem;text-align:right}
.bar button{font:inherit;font-weight:600;background:#3b5bdb;color:#fff;border:0;border-radius:8px;padding:.55rem 1rem;cursor:pointer}
h1{font-size:1.7rem;margin:0 0 1rem;color:#1f3864}
h2{font-size:1.25rem;margin:2rem 0 .7rem;padding-bottom:.3rem;border-bottom:1px solid #d0d7e5;color:#2f5496}
h3{font-size:1.05rem;margin:1.4rem 0 .5rem;color:#2f5496}
h4{font-size:.95rem;margin:1rem 0 .4rem}
p{margin:.4rem 0 .7rem}
blockquote{margin:.6rem 0 1rem;padding:.6rem 1rem;background:#f3f6fc;border-left:4px solid #8ea9db;color:#404040}
ul,ol{margin:.3rem 0 .8rem;padding-left:1.4rem}
li{margin:.25rem 0}
li.l1{margin-left:1.4rem}li.l2{margin-left:2.8rem}
code{font-family:Consolas,"Cascadia Mono",monospace;font-size:.88em;background:#f2f4f8;border-radius:4px;padding:0 .25rem}
pre{font-family:Consolas,monospace;font-size:.82rem;background:#f2f4f8;padding:.8rem 1rem;border-radius:8px;overflow-x:auto}
.dg{margin:1rem 0;overflow-x:auto;border:1px solid #e6e8ee;border-radius:8px;padding:.5rem;background:#fff}.dg svg{max-width:100%;height:auto}
.tw{overflow-x:auto;margin:.4rem 0 1rem}
table{border-collapse:collapse;width:100%;font-size:.88rem}
th,td{border:1px solid #d6dbe6;padding:.4rem .55rem;vertical-align:top;text-align:left}
th{background:#e8ecf5}
hr{border:0;border-top:1px solid #d0d7e5;margin:2rem 0 1rem}
@media print{body{background:#fff}.bar{display:none}main{border:0;padding:0;max-width:none}h2,h3{break-after:avoid}tr,li{break-inside:avoid}thead{display:table-header-group}}
`
