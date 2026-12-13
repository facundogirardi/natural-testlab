export type Status = "PASO" | "FALLO" | "NUEVO" | "ERROR" | "OMITIDO";

export interface Field {
  nivel: number;
  nombre: string;
  formato?: string;
  largo?: number;
  decimales?: number;
  ocurrencias?: number;
  vista?: string;
  ddm?: string;
  seccion: string;
  origen?: string;
  hijos?: Field[];
}

export interface WorkFile { numero: number; campos: string[]; lrecl: number; linea: number }
export interface Screen { mapa?: string; campos: string[]; linea: number }
export interface Comparison { campo: string; op: string; valor?: string; contra_campo?: string }
export interface Rule {
  id: string;
  linea: number;
  tipo: string;
  texto: string;
  comparaciones: Comparison[];
  efectos: string[];
  sobre: "entrada" | "adabas" | "interno";
  dentro_de?: string;
}
export interface DBAccess { sentencia: string; vista?: string; ddm?: string; descriptor?: string; valor?: string; linea: number; linea_fin?: number }

export interface Analysis {
  programa: string;
  tipo: "batch" | "online" | "subprograma";
  tipo_motivo: string;
  lineas: number;
  datos: { campos: Field[]; data_areas_faltantes?: string[] };
  work_files_entrada: WorkFile[];
  work_files_salida: WorkFile[];
  pantallas: Screen[];
  parametros: string[];
  reportes: { numero: number; lineas: number[] }[];
  adabas: DBAccess[];
  llamadas: { tipo: string; nombre: string; linea: number }[];
  reglas: Rule[];
  advertencias: string[];
  campos_entrada?: FieldCheck[];
  revision?: Review;
}

export type Severity = "alta" | "media" | "baja" | "info";

export interface Finding {
  severidad: Severity;
  categoria: string;
  linea?: number;
  campo?: string;
  mensaje: string;
  sugerencia?: string;
}

export interface Relation { tipo: string; nombre: string; detalle?: string; lineas?: number[]; nota?: string }

/** Revisión del código: qué hace el programa, relaciones y hallazgos. */
export interface Review {
  resumen: string;
  comentario?: string[];
  relaciones: Relation[];
  hallazgos: Finding[];
  por_severidad: Partial<Record<Severity, number>>;
  variables: number;
}

export interface FieldCheck {
  campo: string;
  formato: string;
  origen: string;
  reglas?: string[];
  valida_valor: boolean;
  valida_formato: boolean;
  calculos?: number[];
  riesgo?: string;
  parece_fecha?: boolean;
  clave_adabas?: boolean;
  sin_uso?: boolean;
}

export interface Expect {
  rc?: number;
  textos?: string[];
  textos_ausentes?: string[];
  min_registros?: Record<string, number>;
  notas?: string[];
}

export type Values = Record<string, string>;

export interface Case {
  id: string;
  titulo: string;
  que_prueba: string;
  tipo: string;
  regla?: string;
  linea?: number;
  work_files?: Record<string, Values[]>;
  pantallas?: Values[];
  parametros?: Values;
  esperado: Expect;
  precondiciones?: string[];
  pendiente?: string;
  adabas_real?: boolean;
  adabas_motivo?: string;
  origen: "generado" | "editado" | "manual";
}

export interface Summary { total: number; paso: number; fallo: number; nuevo: number; error: number; omitido: number }

export interface Approval { decision: "aprobado" | "rechazado"; por: string; fecha: string; comentario?: string; casos: string[]; corrida: string }

export interface Check { que: string; ok: boolean; detalle?: string }

export interface FileDiff {
  dd: string;
  que: string;
  igual: boolean;
  falta?: "linea-base" | "corrida";
  registros_linea_base: number;
  registros: number;
  campos?: { registro: number; campo: string; antes: string; despues: string }[];
  lineas?: { op: "-" | "+"; linea: number; texto: string }[];
  recortado?: boolean;
}

export interface CaseResult {
  caso: string;
  titulo: string;
  estado: Status;
  rc: number;
  abend?: string;
  jobid?: string;
  duracion_ms: number;
  entradas: { dd: string; que: string; archivo: string; registros: number }[] | null;
  salidas: { dd: string; que: string; archivo: string; registros: number }[] | null;
  verificaciones: Check[];
  diferencias: FileDiff[];
  linea_base?: string;
  adabas?: "simulado" | "real";
  reglas_ejecutadas?: string[];
  cobertura_medida?: boolean;
  error?: string;
}

