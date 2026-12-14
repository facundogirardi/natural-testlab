package natural

import (
	"strings"
)

// Qué hace una sentencia con un campo (rastreo de un campo).
const (
	TrDefine  = "definición"
	TrInput   = "entra por pantalla"
	TrWorkIn  = "entra por work file"
	TrWorkOut = "sale por work file"
	TrReport  = "sale en el reporte"
	TrAssign  = "recibe un valor"
	TrSource  = "se usa para calcular o mover"
	TrCompare = "se compara"
	TrKey     = "clave de búsqueda Adabas"
	TrAdabasW = "se graba en Adabas"
	TrAdabasR = "se lee de Adabas"
	TrCall    = "se pasa a otro objeto"
	TrReset   = "se limpia (RESET)"
	TrOther   = "aparece"
)

// FieldUse es una línea donde aparece el campo.
type FieldUse struct {
	Line  int    `json:"linea"`
	What  string `json:"que"`
	Code  string `json:"codigo"`
	Other string `json:"con,omitempty"` // el otro objeto: campo origen/destino, subprograma, vista
}

// TraceField recorre el fuente y dice, sentencia por sentencia, qué se hace con el campo: de dónde
// recibe su valor, contra qué se compara, a dónde va (reporte, work file, Adabas, otro programa).
// Reconoce también los nombres calificados (VISTA.CAMPO) y los índices (CAMPO(1)).
func TraceField(src, field string) []FieldUse {
	field = strings.ToUpper(strings.TrimSpace(field))
	if field == "" {
		return nil
	}
	lines := splitLines(src)
	raw := strings.Split(strings.ReplaceAll(src, "\r\n", "\n"), "\n")
	code := func(n int) string {
		if n >= 1 && n <= len(raw) {
			return strings.TrimSpace(raw[n-1])
		}
		return ""
	}
	match := func(t string) bool {
		if t == field {
			return true
		}
		if i := strings.LastIndexByte(t, '.'); i >= 0 && t[i+1:] == field {
			return true
		}
		return false
	}
	var out []FieldUse
	// el DEFINE DATA se lee por línea: "1 #CAMPO (A10)", "2 CAMPO" dentro de una vista
	body := lines[:0:0]
	inDefine := false
	for _, l := range lines {
		toks := tokenize(l.Text)
		switch {
		case len(toks) >= 2 && toks[0] == "DEFINE" && toks[1] == "DATA":
			inDefine = true
		case inDefine && len(toks) > 0 && toks[0] == "END-DEFINE":
			inDefine = false
		case inDefine:
			if len(toks) > 1 && isDigits(toks[0]) && match(toks[1]) {
				out = append(out, FieldUse{Line: l.N, What: TrDefine, Code: code(l.N)})
			}
		default:
			body = append(body, l)
		}
	}
	for _, s := range statements(body) {
		pos := -1
		for i, t := range s.Toks {
			if match(t) {
				pos = i
				break
			}
		}
		if pos < 0 {
			continue
		}
		u := FieldUse{Line: s.Line, Code: code(s.Line)}
		kw := s.kw(0)
		after := func(word string) bool { // el campo está después de esta palabra
			for i := 0; i < pos; i++ {
				if s.Toks[i] == word {
					return true
				}
			}
			return false
		}
		switch {
		case kw == "INPUT" || kw == "REINPUT":
			u.What = TrInput
		case kw == "READ" && s.kw(1) == "WORK":
			u.What = TrWorkIn
		case kw == "WRITE" && s.kw(1) == "WORK":
			u.What = TrWorkOut
		case kw == "WRITE" || kw == "DISPLAY" || kw == "PRINT" || kw == "NEWPAGE":
			u.What = TrReport
		case kw == "CALLNAT" || kw == "FETCH" || kw == "PERFORM" || kw == "CALL":
			u.What, u.Other = TrCall, strings.Trim(s.kw(1), `'"`)
		case kw == "RESET":
			u.What = TrReset
		case (kw == "FIND" || kw == "READ" || kw == "HISTOGRAM" || kw == "GET") && (after("WITH") || after("BY") || after("=") || after("EQ")):
			u.What, u.Other = TrKey, viewName(s.Toks)
		case kw == "STORE" || kw == "UPDATE":
			u.What = TrAdabasW
		case kw == "IF" || kw == "WHEN" || kw == "DECIDE" || kw == "VALUE" || kw == "ACCEPT" || kw == "REJECT" || kw == "UNTIL" || kw == "WHILE" || kw == "REPEAT":
			u.What = TrCompare
		case kw == "MOVE" || kw == "COMPRESS" || kw == "SEPARATE" || kw == "EXAMINE":
			if after("TO") || after("INTO") || after("GIVING") {
				u.What = TrAssign
				if pos >= 2 {
					u.Other = s.Toks[1]
				}
			} else {
				u.What = TrSource
				for i, t := range s.Toks {
					if (t == "TO" || t == "INTO") && i+1 < len(s.Toks) {
						u.Other = s.Toks[i+1]
					}
				}
			}
		case kw == "ADD" || kw == "SUBTRACT" || kw == "MULTIPLY" || kw == "DIVIDE":
			// ADD a TO b, SUBTRACT a FROM b, DIVIDE a INTO b, MULTIPLY b BY a, ... GIVING c
			giving := slicesContains(s.Toks, "GIVING")
			switch {
			case after("GIVING"):
				u.What = TrAssign
			case giving:
				u.What = TrSource
			case kw == "MULTIPLY" && pos == 1, after("TO"), after("FROM"), after("INTO"):
				u.What = TrAssign
			default:
				u.What = TrSource
			}
		case kw == "COMPUTE" || kw == "ASSIGN":
			if pos <= 2 && !after("=") && !after(":=") {
				u.What = TrAssign
			} else {
				u.What = TrSource
			}
		case pos == 0 && (s.kw(1) == ":=" || s.kw(1) == "=" || s.kw(1) == ":"):
			u.What = TrAssign
		case isAssignment(s.Toks):
			u.What = TrSource
			u.Other = s.Toks[0]
		default:
			u.What = TrOther
		}
		if u.What == TrOther && (kw == "FIND" || kw == "READ" || kw == "GET" || kw == "HISTOGRAM") {
			u.What = TrAdabasR
		}
		out = append(out, u)
	}
	return out
}

