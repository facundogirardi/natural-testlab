import type { ReactNode } from "react";
import type { Coverage, MeasuredCoverage, Output, Status, Summary } from "../types";

// ---------- íconos (trazo simple, heredan el color) ----------
const PATHS: Record<string, string> = {
  play: "M7 4.5v15l12-7.5z",
  upload: "M12 16V4m0 0L7 9m5-5 5 5M4 16v3a1 1 0 0 0 1 1h14a1 1 0 0 0 1-1v-3",
  download: "M12 4v12m0 0-5-5m5 5 5-5M4 20h16",
  refresh: "M20 11a8 8 0 1 0-2.3 5.7M20 4v7h-7",
  plus: "M12 5v14M5 12h14",
  search: "m20 20-4.5-4.5M11 18a7 7 0 1 1 0-14 7 7 0 0 1 0 14z",
  alert: "M12 9v4m0 3.5v.5M10.3 4.2 2.6 18a2 2 0 0 0 1.7 3h15.4a2 2 0 0 0 1.7-3L13.7 4.2a2 2 0 0 0-3.4 0z",
  info: "M12 11v5m0-8.5V8M12 21a9 9 0 1 1 0-18 9 9 0 0 1 0 18z",
  check: "m5 12.5 4.5 4.5L19 7.5",
  x: "M6 6l12 12M18 6 6 18",
  batch: "M4 6h16M4 12h16M4 18h10",
  online: "M3 5h18v11H3zM8 20h8m-4-4v4",
  sub: "M8 4H5v16h3M16 4h3v16h-3M9 12h6",
  db: "M4 6c0-1.7 3.6-3 8-3s8 1.3 8 3-3.6 3-8 3-8-1.3-8-3zm0 0v12c0 1.7 3.6 3 8 3s8-1.3 8-3V6M4 12c0 1.7 3.6 3 8 3s8-1.3 8-3",
  file: "M14 3H6a1 1 0 0 0-1 1v16a1 1 0 0 0 1 1h12a1 1 0 0 0 1-1V8zm0 0v5h5",
  flask: "M9 3h6M10 3v6L4.5 18.5A1.7 1.7 0 0 0 6 21h12a1.7 1.7 0 0 0 1.5-2.5L14 9V3M7 15h10",
  back: "M15 5l-7 7 7 7",
  edit: "M4 20h4L19 9l-4-4L4 16zm9-13 4 4",
  trash: "M5 7h14M10 7V4h4v3m-7 0 1 13h8l1-13",
  shield: "M12 3 4 6v6c0 4.5 3.4 8.3 8 9 4.6-.7 8-4.5 8-9V6z",
  link: "M10 14a4 4 0 0 0 5.7 0l3-3a4 4 0 0 0-5.7-5.7l-1 1M14 10a4 4 0 0 0-5.7 0l-3 3a4 4 0 0 0 5.7 5.7l1-1",
  code: "m8 8-4 4 4 4m8-8 4 4-4 4m-6 3 4-14",
  list: "M9 6h11M9 12h11M9 18h11M4.5 6h.01M4.5 12h.01M4.5 18h.01",
  bulb: "M9 18h6m-5 3h4M12 3a6 6 0 0 0-3.5 10.9c.6.4 1 1.1 1 1.9V16h5v-.2c0-.8.4-1.5 1-1.9A6 6 0 0 0 12 3z",
  map: "M9 4 3 6v14l6-2 6 2 6-2V4l-6 2zm0 0v14m6-12v14",
  report: "M6 3h9l4 4v14H6zM9 12h7M9 16h7M9 8h3",
  grid: "M4 4h7v7H4zm9 0h7v7h-7zM4 13h7v7H4zm9 0h7v7h-7z",
};

export function Icon({ name, size = 16, className }: { name: keyof typeof PATHS | string; size?: number; className?: string }) {
  return (
    <svg className={className} width={size} height={size} viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth={2} strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
      <path d={PATHS[name] ?? PATHS.info} />
    </svg>
  );
}

// ---------- estados ----------
const LABEL: Record<Status, string> = { PASO: "Pasó", FALLO: "Falló", NUEVO: "Nuevo", ERROR: "Error", OMITIDO: "Omitido" };
const SYMBOL: Record<Status, string> = { PASO: "✔", FALLO: "✖", NUEVO: "●", ERROR: "✖", OMITIDO: "–" };
export const STATUS_HELP: Record<Status, string> = {
  PASO: "Las salidas son iguales a la línea base y se cumplió lo esperado.",
  FALLO: "Algo distinto de lo esperado o de la línea base: revisalo.",
  NUEVO: "Todavía no tiene línea base: revisá las salidas y, si están bien, fijala.",
  ERROR: "No se pudo ejecutar (entradas, conexión, cancelación).",
  OMITIDO: "No se ejecutó: el caso tiene datos a completar.",
};

// El estado siempre lleva símbolo y texto (nunca solo color).
export function StatusBadge({ status }: { status: Status }) {
  return (
    <span className={`badge st-${status.toLowerCase()}`} title={STATUS_HELP[status]}>
      <span aria-hidden="true">{SYMBOL[status]}</span> {LABEL[status]}
    </span>
  );
}