/** Cobertura medida con las sondas de la copia instrumentada: lo que el programa ejecutó. */
export interface MeasuredCoverage {
  work_file: number;
  reglas: number;
  con_sonda: number;
  ejecutadas: string[];
  no_ejecutadas: string[];
  casos_medidos: number;
  porcentaje: number;
  porcentaje_total: number;
  sin_sonda?: Record<string, string>;
  casos_por_regla?: Record<string, string[]>;
}

export interface Run {
  id: string;
  adabas?: "simulado" | "real";
  programa: string;
  inicio: string;
  fin: string;
  entorno: string;
  formato: string;
  code_page?: string;
  fuente_sha256: string;
  resumen: Summary;
  resultados?: CaseResult[];
  aprobaciones?: Approval[];
  cobertura_medida?: MeasuredCoverage;
}

export interface Baseline { corrida: string; aprobado_por: string; fecha: string; formato: string; rc: number; abend?: string }

export interface ProgramDetail {
  programa: string;
  analisis: Analysis;
  casos: Case[];
  fuente_sha256: string;
  archivos_fuente: string[];
  corridas: Run[];
  linea_base: Record<string, Baseline>;
  conductor?: string;
  cobertura?: Coverage;
  impacto?: Impact;
  cobertura_medida?: MeasuredCoverage;
  cobertura_medida_corrida?: string;
}

export interface ProgramSummary {
  programa: string;
  tipo: string;
  casos: number;
  pendientes: number;
  con_linea_base: number;
  ultima_corrida?: Run;
  advertencias: number;
  cobertura?: number;
  /** % de reglas ejecutadas en la última corrida que midió (-1 = nunca se midió) */
  cobertura_medida?: number;
}

export interface Output {
  dd: string;
  que: string;
  tipo: "workfile" | "reporte" | "log";
  columnas?: string[];
  filas?: string[][];
  texto?: string;
  error?: string;
}

export interface CaseFiles { entradas: Output[] | null; salidas: Output[] | null; linea_base: Output[] | null; log?: string }

export interface Config { entorno: string; formato: string; runner: string; usuario_por_header: boolean; raiz: string; adabas?: string; en_host?: boolean; mide_cobertura?: boolean }

export interface PlanFile { dd: string; que: string; lrecl?: number }
export interface PlanCase { caso: string; jcl: string; entradas: PlanFile[] | null; salidas: PlanFile[] | null; omitido?: string; adabas?: string; fuente_simulado?: string }
export interface Plan { en_host: boolean; entorno: string; casos: PlanCase[] }

export interface Coverage {
  reglas: number;
  reglas_cubiertas: number;
  reglas_pendientes?: string[];
  reglas_sin_casos?: string[];
  reglas_internas?: string[];
  campos: number;
  campos_sin_riesgo: number;
  campos_sin_validar?: string[];
  campos_sin_probar?: string[];
  porcentaje: number;
  porcentaje_entrada?: number;
}

export interface RuleChange {
  id: string;
  linea: number;
  antes?: string;
  despues?: string;
}

export interface Impact {
  fecha: string;
  fuente_anterior: string;
  fuente_nueva: string;
  reglas_nuevas?: RuleChange[];
  reglas_quitadas?: RuleChange[];
  reglas_modificadas?: RuleChange[];
  campos_nuevos?: string[];
  campos_quitados?: string[];
  campos_modificados?: string[];
  registros_modificados?: string[];
  casos_nuevos?: string[];
  casos_quitados?: string[];
  casos_a_revisar?: string[];
  lineas_base_viejas?: string[];
}

export interface DBCheck {
  ddm: string;
  descriptor: string;
  valor: string;
  alfanumerico?: boolean;
  debe_existir: boolean;
}

export interface CheckResult {
  nro: number;
  chequeo: DBCheck;
  casos: string[];
  encontrados?: number;
  ok: boolean;
}

export interface Verification {
  fecha: string;
  entorno: string;
  rc: number;
  abend?: string;
  chequeos: CheckResult[];
  error?: string;
}

export interface PreconditionsPlan {
  programa: string;
  fuente?: string;
  chequeos?: CheckResult[];
  error?: string;
  ultima?: Verification | null;
}
