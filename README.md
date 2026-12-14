# natural-testlab

Pruebas de regresión para programas **Natural / Adabas**, batch y online.

Le das el fuente de un programa y el testlab:

1. **Lo analiza**: el `DEFINE DATA` (con sus data areas), qué lee (work files, `INPUT`, mapas, parámetros), qué graba (work files, reportes, Adabas) y **cada validación** (`IF`, `DECIDE`, `MASK`, `ACCEPT/REJECT`, `IF NO RECORDS FOUND`) con lo que provoca (`REINPUT`, `TERMINATE`, rechazos, mensajes).
2. **Revisa el código** y explica el programa: un párrafo con **qué hace**, sus **relaciones** (subrutinas, subprogramas, data areas, mapas, archivos Adabas, work files) y un reporte de **hallazgos**: variables sin uso o sin valor, validaciones cruzadas que se contradicen o dejan ramas muertas, campos sin validación, incongruencias de formato, truncamientos, código inalcanzable y riesgos con Adabas.
3. **Genera los casos de prueba para todas las validaciones**, con sus archivos de entrada: el camino normal, cada regla, los dos lados de cada límite, cada condición de un `AND` por separado, cada forma de romper una máscara, el archivo vacío y un lote completo. Lo esperado sale del fuente.
4. **Detecta los campos que el programa no valida** y que lo pueden romper (numéricos usados en cuentas sin `IS (N..)`, claves de búsqueda en Adabas, fechas sin `MASK`) y genera casos de **robustez** con datos inválidos: letras en un numérico, blancos, fechas inexistentes.
5. **Los ejecuta** en el mainframe (Zowe CLI por RSE o z/OSMF, siempre con confirmación) o con un comando local. Por defecto **no graba en Adabas**: los `STORE`/`UPDATE`/`DELETE` se simulan y queda registrado lo que se habría grabado. Las precondiciones de Adabas se pueden verificar antes con un programa de solo lectura.
6. Arma un **reporte en Markdown** con la cobertura, qué se probó, las entradas, las salidas y las verificaciones, y un **paquete .zip** con los archivos que leyó y grabó el programa en cada caso (originales y en CSV). La conformidad del usuario se gestiona por mail con esos dos archivos.
7. Las salidas correctas se fijan como **línea base**. Después de un cambio se reimporta el fuente (el testlab muestra el **impacto**: reglas, campos y casos que cambiaron), se corren los mismos casos y cada salida se compara campo por campo.
8. Arma la **documentación**: el análisis técnico y un **documento funcional** para el área usuaria (objetivo, reglas de negocio, casos de uso, escenarios de aceptación y plantilla para pedir un cambio), en **Word, PDF o Markdown**.
9. Con la **aplicación entera** cargada (programas, data areas, mapas, DDMs y JCL) muestra el **sistema**: quién llama a quién, qué programas leen y graban cada archivo Adabas, en qué job corre cada programa, y responde «¿a quién afecta si cambio esto?».
10. Corre **muchos programas a la vez** (`ntl probar -todos -paralelo 8`, o desde la web) con un resumen por programa, para una regresión completa antes de un pase.
11. Sirve para **saber todo** de la aplicación desde un solo lugar: una **búsqueda global** (programas, campos, archivos, textos de mensajes, jobs, datasets), el **árbol de llamadas** de cada programa, el **rastreo de un campo** (de dónde le llega el valor, dónde decide, a dónde va y qué otros programas lo usan) y la **cadena de cada job** con quién crea y quién lee cada dataset. Todo con **diagramas** de cajas y flechas, que también van en los documentos.

```
fuente .NSP + data areas ──▶ análisis ──▶ casos + archivos de entrada
                                               │
                                               ▼
                    ejecución (Zowe / comando, Adabas simulado) ──▶ salidas
                                               │
              ┌────────────────────────────────┴───────────────┐
     sin línea base: NUEVO                          con línea base: PASÓ / FALLÓ
     salidas correctas ──▶ línea base               (diferencias campo por campo)
                                               │
                                               ▼
                     reporte.md + paquete .zip (entradas y salidas) ──▶ conformidad por mail
```

> Los fuentes de `ejemplos/` (programas, la biblioteca de ejemplo con sus JCL y DDMs) y todos los datos de prueba son ficticios.

## Contenido