export function RunMini({ s }: { s: Summary }) {
  return (
    <span className="run-mini" aria-label={`${s.paso} pasaron, ${s.fallo + s.error} fallaron, ${s.nuevo} nuevos`}>
      <span className="ok" title="Pasaron">✔ {s.paso}</span>
      <span className="bad" title="Fallaron o dieron error">✖ {s.fallo + s.error}</span>
      <span className="new" title="Nuevos (sin línea base)">● {s.nuevo}</span>
    </span>
  );
}

// ---------- tipos de caso ----------
export const KIND: Record<string, { label: string; help: string }> = {
  nominal: { label: "Camino normal", help: "Datos válidos que no disparan ninguna validación: el programa tiene que procesar sin errores." },
  regla: { label: "Regla", help: "Hace que se cumpla una condición del programa (IF, DECIDE, ACCEPT/REJECT) para ver qué provoca." },
  limite: { label: "Límite", help: "Valores justo en el borde de una comparación numérica (valor −1, el valor, valor +1)." },
  condicion: { label: "Condición", help: "En una condición con AND, prueba que cada parte pesa: una en falso y las demás en verdadero." },
  formato: { label: "Formato", help: "Valores que cumplen y que rompen un MASK (fechas, dígitos, letras)." },
  robustez: { label: "Robustez", help: "Datos inválidos en campos que el programa no valida, para ver si cancela." },
  precondicion: { label: "Datos Adabas", help: "Necesita datos en la base de prueba (que exista o que no exista un registro)." },
  vacio: { label: "Archivo vacío", help: "Sin registros de entrada: totales en cero, sin cancelar." },
  lote: { label: "Lote", help: "Todos los registros juntos: totales, contadores y cortes." },
  salida: { label: "Salida", help: "Sale del programa con la tecla de salida." },
};

export function KindTag({ kind }: { kind: string }) {
  const k = KIND[kind];
  return <span className={`kind k-${kind}`} title={k?.help}>{k?.label ?? kind}</span>;
}

export const SOURCE: Record<string, { label: string; help: string }> = {
  entrada: { label: "Entrada", help: "Depende de los datos que recibe el programa: el testlab arma los casos solo." },
  adabas: { label: "Adabas", help: "Depende de lo que hay en la base: el caso indica qué datos tienen que existir." },
  interno: { label: "Interna", help: "Depende de datos que calcula el programa (acumulados, marcas, CALLNAT): se verifica con la corrida." },
};

export function SourceTag({ src }: { src: string }) {
  return <span className={`src src-${src}`} title={SOURCE[src]?.help}>{SOURCE[src]?.label ?? src}</span>;
}

// ---------- barras ----------
export type Segment = { value: number; cls: string; label: string };

export function StackedBar({ segments, thin, title }: { segments: Segment[]; thin?: boolean; title?: string }) {
  const total = segments.reduce((n, s) => n + s.value, 0);
  return (
    <div className={`sbar ${thin ? "thin" : ""}`} role="img" aria-label={title ?? segments.map((s) => `${s.label}: ${s.value}`).join(", ")}>
      {total > 0 && segments.filter((s) => s.value > 0).map((s) => (
        <span key={s.label} className={s.cls} style={{ width: `${(s.value * 100) / total}%` }} title={`${s.label}: ${s.value}`} />
      ))}
    </div>
  );
}

export function Legend({ segments }: { segments: Segment[] }) {
  return (
    <div className="legend">
      {segments.map((s) => <span key={s.label}><i className={s.cls} /> {s.label} <b>{s.value}</b></span>)}
    </div>
  );
}

export function Meter({ pct, title }: { pct: number | undefined; title?: string }) {
  if (pct === undefined || pct === null) return <span className="faint">—</span>;
  const cls = pct >= 80 ? "seg-good" : pct >= 50 ? "seg-warn" : "seg-bad";
  return (
    <span className="meter" title={title ?? "Cobertura estimada: reglas con caso listo + campos de entrada validados o probados"}>
      <StackedBar thin segments={[{ value: pct, cls, label: "Cubierto" }, { value: 100 - pct, cls: "seg-none", label: "Falta" }]} />
      <b>{pct}%</b>
    </span>
  );
}

export function coverageSegments(c: Coverage): Segment[] {
  const pending = c.reglas_pendientes?.length ?? 0;
  const none = c.reglas_sin_casos?.length ?? 0;
  const internal = c.reglas_internas?.length ?? 0;
  return [
    { value: c.reglas_cubiertas, cls: "seg-good", label: "Con caso listo" },
    { value: pending, cls: "seg-warn", label: "Caso a completar" },
    { value: none, cls: "seg-bad", label: "Sin caso" },
    { value: internal, cls: "seg-neutral", label: "Internas" },
  ];
}

