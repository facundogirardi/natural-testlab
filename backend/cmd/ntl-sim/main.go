// ntl-sim simula, en Go, los programas Natural de ejemplo (CTAS0020 y CLIM0100) para probar
// natural-testlab sin mainframe. También muestra cómo se conecta un programa migrado a Go al
// runner "comando": lee las entradas de NTL_ENTRADA, deja las salidas en NTL_SALIDA y el código
// de salida es el RC.
//
// Con NTL_SIM_BUG=1 introduce un error a propósito (el límite de autorización de CTAS0020 pasa
// de "> 1.000.000" a ">= 1.000.000"), para ver cómo la prueba de regresión lo detecta.
package main

import (
	"bufio"
	"fmt"
	"math/big"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

func main() {
	if len(os.Args) < 2 {
		fmt.Fprintln(os.Stderr, "uso: ntl-sim PROGRAMA (con NTL_ENTRADA y NTL_SALIDA)")
		os.Exit(16)
	}
	in, out := os.Getenv("NTL_ENTRADA"), os.Getenv("NTL_SALIDA")
	var rc int
	var err error
	switch strings.ToUpper(os.Args[1]) {
	case "CTAS0020":
		rc, err = ctas0020(in, out)
	case "CLIM0100":
		rc, err = clim0100(in, out)
	case "NTLVERIF":
		rc, err = verificar(out)
	default:
		err = fmt.Errorf("el simulador no conoce el programa %s (solo CTAS0020 y CLIM0100)", os.Args[1])
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(16)
	}
	os.Exit(rc)
}

// --- formato texto de natural-testlab: numéricos zoned con signo sobrepunzado ---

func zoned(v *big.Rat, digits, decimals int) string {
	scaled := new(big.Rat).Mul(v, new(big.Rat).SetInt(new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(decimals)), nil)))
	n := new(big.Int).Quo(scaled.Num(), scaled.Denom())
	neg := n.Sign() < 0
	s := new(big.Int).Abs(n).String()
	s = strings.Repeat("0", max(0, digits-len(s))) + s
	if neg {
		last := s[len(s)-1]
		if last == '0' {
			s = s[:len(s)-1] + "}"
		} else {
			s = s[:len(s)-1] + string(rune('J'+last-'1'))
		}
	}
	return s
}

func unzoned(s string, decimals int) *big.Rat {
	s = strings.TrimSpace(s)
	if s == "" {
		return new(big.Rat)
	}
	neg := false
	last := s[len(s)-1]
	switch {
	case last == '}':
		s, neg = s[:len(s)-1]+"0", true
	case last >= 'J' && last <= 'R':
		s, neg = s[:len(s)-1]+string(rune('1'+last-'J')), true
	case last == '{':
		s = s[:len(s)-1] + "0"
	case last >= 'A' && last <= 'I':
		s = s[:len(s)-1] + string(rune('1'+last-'A'))
	}
	n, ok := new(big.Int).SetString(strings.ReplaceAll(s, " ", "0"), 10)
	if !ok {
		n = big.NewInt(0)
	}
	if neg {
		n.Neg(n)
	}
	return new(big.Rat).SetFrac(n, new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(decimals)), nil))
}

func field(line string, from, length int) string {
	if from >= len(line) {
		return strings.Repeat(" ", length)
	}
	s := line[from:min(len(line), from+length)]
	return s + strings.Repeat(" ", length-len(s))
}

func pad(s string, n int) string {
	if len(s) > n {
		return s[:n]
	}
	return s + strings.Repeat(" ", n-len(s))
}

func edit(v *big.Rat) string { // EM=Z,ZZZ,ZZZ,ZZ9.99 simplificado
	s := v.FloatString(2)
	neg := strings.HasPrefix(s, "-")
	s = strings.TrimPrefix(s, "-")
	ip, frac, _ := strings.Cut(s, ".")
	var b strings.Builder
	for i, c := range ip {
		if i > 0 && (len(ip)-i)%3 == 0 {
			b.WriteByte(',')
		}
		b.WriteRune(c)
	}
	out := b.String() + "." + frac
	if neg {
		out += "-"
	}
	return fmt.Sprintf("%18s", out)
}

func header(w *bufio.Writer, title string) {
	fmt.Fprintf(w, "%-60s %s  PAGE 1\n", title, time.Now().Format("02/01/06 15:04:05"))
	fmt.Fprintln(w)
}

func readLines(path string) ([]string, error) {
	b, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []string
	for _, l := range strings.Split(strings.ReplaceAll(string(b), "\r\n", "\n"), "\n") {
		if l != "" {
			out = append(out, l)
		}
	}
	return out, nil
}

