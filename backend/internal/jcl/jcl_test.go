package jcl

import "testing"

const job = `//CTAS020J JOB CLASS=A,MSGCLASS=X                                      00010000
//*----------------------------------------------
//*  APLICA LOS MOVIMIENTOS DEL DIA
//*----------------------------------------------
//BORRA    EXEC PGM=IEFBR14
//DD1      DD DSN=CTAS.MOVIM.APLICADOS,DISP=(MOD,DELETE)
//*  PROCESO PRINCIPAL
//PASO10   EXEC PGM=NATBATCH,REGION=0M
//CMWKF01  DD DSN=CTAS.MOVIM.DIA,DISP=SHR
//CMWKF02  DD DSN=CTAS.MOVIM.APLICADOS,
//            DISP=(NEW,CATLG)
//CMPRT01  DD SYSOUT=*
//CMSYNIN  DD DDNAME=SYSIN
//SYSIN    DD *
LOGON CTAS
CTAS0020
20261201
FIN
/*
//PASO20   EXEC PGM=NATBATCH
//CMSYNIN  DD *
LOGON CTAS
CTAS0030
CLIM0100
FIN
/*
`

func TestParse(t *testing.T) {
	known := func(n string) bool { return n == "CLIM0100" }
	steps := Parse("CTAS020J", job, known)
	if len(steps) != 2 {
		t.Fatalf("pasos: %+v", steps)
	}
	s := steps[0]
	if s.Job != "CTAS020J" || s.Step != "PASO10" || s.Library != "CTAS" || len(s.Programs) != 1 || s.Programs[0] != "CTAS0020" {
		t.Fatalf("paso 1: %+v", s)
	}
	if s.WorkFile(1) != "CTAS.MOVIM.DIA" || s.WorkFile(2) != "CTAS.MOVIM.APLICADOS" || s.DDs["CMPRT01"] != "SYSOUT=*" {
		t.Fatalf("DDs: %+v", s.DDs)
	}
	if s.Comment != "PROCESO PRINCIPAL" {
		t.Fatalf("comentario: %q", s.Comment)
	}
	// la segunda línea después de LOGON es un programa solo si se lo conoce
	if p := steps[1].Programs; len(p) != 2 || p[0] != "CTAS0030" || p[1] != "CLIM0100" {
		t.Fatalf("paso 2: %+v", p)
	}
	idx := Build(map[string]string{"CTAS020J": job}, known)
	if len(idx["CTAS0020"]) != 1 || len(idx["CLIM0100"]) != 1 {
		t.Fatalf("índice: %+v", idx)
	}
}
