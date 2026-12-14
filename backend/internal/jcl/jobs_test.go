package jcl

import "testing"

const cadena = `//CTASDIA  JOB (ACCT),'CIERRE DIARIO',CLASS=A
//*  ORDENA LOS MOVIMIENTOS
//SORT01   EXEC PGM=SORT
//SORTIN   DD DSN=CTAS.MOVIM.ENTRADA,DISP=SHR
//         DD DSN=CTAS.MOVIM.AJUSTES,DISP=SHR
//SORTOUT  DD DSN=&&MOVORD,DISP=(NEW,PASS),
//            SPACE=(CYL,(5,5)),UNIT=SYSDA
//SYSIN    DD *
  SORT FIELDS=(1,8,CH,A)
/*
//*  ACTUALIZA SALDOS
//PASO20   EXEC PGM=NATBATCH,COND=(4,LT)
//CMWKF01  DD DSN=&&MOVORD,DISP=(OLD,DELETE)
//CMWKF02  DD DSN=CTAS.SALDOS.DIA(+1),
//            DISP=(NEW,CATLG,DELETE)
//CMPRT01  DD SYSOUT=*
//CMSYNIN  DD *
LOGON CTAS
CTAS0020
FIN
/*
//PASO30   EXEC CTASPROC
//ENTRADA  DD DSN=CTAS.SALDOS.DIA(0),DISP=SHR
`

func TestJobCompleto(t *testing.T) {
	jobs := ParseJob("CTASDIA", cadena, nil)
	if len(jobs) != 1 || jobs[0].Name != "CTASDIA" || len(jobs[0].Steps) != 3 {
		t.Fatalf("jobs: %+v", jobs)
	}
	s := jobs[0].Steps
	if s[0].Pgm != "SORT" || len(s[0].DDs) != 4 || !s[0].DDs[1].Concat || s[0].DDs[1].Name != "SORTIN" || s[0].DDs[1].DSN != "CTAS.MOVIM.AJUSTES" {
		t.Fatalf("paso SORT: %+v", s[0])
	}
	if d := s[0].DDs[2]; !d.Temp || d.Role != RoleCreate {
		t.Fatalf("temporal: %+v", d)
	}
	if s[0].Comment != "ORDENA LOS MOVIMIENTOS" {
		t.Fatalf("comentario: %q", s[0].Comment)
	}
	if !s[1].Natural || s[1].Library != "CTAS" || len(s[1].Programs) != 1 || s[1].Programs[0] != "CTAS0020" || s[1].Cond != "(4,LT)" {
		t.Fatalf("paso Natural: %+v", s[1])
	}
	if d := s[1].DDs[1]; d.DSN != "CTAS.SALDOS.DIA" || d.Gen != "+1" || d.Disp != "NEW" || d.Role != RoleCreate {
		t.Fatalf("GDG con continuación: %+v", d)
	}
	if !s[2].Proc || s[2].Pgm != "CTASPROC" || s[2].DDs[0].Gen != "0" || s[2].DDs[0].Role != RoleRead {
		t.Fatalf("PROC: %+v", s[2])
	}
}