func create(dir, name string) (*os.File, *bufio.Writer, error) {
	f, err := os.Create(filepath.Join(dir, name))
	if err != nil {
		return nil, nil, err
	}
	return f, bufio.NewWriter(f), nil
}

// --- CTAS0020 ---

func ctas0020(in, out string) (int, error) {
	lines, err := readLines(filepath.Join(in, "CMWKF01.txt"))
	if err != nil {
		return 16, err
	}
	f2, wf2, err := create(out, "CMWKF02.txt")
	if err != nil {
		return 16, err
	}
	defer f2.Close()
	f3, wf3, err := create(out, "CMWKF03.txt")
	if err != nil {
		return 16, err
	}
	defer f3.Close()
	fr, rep, err := create(out, "CMPRT01.txt")
	if err != nil {
		return 16, err
	}
	defer fr.Close()
	header(rep, "CTAS0020 - CONTROL DE MOVIMIENTOS APLICADOS")

	limit := big.NewRat(1000000, 1)
	bug := os.Getenv("NTL_SIM_BUG") == "1"
	var leidos, aplicados, rechazados int
	deb, cred := new(big.Rat), new(big.Rat)
	reject := func(cuenta, motivo string) {
		fmt.Fprintf(wf3, "%s%s\n", pad(cuenta, 10), pad(motivo, 30))
		rechazados++
	}
	for _, l := range lines {
		leidos++
		cuenta, tipo := field(l, 0, 10), field(l, 10, 1)
		importe := unzoned(field(l, 11, 13), 2)
		switch {
		case strings.TrimSpace(cuenta) == "":
			reject(cuenta, "CUENTA EN BLANCO")
			continue
		case tipo != "D" && tipo != "C":
			reject(cuenta, "TIPO DE MOVIMIENTO INVALIDO")
			continue
		case importe.Sign() <= 0:
			reject(cuenta, "IMPORTE NO POSITIVO")
			continue
		}
		marca := " "
		autoriza := importe.Cmp(limit) > 0
		if bug {
			autoriza = importe.Cmp(limit) >= 0
		}
		if autoriza {
			marca = "A"
			fmt.Fprintf(rep, "REQUIERE AUTORIZACION %s %s\n", cuenta, edit(importe))
		}
		if tipo == "D" {
			deb.Add(deb, importe)
		} else {
			cred.Add(cred, importe)
		}
		fmt.Fprintf(wf2, "%s%s%s%s\n", cuenta, tipo, zoned(importe, 13, 2), marca)
		aplicados++
	}
	fmt.Fprintf(rep, "LEIDOS %7d APLICADOS %7d RECHAZADOS %7d\n", leidos, aplicados, rechazados)
	fmt.Fprintf(rep, "TOTAL DEBITOS  %s\n", edit(deb))
	fmt.Fprintf(rep, "TOTAL CREDITOS %s\n", edit(cred))
	for _, w := range []*bufio.Writer{wf2, wf3, rep} {
		if err := w.Flush(); err != nil {
			return 16, err
		}
	}
	if rechazados > 0 && aplicados == 0 {
		return 8, nil // TERMINATE 8
	}
	return 0, nil
}

// --- CLIM0100 ---

type cliente struct {
	nombre, tipoDoc, estado string
	nroDoc                  string
	limite                  string
}

// Base de prueba simulada (en el mainframe sería el archivo CLIENTES de Adabas de desarrollo).
var clientes = map[string]*cliente{
	"12345": {nombre: "PEREZ JUAN", tipoDoc: "DNI", nroDoc: "20123456789", estado: "A", limite: "150,000.00"},
	"1":     {nombre: "SUCURSAL CENTRO (INTERNO)", tipoDoc: "CUIT", nroDoc: "30111111119", estado: "A", limite: "0.00"},
	"999":   {nombre: "TESORERIA (INTERNO)", tipoDoc: "CUIT", nroDoc: "30222222229", estado: "A", limite: "0.00"},
	"1000":  {nombre: "GOMEZ ANA", tipoDoc: "DNI", nroDoc: "27234567890", estado: "A", limite: "80,000.00"},
	"77777": {nombre: "LOPEZ RAUL", tipoDoc: "DNI", nroDoc: "20345678901", estado: "B", limite: "0.00"},
}

