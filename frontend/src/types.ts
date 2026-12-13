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
  error?: string;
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
}

export interface ProgramSummary {
  programa: string;
  tipo: string;
  casos: number;
  pendientes: number;
  con_linea_base: number;
  ultima_corrida?: Run;
  advertencias: number;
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

export interface Config { entorno: string; formato: string; runner: string; usuario_por_header: boolean; raiz: string }
