# natural-testlab

Pruebas de regresión para programas **Natural / Adabas**, batch y online.

Le das el fuente de un programa y el testlab:

1. **Lo analiza**: el `DEFINE DATA` (con sus data areas), qué lee (work files, `INPUT`, mapas, parámetros), qué graba (work files, reportes, Adabas) y **cada validación** (`IF`, `DECIDE`, `MASK`, `ACCEPT/REJECT`, `IF NO RECORDS FOUND`) con lo que provoca (`REINPUT`, `TERMINATE`, rechazos, mensajes).
2. **Genera los casos de prueba para todas las validaciones**, con sus archivos de entrada: el camino normal, cada regla, los dos lados de cada límite, cada condición de un `AND` por separado, cada forma de romper una máscara, el archivo vacío y un lote completo. Lo esperado sale del fuente.
3. **Los ejecuta** en el mainframe (Zowe CLI) o con un comando local. Por defecto **no graba en Adabas**: los `STORE`/`UPDATE`/`DELETE` se simulan y queda registrado lo que se habría grabado.
4. Arma un **reporte en Markdown** con qué se probó, las entradas, las salidas y las verificaciones, y al lado una **carpeta de evidencia** con los archivos que leyó y grabó el programa en cada caso (originales y en CSV).
5. Lo que el usuario **aprueba** queda como **línea base**. Después de un cambio se corren los mismos casos y cada salida se compara campo por campo: cualquier cambio de comportamiento queda marcado.

```
fuente .NSP + data areas ──▶ análisis ──▶ casos + archivos de entrada
                                               │
                                               ▼
                    ejecución (Zowe / comando, Adabas simulado) ──▶ salidas
                                               │
              ┌────────────────────────────────┴───────────────┐
     sin línea base: NUEVO                          con línea base: PASÓ / FALLÓ
     el usuario revisa y aprueba ──▶ línea base     (diferencias campo por campo)
                                               │
                                               ▼
                            reporte.md + carpeta de evidencia
```

> Los fuentes de `ejemplos/fuentes` y todos los datos de prueba son ficticios.

## Contenido

