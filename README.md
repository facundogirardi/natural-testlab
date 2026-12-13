# natural-testlab

Pruebas de regresión para programas **Natural / Adabas**, batch y online.

1. **Analiza** el fuente: el `DEFINE DATA` (con sus data areas), qué lee (work files, `INPUT` o mapas, parámetros), qué graba (work files, reportes), los accesos a Adabas y cada regla (`IF`, `DECIDE`, `ACCEPT/REJECT`, `IF NO RECORDS FOUND`) con lo que provoca (`REINPUT`, `TERMINATE`, rechazos, mensajes).
2. **Genera los casos de prueba** con sus archivos de entrada: el camino normal, un caso por regla, los valores límite de cada comparación, el archivo vacío y un lote completo. Lo esperado sale del fuente: el mensaje del `REINPUT`, el RC del `TERMINATE`, los textos que se graban.
3. **Ejecuta** los casos en el entorno que configures (mainframe con la Zowe CLI, o un comando local).
4. Arma un **reporte** en **Markdown** (también HTML imprimible y un ZIP con todo) con qué se probó, las entradas, las salidas y las verificaciones, para que el **usuario lo revise y dé el OK**.
5. Lo aprobado queda como **línea base**. Cuando se cambia el programa se vuelven a ejecutar los mismos casos y se compara cada salida campo por campo con la línea base: cualquier cambio de comportamiento queda marcado.

```
fuente .NSP + data areas ──▶ análisis ──▶ casos + archivos de entrada
                                               │
                                               ▼
                         ejecución (Zowe / comando) ──▶ salidas
                                               │
              ┌────────────────────────────────┴───────────────┐
     sin línea base: NUEVO                          con línea base: PASÓ / FALLÓ
     el usuario revisa y aprueba ──▶ línea base     (diferencias campo por campo)
```

> Los fuentes de `ejemplos/fuentes` y los datos de prueba son ficticios.

## Uso rápido (demo local)

Necesitás Go 1.27 y Node 24.

```bash
cd frontend && npm ci && npm run build && cd ..
cd backend
go run ./cmd/ntl importar ../ejemplos/fuentes/CTAS0020.NSP ../ejemplos/fuentes/CTAS020L.NSL
go run ./cmd/ntl importar ../ejemplos/fuentes/CLIM0100.NSP
STATIC_DIR=../frontend/dist go run ./cmd/ntl servir      # http://127.0.0.1:8080
```

La primera vez se crea `pruebas/ntl.json` configurado con **un simulador** (`cmd/ntl-sim`) que imita a los dos programas de ejemplo, para poder ver el ciclo completo sin mainframe. Para ver una regresión, aprobá una corrida y volvé a levantar el servidor con `NTL_SIM_BUG=1`: el simulador cambia `> 1000000` por `>= 1000000` y el caso del valor límite falla, con la diferencia en el reporte y en el work file.

## Línea de comandos

```
ntl analizar FUENTE [-I carpeta-data-areas] [-json]   muestra el análisis y los casos que generaría
ntl importar FUENTE [DATA-AREAS...]                   carga el programa y genera sus casos
ntl probar PROGRAMA [-casos C01,C02]                  ejecuta y compara con la línea base
ntl aprobar PROGRAMA CORRIDA -por NOMBRE [-comentario X] [-rechazar] [-casos ...]
ntl reporte PROGRAMA CORRIDA [-o reporte.md | -o reporte.html | -o paquete.zip]   (Markdown por defecto)
ntl preparar PROGRAMA -o CARPETA [-casos ...] [-hlq X]  arma entradas EBCDIC + JCL por caso, sin tocar el host
ntl servir                                            interfaz web
```

`ntl preparar` sirve para revisar (y hacer aprobar) exactamente lo que se mandaría al mainframe antes de mandarlo: deja `CASO/entradas/JOB.jcl`, los work files en EBCDIC y un `LEEME.txt` con los datasets a crear.