func clim0100(in, out string) (int, error) {
	lines, err := readLines(filepath.Join(in, "CMOBJIN.txt"))
	if err != nil {
		return 16, err
	}
	f, w, err := create(out, "CMPRINT.txt")
	if err != nil {
		return 16, err
	}
	defer f.Close()
	defer w.Flush()
	screen := func(nro, tipo, opc, msg string) {
		fmt.Fprintln(w, "CLIM010M            CONSULTA Y BAJA DE CLIENTES")
		fmt.Fprintf(w, "  NRO. CLIENTE: %-8s  TIPO DOC: %-4s  OPCION: %-1s\n", nro, tipo, opc)
		fmt.Fprintf(w, "  %s\n\n", msg)
	}
	for _, l := range lines {
		if strings.HasPrefix(l, "%K") {
			if strings.TrimPrefix(l, "%K") == "PF3" {
				fmt.Fprintln(w, "*** FIN (PF3) ***")
				return 0, nil
			}
			continue
		}
		parts := strings.Split(l, ",")
		for len(parts) < 3 {
			parts = append(parts, "")
		}
		nroTxt, tipo, opc := strings.TrimSpace(parts[0]), strings.TrimSpace(parts[1]), strings.TrimSpace(parts[2])
		nro := strings.TrimLeft(nroTxt, "0")
		switch {
		case nro == "":
			screen(nroTxt, tipo, opc, "INGRESE EL NUMERO DE CLIENTE")
			continue
		case tipo != "DNI" && tipo != "CUIT" && tipo != "":
			screen(nroTxt, tipo, opc, "TIPO DE DOCUMENTO INVALIDO")
			continue
		}
		n := new(big.Int)
		n.SetString(nro, 10)
		switch opc {
		case "C":
		case "B":
			if n.Cmp(big.NewInt(1000)) < 0 {
				screen(nroTxt, tipo, opc, "CLIENTE INTERNO: NO SE PUEDE DAR DE BAJA")
				continue
			}
		default:
			screen(nroTxt, tipo, opc, "OPCION INVALIDA (C=CONSULTA, B=BAJA)")
			continue
		}
		c, ok := clientes[nro]
		if !ok {
			screen(nroTxt, tipo, opc, "CLIENTE INEXISTENTE")
			continue
		}
		if c.estado == "B" {
			screen(nroTxt, tipo, opc, "EL CLIENTE ESTA DADO DE BAJA")
			continue
		}
		msg := "CONSULTA OK"
		if opc == "B" {
			if err := grabar(out, "UPDATE", "CLIENTES", c, nro); err != nil {
				return 16, err
			}
			msg = "CLIENTE DADO DE BAJA"
		}
		fmt.Fprintf(w, "CLIENTE %8s %s\nDOCUMENTO %s %s\nLIMITE %s\n%s\n\n", nroTxt, c.nombre, c.tipoDoc, c.nroDoc, c.limite, msg)
	}
	fmt.Fprintln(w, "*** FIN DE DATOS DE ENTRADA ***")
	return 0, nil
}

// grabar hace el UPDATE. Con NTL_ADABAS=simulado no toca la base: deja lo que habría grabado en
// el work file de captura (NTL_ADABAS_WF), igual que la copia simulada que corre en el host.
var opn int

func grabar(out, op, vista string, c *cliente, nro string) error {
	nuevo := *c
	nuevo.estado = "B"
	if os.Getenv("NTL_ADABAS") != "simulado" {
		*c = nuevo
		return nil
	}
	f, err := os.OpenFile(filepath.Join(out, fmt.Sprintf("CMWKF%02s.txt", os.Getenv("NTL_ADABAS_WF"))), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()
	opn++
	limite := strings.ReplaceAll(nuevo.limite, ",", "")
	for _, kv := range [][2]string{{"NRO-CLIENTE", nro}, {"NOMBRE", nuevo.nombre}, {"TIPO-DOC", nuevo.tipoDoc},
		{"NRO-DOC", strings.TrimLeft(nuevo.nroDoc, "0")}, {"ESTADO", nuevo.estado}, {"LIMITE-CRED", limite}} {
		fmt.Fprintf(f, "%s;%d;%s;%s;%s\n", op, opn, vista, kv[0], kv[1])
	}
	return nil
}

// verificar simula el programa de verificación de precondiciones: cuenta en la base simulada
// los registros de cada FIND NUMBER del fuente generado.
func verificar(out string) (int, error) {
	src, err := os.ReadFile(os.Getenv("NTL_FUENTE"))
	if err != nil {
		return 16, err
	}
	f, w, err := create(out, "CMWKF01.txt")
	if err != nil {
		return 16, err
	}
	defer f.Close()
	re := regexp.MustCompile(`(?m)^F(\d+)\. FIND NUMBER \S+ WITH (\S+) = '?([^'\r\n]*)'?`)
	for _, m := range re.FindAllStringSubmatch(string(src), -1) {
		n, _ := strconv.Atoi(m[1])
		cnt := 0
		if m[2] == "NRO-CLIENTE" {
			if _, ok := clientes[strings.TrimLeft(m[3], "0")]; ok {
				cnt = 1
			}
		}
		fmt.Fprintf(w, "%04d%010d\n", n, cnt)
	}
	return 0, w.Flush()
}