- [Instalación](#instalación)
- [Tutorial: un batch de punta a punta](#tutorial-un-batch-de-punta-a-punta)
- [Ejemplo online con Adabas](#ejemplo-online-con-adabas)
- [Qué casos genera](#qué-casos-genera)
- [Editar casos y agregar casos propios](#editar-casos-y-agregar-casos-propios)
- [Adabas: simulado o real](#adabas-simulado-o-real)
- [Reporte y evidencia](#reporte-y-evidencia)
- [Ejecutar en el mainframe](#ejecutar-en-el-mainframe)
- [Línea de comandos](#línea-de-comandos)
- [Configuración (`ntl.json`)](#configuración-ntljson)
- [Usarlo en un pipeline o en el control de pases](#usarlo-en-un-pipeline-o-en-el-control-de-pases)
- [Seguridad](#seguridad) · [Docker](#docker) · [Limitaciones](#limitaciones) · [Desarrollo](#desarrollo)

## Instalación

Necesitás **Go 1.27** y, para la interfaz web, **Node 24**.

```bash
git clone https://github.com/facundogirardi/natural-testlab.git
cd natural-testlab
cd frontend && npm ci && npm run build && cd ..     # interfaz web (opcional)
cd backend && go build -o ntl ./cmd/ntl              # en Windows: ntl.exe
```

Los ejemplos de abajo usan `go run ./cmd/ntl` desde `backend/`; con el binario compilado es lo mismo con `./ntl`.

La **raíz de trabajo** (donde se guardan programas, casos, corridas y la configuración) es la variable `NTL_RAIZ`, por defecto `./pruebas`. La primera vez se crea `ntl.json` apuntando a un **simulador** (`cmd/ntl-sim`) que imita a los programas de ejemplo, así se puede ver el ciclo completo sin mainframe.

## Tutorial: un batch de punta a punta

`ejemplos/fuentes/CTAS0020.NSP` lee movimientos de un work file, valida cuenta, tipo e importe, graba los aplicados en el work file 2 y los rechazados en el 3, y marca los importes de más de 1.000.000 para autorización.

### 1. Ver qué entiende del programa

```bash
cd backend
go run ./cmd/ntl analizar ../ejemplos/fuentes/CTAS0020.NSP
```

```
CTAS0020 · batch (lee 1 work file(s) y no tiene INPUT)
  entrada  work file 1  LRECL 26   #CUENTA, #TIPO, #IMPORTE, #FECHA
  salida   work file 2  LRECL 19   #A-CUENTA, #A-TIPO, #A-IMPORTE, #A-MARCA
  salida   work file 3  LRECL 40   #R-CUENTA, #R-MOTIVO

Reglas (8):
  R1   línea 25   [entrada] IF #CUENTA = ' '
         → MOVE 'CUENTA EN BLANCO' TO #R-MOTIVO
         → WRITE WORK FILE 3
  R2   línea 30   [entrada] IF #TIPO NE 'D' AND #TIPO NE 'C'
  R3   línea 35   [entrada] IF #IMPORTE <= 0
  R4   línea 41   [entrada] IF #IMPORTE > 1000000
  ...
Casos (16):
  C01 vacio        Archivo de entrada vacío
  C02 nominal      Registro válido (camino normal)
  C03 regla        Validación R1: #CUENTA = (blanco)
  C04 regla        Validación R2: #TIPO = P
  C05 condicion    Validación R2 sin la condición 2 (#TIPO != 'C'): #TIPO = C (no se tiene que cumplir)
  C06 regla        Validación R3: #IMPORTE = 0
  C07 limite       Límite de #IMPORTE <= 0: #IMPORTE = -0.01 (se tiene que cumplir)
  C08 limite       Límite de #IMPORTE <= 0: #IMPORTE = 0.01 (no se tiene que cumplir)
  C09 regla        Regla R4: #IMPORTE = 1000000.01
  C10 limite       Límite de #IMPORTE > 1000000: #IMPORTE = 1000000 (no se tiene que cumplir)
  ...
```

`analizar` no guarda nada: sirve para mirar antes de importar. Con `-json` da el análisis y los casos completos.

### 2. Importarlo (se guardan el fuente, el análisis y los casos)

```bash
go run ./cmd/ntl importar ../ejemplos/fuentes/CTAS0020.NSP ../ejemplos/fuentes/CTAS020L.NSL
# CTAS0020 importado: batch, 16 casos, 8 reglas.
```

Si el programa usa data areas (`LOCAL USING CTAS020L`), pasalas en el mismo comando.

### 3. Correr los casos

```bash
go run ./cmd/ntl probar CTAS0020
```

```
Corrida 20261213-103000 · comando local · 16 casos

  NUEVO    C01  Archivo de entrada vacío
  NUEVO    C02  Registro válido (camino normal)
  ...
Pasaron 0 · fallaron 0 · error 0 · nuevos 16 · omitidos 0
Reporte: ntl reporte CTAS0020 20261213-103000 -o CTAS0020-20261213-103000.md
Hay casos nuevos: revisalos y aprobalos con  ntl aprobar CTAS0020 20261213-103000 -por "Nombre"
```

La primera vez todo sale **NUEVO**: todavía no hay nada aprobado contra qué comparar. Igual se controla lo que se deriva del fuente (el mensaje de rechazo, el work file donde tiene que caer el registro, el RC).

### 4. Generar el reporte y la evidencia

```bash
go run ./cmd/ntl reporte CTAS0020 20261213-103000 -o CTAS0020-20261213-103000.md
# Evidencia: CTAS0020-20261213-103000-evidencia (... archivos)
```

Deja el reporte en Markdown y, al lado, la carpeta `CTAS0020-20261213-103000-evidencia/` con las entradas y salidas de cada caso (ver [Reporte y evidencia](#reporte-y-evidencia)).

### 5. Revisar y aprobar

Quien conoce el negocio revisa el reporte y da el OK:

```bash
go run ./cmd/ntl aprobar CTAS0020 20261213-103000 -por "Ana Gómez" -comentario "Revisado con el usuario"
```

También se puede aprobar caso por caso (`-casos C01,C03`) o rechazar (`-rechazar`). Lo aprobado pasa a ser la **línea base**.

### 6. Cambiar el programa y detectar la regresión

El simulador de ejemplo tiene un "cambio" preparado: con `NTL_SIM_BUG=1` el límite de autorización pasa de `> 1000000` a `>= 1000000`.

```bash
NTL_SIM_BUG=1 go run ./cmd/ntl probar CTAS0020
```

```
  PASO     C01  Archivo de entrada vacío
  ...
  FALLO    C10  Límite de #IMPORTE > 1000000: #IMPORTE = 1000000 (no se tiene que cumplir)
           ✖ No aparece "REQUIERE AUTORIZACION" (apareció en una salida)
           ✖ reporte 1 (CMPRT01) distinto de la línea base
           ✖ work file de salida 2 (#A-CUENTA, #A-TIPO, #A-IMPORTE, #A-MARCA) distinto de la línea base

Pasaron 15 · fallaron 1 · error 0 · nuevos 0 · omitidos 0
```

El caso de valor límite atrapa el cambio, y el reporte muestra la diferencia campo por campo contra la línea base (`#A-MARCA` pasa de blanco a `A`). `ntl probar` termina con código 1.

### Lo mismo desde la web

```bash
STATIC_DIR=../frontend/dist go run ./cmd/ntl servir      # http://127.0.0.1:8080
```

En la web se importan fuentes, se ven el análisis y los casos, se editan casos, se ejecuta (todos o los seleccionados, eligiendo Adabas simulado o real), se revisa cada salida contra la línea base y se aprueba. Desde una corrida se descarga el reporte `.md`, el HTML imprimible o el paquete `.zip` con todo.

## Ejemplo online con Adabas

`ejemplos/fuentes/CLIM0100.NSP` es una pantalla de consulta y baja de clientes: hace `FIND` en `CLIENTES` y, con la opción `B`, un `UPDATE`.

```bash
go run ./cmd/ntl importar ../ejemplos/fuentes/CLIM0100.NSP
go run ./cmd/ntl probar CLIM0100
```

- Los online se ejecutan en batch: cada pantalla del caso va como una línea de `CMOBJIN` (`12345,DNI,B`) y las teclas como `%KPF3`.
- El `UPDATE` **no se ejecuta**: corre una copia del programa que, en su lugar, deja lo que habría grabado. En el reporte aparece así:

| # | operación | nro | vista | campo | valor |
|---|---|---|---|---|---|
| 1 | `UPDATE` | `1` | `CLIENTES` | `NRO-CLIENTE` | `12345` |
| 5 | `UPDATE` | `1` | `CLIENTES` | `ESTADO` | `B` |
| 6 | `UPDATE` | `1` | `CLIENTES` | `LIMITE-CRED` | `150000.00` |

Para que esa corrida grabe de verdad: `go run ./cmd/ntl probar CLIM0100 -adabas real` (ver [Adabas: simulado o real](#adabas-simulado-o-real)).

## Qué casos genera

Para cada validación que depende de la entrada, el testlab arma todos estos casos (cambiando solo lo necesario respecto del camino normal, para que cada caso pruebe una sola cosa):

| Tipo | Qué cubre | Ejemplo |
|---|---|---|
| `nominal` | Un registro (o pantalla) que no dispara ninguna validación | `#TIPO = D`, `#IMPORTE = 1500` |
| `vacio` | Archivo de entrada sin registros | totales en cero, sin cancelar |
| `regla` | Cada `IF`, cada `VALUE` de un `DECIDE`, el `NONE`, cada `WHEN`, `ACCEPT/REJECT`; en un `OR`, una variante por condición | `#TIPO = P` → `TIPO DE MOVIMIENTO INVALIDO` |
| `limite` | Cada comparación numérica en el valor −ε, el valor y +ε (y las dos puntas de un `THRU`), diciendo si la regla se tiene que cumplir o no | `#IMPORTE = 1000000` (no) · `1000000.01` (sí) |
| `condicion` | En un `AND`, cada condición en falso con las demás en verdadero: prueba que cada una pesa | `#TIPO = C` en `NE 'D' AND NE 'C'` |
| `formato` | Cada `MASK`: un valor que la cumple y uno por cada forma de romperla | `MASK (YYYYMMDD)`: mes 13, día 32, 31 de abril, vacío |
| `lote` | Todos los registros juntos (totales, contadores, cortes) y, si hay `TERMINATE`, un lote solo con rechazados | `TERMINATE 8` |
| `precondicion` | Reglas sobre datos de Adabas (`IF NO RECORDS FOUND`, campos de la vista): dicen qué tiene que existir en la base de prueba | "En CLIENTES NO debe existir NRO-CLIENTE = 99999999" |

Lo esperado se deriva del fuente: el texto del `REINPUT` o del `MOVE` al campo de mensaje, el work file donde cae el registro, el RC del `TERMINATE`. Lo que no se puede deducir queda en **"A verificar por el usuario"** y se valida al aprobar.

Si un valor no se puede calcular (por ejemplo, un `VALUE #V-PERIODO(1)` contra un vector que arma el programa), el caso queda **a completar** y no se ejecuta hasta que alguien carga el dato.

El analizador entiende los estilos habituales: prefijo `#` o `Ñ`, `REDEFINE` en el nivel estándar (`1 REDEFINE #X`), `DECIDE ... VALUE` contra campos calculados, batch con `INPUT` sin mapa (parámetros por `CMOBJIN`) y máscaras con separadores (`MASK (DD/MM/YYYY)`).

## Editar casos y agregar casos propios

Los casos están en `pruebas/programas/PROGRAMA/casos.json` y se editan desde la web (registros, pantallas, lo esperado, precondiciones) o a mano. Un caso manual para un batch con parámetro:

```json
{
  "id": "M01",
  "titulo": "Cambio de año (proceso 202601)",
  "que_prueba": "Con proceso en enero el vector cruza de año: 202512 va al work file 2.",
  "tipo": "limite",
  "pantallas": [{ "#PERIODO-PROCESO": "202601" }],
  "work_files": {
    "1": [{ "#CUENTA": "0000012345", "#PERIODO": "202512", "#IMPORTE": "150.00" }]
  },
  "esperado": {
    "rc": 0,
    "registros": { "2": 1, "26": 0 },
    "textos": ["FIN NORMAL"],
    "notas": ["Revisar que el registro salga sin modificar."]
  },
  "origen": "manual"
}
```

- `registros`: cantidad **exacta** de registros por work file de salida (`min_registros` para un mínimo).
- `textos` / `textos_ausentes`: textos que tienen que aparecer (o no) en alguna salida.
- `adabas_real` + `adabas_motivo`: ver la sección siguiente.

Si el programa cambia y se vuelve a importar, los casos **editados y manuales se conservan**; los generados se regeneran.

## Adabas: simulado o real

**Por defecto las pruebas no graban en Adabas.** Si el programa tiene `STORE`, `UPDATE` o `DELETE`, cada caso corre una **copia simulada** del fuente (`entradas/PROGRAMA-SIMULADO.NSP`):

- esas sentencias quedan comentadas con `*NTL`;
- en su lugar se graba en el work file 32 una fila por campo con lo que se habría grabado (`operación; nro; vista; campo; valor`);
- esa salida («Adabas SIMULADO») va al reporte y a la línea base: si un cambio altera lo que el programa grabaría, también se detecta.

**Cómo decidir si se graba o no**, de lo más general a lo más puntual:

| Dónde | Cómo | Alcance |
|---|---|---|
| `ntl.json` | `"adabas": { "modo": "simulado" }` o `"real"` | valor por defecto de todas las corridas |
| Línea de comandos | `ntl probar PROGRAMA -adabas real` (o `simulado`) | esa corrida |
| Web | selector **Adabas: simulado / real** junto a "Ejecutar" (pide confirmación para real) | esa corrida |
| Caso | `"adabas_real": true` con `"adabas_motivo"` obligatorio (en la web: "Escribir en Adabas de verdad") | solo ese caso, aunque la corrida sea simulada |

El modo queda registrado en la corrida y en el reporte ("Adabas: simulado" o "⚠ Adabas: REAL"). Si la línea base se aprobó en un modo y la corrida es en el otro, la captura del simulado no cuenta como diferencia.

Cuándo conviene grabar de verdad: cuando el caso depende de volver a leer lo que grabó. El análisis avisa cuando el programa lee un archivo después de grabarlo y cuando hace `CALLNAT` (lo que graben los subprogramas **no** se simula).

Lo que no se puede simular da error en vez de grabar: programas en modo reporte (sin `DEFINE DATA`) y un `STORE`/`UPDATE` en la misma línea que otra sentencia (`IF ... STORE X`).

En el mainframe la copia simulada se cataloga en una librería de prueba (`zowe.libreria_simulada`) y el job hace `LOGON` a esa librería.

## Reporte y evidencia

```bash
ntl reporte PROGRAMA CORRIDA -o reporte.md      # Markdown + carpeta de evidencia (por defecto)
ntl reporte PROGRAMA CORRIDA -o reporte.html    # HTML imprimible
ntl reporte PROGRAMA CORRIDA -o paquete.zip     # todo junto: reporte.md, reporte.html, evidencia, JSON
```

El **reporte** tiene: qué se analizó, el resumen de casos, y por cada caso qué prueba, las entradas, las salidas, las verificaciones y la comparación con la línea base; al final, el espacio para la conformidad del usuario.

La **evidencia** son los archivos reales de cada caso, y el reporte los enlaza:

```
reporte-evidencia/
  C03/
    entradas/CMWKF01.txt         el work file tal como entró al programa
    entradas/CMWKF01.csv         el mismo, legible: un campo por columna
    entradas/JOB.jcl             el JCL (con Zowe)
    salidas/CMWKF03.txt          el work file tal como lo grabó el programa
    salidas/CMWKF03.csv          el mismo en CSV (abre en Excel; útil si el original está en EBCDIC)
    salidas/CMPRINT.txt          reportes y pantallas
    salidas/CMWKF32.txt/.csv     lo que se habría grabado en Adabas (si es simulado)
    log.txt                      log de la ejecución
```

## Ejecutar en el mainframe

### Revisar antes de mandar: `ntl preparar`

```bash
ntl preparar CTAS0020 -o paquete-host
```

Arma, **sin conectarse al host**, por cada caso: las entradas en EBCDIC, el `JOB.jcl` y (si el programa graba en Adabas) la copia simulada a catalogar, más un `LEEME.txt` con los datasets que se crearían. Sirve para revisar y hacer aprobar exactamente lo que se va a mandar.

### Correr con Zowe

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

Por cada caso se suben las entradas a `HLQ.PROGRAMA.CASO.CMWKFnn`, se arma el JCL con `NATBATCH`, se hace submit esperando el resultado, se toma el RC o el ABEND y se bajan el spool (`CMPRINT`, `CMPRTnn`, `JESMSGLG`, `JESYSMSG`) y los work files de salida. Los work files viajan en binario (EBCDIC con la `code_page`: zonados, empaquetados, binarios).

### Otro mecanismo: `"runner": "comando"`

Ejecuta un programa local por caso con las variables `NTL_PROGRAMA`, `NTL_CASO`, `NTL_ENTRADA`, `NTL_SALIDA`, `NTL_TIPO`, `NTL_ADABAS` (`simulado`/`real`), `NTL_FUENTE` (la copia simulada) y `NTL_ADABAS_WF`. Lee las entradas de `NTL_ENTRADA` (`CMWKF01.txt`, `CMOBJIN.txt`), deja las salidas en `NTL_SALIDA` y su código de salida es el RC. Sirve para un script propio, Natural for Open Systems, o un modelo del programa para validar los casos antes de ir al host.

## Línea de comandos

```
ntl analizar FUENTE [-I carpeta-data-areas] [-json]     muestra el análisis y los casos que generaría
ntl importar FUENTE [DATA-AREAS...]                     carga el programa y genera sus casos
ntl probar PROGRAMA [-casos C01,C02] [-adabas simulado|real]
                                                        ejecuta y compara con la línea base
ntl aprobar PROGRAMA CORRIDA -por NOMBRE [-comentario X] [-rechazar] [-casos ...]
ntl reporte PROGRAMA CORRIDA [-o reporte.md | reporte.html | paquete.zip]
ntl preparar PROGRAMA -o CARPETA [-casos ...] [-hlq X]  entradas EBCDIC + JCL por caso, sin tocar el host
ntl servir                                              interfaz web (http://127.0.0.1:8080)
```

## Configuración (`ntl.json`)

```json
{
  "runner": "comando",
  "comando": { "args": ["./mi-programa", "{programa}"], "timeout_seg": 120 },
  "zowe": { "...": "ver Ejecutar en el mainframe" },
  "online": { "delimitador": ",", "prefijo_tecla": "%K" },
  "adabas": { "modo": "simulado", "work_file_simulacion": 32 },
  "mascaras": ["\\b\\d{2}/\\d{2}/\\d{2,4}\\b", "\\b\\d{2}:\\d{2}(:\\d{2})?\\b", "\\bPAGE\\s+\\d+\\b"]
}
```

- `online`: cómo se arma `CMOBJIN` para los online. **Hay que validarlo en cada instalación** (parámetros `ID`, `CF`, `IM=D`, la tecla de salida).
- `adabas.modo`: `simulado` (por defecto) o `real`. `work_file_simulacion`: dónde queda la captura (que el programa no lo use).
- `mascaras`: expresiones regulares de lo que cambia en cada corrida (fecha, hora, página, JOBID). Se reemplazan antes de comparar con la línea base.

Variables de entorno de `ntl servir`: `NTL_RAIZ`, `HOST` (por defecto `127.0.0.1`), `PORT` (por defecto `8080`), `STATIC_DIR` (la web compilada), `USER_HEADER` (ver Seguridad).

## Usarlo en un pipeline o en el control de pases

`ntl probar` termina con **0** si todo pasó, **1** si algún caso falló o dio error y **3** si hay casos nuevos sin aprobar:

```bash
ntl probar CTAS0020 -adabas simulado
case $? in
  0) echo "Sin regresiones" ;;
  3) echo "Hay casos nuevos: revisar y aprobar antes del pase"; exit 1 ;;
  *) echo "REGRESIÓN: no promover"; exit 1 ;;
esac
```

## Qué queda guardado

Todo es archivo, en la raíz de trabajo, para poder versionarlo o auditarlo:

```
pruebas/
  ntl.json                          configuración del entorno
  programas/CTAS0020/
    fuente/                         fuentes importados (y su SHA-256)
    analisis.json  casos.json
    corridas/20261213-103000/
      corrida.json                  resultado por caso, modo Adabas, verificaciones, diferencias
      C03/entradas/ ...             archivos de entrada usados (y JOB.jcl, copia simulada)
      C03/salidas/ ...              salidas obtenidas, log.txt
    linea-base/C03/...              salidas aprobadas; linea-base.json dice de qué corrida y quién
    aprobaciones.json               historial de OKs y rechazos
```

## Seguridad

- **No tiene login.** Por defecto escucha solo en `127.0.0.1`. Para compartirlo, ponelo detrás de un proxy con autenticación corporativa (IAP, SSO) y definí `USER_HEADER` (por ejemplo `X-Goog-Authenticated-User-Email`): quien aprueba se toma de ese header y no del formulario.
- Los fuentes y los datos de prueba son **información de la empresa**: no los subas a servicios externos sin autorización. La herramienta no manda nada afuera; solo habla con el mainframe a través de tu Zowe CLI.
- Usá datos de prueba ficticios o enmascarados, nunca datos productivos de clientes.
- Guardá la raíz de trabajo (fuentes, casos, evidencia) en un repositorio **privado** de la empresa, no en este.

## Docker

```bash
docker build -t natural-testlab .
docker run -p 8080:8080 -v ntl-datos:/data natural-testlab
```

La imagen trae la Zowe CLI y el simulador. Para el runner `zowe`, montá tu configuración (`-v ~/.zowe:/home/node/.zowe:ro`).

## Limitaciones

- El análisis es estático y por patrones: cubre las construcciones habituales y reporta, en lugar de adivinar, lo que no entiende (advertencias del análisis). No reemplaza la revisión de un analista.
- Los casos cubren cada validación, sus límites y cada condición por separado, no todas las combinaciones posibles entre validaciones distintas.
- Las validaciones contra valores que calcula el programa (vectores, fechas del sistema) quedan a completar.
- La copia con Adabas simulado se genera con `COMPRESS` + `WRITE WORK FILE`: catalogala una vez en la librería de prueba de tu instalación para validarla antes de confiar en ella.

## Desarrollo

```bash
cd backend && go vet ./... && go test ./...
cd frontend && npm run dev      # con el backend en :8080
```

Licencia MIT.