El analizador reconoce el estilo con prefijo `Ñ` (o `#`), `REDEFINE` en el nivel estándar (`1 REDEFINE #X`), `DECIDE ... VALUE` contra campos calculados (p. ej. `VALUE #V-PERIODO(1)`: el caso queda pendiente hasta que se complete el valor) y los batch con `INPUT` sin mapa (parámetro por CMOBJIN). En `esperado.registros` se puede fijar la cantidad exacta de registros de cada work file de salida.

`ntl probar` termina con **0** si todo pasó, **1** si algún caso falló o dio error y **3** si hay casos nuevos sin aprobar: sirve para meterlo en un pipeline o en el control de pases (no se promueve un programa con regresiones).

## Qué queda guardado

Todo es archivo, en la raíz de trabajo (`NTL_RAIZ`, por defecto `./pruebas`), para poder versionarlo o auditarlo:

```
pruebas/
  ntl.json                          configuración del entorno
  programas/CTAS0020/
    fuente/                         fuentes importados (y su SHA-256)
    analisis.json  casos.json
    corridas/20261213-003309/
      corrida.json                  resultado por caso, verificaciones, diferencias, aprobaciones
      C03/entradas/CMWKF01.txt ...  archivos de entrada usados (y JOB.jcl con Zowe)
      C03/salidas/CMPRT01.txt ...   salidas obtenidas, log.txt
    linea-base/C03/...              salidas aprobadas; linea-base.json dice de qué corrida y quién
    aprobaciones.json               historial de OKs y rechazos
```

Los casos generados se pueden **editar** (registros, pantallas, lo esperado) y se pueden **agregar casos manuales**. Si se vuelve a analizar el programa (por ejemplo, porque cambió), los casos editados o manuales se conservan.

## Batch y online

- **Batch**: cada work file de entrada se arma con los registros del caso (`CMWKF01`…), y se comparan los work files de salida y los reportes (`CMPRINT`, `CMPRTnn`).
- **Online**: se ejecuta en batch, con los datos de cada pantalla en `CMOBJIN` (un `INPUT` por línea, campos separados por el delimitador de entrada, y las teclas como `%K` + tecla, por ejemplo `%KPF3`). **Esto hay que validarlo en cada instalación** (parámetros `ID`, `CF`, `IM=D` y cómo responde el programa a la tecla de salida): está configurado en `online` de `ntl.json`. Los mapas con lógica propia (processing rules) pueden necesitar ajustes.
- **Subprogramas**: se genera un programa conductor (`NTLD...`, solapa Análisis) que lee los parámetros de un work file, hace el `CALLNAT` y graba lo devuelto. Hay que catalogarlo en la librería de pruebas.
- **Reglas sobre datos de Adabas**: el caso indica la **precondición** (qué registro tiene que existir o no existir). Si el valor no se puede deducir, el caso queda **a completar** y no se ejecuta hasta que alguien lo complete. Los datos de la base de pruebas los tiene que garantizar el equipo (o un job de carga previo).

## Adabas: simulado por defecto

Las pruebas **no graban en Adabas**: si el programa tiene `STORE`, `UPDATE` o `DELETE`, cada caso corre una **copia simulada** del fuente (`entradas/PROGRAMA-SIMULADO.NSP`) donde esas sentencias quedan comentadas con `*NTL` y en su lugar se graba, en el work file 32 (`adabas.work_file_simulacion` en `ntl.json`), una fila por campo con lo que se habría grabado: `operación; nro; vista; campo; valor`. Esa salida («Adabas SIMULADO») aparece en el reporte y se compara contra la línea base como cualquier otra, así que un cambio en lo que el programa grabaría también se detecta.