// Literals devuelve los textos entre comillas del programa (mensajes, títulos, códigos), sin
// repetir y en el orden en que aparecen: sirven para buscar "¿qué programa muestra este mensaje?".
// Se descartan los muy cortos (un código de una o dos letras no ayuda a buscar).
func Literals(src string, max int) []string {
	seen := map[string]bool{}
	var out []string
	for _, l := range splitLines(src) {
		for _, t := range tokenize(l.Text) {
			if len(t) < 2 || t[0] != '\'' && t[0] != '"' {
				continue
			}
			s := strings.TrimSpace(strings.Trim(t, `'"`))
			if len([]rune(s)) < 4 || seen[strings.ToUpper(s)] {
				continue
			}
			seen[strings.ToUpper(s)] = true
			out = append(out, s)
			if len(out) >= max {
				return out
			}
		}
	}
	return out
}

func slicesContains(xs []string, x string) bool {
	for _, y := range xs {
		if y == x {
			return true
		}
	}
	return false
}

// viewName es la vista de un READ/FIND: salta el límite "(1)" y las palabras MULTI-FETCH, PHYSICAL...
func viewName(toks []string) string {
	for i := 1; i < len(toks); i++ {
		t := toks[i]
		switch {
		case t == "(" || t == ")" || isDigits(t) || t == "FIRST" || t == "UNIQUE" || t == "NUMBER" || t == "PHYSICAL" || t == "LOGICAL" || t == "MULTI-FETCH" || t == "OF" || t == "ON" || t == "OFF" || t == "IN" || t == "FILE" || t == "ALL":
			continue
		}
		return t
	}
	return ""
}