/** Segmentos de la cobertura medida: reglas ejecutadas, no ejecutadas y sin sonda. */
export function measuredSegments(m: MeasuredCoverage): Segment[] {
  return [
    { value: m.ejecutadas.length, cls: "seg-good", label: "Ejecutadas" },
    { value: m.no_ejecutadas.length, cls: "seg-bad", label: "Ningún caso las ejecutó" },
    { value: Object.keys(m.sin_sonda ?? {}).length, cls: "seg-neutral", label: "Sin sonda" },
  ];
}

// ---------- bloques ----------
export function Stat({ label, icon, children, note }: { label: string; icon?: string; children: ReactNode; note?: ReactNode }) {
  return (
    <div className="stat">
      <span className="stat-label">{icon && <Icon name={icon} size={15} />}{label}</span>
      {children}
      {note && <span className="stat-note">{note}</span>}
    </div>
  );
}

export function Notice({ kind = "info", children }: { kind?: "info" | "warn" | "bad"; children: ReactNode }) {
  return (
    <div className={`notice ${kind}`}>
      <Icon name={kind === "info" ? "info" : "alert"} size={18} />
      <div className="grow">{children}</div>
    </div>
  );
}

export function Empty({ icon = "file", title, children }: { icon?: string; title: string; children?: ReactNode }) {
  return (
    <div className="empty">
      <Icon name={icon} size={36} />
      <b>{title}</b>
      {children && <div className="small">{children}</div>}
    </div>
  );
}

export function Segmented<T extends string>({ value, options, onChange }: { value: T; options: { value: T; label: string; count?: number }[]; onChange: (v: T) => void }) {
  return (
    <div className="seg" role="tablist">
      {options.map((o) => (
        <button key={o.value} role="tab" aria-selected={value === o.value} className={value === o.value ? "on" : ""} onClick={() => onChange(o.value)}>
          {o.label}{o.count !== undefined && <span className="count">{o.count}</span>}
        </button>
      ))}
    </div>
  );
}

export function Search({ value, onChange, placeholder }: { value: string; onChange: (v: string) => void; placeholder: string }) {
  return (
    <label className="search" style={{ margin: 0 }}>
      <span className="sr-only">{placeholder}</span>
      <Icon name="search" size={15} />
      <input type="search" value={value} onChange={(e) => onChange(e.target.value)} placeholder={placeholder} />
    </label>
  );
}

export const TYPE_ICON: Record<string, string> = { batch: "batch", online: "online", subprograma: "sub" };
export const TYPE_LABEL: Record<string, string> = { batch: "Batch", online: "Online", subprograma: "Subprograma" };

export function OutputView({ o }: { o: Output }) {
  if (o.tipo === "workfile") {
    if (o.error) return <p className="error">{o.error}</p>;
    if (!o.filas?.length) return <p className="muted small">(sin registros)</p>;
    return (
      <div className="table-wrap">
        <table className="grid">
          <thead><tr><th>#</th>{o.columnas!.map((c) => <th key={c}>{c}</th>)}</tr></thead>
          <tbody>
            {o.filas.slice(0, 200).map((r, i) => (
              <tr key={i}><td className="muted">{i + 1}</td>{r.map((v, j) => <td key={j}>{v === "" ? <span className="faint">(blanco)</span> : v}</td>)}</tr>
            ))}
          </tbody>
        </table>
        {o.filas.length > 200 && <p className="muted small">… y {o.filas.length - 200} registros más.</p>}
      </div>
    );
  }
  return <pre className="code">{o.texto || "(vacío)"}</pre>;
}

/** Menú para bajar un documento del programa en Markdown, Word o HTML imprimible (PDF). */
export function DownloadMenu({ prog, kind, label, icon = "download", small }: { prog: string; kind: "analisis" | "funcional"; label: string; icon?: string; small?: boolean }) {
  const base = `/api/programas/${encodeURIComponent(prog)}/${kind}`;
  const name = `${prog}-${kind}`;
  return (
    <details className={`dl-menu ${small ? "small" : ""}`} onClick={(e) => e.stopPropagation()}>
      <summary className="button"><Icon name={icon} size={14} /> {label} <span className="caret">▾</span></summary>
      <div className="dl-pop" role="menu">
        <a role="menuitem" href={`${base}.docx`} download={`${name}.docx`}><b>Word</b><span>.docx, para editar y compartir</span></a>
        <a role="menuitem" href={`${base}.html`} target="_blank" rel="noopener"><b>PDF / imprimir</b><span>se abre listo para guardar como PDF</span></a>
        <a role="menuitem" href={`${base}.md`} download={`${name}.md`}><b>Markdown</b><span>.md, para el repositorio o la wiki</span></a>
      </div>
    </details>
  );
}

export function Section({ title, icon, sub, actions, children }: { title: ReactNode; icon?: string; sub?: ReactNode; actions?: ReactNode; children: ReactNode }) {
  return (
    <section className="section">
      <div className="section-head">
        <div>
          <h2 className="section-title">{icon && <span className="ico"><Icon name={icon} size={16} /></span>}{title}</h2>
          {sub && <p className="section-sub">{sub}</p>}
        </div>
        {actions && <div className="actions">{actions}</div>}
      </div>
      {children}
    </section>
  );
}