- **Solo cuando hace falta** (por ejemplo, el caso depende de volver a leer lo que grabó) se marca el caso **«Escribir en Adabas de verdad»**, con un **motivo** obligatorio que queda en el reporte. Ese caso corre el programa original.
- El análisis avisa cuando el programa vuelve a leer un archivo que graba, y cuando hace `CALLNAT`: lo que graben los subprogramas **no** se simula.
- En el mainframe la copia simulada se cataloga en una librería de prueba (`zowe.libreria_simulada`) y el job hace `LOGON` a esa librería. `ntl preparar` deja la copia y el JCL para revisarlos antes.
- Limitaciones: programas en modo reporte (sin `DEFINE DATA`) y `STORE`/`UPDATE` en la misma línea que otra sentencia (`IF ... STORE X`) no se pueden simular: el caso da error en vez de grabar.

## Ejecutar en el mainframe (Zowe)

Configurá la Zowe CLI con un perfil z/OSMF que funcione (`zowe zosmf check status`) y en `ntl.json`:

```json
{
  "runner": "zowe",
  "zowe": {
    "args_extra": ["--zosmf-profile", "desa"],
    "hlq": "USR1234.NTL",
    "job_card": ["//{job} JOB (ACCT),'NTL PRUEBA',CLASS=A,MSGCLASS=X,NOTIFY=&SYSUID"],
    "steplib": ["SAG.NAT.LOAD"],
    "natbatch": "NATBATCH",
    "parm": "IM=D,MADIO=0,MT=0,MAXCL=0",
    "libreria": "PRUEBAS",
    "libreria_simulada": "NTLSIM",
    "code_page": "cp037"
  }
}
```

Por cada caso se suben las entradas a `HLQ.programa.caso.CMWKFnn`, se arma un JCL con `NATBATCH`, se hace submit esperando el resultado, se toma el RC o el ABEND, se bajan el spool (`CMPRINT`, `CMPRTnn`, `JESMSGLG`, `JESYSMSG`) y los work files de salida. Los nombres de librerías, el nucleus y la clase de job son de cada instalación: el JCL generado queda en la carpeta del caso (`entradas/JOB.jcl`) para revisarlo.

Con Zowe los work files se graban y leen en binario (EBCDIC con la `code_page` indicada: zonados, empaquetados, binarios). Con el runner `comando` son líneas de texto de ancho fijo, legibles.

También existe `"runner": "comando"`: ejecuta cualquier programa local por caso, con las variables `NTL_PROGRAMA`, `NTL_CASO`, `NTL_ENTRADA`, `NTL_SALIDA` y `NTL_TIPO`; su código de salida es el RC. Sirve para usar otro mecanismo de ejecución (un script propio, Natural for Open Systems, etc.).

## Seguridad y confidencialidad

- **No tiene login.** Por defecto escucha solo en `127.0.0.1`. Para compartirlo, ponelo detrás de un proxy con autenticación corporativa (IAP, SSO) y definí `USER_HEADER` (por ejemplo `X-Goog-Authenticated-User-Email`): quien aprueba se toma de ese header y no del formulario, y la aprobación queda auditable.
- Los fuentes y los datos de prueba son **información de la empresa**: no los subas a servicios externos sin autorización. La herramienta no manda nada afuera; solo habla con el mainframe a través de tu Zowe CLI.
- Usá datos de prueba ficticios o enmascarados, nunca datos productivos de clientes.

## Docker

```bash
docker build -t natural-testlab .
docker run -p 8080:8080 -v ntl-datos:/data natural-testlab
```

La imagen trae la Zowe CLI y el simulador. Para el runner `zowe`, montá tu configuración (`-v ~/.zowe:/home/node/.zowe:ro`).

## Limitaciones

- El análisis es estático y por patrones: cubre las construcciones habituales de Natural reportando, en lugar de adivinar, lo que no entiende (solapa Análisis → advertencias). No reemplaza la revisión de un analista.
- Los casos cubren cada regla una vez y sus límites, no todas las combinaciones.
- Para comparar, se enmascaran fechas, horas, número de página y JOBID (`mascaras` en `ntl.json`); si los reportes tienen otros datos variables (secuencias, timestamps propios) agregá la expresión regular correspondiente.

## Desarrollo

```bash
cd backend && go vet ./... && go test ./...
cd frontend && npm run dev      # con el backend en :8080
```

Licencia MIT.