- [Instalación](#instalación) · [Arranque rápido: un solo comando](#arranque-rápido-un-solo-comando)
- [Tutorial: un batch de punta a punta](#tutorial-un-batch-de-punta-a-punta)
- [Ejemplo online con Adabas](#ejemplo-online-con-adabas)
- [Qué casos genera](#qué-casos-genera)
- [Campos sin validar y casos de robustez](#campos-sin-validar-y-casos-de-robustez)
- [Análisis del programa y revisión del código](#análisis-del-programa-y-revisión-del-código)
- [Documento funcional](#documento-funcional) (Word, PDF o Markdown)
- [Sistema: biblioteca entera e impacto](#sistema-biblioteca-entera-e-impacto)
- [Explorar: búsqueda, árbol de llamadas, campos, jobs y datasets](#explorar-búsqueda-árbol-de-llamadas-campos-jobs-y-datasets)
- [Cobertura](#cobertura)
- [Impacto de un cambio de fuente](#impacto-de-un-cambio-de-fuente)
- [Editar casos y agregar casos propios](#editar-casos-y-agregar-casos-propios)
- [Adabas: simulado o real](#adabas-simulado-o-real)
- [Precondiciones de Adabas](#precondiciones-de-adabas)
- [Reporte y evidencia](#reporte-y-evidencia)
- [Varios programas a la vez](#varios-programas-a-la-vez)
- [Ejecutar en el mainframe](#ejecutar-en-el-mainframe) · [Primera prueba con Zowe, paso a paso](#primera-prueba-con-zowe-paso-a-paso)
- [Calibrar el analizador con tus fuentes](#calibrar-el-analizador-con-tus-fuentes)
- [Línea de comandos](#línea-de-comandos)
- [Configuración (`ntl.json`)](#configuración-ntljson)
- [Usarlo en un pipeline o en el control de pases](#usarlo-en-un-pipeline-o-en-el-control-de-pases)
- [API](#api)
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

### Arranque rápido: un solo comando

Desde la carpeta del repositorio:

| Sistema | Comando |
|---|---|
| Windows (doble clic o consola) | `iniciar.cmd` |
| Windows PowerShell | `.\iniciar.ps1` |
| Linux, Mac o Git Bash | `./iniciar.sh` |

Compila lo que haga falta (la primera vez instala las dependencias de la web; después, solo si cambió algún fuente), levanta el servidor y abre el navegador en `http://127.0.0.1:8080`. **Ctrl+C** lo detiene. Si ya está corriendo, solo abre el navegador.

| Opción (PowerShell · bash) | Qué hace |
|---|---|
| `-Demo` · `--demo` | Carga la **biblioteca de ejemplo** (`ejemplos/biblioteca`: un menú, un subprograma, tres batch, dos jobs encadenados, DDMs) en `pruebas-demo/`, para ver todo funcionando sin fuentes propios |
| `-Raiz D:\testlab` · `--raiz DIR` | Otra raíz de trabajo (por defecto `./pruebas` o `NTL_RAIZ`) |
| `-Puerto 9090` · `--puerto 9090` | Otro puerto |
| `-Desarrollo` · `--desarrollo` | Además levanta Vite con recarga en caliente en `:5173` (para modificar la web) |
| `-Recompilar` · `--recompilar` | Fuerza la compilación de la web y del backend |
| `-SinNavegador` · `--sin-navegador` | No abre el navegador |

El ejecutable queda en `bin/` y no se sube al repositorio.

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
Casos (18):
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
  C17 robustez     Campo sin validar #IMPORTE: dato no numérico (letras)
  C18 robustez     Campo sin validar #IMPORTE: campo en blancos
```

`analizar` no guarda nada: sirve para mirar antes de importar. Con `-json` da el análisis y los casos completos.

### 2. Importarlo (se guardan el fuente, el análisis y los casos)

```bash
go run ./cmd/ntl importar ../ejemplos/fuentes/CTAS0020.NSP ../ejemplos/fuentes/CTAS020L.NSL
# CTAS0020 importado: batch, 18 casos, 8 reglas.
# Cobertura: 100% (8/8 reglas con caso listo, 3/4 campos sin riesgo; con riesgo: #IMPORTE)
```

Si el programa usa data areas (`LOCAL USING CTAS020L`), pasalas en el mismo comando.

### 3. Correr los casos

```bash
go run ./cmd/ntl probar CTAS0020
```

```
Corrida 20261213-103000 · comando local · 18 casos

  NUEVO    C01  Archivo de entrada vacío
  NUEVO    C02  Registro válido (camino normal)
  ...
Pasaron 0 · fallaron 0 · error 0 · nuevos 18 · omitidos 0
Reporte: ntl reporte CTAS0020 20261213-103000 -o CTAS0020-20261213-103000.md
Hay casos nuevos: si las salidas son correctas, fijalas como línea base con  ntl aprobar CTAS0020 20261213-103000 -por "Nombre"
```

La primera vez todo sale **NUEVO**: todavía no hay línea base contra qué comparar. Igual se controla lo que se deriva del fuente (el mensaje de rechazo, el work file donde tiene que caer el registro, el RC).

### 4. Generar el reporte y la evidencia

```bash
go run ./cmd/ntl reporte CTAS0020 20261213-103000 -o CTAS0020-20261213-103000.md
# Evidencia: CTAS0020-20261213-103000-evidencia (... archivos)
```

Deja el reporte en Markdown y, al lado, la carpeta `CTAS0020-20261213-103000-evidencia/` con las entradas y salidas de cada caso (ver [Reporte y evidencia](#reporte-y-evidencia)).

### 5. Mandar al usuario y fijar la línea base

El reporte `.md` y el paquete `.zip` (`-o CTAS0020-20261213-103000.zip`) se mandan por mail al usuario para su conformidad. Cuando las salidas son correctas, se fijan como **línea base**:

```bash
go run ./cmd/ntl aprobar CTAS0020 20261213-103000 -por "Ana Gómez"
```

También se puede fijar caso por caso (`-casos C01,C03`).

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

Pasaron 17 · fallaron 1 · error 0 · nuevos 0 · omitidos 0
```

El caso de valor límite atrapa el cambio, y el reporte muestra la diferencia campo por campo contra la línea base (`#A-MARCA` pasa de blanco a `A`). `ntl probar` termina con código 1.

### Lo mismo desde la web

```bash
STATIC_DIR=../frontend/dist go run ./cmd/ntl servir      # http://127.0.0.1:8080
```

En la web se importan fuentes, se ven el análisis (con los campos de entrada y qué valida el programa de cada uno, y las precondiciones de Adabas), la cobertura, el impacto del último cambio de fuente y los casos; se editan casos, se ejecuta (todos o los seleccionados, eligiendo Adabas simulado o real), se revisa cada salida contra la línea base y se fija la línea base. Desde una corrida se descarga el reporte `.md` y el paquete `.zip` con las entradas y salidas.

Lo que hay en la web, de un vistazo:

| Pantalla | Qué tiene |
|---|---|
| **Programas** (`#/`) | La lista (buscador, filtro por tipo, paginada para miles), cargar un programa, **cargar una biblioteca entera** (carpeta), **ejecutar varios programas a la vez** (seleccionados, filtrados o todos) y bajar el análisis o el documento funcional de cada uno. |
| **Programa** → Resumen | Qué hace (en castellano), relaciones, **quién lo usa y en qué job corre**, y los campos del DDM de cada archivo. |
| **Programa** → Revisión del código | Hallazgos por severidad y categoría, con sugerencia; **«No es un problema»** para descartar y **Restaurar**. |
| **Programa** → Reglas y validaciones | Cada regla con lo que provoca, los campos de entrada y qué se valida de cada uno, y las precondiciones de Adabas. |
| **Programa** → Casos | Filtros, **agrupados por regla**, editar y agregar casos, ejecutar todos o los seleccionados. |
| **Programa** → Corridas / corrida | Resultado por caso, salidas contra la línea base campo por campo, fijar la línea base, reporte `.md` y `.zip`. |
| **Programa** → Mapa y campos | **Árbol de llamadas** (quién lo llama, qué llama, archivos Adabas y jobs, como diagrama) y **rastreo de un campo** con su diagrama de flujo. |
| **Sistema** (`#/sistema`) | Archivos Adabas con quién lee y quién graba, objetos más usados, llamados sin cargar y **análisis de impacto**. |
| **Sistema** → Jobs y datasets | Todos los jobs y datasets; cada **job** con el diagrama de su cadena (pasos en orden, qué lee y qué deja cada uno) y cada **dataset** con quién lo crea y quién lo lee. |
| **Búsqueda** (barra de arriba) | Busca en todo: programas, quién usa un objeto, campos de Adabas, textos de mensajes, jobs y datasets. |

Los menús **Análisis** y **Documento funcional** bajan cada documento en **Word**, **PDF** (página lista para imprimir) o **Markdown**.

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
| `robustez` | Campos que el programa no valida y lo pueden romper: datos inválidos de a uno (ver abajo) | `#IMPORTE` con letras · `#FECHA = 20260230` |

Lo esperado se deriva del fuente: el texto del `REINPUT` o del `MOVE` al campo de mensaje, el work file donde cae el registro, el RC del `TERMINATE`. Lo que no se puede deducir queda en **"A verificar"** en el reporte.

Si un valor no se puede calcular (por ejemplo, un `VALUE #V-PERIODO(1)` contra un vector que arma el programa), el caso queda **a completar** y no se ejecuta hasta que alguien carga el dato.

El analizador entiende los estilos habituales: prefijo `#` o `Ñ`, `REDEFINE` en el nivel estándar (`1 REDEFINE #X`), `DECIDE ... VALUE` contra campos calculados, batch con `INPUT` sin mapa (parámetros por `CMOBJIN`), asignaciones `#X := valor` y máscaras con separadores (`MASK (DD/MM/YYYY)`).

Además:

- **Condiciones completas:** `AND`, `OR` y `NOT` con paréntesis y su precedencia (`IF NOT (#T = 'L' OR #T = 'S') AND #MON < 100`), variables lógicas solas (`IF #FIN`, `IF NOT #FIN`), `¬=`, rangos en `VALUE 1:5`, `IF NO` y `IF NO RECORD FOUND`. Con lógica mixta se arma un caso por cada forma de cumplir la condición.
- **Comparaciones entre campos de entrada** (`IF #DESDE > #HASTA`): el valor de un campo se elige según el que tiene el otro en el caso.
- **Teclas de función:** en programas con pantalla, `*PF-KEY` es parte de la entrada del caso: un caso por cada tecla que el programa trata (`PF3`, `PF5`…), uno con Enter (`ENTR`) y uno con una tecla que no trata (para el `NONE`).
- **Copias de la entrada:** si un campo interno solo recibe el valor de un campo de entrada (`MOVE #ENT-IMP TO #IMP`) y la regla está después de la copia, la regla se prueba cambiando `#ENT-IMP`. En un corte de control (`IF #ANT-COD NE #COD` antes de `MOVE #COD TO #ANT-COD`) no se sigue, porque es el registro anterior.
- **Registros con formatos binarios:** campos `B` comparados con decimales (`IF #COD-B2 = 17760`) se cargan como `H'4560'`; fechas `D` y horas `T` se graban en el formato interno de Natural en EBCDIC; los `L` como `X'02'`/`X'00'`. Un registro `A` redefinido en parte con campos binarios o empaquetados se arma con los subcampos y un relleno hasta el largo total. Cada `FILLER` tiene su largo (`FILLER`, `FILLER`…) y un nombre repetido en dos grupos va calificado (`#SAL.#COD`).

## Campos sin validar y casos de robustez

Los casos de arriba prueban **lo que el programa valida**. Además, el testlab revisa cada campo de entrada (work file, pantalla o parámetro) para encontrar **lo que no valida** y lo puede romper:

| Riesgo | Cuándo | Casos de robustez |
|---|---|---|
| Numérico sin control de formato usado en cuentas | `ADD #IMPORTE ...` sin `IF #IMPORTE IS (N..)` | letras (`AAA`) y blancos: un S0C7 / NAT1305 |
| Numérico sin control de formato usado en comparaciones | `IF #IMPORTE > 0` sin `IS` | letras y blancos |
| Clave de búsqueda en Adabas sin validar | `FIND ... WITH NRO-CLIENTE = #NRO` sin ninguna regla sobre `#NRO` | blancos, cero, valor máximo, caracteres especiales |
| Fecha sin `MASK` que se usa | `#FECHA` se mueve o compara sin `MASK (YYYYMMDD)` | mes 13, 30 de febrero, ceros |

Los campos que el programa recibe pero **no usa** (o solo copia) no son un riesgo y no generan casos. Los datos inválidos se graban **crudos** en el registro (por ejemplo, letras en un campo zonado), tal como llegarían de un archivo corrupto. Lo esperado en un caso de robustez es que el programa **no cancele**: si cancela, falta una validación; si acepta el dato, el usuario decide si es correcto.

En la web, la pestaña **Análisis** muestra la tabla "Campos de entrada y validación" (qué reglas controlan cada campo, si tiene control de formato, en qué líneas se usa en cuentas y el riesgo). El reporte lista los campos con riesgo.

## Análisis del programa y revisión del código

Además de las pruebas, el testlab hace un **análisis completo del fuente**, sin ejecutar nada. Sale en `ntl analizar`, en las pestañas **Resumen**, **Revisión del código** y **Reglas y validaciones** de la web, en el reporte de cada corrida y como archivo propio (`analisis.md`). Tiene cuatro partes:

**1. Qué hace el programa.** Un párrafo armado a partir del fuente (y del comentario de cabecera, si tiene): qué tipo de programa es, qué recibe, qué archivos Adabas usa y cómo (lee, busca, actualiza, da de alta, borra), cuántas decisiones toma y qué provocan, qué produce, a qué llama y cuándo corta con `TERMINATE`. Para el ejemplo:

> CTAS0020 es un programa batch de 73 líneas que, según su comentario, «Aplica los movimientos del día y separa los rechazados». Recibe el work file 1 (#CUENTA, #TIPO, #IMPORTE, #FECHA). Toma 8 decisiones (IF/DECIDE/ACCEPT/REJECT): 7 sobre los datos de entrada y 1 interna (contadores, marcas, resultados de llamadas); según el resultado descarta registros y separa registros en work files. Produce el work file 2, el work file 3 y el reporte 1 (CMPRT01). Usa la subrutina interna RECHAZAR. Corta con TERMINATE 8 cuando #RECHAZADOS > 0 AND #APLICADOS = 0 (línea 63).

**2. Relaciones.** Con qué trabaja el programa, con las líneas donde lo usa: data areas (LDA, PDA, GDA; avisa si no se cargó o si no se usa ningún campo), mapas, subrutinas internas (dónde se definen, qué hacen y desde dónde se llaman; avisa si nadie las llama), subrutinas externas, subprogramas (`CALLNAT`, con los parámetros), programas (`FETCH`), copycodes (`INCLUDE`), archivos Adabas (vista, accesos y descriptores, si solo lee o también graba), work files de entrada y salida y reportes.

**3. Revisión del código.** Cada hallazgo tiene severidad (**alta**: puede cancelar, dar un resultado equivocado o no compilar · **media**: lógica que no se ejecuta, se contradice o depende de datos sin controlar · **baja**: código de más o poco prolijo · **info**), la línea y una sugerencia:

| Categoría | Qué detecta |
|---|---|
| Variables sin uso | Campos definidos que no se usan; campos de la vista que Adabas lee y nadie usa; campos de entrada que llegan y no se usan; parámetros sin uso; campos de la LDA sin uso (agrupados) |
| Se asigna y no se usa | Se le asigna un valor y nunca se lee: no se muestra, no se graba ni se compara (un total que no sale en el reporte, un mensaje que se arma y no se muestra) |
| Se usa sin valor | Se lee y nadie le asigna nada ni tiene `INIT` (siempre vale blanco o cero); se graba en Adabas con `STORE` sin asignarlo; variables que el código usa y no están definidas |
| Validaciones cruzadas | Condiciones que **nunca se cumplen** o **siempre se cumplen** por lo que ya se validó antes (`IF #TIPO NE 'D' AND #TIPO NE 'C' … ESCAPE TOP` y más abajo `IF #TIPO = 'X'`) o por la rama en la que están; ramas `VALUE` o `NONE` de un `DECIDE` que no se pueden ejecutar; valores repetidos en un `DECIDE ON FIRST`; campos que se validan y después no se usan |
| Condiciones contradictorias | `IF #A = 'X' AND #A = 'Y'` (nunca), `IF #A NE 'X' OR #A NE 'Y'` (siempre: casi seguro que era `AND`) |
| Incongruencias de formato | Comparar con un literal que no entra en el campo (`#COD (A2) = 'XYZ'`, `#N (N2) > 500`), un alfanumérico con un número, decimales que el campo no tiene |
| Truncamientos | `MOVE` de un literal o de un campo más largo, numéricos con menos enteros en el destino, acumuladores más chicos que lo que suman |
| Código inalcanzable | Sentencias después de un `ESCAPE`, `REINPUT`, `STOP`, `TERMINATE` o `FETCH` en el mismo bloque; subrutinas que nadie llama |
| Orden de validación | Un campo que se usa en una cuenta o para buscar en Adabas **antes** de validarlo |
| Errores en ejecución | Divisiones por un campo que no se controla que sea distinto de cero (NAT1302), índices que vienen de la entrada sin controlar el rango (NAT1316) |
| Adabas | Grabaciones sin `END TRANSACTION`, `UPDATE`/`DELETE` dentro de un `READ`/`FIND` sin `END TRANSACTION` en el loop (transacción larga), `FIND` sin `IF NO RECORDS FOUND` y `READ` sin clave en un online |
| Campos sin validación | Los de la sección anterior (numéricos sin control de formato, claves de Adabas, fechas sin `MASK`) |

Las validaciones cruzadas siguen el flujo: una validación que corta (`ESCAPE`, `REINPUT`, `TERMINATE`, `REJECT`) vale para lo que viene después en el mismo bloque, mientras el campo no se vuelva a asignar (tampoco en una subrutina que se llame en el medio, ni con una lectura de Adabas si es un campo de la vista). Si el programa usa un mapa o un copycode que no se cargó, la revisión de variables no se hace (ahí puede usar cualquier campo) y se avisa: subí los `.NSM` y `.NSC` junto al programa.

**4. Campos de entrada sin validación completa.** Qué campos no se controlan en valor o en formato, dónde se usan y qué riesgo tienen.

```bash
ntl analizar ../ejemplos/fuentes/CTAS0020.NSP                      # por pantalla
ntl analizar ../ejemplos/fuentes/CTAS0020.NSP -o CTAS0020-analisis.md
```

En la web, el menú **Análisis** (arriba a la derecha en la página del programa, y en cada fila de la lista) lo baja en **Word** (`.docx`), **PDF** (abre una página lista para imprimir o guardar como PDF) o **Markdown** (`GET /api/programas/{programa}/analisis.docx|.html|.md`). Desde la línea de comandos, el formato sale de la extensión: `-o X.docx`, `-o X.html` o `-o X.md`. Es un análisis estático: no reemplaza la revisión de quien conoce el programa, pero señala dónde mirar. Para ver cuántos hallazgos de cada tipo salen sobre todos los fuentes del equipo, usá `ntl calibrar`.

## Documento funcional

Además del análisis técnico, el testlab arma un **documento funcional** del programa, pensado para el área usuaria: describe qué hace hoy el programa, en lenguaje de negocio, para usarlo como base de un pedido de cambio.

```bash
ntl funcional CTAS0020 -o CTAS0020-funcional.docx     # o .md, o .html para imprimir como PDF
```

En la web: menú **Documento funcional** en la página del programa y **Funcional** en cada fila de la lista, en Word, PDF o Markdown (`GET /api/programas/{programa}/funcional.docx|.html|.md`). Si cargaste la biblioteca y los JCL (ver [Sistema](#sistema-biblioteca-entera-e-impacto)), dice quién llama al programa, en qué job y paso corre y qué dataset es cada work file. Tiene:

1. **Identificación**: programa, tipo, fuentes, versión, y los datos que hay que completar (sistema, área usuaria, frecuencia).
2. **Objetivo**: el comentario de cabecera del fuente y el resumen de qué hace.
3. **Cómo se ejecuta**: batch (work files, reportes, códigos de retorno), online (mapa y teclas) o subprograma (parámetros).
4. **Entradas** y 5. **Salidas**: cada campo con su formato, su descripción (el comentario `/* ...` del DEFINE DATA) y qué valida el programa.
6. **Datos en Adabas**: archivos, operación (búsqueda, alta, modificación, baja) y por qué clave.
7. **Reglas de negocio**: cada decisión traducida, por ejemplo `IF #TIPO NE 'D' AND #TIPO NE 'C'` → «Si `#TIPO` no es «D» ni «C» → carga «TIPO DE MOVIMIENTO INVALIDO» en `#R-MOTIVO`; ejecuta la rutina `RECHAZAR` (que graba un registro en el work file 3); deja este registro y sigue con el próximo».
8. **Casos de uso**: actor, precondiciones, flujo principal, flujos alternativos y de excepción (FA-1, FA-2…), postcondiciones y subrutinas.
9. **Escenarios de aceptación**: los casos de prueba del testlab como «dado / entonces».
10. **Mensajes**: los textos que muestra, graba o imprime, y con qué regla.
11. **Dependencias y puntos de atención**: objetos relacionados y lo que encontró la revisión del código.
12. **Pedido de cambio**: una plantilla para completar citando reglas (R…), flujos (FA-…) y escenarios (C…).

Es una descripción del código tal como está: lo que no se puede deducir del fuente (objetivo de negocio, área usuaria, para qué sirve cada subrutina) queda marcado _a completar_.

### Hallazgos que no son un problema

Cada hallazgo de la revisión tiene el botón **No es un problema**: pide quién lo descarta y por qué, lo saca de los totales y del documento funcional, y queda en una lista de descartados con **Restaurar**. Se guarda en `descartes.json` del programa con una clave estable (no depende del número de línea), así que sobrevive a cambios del fuente (`POST`/`DELETE /api/programas/{programa}/hallazgos/{clave}/descarte`).

### Casos agrupados por regla

En la pestaña **Casos**, la opción **Agrupar por regla** muestra los casos debajo de la regla (IF, DECIDE…) que prueba cada uno, con el texto de la regla; los que no apuntan a una regla (camino normal, archivo vacío, lote, robustez) van en **Generales**. Los grupos con casos que fallaron se abren solos.

## Sistema: biblioteca entera e impacto

Además de cargar programas sueltos, se puede cargar **la aplicación entera**: programas, subprogramas, data areas, mapas, copycodes, DDMs (`.NSD`) y JCL.

```bash
ntl biblioteca ./fuentes-de-la-aplicacion     # recorre la carpeta y sus subcarpetas
```

En la web: **Cargar una biblioteca entera → Elegir carpeta** en la página de programas. Sube los archivos en tandas (primero areas, mapas, DDMs y JCL; después los programas) y muestra el avance (`POST /api/biblioteca`, multipart, campo `archivos`).

Con la biblioteca cargada:

- **DDM**: el análisis completa el formato de cada campo de las vistas con el del DDM y avisa si un `FIND`/`READ ... BY`/`HISTOGRAM` usa un campo que no es descriptor (NAT3061) o que no existe, y si el formato de la vista no coincide con el del DDM. En el resumen del programa aparecen los campos que usa de cada archivo, con su número de file y si son descriptores.
- **JCL**: lee **todos los pasos** de cada job (Natural, SORT, utilitarios, procedimientos) con sus DD: dataset, `DISP`, líneas de continuación, concatenaciones, generaciones de GDG (`(+1)`, `(0)`) y temporales (`&&`). En los pasos Natural reconoce el `LOGON`, los programas del `CMSYNIN` y, con el análisis del programa, si un `CMWKFnn` se lee o se graba. El resumen del programa muestra **en qué job y paso corre** y qué dataset es cada work file. No expande procedimientos ni resuelve símbolos.
- **Quién lo usa**: en el resumen de cada programa, los programas que lo llaman (`CALLNAT`, `FETCH`, `PERFORM`, `USING`…).
- **Sistema** (`#/sistema`, `GET /api/sistema`): cuántos programas hay de cada tipo, cada archivo Adabas con los programas que lo **leen** y los que lo **graban**, los objetos más usados y los que se llaman pero no están cargados.
- **Análisis de impacto** (`GET /api/sistema/buscar?q=`): «¿qué programas toco si cambio esto?». Se busca por subprograma, subrutina, data area, mapa, archivo Adabas (nombre del DDM o número de file) o campo de Adabas, y dice qué programas lo usan, cómo y en qué líneas.

La lista de programas se pagina y se busca, para trabajar con miles.

## Explorar: búsqueda, árbol de llamadas, campos, jobs y datasets

Con la biblioteca cargada, el testlab sirve para **entender la aplicación**, no solo para probarla. Todos los diagramas son de cajas y flechas en columnas: al pasar el mouse por una caja se resaltan sus relaciones, con un clic se abre, y cada uno se baja como imagen **SVG** (botón SVG) para pegarlo en un documento.

**Búsqueda global** (la caja de la barra de arriba, `GET /api/buscar?q=`). Escribís cualquier cosa y devuelve, agrupado:

- **Quién lo usa**: si es un subprograma, subrutina, data area, mapa, archivo o campo de Adabas, los programas que lo usan y en qué líneas (el análisis de impacto).
- **Programas** cuyo nombre o comentario lo contiene (con su tipo y aplicación).
- **Campos de Adabas** con ese nombre y qué programas los usan.
- **Textos**: los mensajes y títulos de los programas (`'CLIENTE INEXISTENTE'`): «¿qué programa muestra este mensaje?».
- **Jobs** y **datasets** que lo contienen.

**Árbol de llamadas** (programa → *Mapa y campos*, `GET /api/programas/{p}/arbol?arriba=2&abajo=3&archivos=1`): a la izquierda los jobs donde corre y los programas que lo llaman (hasta N niveles), en el centro el programa, a la derecha lo que llama (`CALLNAT`, `FETCH`, `PERFORM` externo) y los archivos Adabas que lee o graba cada uno (las flechas que graban, en rojo). Los objetos llamados que no están cargados aparecen punteados; los que tienen hallazgos graves, con un círculo rojo.

**Rastreo de un campo** (misma pestaña, `GET /api/programas/{p}/campos/{campo}`): elegís un campo y muestra, sentencia por sentencia, qué se hace con él — de dónde le llega el valor (pantalla, work file, Adabas, un `MOVE`/`COMPUTE`), dónde se compara, si es clave de búsqueda, a dónde sale (reporte, work file, `STORE`/`UPDATE`, `CALLNAT`) — con un diagrama de flujo y la tabla de líneas filtrable. Si el campo es de Adabas, agrega **qué otros programas lo graban, lo leen o buscan por él**; si viene de una data area, qué otros programas usan esa data area. Reconoce `VISTA.CAMPO` e índices.

**Jobs y datasets** (*Sistema → Jobs y datasets*, `GET /api/sistema/jobs`, `…/jobs/{job}`, `GET /api/sistema/datasets?q=`, `…/datasets/{dsn}`):

- Cada **job** con el diagrama de su cadena: los pasos de arriba hacia abajo (con su `COND`), a la izquierda los datasets que lee cada paso y a la derecha los que crea o graba. Debajo, el detalle de cada paso y cada DD con su rol (**crea**, **agrega**, **actualiza**, **lee**).
- Cada **dataset** con los pasos que lo crean o graban y los que lo leen, de todos los jobs cargados. Un dataset que ningún JCL cargado graba se marca como **origen externo**.

Los documentos (análisis y documento funcional, en Markdown, Word y PDF) llevan además un **diagrama de contexto** del programa: qué lo ejecuta, qué recibe, qué produce y a quién llama. En Markdown va como diagrama Mermaid (GitHub y la mayoría de los visores lo dibujan), en PDF/HTML como imagen y en Word como lista de relaciones.

## Cobertura

Hay dos cifras: la **estimada**, que sale de leer el fuente (qué reglas tienen un caso armado para dispararlas), y la **medida**, que dice qué reglas ejecutó de verdad el programa al correr los casos. Cuando hay una corrida que midió, la web y el reporte muestran la medida.

### Cobertura medida (lo que ejecutó el programa)

Cada caso corre una **copia instrumentada** del programa: al principio de cada rama (`IF`, `WHEN`, `VALUE`, `NONE`, `IF NO RECORDS FOUND`) se agrega una sonda que graba el id de la regla en un work file (por defecto el 31), y en `ACCEPT`/`REJECT IF` la sonda va antes, con la misma condición:

```natural
IF #IMPORTE > 1000
  MOVE 'R2' TO #NTL-COB  /* NTL: cobertura
  WRITE WORK FILE 31 #NTL-COB
  ADD #IMPORTE TO #TOTAL
```

La sonda no cambia lo que hace el programa: solo mueve el id a una variable nueva y la escribe. Al terminar la corrida, la cobertura medida dice qué reglas ejecutó al menos un caso, cuáles **ningún caso ejecutó** (faltan casos o datos para llegar ahí) y qué casos pasaron por cada regla. Incluye las reglas internas, que la estimada no puede cubrir.

Detalles del armado de la copia:

- Una rama que empieza en la misma línea que la condición (`IF #A = 0 ESCAPE TOP`, `VALUE 'X' IF ...`, `NONE VALUES IGNORE`) se parte en dos líneas para poner la sonda en el medio.
- En **modo reporte** la sonda va dentro del `DO ... DOEND`; si el `IF` toma una sola sentencia simple, se arma el `DO ... DOEND` alrededor. Si no hay `DEFINE DATA`, la variable se define con `RESET #NTL-COB (A8)` al principio.
- Las **referencias por número de línea** (`*ISN(0249)`, `CAMPO (0270)`, `ESCAPE BOTTOM (0310)`, `*TIMD(0612)`, `IF *ERROR-LINE = (0356)`) son la línea física del fuente: al insertar líneas, la copia las renumera para que sigan apuntando a la misma sentencia. Con Adabas simulado, el `*ISN` de un `STORE` simulado pasa a ser el número de operación de la simulación.
- Lo que no se puede medir sin cambiar el programa (por ejemplo, un `IF` de modo reporte cuya única sentencia es otro `IF`) queda **sin sonda**, con el motivo, y no cuenta ni como ejecutado ni como no ejecutado.

En el mainframe la copia se cataloga en la librería de prueba (`zowe.libreria_simulada`, la misma de la copia con Adabas simulado: si el programa graba, una sola copia lleva las dos cosas) y el job hace `LOGON` a esa librería. `ntl preparar` deja la copia en la carpeta de cada caso (`PROGRAMA-COBERTURA.NSP` o `PROGRAMA-SIMULADO.NSP`). El work file de las sondas no es una salida del programa: no se verifica ni se compara con la línea base. Con un runner local que no corre la copia, la corrida dice "sin medir". Se apaga con `"cobertura": { "medir": false }` en `ntl.json`.

### Cobertura estimada

Cada programa muestra un porcentaje de cobertura estimada: **reglas con al menos un caso listo para correr** más **campos de entrada sin riesgo o probados con datos inválidos**, sobre el total. Se ve en la lista de programas, en la cabecera del programa (con el detalle de reglas sin casos o con casos a completar) y en el reporte de cada corrida, junto con cuántas reglas se ejercitaron en esa corrida.

Las **reglas internas** dependen de datos que calcula el programa (acumulados, marcas, resultados de un `CALLNAT`, variables de sistema como `*DEVICE`): no hay un valor de entrada que se pueda elegir para cumplirlas, así que no generan casos propios; se listan aparte y se verifican con la corrida (los casos de lote y los nominales suelen pasar por ellas). Por eso se muestran dos cifras: la cobertura total y la de **lo que se controla desde la entrada** (sin las internas).

## Impacto de un cambio de fuente

Al reimportar un programa con un fuente distinto, el testlab compara contra el análisis anterior y muestra:

- reglas nuevas, quitadas y modificadas (misma posición, otra condición: `IF #IMPORTE > 1000000` → `> 2000000`);
- campos nuevos, quitados o con otro formato, y registros de entrada con otro largo;
- casos generados nuevos y quitados, y casos manuales que tocan una regla o un campo que cambió;
- **líneas base que ya no corresponden** porque el caso con ese número ahora es otro o cambió su entrada: hay que volver a ejecutar y fijar la línea base.

```
$ ntl importar CTAS0020.NSP CTAS020L.NSL        # con el límite cambiado a 2000000
CTAS0020 importado: batch, 18 casos, 8 reglas.
Impacto del cambio de fuente:
  ~ regla R4 (línea 41): IF #IMPORTE > 1000000 → IF #IMPORTE > 2000000
  casos nuevos:
     C09 Regla R4: #IMPORTE = 2000000.01
     C10 Límite de #IMPORTE > 2000000: #IMPORTE = 2000000 (no se tiene que cumplir)
     C11 Límite de #IMPORTE > 2000000: #IMPORTE = 1999999.99 (no se tiene que cumplir)
  casos quitados:
     C09 Regla R4: #IMPORTE = 1000000.01
     ...
  ⚠ líneas base que ya no corresponden (volvé a ejecutar y fijar la línea base):
     C09 (ahora: Regla R4: #IMPORTE = 2000000.01)
     C10 (ahora: Límite de #IMPORTE > 2000000: #IMPORTE = 2000000 (no se tiene que cumplir))
     C11 (ahora: Límite de #IMPORTE > 2000000: #IMPORTE = 1999999.99 (no se tiene que cumplir))
     C16 (ahora: Lote completo (8 registros))
Cobertura: 100% (8/8 reglas con caso listo, 3/4 campos sin riesgo; con riesgo: #IMPORTE)
```

En la web aparece como un recuadro arriba de las pestañas del programa.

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

El modo queda registrado en la corrida y en el reporte ("Adabas: simulado" o "⚠ Adabas: REAL"). Si la línea base se fijó en un modo y la corrida es en el otro, la captura del simulado no cuenta como diferencia.

Cuándo conviene grabar de verdad: cuando el caso depende de volver a leer lo que grabó. El análisis avisa cuando el programa lee un archivo después de grabarlo y cuando hace `CALLNAT` (lo que graben los subprogramas **no** se simula).

Lo que no se puede simular da error en vez de grabar: programas en modo reporte (sin `DEFINE DATA`) y un `STORE`/`UPDATE` en la misma línea que otra sentencia (`IF ... STORE X`).

En el mainframe la copia simulada se cataloga en una librería de prueba (`zowe.libreria_simulada`) y el job hace `LOGON` a esa librería. La misma copia lleva las sondas de la cobertura medida (ver Cobertura).

## Precondiciones de Adabas

Los casos que leen Adabas necesitan datos en la base de prueba: que exista el cliente del camino normal, que **no** exista el del caso de registro inexistente. Cada caso lleva esas precondiciones en forma verificable, y el testlab genera un programa Natural de **solo lectura** (`NTLVERIF`: un `FIND NUMBER` por chequeo, sin `STORE`/`UPDATE`/`DELETE` ni `END TRANSACTION`) que cuenta los registros:

```bash
ntl precondiciones CLIM0100 -fuente NTLVERIF.NSP   # solo genera el fuente, para revisarlo y catalogarlo
ntl precondiciones CLIM0100 [-confirmar]           # lo ejecuta y compara
```

```
✔ CLIENTES NRO-CLIENTE = 12345 (debe existir): hay 1 · casos C01, C06, C07, C08, C09, C15, C19
✔ CLIENTES NRO-CLIENTE = 1000 (debe existir): hay 1 · casos C11
✖ CLIENTES NRO-CLIENTE = 1001 (debe existir): hay 0 · casos C13
✔ CLIENTES NRO-CLIENTE = 99999999 (NO debe existir): hay 0 · casos C18
```

(Con el simulador de ejemplo. `ntl precondiciones` termina con 1 si algún chequeo no se cumple: acá el caso C13 necesita un cliente 1001 que la base de prueba no tiene; hay que darlo de alta o cambiar el valor del caso.)

Así un caso que fallaría por falta de datos se detecta **antes** de correrlo. En el mainframe, catalogá `NTLVERIF` en la librería de la copia simulada (`zowe.libreria_simulada`); la ejecución pide la misma confirmación que una corrida. En la web está en la pestaña **Análisis** ("Verificar en la base").

## Reporte y evidencia

```bash
ntl reporte PROGRAMA CORRIDA -o reporte.md      # Markdown + carpeta de evidencia (por defecto)
ntl reporte PROGRAMA CORRIDA -o paquete.zip     # reporte.md + entradas y salidas de cada caso
```

El **reporte** tiene: qué hace el programa, qué se analizó, el análisis del programa (relaciones, revisión del código y campos sin validación completa), la cobertura y los campos con riesgo, el resumen de casos, y por cada caso qué prueba, las entradas, las salidas, las verificaciones y la comparación con la línea base. Junto con el `.zip` es lo que se manda por mail al usuario para su conformidad.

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

## Varios programas a la vez

Para una regresión completa (por ejemplo, antes de un pase o después de un cambio en un subprograma que usan muchos) se pueden correr los casos de varios programas juntos. Programas distintos corren **en paralelo**; los casos de un mismo programa, uno detrás de otro.

```bash
ntl probar CTAS0020 CLIM0100 CTAS0010              # los que nombrás
ntl probar -todos                                  # todos los programas cargados
ntl probar -lista programas-del-pase.txt           # uno por línea; lo que sigue a # es comentario
ntl probar -todos -paralelo 8 -o resumen.md        # 8 a la vez y un resumen en Markdown (o .json)
```

```
Ejecutando 3 programas, hasta 3 a la vez (comando local). Ctrl+C corta los que faltan.

[1/3] ✖ FALLO  CTAS0010 3 casos: 0 pasaron, 0 fallaron, 3 error, 0 nuevos  (0.1s)
[2/3] ● NUEVO  CLIM0100 18 casos: 0 pasaron, 0 fallaron, 0 error, 17 nuevos  (0.4s)
[3/3] ✔ PASO   CTAS0020 18 casos: 18 pasaron, 0 fallaron, 0 error, 0 nuevos  (0.5s)

3 programas en 1s: 1 pasaron · 1 fallaron · 1 con casos nuevos · 0 no se ejecutaron
Para mirar: CTAS0010
```

- **`-paralelo N`**: cuántos programas a la vez. Por defecto 4 con el comando local y **2 en el mainframe**, porque ahí cada caso es un job y no conviene llenar la cola (máximo 32).
- **`-adabas`** y **`-confirmar`** valen para todos los programas, igual que con uno solo. En el mainframe sin `-confirmar` no corre ninguno.
- **`-o resumen.md`** deja una tabla con el resultado de cada programa y su corrida (`.json` para procesarlo); cada programa tiene además su corrida y su reporte de siempre (`ntl reporte PROGRAMA CORRIDA`).
- **Ctrl+C** deja terminar los que están corriendo y marca el resto como cancelados.
- **Código de salida**: **2** si algún programa no se pudo ejecutar (no existe, sin casos, cancelado), si no **1** si alguno falló, **3** si hay casos nuevos sin línea base y **0** si todo pasó.

En la web, en **Programas**: marcá los programas y **Ejecutar seleccionados**, o **Ejecutar todos / los filtrados** (con el filtro y el buscador de la lista), eligiendo cuántos **a la vez**. Al terminar se ve una tabla con lo que hay que mirar primero y el link a cada corrida. Por la API: `POST /api/corridas` con `{"programas": ["CTAS0020", "CLIM0100"], "paralelo": 4}` o `{"todos": true}`.

## Ejecutar en el mainframe

### Primera prueba con Zowe, paso a paso

La primera vez conviene ir de lo más inocuo a lo real, verificando cada paso. Nada de esto graba en Adabas.

**1. Instalar la Zowe CLI** (necesita Node) y, si tu instalación usa RSE, su plugin:

```bash
npm install -g @zowe/cli
zowe plugins install @ibm/rse-api-for-zowe-cli      # solo si usás RSE en lugar de z/OSMF
zowe --version
```

**2. Crear y probar el perfil** con los datos de tu instalación (host, puerto, usuario):

```bash
zowe config init                       # crea zowe.config.json y pide usuario y clave
zowe zosmf check status                # z/OSMF: tiene que responder el estado del sistema
zowe zos-files list data-set "MIUSR.*" # tiene que listar tus datasets
```

**3. Configurar `ntl.json`** en la raíz de trabajo. Partí de [`ejemplos/ntl.zowe.json`](ejemplos/ntl.zowe.json) y reemplazá **todos** los valores por los de tu instalación (los del ejemplo son ficticios):

| Campo | Qué poner |
|---|---|
| `args_extra` | El perfil de Zowe si tenés más de uno: `["--zosmf-profile", "desa"]` |
| `hlq` | El calificador donde el testlab puede crear y borrar datasets de prueba (`TUUSUARIO.NTL`) |
| `job_card` | La tarjeta JOB que usás siempre (cuenta, `CLASS`, `MSGCLASS`); `{job}` se reemplaza por el nombre del job |
| `job_nombre` | Cómo se llaman los jobs: `{caso}` (C01), `{prog}`, `{n}` (número de secuencia). Por defecto `NTL{caso}`. Si tu instalación exige que empiece con tu usuario: `"MIUSR{n}"`. Se corta a 8 caracteres |
| `steplib` | La librería de carga de Natural batch |
| `natbatch` y `parm` | El programa del `EXEC` y los parámetros dinámicos que usa tu instalación en batch |
| `libreria` | La librería Natural donde **ya está catalogado** el programa a probar |
| `libreria_simulada` | Una librería de prueba (solo hace falta para programas que graban en Adabas o para medir cobertura) |

Para la primera prueba dejá `"cobertura": {"medir": false}` y elegí un **batch que no grabe en Adabas**: así corre el programa original desde `libreria` y no hace falta catalogar nada.

**4. Verificar la conexión** (solo lee; no somete nada):

```bash
ntl host verificar
```

Revisa, uno por uno: la configuración, la Zowe CLI, el perfil (lista `HLQ.*`), que existan las `steplib` y si falta la librería de prueba. Cada ✖ viene con qué corregir. Cuando todo da ✔, probá la tarjeta JOB con un job vacío:

```bash
ntl host verificar -job                # somete un IEFBR14: no ejecuta Natural ni toca datos; espera CC 0000
```

**5. Revisar lo que se va a mandar**, sin conectarse:

```bash
ntl importar PROGRAMA.NSP              # o ntl biblioteca CARPETA
ntl preparar PROGRAMA -o paquete -casos C01
```

Mirá `paquete/C01/JOB.jcl` (tarjeta, `STEPLIB`, `LOGON`, DDs) y `LEEME.txt` (los datasets que se van a crear).

**6. Correr un solo caso**:

```bash
ntl probar PROGRAMA -casos C01                # sin -confirmar: muestra el plan y no se conecta
ntl probar PROGRAMA -casos C01 -confirmar     # sube las entradas, somete, espera y baja las salidas
```

El resultado sale **NUEVO** (todavía no hay línea base). Revisá el RC, el spool y las salidas en la web (`iniciar.cmd` → el programa → Corridas). Si están bien, fijalas como línea base; desde ahí, cada corrida compara contra ellas.

**7. Después**: el resto de los casos, los programas que graban (con Adabas simulado: `ntl preparar` deja la copia `-SIMULADO.NSP` para catalogar en `libreria_simulada`), la cobertura medida y varios programas a la vez (`-paralelo 2` en el host).

Si algo falla, el mensaje dice en qué paso (subir, someter, esperar, bajar) y el JCL y el log quedan en la carpeta de la corrida. Los datasets de prueba quedan en `HLQ.PROGRAMA.CASO.*`.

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
    "job_nombre": "NTL{caso}",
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

#### Con el plugin RSE

Si en tu instalación se usa la RSE API (`zowe rse ...`) en lugar de z/OSMF:

```json
{
  "runner": "zowe",
  "zowe": {
    "api": "rse",
    "entorno": { "NO_PROXY": "<host-rse>", "NODE_TLS_REJECT_UNAUTHORIZED": "0" },
    "hlq": "USR1234.NTL",
    "libreria": "PRUEBAS",
    "libreria_simulada": "NTLSIM",
    "...": "job_card, steplib, natbatch, parm y code_page como arriba"
  }
}
```

- `entorno`: variables que se pasan a cada comando de la CLI (proxy, certificados de la instalación).
- `comandos`: si algún comando de tu versión de la CLI es distinto, se redefine por operación (`borrar`, `crear`, `subir`, `submit`, `spool`, `ver_spool`, `bajar`) con los marcadores `{ds}`, `{file}`, `{lrecl}`, `{jcl}`, `{jobid}`, `{id}`. Por ejemplo `"comandos": {"submit": ["rse", "submit", "lf", "{jcl}", "--wait-for-output", "--rfj"]}`.
- Las respuestas JSON de RSE (envueltas en `data.apiResponse`) y las de z/OSMF se leen igual.

#### Siempre con confirmación

Correr en el mainframe **pide confirmación**: en la línea de comandos `ntl probar PROGRAMA -confirmar` (sin `-confirmar` no se conecta y explica qué revisar), y en la web se muestra antes el **plan** (datasets que se van a crear y el JCL de cada caso) con el botón "Confirmar y ejecutar en el mainframe". Revisalo antes con `ntl preparar`.

Si un caso falla por la comunicación con el host (la CLI no responde, el submit no devuelve un job), **no se reintenta** y los casos que quedaban se marcan como no ejecutados: hay que ver qué pasó antes de volver a correr. Los programas online con `INPUT USING MAP` se prueban alimentando `CMOBJIN` en batch, nunca con una terminal.

### Otro mecanismo: `"runner": "comando"`

Ejecuta un programa local por caso con las variables `NTL_PROGRAMA`, `NTL_CASO`, `NTL_ENTRADA`, `NTL_SALIDA`, `NTL_TIPO`, `NTL_ADABAS` (`simulado`/`real`), `NTL_FUENTE` (la copia simulada) y `NTL_ADABAS_WF`. Lee las entradas de `NTL_ENTRADA` (`CMWKF01.txt`, `CMOBJIN.txt`), deja las salidas en `NTL_SALIDA` y su código de salida es el RC. Sirve para un script propio, Natural for Open Systems, o un modelo del programa para validar los casos antes de ir al host.

## Calibrar el analizador con tus fuentes

```bash
ntl calibrar CARPETA [-v]
```

Analiza **todos** los programas y subprogramas de una carpeta (por ejemplo, el repositorio de fuentes del equipo, buscando las data areas en toda la carpeta) y resume qué tan bien los entiende: tipos, programas sin reglas o sin entradas detectadas, casos a completar, campos con riesgo, programas que graban en Adabas y cuántos se pueden simular, data areas que faltan, y las advertencias más comunes (con `-v`, un ejemplo de cada una y el detalle por programa). Además **arma las entradas de cada caso en texto y en EBCDIC** (lo mismo que haría una corrida o `ntl preparar`) y muestra los errores agrupados, y mide la **cobertura** de todos los programas: total y sin las reglas internas, programas al 100%, reglas sin casos o solo con casos a completar (por tipo y origen) y por qué quedan casos a completar. También arma la **copia de prueba** de cada programa (con sondas de cobertura y, si graba, con Adabas simulado), cuenta cuántas reglas se pueden medir y **controla cada copia**: que el analizador encuentre en ella las mismas reglas que en el original y que cada referencia por número de línea siga apuntando al mismo tipo de sentencia. Termina con código 1 si el analizador falla o si algún caso no se puede armar. También resume la **revisión del código**: cuántos hallazgos hay de cada severidad y categoría (con `-v`, ejemplos de cada una). Sirve para encontrar los patrones que el analizador todavía no reconoce y para ver qué problemas son más comunes en los fuentes del equipo.

**Medir la precisión de los hallazgos.** `-muestra 60 -sev alta -o muestra.csv` arma además una muestra al azar de hallazgos (de las severidades pedidas) con la línea de código de cada uno, en un CSV que abre Excel. Marcás en la columna *real* si cada uno es un problema de verdad (`si`/`no`) y `ntl calibrar -verificar muestra.csv` calcula la precisión por categoría. Sirve para saber cuánto confiar en cada tipo de hallazgo y cuáles conviene mejorar.

Las data areas se buscan primero en la carpeta de la **misma aplicación** que el programa (en una biblioteca real, distintas aplicaciones tienen data areas con el mismo nombre y distinto contenido) y después en el resto; lo mismo hace `ntl biblioteca` al cargar.

**Solo lee y muestra estadísticas por pantalla** (y el CSV de la muestra, si lo pedís): no envía nada a ningún lado. Corrélo en tu máquina, sobre tu copia de los fuentes.

## Línea de comandos

```
ntl analizar FUENTE [-I carpeta-data-areas] [-json] [-o analisis.md|.docx|.html]
                                                        qué hace, relaciones, revisión del código y los casos que generaría
ntl importar FUENTE [DATA-AREAS...]                     carga el programa, genera sus casos y muestra el impacto
ntl biblioteca CARPETA                                  carga la aplicación entera (programas, areas, mapas, DDMs, JCL)
ntl probar PROGRAMA [-casos C01,C02] [-adabas simulado|real] [-confirmar]
                                                        ejecuta y compara con la línea base
ntl probar PROG1 PROG2 ... | -todos | -lista archivo [-paralelo N] [-o resumen.md|.json]
                                                        varios programas a la vez, con un resumen por programa
ntl aprobar PROGRAMA CORRIDA -por NOMBRE [-casos ...]   fija las salidas de la corrida como línea base
ntl reporte PROGRAMA CORRIDA [-o reporte.md | paquete.zip]
ntl funcional PROGRAMA [-o funcional.md|.docx|.html]    documento funcional: reglas de negocio, casos de uso, plantilla de cambio
ntl preparar PROGRAMA -o CARPETA [-casos ...] [-hlq X]  entradas EBCDIC + JCL por caso, sin tocar el host
ntl precondiciones PROGRAMA [-fuente X.NSP] [-casos ...] [-confirmar]
                                                        verifica en Adabas (solo lectura) los datos que piden los casos
ntl host verificar [-job]                               verifica Zowe, perfil, HLQ y STEPLIB (-job: somete un IEFBR14)
ntl calibrar CARPETA [-v] [-muestra N -sev alta -o muestra.csv]
                                                        estadísticas del analizador sobre todos los fuentes
ntl calibrar -verificar muestra.csv                     precisión de los hallazgos según la muestra revisada
ntl servir                                              interfaz web (http://127.0.0.1:8080; más simple: iniciar.cmd / iniciar.sh)
```

## Configuración (`ntl.json`)

```json
{
  "runner": "comando",
  "comando": { "args": ["./mi-programa", "{programa}"], "timeout_seg": 120 },
  "zowe": { "...": "ver Ejecutar en el mainframe" },
  "online": { "delimitador": ",", "prefijo_tecla": "%K" },
  "adabas": { "modo": "simulado", "work_file_simulacion": 32 },
  "cobertura": { "medir": true, "work_file": 31 },
  "mascaras": ["\\b\\d{2}/\\d{2}/\\d{2,4}\\b", "\\b\\d{2}:\\d{2}(:\\d{2})?\\b", "\\bPAGE\\s+\\d+\\b"]
}
```

- `online`: cómo se arma `CMOBJIN` para los online. **Hay que validarlo en cada instalación** (parámetros `ID`, `CF`, `IM=D`, la tecla de salida).
- `adabas.modo`: `simulado` (por defecto) o `real`. `work_file_simulacion`: dónde queda la captura (que el programa no lo use).
- `cobertura.medir`: `true` (por defecto) corre la copia instrumentada para medir qué reglas se ejecutan; `work_file`: dónde graban las sondas (si el programa ya lo usa, se toma el primero libre bajando desde el 31).
- `mascaras`: expresiones regulares de lo que cambia en cada corrida (fecha, hora, página, JOBID). Se reemplazan antes de comparar con la línea base.

Variables de entorno de `ntl servir`: `NTL_RAIZ`, `HOST` (por defecto `127.0.0.1`), `PORT` (por defecto `8080`), `STATIC_DIR` (la web compilada), `USER_HEADER` (ver Seguridad).

## Usarlo en un pipeline o en el control de pases

`ntl probar` termina con **0** si todo pasó, **1** si algún caso falló o dio error, **3** si hay casos nuevos sin línea base y, con varios programas, **2** si alguno no se pudo ejecutar:

```bash
ntl probar CTAS0020 -adabas simulado
case $? in
  0) echo "Sin regresiones" ;;
  3) echo "Hay casos nuevos: revisar y fijar la línea base antes del pase"; exit 1 ;;
  *) echo "REGRESIÓN: no promover"; exit 1 ;;
esac
```

Para todos los programas de un pase a la vez, con el resumen como evidencia:

```bash
ntl probar -lista pase-1234.txt -paralelo 4 -o pase-1234-pruebas.md || exit 1
```

### Con control-pases

`GET /api/estado?programas=CTAS0020,CLIM0100` devuelve, por programa, si las pruebas están **OK** y si no, por qué:

```json
{"programas": [
  {"programa": "CTAS0020", "existe": true, "ok": true, "cobertura": 100, "campos_sin_validar": ["#IMPORTE"], "ultima_corrida": {"id": "..."}},
  {"programa": "CLIM0100", "existe": true, "ok": false, "motivo": "la última corrida tiene 1 caso(s) fallidos o con error"}
]}
```

Un programa está OK si su última corrida es sobre el fuente vigente y no tiene casos fallidos, con error ni sin línea base. [control-pases](https://github.com/facundogirardi/control-pases) lo consulta con `TESTLAB_URL`: no deja **enviar** ni **aprobar** un pase si alguno de sus programas no está OK (salvo emergencias, que quedan registradas).

## API

La web usa esta API, que también sirve para integrarlo con otras herramientas. Responde JSON (salvo los documentos y el `.zip`) y los errores vienen como `{"error": "..."}`.

| Método y ruta | Qué hace |
|---|---|
| `GET /api/config` | Entorno, formato, runner, si ejecuta en el mainframe |
| `GET /api/programas` | Lista de programas con casos, cobertura, última corrida y hallazgos |
| `POST /api/programas` | Carga un programa (multipart `archivos`: el fuente y sus data areas) |
| `GET /api/programas/{p}` | Detalle: análisis, casos, corridas, línea base, cobertura, impacto |
| `POST /api/programas/{p}/regenerar` | Vuelve a analizar y regenera los casos generados |
| `POST /api/programas/{p}/casos` · `PUT`/`DELETE …/casos/{id}` | Agrega, edita o borra un caso |
| `POST /api/programas/{p}/corridas` | Ejecuta los casos (`{"casos": [...], "adabas": "simulado", "confirmar_host": false}`) |
| `GET /api/programas/{p}/plan` | Qué se va a crear y someter en el mainframe, sin ejecutar |
| `GET`/`POST /api/programas/{p}/precondiciones` | Ver y verificar (solo lectura) los datos de Adabas que piden los casos |
| `GET /api/programas/{p}/corridas/{r}` | Resultado de una corrida; `…/casos/{id}` entradas, salidas y línea base de un caso |
| `POST /api/programas/{p}/corridas/{r}/aprobacion` | Fija (o rechaza) las salidas como línea base |
| `GET /api/programas/{p}/corridas/{r}/reporte.md` · `paquete.zip` | Reporte y evidencia |
| `GET /api/programas/{p}/analisis.{md,docx,html}` | Análisis del programa en Markdown, Word o HTML imprimible |
| `GET /api/programas/{p}/funcional.{md,docx,html}` | Documento funcional |
| `GET /api/programas/{p}/usos` | Quién lo llama y en qué jobs corre |
| `POST`/`DELETE /api/programas/{p}/hallazgos/{clave}/descarte` | Marca un hallazgo como «no es un problema» (`{"por", "motivo"}`) o lo restaura |
| `POST /api/corridas` | Varios programas a la vez (`{"programas": [...]}` o `{"todos": true}`, `"paralelo"`) |
| `POST /api/biblioteca` | Carga una tanda de la biblioteca (multipart `archivos`, hasta 64 MB) |
| `GET /api/sistema` | Resumen del sistema cargado |
| `GET /api/sistema/buscar?q=` | Impacto: qué programas usan un objeto, archivo o campo |
| `GET /api/buscar?q=` | Búsqueda global: programas, usos, campos de Adabas, textos, jobs y datasets |
| `GET /api/programas/{p}/arbol?arriba=2&abajo=3&archivos=1` | Árbol de llamadas (nodos y flechas, en niveles) |
| `GET /api/programas/{p}/campos/{campo}` | Rastreo de un campo: usos por línea, diagrama y otros programas que lo usan |
| `GET /api/sistema/jobs` · `…/jobs/{job}` | Jobs cargados; un job con sus pasos, DDs y el diagrama de la cadena |
| `GET /api/sistema/datasets?q=` · `…/datasets/{dsn}` | Datasets; quién crea, graba y lee uno, con su diagrama |
| `GET /api/estado?programas=A,B` | Si las pruebas de cada programa están OK (para el control de pases) |
| `GET /healthz` | Para el balanceador o el contenedor |

## Qué queda guardado

Todo es archivo, en la raíz de trabajo, para poder versionarlo o auditarlo:

```
pruebas/
  ntl.json                          configuración del entorno
  programas/CTAS0020/
    fuente/                         fuentes importados (y su SHA-256)
    analisis.json  casos.json
    impacto.json                    qué cambió en la última reimportación con otro fuente
    verificacion.json               última verificación de precondiciones (y verificaciones/ con su log)
    corridas/20261213-103000/
      corrida.json                  resultado por caso, modo Adabas, verificaciones, diferencias
      C03/entradas/ ...             archivos de entrada usados (y JOB.jcl, copia simulada)
      C03/salidas/ ...              salidas obtenidas, log.txt
    linea-base/C03/...              salidas fijadas como línea base; linea-base.json dice de qué corrida y quién
    aprobaciones.json               historial: quién fijó la línea base, cuándo y desde qué corrida
    descartes.json                  hallazgos marcados como «no es un problema» (quién, cuándo y por qué)
    referencias.json                qué usa el programa (para el sistema y el impacto)
  biblioteca/                       data areas, mapas, copycodes y DDMs compartidos (ntl biblioteca)
    jcl/  jcl-indice.json           los JCL y en qué job y paso corre cada programa
```

## Seguridad

- **No tiene login.** Por defecto escucha solo en `127.0.0.1`. Para compartirlo, ponelo detrás de un proxy con autenticación corporativa (IAP, SSO) y definí `USER_HEADER` (por ejemplo `X-Goog-Authenticated-User-Email`): quien fija la línea base se toma de ese header y no del formulario.
- Lo que va al mainframe (corridas y verificación de precondiciones) siempre pide confirmación, y nunca se reintenta solo.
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
- La revisión del código es conservadora: ante la duda no marca (campos de tablas con distinto índice, condiciones con funciones o cuentas, programas en modo reporte, mapas o copycodes que no se cargaron). Las validaciones cruzadas se calculan con comparaciones contra literales; no sigue valores entre programas (`CALLNAT`, `FETCH`) ni dentro de una subrutina externa.
- Los casos cubren cada validación, sus límites y cada condición por separado, no todas las combinaciones posibles entre validaciones distintas.
- Las validaciones contra valores que calcula el programa (vectores, fechas del sistema) quedan a completar.
- La copia con Adabas simulado se genera con `COMPRESS` + `WRITE WORK FILE`: catalogala una vez en la librería de prueba de tu instalación para validarla antes de confiar en ella.
- La copia instrumentada se controla con el analizador (mismas reglas, mismas referencias), no con el compilador de Natural: el primer catalogado en la librería de prueba es la validación final.
- El JCL se lee tal cual: un paso que llama a un procedimiento (`PROC`) aparece como tal, pero no se expande su contenido; no se resuelven símbolos (`&HLQ`) ni `INCLUDE`. Un programa que solo se ejecuta dentro de un procedimiento no muestra su job, y un dataset con símbolos aparece con el símbolo. El orden entre jobs (el planificador) no está en el JCL: la cadena entre jobs se ve por los datasets que comparten.
- El rastreo de un campo clasifica cada sentencia por su forma (`MOVE … TO`, `IF`, `WRITE WORK`…): no sigue el valor a través de `REDEFINE` ni de los parámetros de otro programa.
- El sistema y el impacto ven lo que está cargado: lo que se llama de forma dinámica (`CALLNAT #NOMBRE`) o vive en otra biblioteca no cargada aparece como «no cargado» o no aparece.
- Los documentos en Word y PDF salen del mismo Markdown: formato simple (títulos, tablas, listas), pensado para editar, no para imprimir con la plantilla de la empresa.

## Desarrollo

```bash
cd backend && gofmt -l . && go vet ./... && go test ./...
cd frontend && npm run build    # tsc + vite
./iniciar.sh --desarrollo        # backend + Vite con recarga en caliente (Windows: .\iniciar.ps1 -Desarrollo)
```

Estructura del backend (Go; la única dependencia es `golang.org/x/text`, para las code pages EBCDIC):

| Paquete | Qué hace |
|---|---|
| `cmd/ntl` | La línea de comandos y el servidor web |
| `cmd/ntl-sim` | Simulador de los programas de ejemplo, para los tests y para probar sin host |
| `internal/natural` | Analizador de fuentes Natural: DEFINE DATA, reglas, entradas y salidas, revisión del código, DDM, copia instrumentada |
| `internal/casegen` | Generación de casos y cobertura estimada |
| `internal/engine` | Importar, correr (uno o varios), comparar, línea base, impacto, biblioteca, sistema, descartes, búsqueda global, árbol de llamadas, rastreo de campos, jobs y datasets |
| `internal/runner` | Ejecución: Zowe (RSE / z/OSMF) o comando local |
| `internal/jcl` | Lectura de los JCL: jobs completos, pasos, DDs con DISP, GDG y temporales |
| `internal/report` | Reporte de corrida, análisis y documento funcional en Markdown |
| `internal/doc` | Markdown a Word (.docx) y a HTML imprimible, con los diagramas en SVG |
| `internal/api` | API HTTP |
| `internal/codec`, `ebcdic`, `numeric`, `compare`, `store` | Formatos de registro, EBCDIC, empaquetados, comparación y almacenamiento en archivos |

El front es React + TypeScript (Vite), en `frontend/src`: `pages/` (Programas, Programa, Corrida, Sistema, editor de casos) y `components/UI.tsx`.

Licencia MIT.
