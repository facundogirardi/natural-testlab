import { useEffect, useState, type ReactNode } from "react";
import { api, fmtDate, prog as progUrl } from "../api";
import type { Analysis, Case, Config, Coverage, Field, Finding, Impact, MeasuredCoverage, Plan, PreconditionsPlan, ProgramDetail, Review, Run, Severity, Usage, Verification } from "../types";
import {
  coverageSegments, DownloadMenu, Empty, measuredSegments, Icon, KIND, KindTag, Legend, Notice, RunMini, Search, Segmented, SourceTag, StackedBar, Stat,
  Section, StatusBadge, TYPE_ICON, TYPE_LABEL,
} from "../components/UI";
import CaseEditor from "./CaseEditor";
import { CallTreeView, FieldTraceView } from "./ProgramMap";

type CaseFilter = "todos" | "listos" | "completar" | "sin-base" | "fallaron" | string;

export default function ProgramPage({ prog, tab: tabParam, sub, config }: { prog: string; tab: string; sub?: string; config: Config | null }) {
  const [p, setP] = useState<ProgramDetail | null>(null);
  const [error, setError] = useState("");
  const [selected, setSelected] = useState<Set<string>>(new Set());
  const [editing, setEditing] = useState<Case | "nuevo" | null>(null);
  const [running, setRunning] = useState(false);
  const [adabas, setAdabas] = useState<"simulado" | "real">("simulado");
  const [plan, setPlan] = useState<{ ids: string[]; data: Plan } | null>(null);

  const load = () =>
    api.get<ProgramDetail>(progUrl(prog)).then((d) => { setP(d); setError(""); }).catch((e: Error) => setError(e.message));
  useEffect(() => { load(); }, [prog]); // eslint-disable-line react-hooks/exhaustive-deps

  if (error && !p) return <Notice kind="bad">{error}</Notice>;
  if (!p) return <p className="muted">Cargando…</p>;
  const a = p.analisis;
  // Sin pestaña (o la vieja "analisis") se abre el resumen.
  const tab = !tabParam || tabParam === "analisis" ? (a.revision ? "resumen" : "reglas") : tabParam;
  const writes = a.adabas.some((d) => ["STORE", "UPDATE", "DELETE"].includes(d.sentencia));
  const base = (t: string) => `#/p/${encodeURIComponent(prog)}/${t}`;

  async function run(ids: string[], hostOK = false) {
    if (!hostOK && writes && adabas === "real" && !confirm("Los casos van a GRABAR en Adabas de verdad (STORE/UPDATE/DELETE). ¿Seguro?")) return;
    if (config?.en_host && !hostOK) {
      try {
        const q = ids.length ? `?casos=${ids.join(",")}` : "";
        setPlan({ ids, data: await api.get<Plan>(`${progUrl(prog)}/plan${q}`) });
      } catch (e) { setError((e as Error).message); }
      return;
    }
    setPlan(null);
    setRunning(true);
    setError("");
    try {
      const r = await api.post<Run>(`${progUrl(prog)}/corridas`, { casos: ids, confirmar_host: hostOK, ...(writes ? { adabas } : {}) });
      location.hash = `#/p/${encodeURIComponent(prog)}/corrida/${r.id}`;
    } catch (e) {
      setError((e as Error).message);
      setRunning(false);
    }
  }

  async function regenerate() {
    if (!confirm("Se vuelve a analizar el fuente y se regeneran los casos generados. Los casos editados o manuales se conservan. ¿Seguir?")) return;
    try { setP(await api.post<ProgramDetail>(`${progUrl(prog)}/regenerar`)); } catch (e) { setError((e as Error).message); }
  }

  async function remove(c: Case) {
    if (!confirm(`¿Borrar el caso ${c.id} "${c.titulo}"? Su línea base deja de usarse.`)) return;
    try { await api.del(`${progUrl(prog)}/casos/${c.id}`); load(); } catch (e) { setError((e as Error).message); }
  }

  const runnable = p.casos.filter((c) => !c.pendiente);
  const pending = p.casos.length - runnable.length;
  const lastRun = p.corridas[0];
  const withBase = Object.keys(p.linea_base).length;
  const risky = a.campos_entrada?.filter((f) => f.riesgo) ?? [];

  return (
    <section>
      {plan && <HostPlan plan={plan} writes={writes} adabas={adabas} running={running} onCancel={() => setPlan(null)} onConfirm={() => run(plan.ids, true)} />}

      <div className="page-head">
        <div>
          <a className="crumb" href="#/"><Icon name="back" size={14} /> Programas</a>
          <h1>
            <span className={`prog-icon ${a.tipo}`}><Icon name={TYPE_ICON[a.tipo] ?? "file"} size={18} /></span>
            <span className="mono">{p.programa}</span>
            <span className="tag tag-type" title={a.tipo_motivo}>{TYPE_LABEL[a.tipo] ?? a.tipo}</span>
          </h1>
          <p className="lead small">
            {a.lineas} líneas · {p.archivos_fuente.join(", ")} · versión <span className="mono">{p.fuente_sha256.slice(0, 10)}</span>
          </p>
        </div>
        <div className="actions">
          <DownloadMenu prog={p.programa} kind="analisis" label="Análisis" />
          <DownloadMenu prog={p.programa} kind="funcional" label="Documento funcional" icon="report" />
          {writes && (
            <label className="check" style={{ margin: 0 }} title="Por defecto la prueba simula las grabaciones: no toca la base.">
              <Icon name="db" size={15} /> Adabas
              <select value={adabas} onChange={(e) => setAdabas(e.target.value as "simulado" | "real")}>
                <option value="simulado">simulado (no graba)</option>
                <option value="real">real (graba en la base)</option>
              </select>
            </label>
          )}
          {selected.size > 0 && (
            <button onClick={() => run([...selected])} disabled={running}><Icon name="play" size={14} /> Ejecutar {selected.size} seleccionado{selected.size > 1 ? "s" : ""}</button>
          )}
          <button onClick={() => run([])} disabled={running || runnable.length === 0} className="primary">
            <Icon name="play" size={14} /> {running ? "Ejecutando…" : `Ejecutar todos (${runnable.length})`}
          </button>
        </div>
      </div>

      {error && <Notice kind="bad">{error}</Notice>}

      <div className="stats">
        {p.cobertura_medida ? (
          <MeasuredStat m={p.cobertura_medida} runUrl={`#/p/${encodeURIComponent(prog)}/corrida/${p.cobertura_medida_corrida}`} estimated={p.cobertura?.porcentaje} />
        ) : p.cobertura && <CoverageStat c={p.cobertura} measures={!!config?.mide_cobertura} />}
        <Stat label="Casos de prueba" icon="file" note={
          <>{withBase} con línea base{pending > 0 && <> · <span className="pending">{pending} a completar</span></>}</>
        }>
          <span className="stat-value">{p.casos.length} <small>{runnable.length} listos</small></span>
          <StackedBar thin segments={[
            { value: withBase, cls: "seg-good", label: "Con línea base" },
            { value: runnable.length - withBase, cls: "seg-new", label: "Sin línea base" },
            { value: pending, cls: "seg-warn", label: "A completar" },
          ]} />
        </Stat>
        <Stat label="Última corrida" icon="play" note={lastRun ? <a href={`#/p/${encodeURIComponent(prog)}/corrida/${lastRun.id}`}>{fmtDate(lastRun.inicio)} · ver detalle</a> : "Todavía no se ejecutó"}>
          {lastRun ? (
            <>
              <span className="stat-value" style={{ fontSize: "1.4rem" }}><RunMini s={lastRun.resumen} /></span>
              <StackedBar thin segments={[
                { value: lastRun.resumen.paso, cls: "seg-good", label: "Pasaron" },
                { value: lastRun.resumen.fallo + lastRun.resumen.error, cls: "seg-bad", label: "Fallaron" },
                { value: lastRun.resumen.nuevo, cls: "seg-new", label: "Nuevos" },
                { value: lastRun.resumen.omitido, cls: "seg-neutral", label: "Omitidos" },
              ]} />
            </>
          ) : <span className="stat-value faint">—</span>}
        </Stat>
        <Stat label="Campos de entrada" icon="shield" note={risky.length ? <>Con riesgo: <span className="mono">{risky.map((f) => f.campo).join(", ")}</span></> : "Ninguno con riesgo: todos validados o solo copiados"}>
          <span className="stat-value">{a.campos_entrada?.length ?? 0} {risky.length > 0 && <small className="pending">▲ {risky.length} sin validar</small>}</span>
        </Stat>
      </div>

      {a.advertencias.length > 0 && (
        <Notice kind="warn">
          <details>
            <summary><b>{a.advertencias.length} advertencia{a.advertencias.length > 1 ? "s" : ""} del análisis</b> <span className="muted">— cosas que el testlab no pudo resolver solo</span></summary>
            <ul>{a.advertencias.map((w, i) => <li key={i}>{w}</li>)}</ul>
          </details>
        </Notice>
      )}

      {p.impacto && p.impacto.fuente_nueva === p.fuente_sha256 && <ImpactView im={p.impacto} />}

      <nav className="tabs">
        {a.revision && <a className={tab === "resumen" ? "active" : ""} href={base("resumen")}>Resumen</a>}
        {a.revision && <a className={tab === "revision" ? "active" : ""} href={base("revision")}>Revisión del código <span className={`count ${(a.revision.por_severidad.alta ?? 0) > 0 ? "alert" : ""}`}>{a.revision.hallazgos.filter((f) => !f.descartado).length}</span></a>}
        <a className={tab === "reglas" ? "active" : ""} href={base("reglas")}>Reglas y validaciones <span className="count">{a.reglas.length}</span></a>
        <a className={tab === "casos" ? "active" : ""} href={base("casos")}>Casos <span className="count">{p.casos.length}</span></a>
        <a className={tab === "corridas" ? "active" : ""} href={base("corridas")}>Corridas <span className="count">{p.corridas.length}</span></a>
        <a className={tab === "fuente" ? "active" : ""} href={base("fuente")}>Datos (DEFINE DATA)</a>
        <a className={tab === "mapa" ? "active" : ""} href={base("mapa")}>Mapa y campos</a>
      </nav>

      {tab === "casos" && (
        <CasesView p={p} selected={selected} setSelected={setSelected} onEdit={setEditing} onRemove={remove} onRegenerate={regenerate} />
      )}
      {tab === "resumen" && a.revision && <OverviewView prog={p.programa} a={a} r={a.revision} />}
      {tab === "revision" && a.revision && <FindingsView r={a.revision} prog={p.programa} user={config?.usuario_por_header ? "" : undefined} onChange={setP} />}
      {tab === "reglas" && <AnalysisView a={a} driver={p.conductor} measured={p.cobertura_medida} />}
      {tab === "reglas" && a.adabas.some((d) => ["READ", "FIND", "GET", "HISTOGRAM"].includes(d.sentencia)) && <PreconditionsView prog={p.programa} host={!!config?.en_host} />}
      {tab === "fuente" && <DataView fields={a.datos.campos} missing={a.datos.data_areas_faltantes} />}
      {tab === "corridas" && <RunsView p={p} />}
      {tab === "mapa" && <CallTreeView prog={p.programa} />}
      {tab === "mapa" && <FieldTraceView key={sub ?? ""} prog={p.programa} fields={a.datos.campos} initial={sub} />}

      {config && tab === "casos" && config.runner === "comando" && (
        <p className="hint">Se ejecuta con un comando local ({config.entorno}). Para ejecutar en el mainframe, configurá <code>runner: "zowe"</code> en ntl.json.</p>
      )}

      {editing && (
        <CaseEditor prog={prog} analysis={a} initial={editing === "nuevo" ? null : editing} onClose={() => setEditing(null)} onSaved={() => { setEditing(null); load(); }} />
      )}
    </section>
  );
}

// ---------- resumen: qué hace y con qué se relaciona ----------

const REL_GROUPS: { title: string; icon: string; kinds: string[] }[] = [
  { title: "Archivos Adabas", icon: "db", kinds: ["archivo Adabas"] },
  { title: "Subrutinas", icon: "code", kinds: ["subrutina interna", "subrutina externa"] },
  { title: "Subprogramas y programas", icon: "link", kinds: ["subprograma (CALLNAT)", "programa (FETCH)"] },
  { title: "Work files y reportes", icon: "report", kinds: ["work file de entrada", "work file de salida", "reporte"] },
  { title: "Pantallas y parámetros", icon: "map", kinds: ["mapa", "parámetros"] },
  { title: "Data areas y copycodes", icon: "grid", kinds: ["data area", "copycode (INCLUDE)"] },
];

function linesText(ls?: number[]) {
  if (!ls?.length) return "";
  const head = ls.slice(0, 6).join(", ");
  return `${ls.length > 1 ? "líneas" : "línea"} ${head}${ls.length > 6 ? ` +${ls.length - 6}` : ""}`;
}

function OverviewView({ prog, a, r }: { prog: string; a: Analysis; r: Review }) {
  const known = new Set(REL_GROUPS.flatMap((g) => g.kinds));
  const groups = [
    ...REL_GROUPS.map((g) => ({ ...g, items: r.relaciones.filter((x) => g.kinds.includes(x.tipo)) })),
    { title: "Otros", icon: "file", kinds: [], items: r.relaciones.filter((x) => !known.has(x.tipo)) },
  ].filter((g) => g.items.length > 0);
  const serious = (r.por_severidad.alta ?? 0) + (r.por_severidad.media ?? 0);
  const active = r.hallazgos.filter((f) => !f.descartado).length;
  return (
    <>
      <Section title="Qué hace el programa" icon="bulb">
        <div className="card">
          <div className="overview">
            <div>
              <SummaryText text={r.resumen} />
              {r.comentario && r.comentario.length > 1 && (
                <details className="small muted">
                  <summary>Comentario del fuente</summary>
                  <pre className="code">{r.comentario.join("\n")}</pre>
                </details>
              )}
            </div>
            <dl className="facts">
              <div><dt>Tipo</dt><dd title={a.tipo_motivo}>{TYPE_LABEL[a.tipo] ?? a.tipo}</dd></div>
              <div><dt>Líneas</dt><dd>{a.lineas}</dd></div>
              {r.variables > 0 && <div><dt>Variables revisadas</dt><dd>{r.variables}</dd></div>}
              <div><dt>Reglas (IF, DECIDE…)</dt><dd>{a.reglas.length}</dd></div>
              <div><dt>Objetos relacionados</dt><dd>{r.relaciones.length}</dd></div>
              <div>
                <dt>Hallazgos</dt>
                <dd><a href={`#/p/${encodeURIComponent(prog)}/revision`}>{active}{serious > 0 && <span className="error-text"> · {serious} a revisar</span>}</a></dd>
              </div>
            </dl>
          </div>
        </div>
      </Section>

      <Section title="Relaciones" icon="link" sub="Con qué trabaja el programa: archivos Adabas, subrutinas, subprogramas, work files, reportes, mapas y data areas.">
        {groups.length === 0 ? <div className="card"><Empty icon="link" title="No usa otros objetos ni archivos" /></div> : (
          <div className="rel-grid">
            {groups.map((g) => (
              <div className="rel-group" key={g.title}>
                <div className="rel-group-head"><span className="ico"><Icon name={g.icon} size={16} /></span>{g.title}<span className="count">{g.items.length}</span></div>
                {g.items.map((x, i) => (
                  <div className="rel-item" key={i}>
                    <div className="rel-name"><span>{x.nombre}</span><span className="lines">{linesText(x.lineas)}</span></div>
                    {(x.detalle || g.kinds.length > 1) && (
                      <div className="rel-detail">{g.kinds.length > 1 && <span className="chip" style={{ marginRight: 6 }}>{x.tipo}</span>}{x.detalle}</div>
                    )}
                    {x.nota && <div className="rel-note">▲ {x.nota}</div>}
                  </div>
                ))}
              </div>
            ))}
          </div>
        )}
      </Section>

      <UsagesView prog={prog} a={a} />
      {a.ddms && Object.keys(a.ddms).length > 0 && <DDMView a={a} />}
    </>
  );
}

/** Quién usa este programa y en qué jobs corre (sale de la biblioteca cargada y de los JCL). */
function UsagesView({ prog, a }: { prog: string; a: Analysis }) {
  const [u, setU] = useState<Usage | null>(null);
  useEffect(() => { api.get<Usage>(`${progUrl(prog)}/usos`).then(setU).catch(() => setU({ llamado_por: [], jobs: [] })); }, [prog]);
  if (!u) return null;
  const callers = u.llamado_por ?? [];
  const jobs = u.jobs ?? [];
  const wfs = [...a.work_files_entrada.map((w) => ({ ...w, dir: "entrada" })), ...a.work_files_salida.map((w) => ({ ...w, dir: "salida" }))];
  return (
    <Section title="Quién lo usa y dónde corre" icon="map" sub={<>Sale de los programas y JCL cargados en el testlab. Para verlo completo cargá la biblioteca entera desde <a href="#/">Programas</a> y mirá el <a href="#/sistema">Sistema</a>.</>}>
      <div className="rel-grid">
        <div className="rel-group">
          <div className="rel-group-head"><span className="ico"><Icon name="link" size={16} /></span>Lo usan<span className="count">{callers.length}</span></div>
          {callers.length === 0 ? <div className="rel-item faint small">Ningún programa cargado lo llama{a.tipo === "batch" ? " (es un batch: lo ejecuta un JCL)" : ""}.</div> : callers.map((c) => (
            <div className="rel-item" key={c.programa + c.tipo}>
              <div className="rel-name"><a className="mono" href={`#/p/${encodeURIComponent(c.programa)}/resumen`}>{c.programa}</a><span className="lines">{linesText(c.lineas)}</span></div>
              <div className="rel-detail"><span className="chip">{c.tipo}</span></div>
            </div>
          ))}
        </div>
        <div className="rel-group">
          <div className="rel-group-head"><span className="ico"><Icon name="batch" size={16} /></span>Jobs<span className="count">{jobs.length}</span></div>
          {jobs.length === 0 ? <div className="rel-item faint small">No aparece en ningún JCL cargado.</div> : jobs.map((j) => (
            <div className="rel-item" key={j.archivo + j.paso}>
              <div className="rel-name"><span className="mono">{j.job} · {j.paso || "paso"}</span><span className="lines">{j.pgm} · LOGON {j.biblioteca || "?"}</span></div>
              {j.comentario && <div className="rel-detail">{j.comentario}</div>}
              {wfs.map((w) => {
                const ds = j.dds?.[`CMWKF${String(w.numero).padStart(2, "0")}`];
                return ds ? <div className="rel-detail" key={w.dir + w.numero}><span className="chip">WF {w.numero} {w.dir}</span> <span className="mono">{ds}</span></div> : null;
              })}
            </div>
          ))}
        </div>
      </div>
    </Section>
  );
}

/** Las definiciones (DDM) de los archivos Adabas que usa el programa. */
function DDMView({ a }: { a: Analysis }) {
  const ddms = Object.values(a.ddms ?? {});
  return (
    <Section title="Archivos Adabas (DDM)" icon="db" sub="Los campos que usa el programa según el DDM cargado. D = descriptor (se puede buscar por él), U = único, S = superdescriptor.">
      <div className="rel-grid">
        {ddms.map((d) => (
          <div className="rel-group" key={d.nombre}>
            <div className="rel-group-head"><span className="ico"><Icon name="db" size={16} /></span>{d.nombre}{d.file ? <span className="chip" style={{ marginLeft: 6 }}>file {d.file}</span> : null}<span className="count">{d.campos?.length ?? 0}</span></div>
            {(d.campos ?? []).map((c) => (
              <div className="rel-item" key={c.corto + c.nombre}>
                <div className="rel-name"><span>{c.nombre}</span><span className="lines">{c.formato}{c.largo ? ` ${c.largo}${c.decimales ? "," + c.decimales : ""}` : ""}{c.descriptor && c.descriptor !== "N" ? ` · ${c.descriptor}` : ""}</span></div>
                {c.observacion && <div className="rel-detail">{c.observacion}</div>}
              </div>
            ))}
          </div>
        ))}
      </div>
    </Section>
  );
}

/** El resumen, una oración por párrafo y con las listas largas entre paréntesis acortadas. */
function SummaryText({ text }: { text: string }) {
  const sentences = text.split(/(?<=[.)»])\s+(?=[A-ZÁÉÍÓÚÑ¿])/);
  return (
    <div className="summary">
      {sentences.map((x, i) => <p key={i}>{shortenLists(x)}</p>)}
    </div>
  );
}

function shortenLists(s: string): ReactNode[] {
  const out: ReactNode[] = [];
  let last = 0;
  for (const m of s.matchAll(/\(([^()]*)\)/g)) {
    const items = m[1].split(", ");
    if (items.length <= 6) continue;
    out.push(s.slice(last, m.index), `(${items.slice(0, 5).join(", ")}`);
    out.push(<span key={m.index} className="faint" title={m[1]}> y {items.length - 5} más</span>, ")");
    last = m.index + m[0].length;
  }
  out.push(s.slice(last));
  // Además, las listas largas de nombres (subrutinas, campos) sin paréntesis.
  return out.flatMap((x) => (typeof x === "string" ? shortenRuns(x) : [x]));
}

function shortenRuns(s: string): ReactNode[] {
  const out: ReactNode[] = [];
  let last = 0;
  for (const m of s.matchAll(/(?:[A-ZÑ#@][A-ZÑ0-9#@-]*, ){8,}[A-ZÑ#@][A-ZÑ0-9#@-]*/g)) {
    const items = m[0].split(", ");
    out.push(s.slice(last, m.index), items.slice(0, 6).join(", "), <span key={"r" + m.index} className="faint" title={m[0]}> y {items.length - 6} más</span>);
    last = m.index + m[0].length;
  }
  out.push(s.slice(last));
  return out;
}

function Effects({ list }: { list: string[] }) {
  const [all, setAll] = useState(false);
  if (!list.length) return <span className="faint">—</span>;
  const shown = all ? list : list.slice(0, 4);
  return (
    <>
      <ul className="plain">{shown.map((e, i) => <li key={i} className="mono">{e}</li>)}</ul>
      {list.length > 4 && <button className="link" style={{ paddingLeft: 0 }} onClick={() => setAll(!all)}>{all ? "ver menos" : `ver ${list.length - 4} más`}</button>}
    </>
  );
}

// ---------- revisión del código ----------

const SEVERITIES: Severity[] = ["alta", "media", "baja", "info"];
const SEV_LABEL: Record<Severity, string> = { alta: "Alta", media: "Media", baja: "Baja", info: "Para tener en cuenta" };
const SEV_HELP: Record<Severity, string> = {
  alta: "Puede cancelar, dar un resultado equivocado o no compilar",
  media: "Lógica que no se ejecuta, se contradice o depende de datos sin controlar",
  baja: "Código de más o poco prolijo: variables sin uso, truncamientos",
  info: "No necesariamente es un problema",
};
const SEV_RANK: Record<Severity, number> = { alta: 0, media: 1, baja: 2, info: 3 };

function FindingsView({ r, prog, user, onChange }: { r: Review; prog: string; user?: string; onChange: (p: ProgramDetail) => void }) {
  const [sev, setSev] = useState<"todas" | Severity>("todas");
  const [q, setQ] = useState("");
  const [err, setErr] = useState("");
  const t = q.trim().toLowerCase();
  const dismissed = r.hallazgos.filter((f) => f.descartado);

  async function dismiss(f: Finding) {
    let por = user ?? localStorage.getItem("ntl-usuario") ?? "";
    if (user === undefined && !por) {
      por = prompt("¿Quién lo descarta? (queda registrado)")?.trim() ?? "";
      if (!por) return;
      localStorage.setItem("ntl-usuario", por);
    }
    const motivo = prompt("¿Por qué no es un problema? (opcional, por ejemplo: «es a propósito, el campo se carga en el mapa»)");
    if (motivo === null) return;
    try { onChange(await api.post<ProgramDetail>(`${progUrl(prog)}/hallazgos/${f.clave}/descarte`, { por, motivo })); setErr(""); }
    catch (e) { setErr((e as Error).message); }
  }
  async function restore(f: Finding) {
    try {
      const res = await fetch(`${progUrl(prog)}/hallazgos/${f.clave}/descarte`, { method: "DELETE" });
      const data = await res.json();
      if (!res.ok) throw new Error(data.error ?? `Error ${res.status}`);
      onChange(data as ProgramDetail);
      setErr("");
    } catch (e) { setErr((e as Error).message); }
  }

  const shown = r.hallazgos.filter((f) => !f.descartado && (sev === "todas" ? f.severidad !== "info" : f.severidad === sev) &&
    (!t || `${f.campo ?? ""} ${f.mensaje} ${f.categoria} ${f.linea ?? ""}`.toLowerCase().includes(t)));
  // Agrupado por categoría; primero las categorías más graves.
  const byCat = new Map<string, Finding[]>();
  for (const f of shown) byCat.set(f.categoria, [...(byCat.get(f.categoria) ?? []), f]);
  const groups = [...byCat.entries()]
    .map(([cat, fs]) => ({ cat, fs: fs.sort((x, y) => SEV_RANK[x.severidad] - SEV_RANK[y.severidad] || (x.linea ?? 0) - (y.linea ?? 0)) }))
    .sort((x, y) => SEV_RANK[x.fs[0].severidad] - SEV_RANK[y.fs[0].severidad] || y.fs.length - x.fs.length);
  const info = r.por_severidad.info ?? 0;

  return (
    <Section title="Revisión del código" icon="shield" sub={
      <>Variables sin uso o usadas sin valor, validaciones que se contradicen o se repiten, ramas que nunca se ejecutan, incongruencias de formato,
        truncamientos, código inalcanzable, divisiones e índices sin control y riesgos con Adabas.</>
    }>
      {r.hallazgos.length === 0 ? <Notice kind="info">No se encontraron problemas en el código ({r.variables} variables revisadas).</Notice> : (
        <>
          <div className="sev-tiles">
            {SEVERITIES.map((s) => {
              const n = r.por_severidad[s] ?? 0;
              return (
                <button key={s} className={`sev-tile sev-${s} ${sev === s ? "on" : ""} ${n === 0 ? "zero" : ""}`} onClick={() => setSev(sev === s ? "todas" : s)} aria-pressed={sev === s}>
                  <b>{n}</b><span className="lbl">{SEV_LABEL[s]}</span><span className="help">{SEV_HELP[s]}</span>
                </button>
              );
            })}
          </div>
          <div className="toolbar">
            <span className="small muted">
              {sev === "todas" ? <>Mostrando severidad alta, media y baja{info > 0 && <> · <button className="link" onClick={() => setSev("info")}>ver {info} para tener en cuenta</button></>}</>
                : <>Mostrando severidad <b>{SEV_LABEL[sev].toLowerCase()}</b> · <button className="link" onClick={() => setSev("todas")}>ver todas</button></>}
            </span>
            <span className="grow" />
            {r.hallazgos.length > 6 && <Search value={q} onChange={setQ} placeholder="Buscar por campo, línea o texto" />}
          </div>
          {groups.length === 0 && <div className="card"><Empty icon="search" title="No hay hallazgos con ese filtro" /></div>}
          {groups.map((g) => (
            <div className="find-group" key={g.cat}>
              <h3>{g.cat[0].toUpperCase() + g.cat.slice(1)} <span className="count">{g.fs.length}</span></h3>
              {g.fs.map((f, i) => <FindingCard key={i} f={f} onDismiss={f.clave ? () => dismiss(f) : undefined} />)}
            </div>
          ))}
          {err && <Notice kind="bad">{err}</Notice>}
          {dismissed.length > 0 && (
            <details className="find-group">
              <summary className="small muted" style={{ cursor: "pointer", marginBottom: "0.5rem" }}>
                <b>{dismissed.length} descartado{dismissed.length > 1 ? "s" : ""}</b> — marcados como «no es un problema»; no cuentan en los totales ni en el documento funcional
              </summary>
              {dismissed.map((f, i) => <FindingCard key={i} f={f} onRestore={() => restore(f)} />)}
            </details>
          )}
        </>
      )}
    </Section>
  );
}

function FindingCard({ f, onDismiss, onRestore }: { f: Finding; onDismiss?: () => void; onRestore?: () => void }) {
  return (
    <div className={`finding sev-${f.severidad} ${f.descartado ? "dismissed" : ""}`}>
      <span className="bar" />
      <div className="finding-body">
        <div className="finding-meta">
          <span className={`tag sev-${f.severidad}`} title={SEV_HELP[f.severidad]}>{SEV_LABEL[f.severidad]}</span>
          {f.linea ? <span className="chip">línea {f.linea}</span> : null}
          {f.campo && <span className="chip mono">{f.campo}</span>}
        </div>
        <div className="finding-msg">{f.mensaje}</div>
        {f.sugerencia && <div className="finding-tip"><Icon name="bulb" size={13} /><span><b>Sugerencia:</b> {f.sugerencia}</span></div>}
        {(onDismiss || onRestore) && (
          <div className="finding-actions">
            {f.descartado && <span className="xsmall muted">Descartado por <b>{f.descartado.por}</b> el {fmtDate(f.descartado.fecha)}{f.descartado.motivo ? <>: «{f.descartado.motivo}»</> : ""}</span>}
            {onDismiss && <button className="link" style={{ paddingLeft: 0 }} onClick={onDismiss} title="Lo saca de los totales y del documento funcional; queda registrado quién y por qué"><Icon name="check" size={13} /> No es un problema</button>}
            {onRestore && <button className="link" onClick={onRestore}><Icon name="refresh" size={13} /> Restaurar</button>}
          </div>
        )}
      </div>
    </div>
  );
}

// ---------- cobertura ----------

function MeasuredStat({ m, runUrl, estimated }: { m: MeasuredCoverage; runUrl: string; estimated?: number }) {
  const segs = measuredSegments(m);
  return (
    <Stat label="Cobertura medida" icon="check" note={
      <>Reglas que el programa <b>ejecutó de verdad</b> en <a href={runUrl}>la última corrida con sondas</a> ({m.casos_medidos} casos). Estimada a partir del fuente: {estimated ?? "—"}%.</>
    }>
      <span className="stat-value" title="Reglas ejecutadas por al menos un caso / reglas con sonda">{m.porcentaje}% <small>{m.ejecutadas.length}/{m.con_sonda} reglas</small></span>
      <StackedBar segments={segs} />
      <Legend segments={segs.filter((s) => s.value > 0)} />
    </Stat>
  );
}

function CoverageStat({ c, measures }: { c: Coverage; measures: boolean }) {
  const segs = coverageSegments(c);
  const internal = c.reglas_internas?.length ?? 0;
  return (
    <Stat label="Cobertura estimada" icon="check" note={
      <>
        {internal > 0
          ? <>Sin las {internal} reglas internas: <b>{c.porcentaje_entrada}%</b> de lo que se controla desde la entrada. </>
          : "Reglas con caso listo + campos validados o probados. "}
        {measures ? "Se mide de verdad al correr los casos con la copia instrumentada." : "La medición real está apagada (cobertura.medir en ntl.json)."}
      </>
    }>
      <span className="stat-value" title={coverageTitle(c)}>{c.porcentaje}% <small>{c.reglas_cubiertas}/{c.reglas} reglas</small></span>
      <StackedBar segments={segs} title={coverageTitle(c)} />
      <Legend segments={segs.filter((s) => s.value > 0)} />
    </Stat>
  );
}

function coverageTitle(c: Coverage): string {
  const out = ["Reglas con caso listo + campos de entrada validados o probados con datos inválidos."];
  if (c.reglas_pendientes?.length) out.push(`Con casos por completar: ${c.reglas_pendientes.join(", ")}`);
  if (c.reglas_sin_casos?.length) out.push(`Sin casos: ${c.reglas_sin_casos.join(", ")}`);
  if (c.reglas_internas?.length) out.push(`Internas (dependen de datos que calcula el programa; se verifican con la corrida): ${c.reglas_internas.join(", ")}`);
  if (c.campos_sin_validar?.length) out.push(`Campos sin validar: ${c.campos_sin_validar.join(", ")}`);
  return out.join("\n");
}

// ---------- casos ----------

function CasesView({ p, selected, setSelected, onEdit, onRemove, onRegenerate }: {
  p: ProgramDetail; selected: Set<string>; setSelected: (s: Set<string>) => void;
  onEdit: (c: Case | "nuevo") => void; onRemove: (c: Case) => void; onRegenerate: () => void;
}) {
  const [filter, setFilter] = useState<CaseFilter>("todos");
  const [q, setQ] = useState("");
  const lastRun = p.corridas[0];
  const lastStatus = new Map((lastRun?.resultados ?? []).map((r) => [r.caso, r.estado]));
  const kinds = [...new Set(p.casos.map((c) => c.tipo))];

  const match = (c: Case) => {
    switch (filter) {
      case "todos": break;
      case "listos": if (c.pendiente) return false; break;
      case "completar": if (!c.pendiente) return false; break;
      case "sin-base": if (c.pendiente || p.linea_base[c.id]) return false; break;
      case "fallaron": { const s = lastStatus.get(c.id); if (s !== "FALLO" && s !== "ERROR") return false; break; }
      default: if (c.tipo !== filter) return false;
    }
    const t = q.trim().toLowerCase();
    return !t || `${c.id} ${c.titulo} ${c.que_prueba}`.toLowerCase().includes(t);
  };
  const shown = p.casos.filter(match);
  const toggle = (id: string) => {
    const s = new Set(selected);
    if (s.has(id)) s.delete(id); else s.add(id);
    setSelected(s);
  };
  const selectable = shown.filter((c) => !c.pendiente);
  const allOn = selectable.length > 0 && selectable.every((c) => selected.has(c.id));
  const failed = p.casos.filter((c) => ["FALLO", "ERROR"].includes(lastStatus.get(c.id) ?? "")).length;
  const [grouped, setGrouped] = useState(() => localStorage.getItem("ntl-casos-por-regla") === "1");
  const setGroup = (v: boolean) => { setGrouped(v); localStorage.setItem("ntl-casos-por-regla", v ? "1" : "0"); };

  const row = (c: Case) => {
    const b = p.linea_base[c.id];
    const st = lastStatus.get(c.id);
    return (
      <tr key={c.id} className={c.pendiente ? "is-pending" : ""}>
        <td><input type="checkbox" disabled={!!c.pendiente} checked={selected.has(c.id)} onChange={() => toggle(c.id)} aria-label={`Seleccionar ${c.id}`} /></td>
        <td className="nowrap">
          <div className="stack" style={{ gap: "0.3rem", alignItems: "flex-start" }}>
            <b className="mono">{c.id}</b>
            <KindTag kind={c.tipo} />
            {c.origen !== "generado" && <span className="tag tag-edit">{c.origen}</span>}
            {c.adabas_real && <span className="tag tag-real" title={c.adabas_motivo}>graba en Adabas</span>}
          </div>
        </td>
        <td style={{ maxWidth: 520 }}>
          <div className="strong">{c.titulo}</div>
          <div className="muted small">{c.que_prueba}</div>
          {c.pendiente && <div className="pending small" style={{ marginTop: 4 }}>▲ <b>A completar:</b> {c.pendiente}</div>}
          {c.precondiciones?.map((pc, i) => <div key={i} className="small" style={{ marginTop: 4 }}><Icon name="db" size={12} /> {pc}</div>)}
        </td>
        <td className="small"><ExpectSummary c={c} /></td>
        <td className="small nowrap">{b ? <span className="ok-text">✔ {b.aprobado_por}<br /><span className="muted">{fmtDate(b.fecha)}</span></span> : <span className="faint">—</span>}</td>
        <td className="small nowrap">{st ? <StatusBadge status={st} /> : <span className="faint">—</span>}</td>
        <td className="nowrap">
          <button className="link" onClick={() => onEdit(c)} title="Editar"><Icon name="edit" size={14} /><span className="sr-only">Editar</span></button>
          <button className="link danger" onClick={() => onRemove(c)} title="Borrar"><Icon name="trash" size={14} /><span className="sr-only">Borrar</span></button>
        </td>
      </tr>
    );
  };

  const head = (
    <thead>
      <tr>
        <th style={{ width: 32 }}>
          <input type="checkbox" checked={allOn} aria-label="Seleccionar todos los visibles"
            onChange={() => { const s = new Set(selected); selectable.forEach((c) => (allOn ? s.delete(c.id) : s.add(c.id))); setSelected(s); }} />
        </th>
        <th>Caso</th>
        <th>Qué prueba</th>
        <th>Qué se espera</th>
        <th>Línea base</th>
        <th>Último resultado</th>
        <th></th>
      </tr>
    </thead>
  );

  // Agrupados por regla, en el orden del fuente; los que no prueban una regla van en "Generales".
  const rules = new Map(p.analisis.reglas.map((r) => [r.id, r]));
  const groups = new Map<string, Case[]>();
  for (const c of shown) {
    const k = c.regla && rules.has(c.regla) ? c.regla : "";
    groups.set(k, [...(groups.get(k) ?? []), c]);
  }
  const groupList = [...groups.entries()].sort(([x], [y]) => (x === "" ? -1 : y === "" ? 1 : (rules.get(x)!.linea - rules.get(y)!.linea)));

  return (
    <>
      <div className="toolbar">
        <Segmented<CaseFilter> value={filter} onChange={setFilter} options={[
          { value: "todos", label: "Todos", count: p.casos.length },
          { value: "listos", label: "Listos", count: p.casos.filter((c) => !c.pendiente).length },
          { value: "completar", label: "A completar", count: p.casos.filter((c) => c.pendiente).length },
          { value: "sin-base", label: "Sin línea base", count: p.casos.filter((c) => !c.pendiente && !p.linea_base[c.id]).length },
          ...(failed ? [{ value: "fallaron", label: "Fallaron", count: failed }] : []),
        ]} />
        <select value={kinds.includes(filter) ? filter : ""} onChange={(e) => setFilter(e.target.value || "todos")} aria-label="Filtrar por tipo de caso">
          <option value="">Todos los tipos</option>
          {kinds.map((k) => <option key={k} value={k}>{KIND[k]?.label ?? k}</option>)}
        </select>
        <Search value={q} onChange={setQ} placeholder="Buscar en los casos" />
        <label className="check" style={{ margin: 0 }} title="Muestra los casos debajo de la regla (IF, DECIDE…) que prueba cada uno">
          <input type="checkbox" checked={grouped} onChange={(e) => setGroup(e.target.checked)} /> Agrupar por regla
        </label>
        <span className="grow" />
        <button onClick={() => onEdit("nuevo")}><Icon name="plus" size={14} /> Nuevo caso</button>
        <button onClick={onRegenerate} title="Vuelve a leer el fuente y regenera los casos automáticos"><Icon name="refresh" size={14} /> Volver a analizar</button>
      </div>

      {grouped && shown.length > 0 ? groupList.map(([id, cs]) => {
        const r = rules.get(id);
        const bad = cs.filter((c) => ["FALLO", "ERROR"].includes(lastStatus.get(c.id) ?? "")).length;
        return (
          <details className="rule-group" key={id || "generales"} open={groupList.length <= 6 || bad > 0}>
            <summary>
              <b className="mono">{r ? r.id : "Generales"}</b>
              <span className="rule-text">{r ? <><span className="faint">línea {r.linea} · </span><span className="mono">{r.texto}</span></> : "Camino normal, archivo vacío, lote, robustez y otros casos que no apuntan a una regla"}</span>
              {bad > 0 && <span className="tag sev-alta">{bad} fallaron</span>}
              <span className="chip">{cs.length} caso{cs.length > 1 ? "s" : ""}</span>
            </summary>
            <div className="table-wrap"><table>{head}<tbody>{cs.map(row)}</tbody></table></div>
          </details>
        );
      }) : <div className="card flush table-wrap">
        {shown.length === 0 ? <Empty icon="search" title="No hay casos con este filtro" /> : (
          <table>
            {head}
            <tbody>
              {shown.map(row)}
            </tbody>
          </table>
        )}
      </div>}
    </>
  );
}

function ExpectSummary({ c }: { c: Case }) {
  const e = c.esperado;
  const items: string[] = [];
  if (e.rc !== undefined && e.rc !== null) items.push(`Termina con RC ${e.rc}`);
  e.textos?.forEach((t) => items.push(`Aparece "${t}"`));
  if (e.min_registros) Object.entries(e.min_registros).forEach(([wf, n]) => items.push(`Work file ${wf}: al menos ${n} registro${n > 1 ? "s" : ""}`));
  if (e.textos_ausentes?.length) items.push(`Sin mensajes de error`);
  e.notas?.forEach((n) => items.push(n));
  if (!items.length) return <span className="muted">Que no cancele; se compara con la línea base</span>;
  return <ul className="plain">{items.map((i, k) => <li key={k}>{i}</li>)}</ul>;
}

// ---------- corridas ----------

function RunsView({ p }: { p: ProgramDetail }) {
  if (p.corridas.length === 0) {
    return <div className="card"><Empty icon="play" title="Todavía no se ejecutó ninguna prueba">Usá <b>Ejecutar todos</b> arriba a la derecha.</Empty></div>;
  }
  return (
    <div className="card flush table-wrap">
      <table>
        <thead><tr><th>Corrida</th><th>Dónde</th><th className="num">Casos</th><th>Resultado</th><th>Línea base</th></tr></thead>
        <tbody>
          {p.corridas.map((r) => {
            const ap = r.aprobaciones?.filter((x) => x.decision === "aprobado").at(-1);
            const url = `#/p/${encodeURIComponent(p.programa)}/corrida/${r.id}`;
            return (
              <tr key={r.id} className="clickable" onClick={() => (location.hash = url)}>
                <td><a className="mono strong" href={url}>{r.id}</a><div className="muted xsmall">{fmtDate(r.inicio)}</div></td>
                <td className="small">{r.entorno} · {r.formato}{r.adabas === "real" && <span className="tag tag-real">Adabas real</span>}{r.fuente_sha256 !== p.fuente_sha256 && <div className="muted xsmall">con otra versión del fuente</div>}</td>
                <td className="num">{r.resumen.total}</td>
                <td style={{ minWidth: 200 }}>
                  <RunMini s={r.resumen} />
                  <div style={{ marginTop: 6 }}>
                    <StackedBar thin segments={[
                      { value: r.resumen.paso, cls: "seg-good", label: "Pasaron" },
                      { value: r.resumen.fallo + r.resumen.error, cls: "seg-bad", label: "Fallaron" },
                      { value: r.resumen.nuevo, cls: "seg-new", label: "Nuevos" },
                      { value: r.resumen.omitido, cls: "seg-neutral", label: "Omitidos" },
                    ]} />
                  </div>
                </td>
                <td className="small">{ap ? <span className="ok-text">✔ fijada por {ap.por}</span> : <span className="faint">—</span>}</td>
              </tr>
            );
          })}
        </tbody>
      </table>
    </div>
  );
}

// ---------- análisis ----------

function AnalysisView({ a, driver, measured }: { a: Analysis; driver?: string; measured?: MeasuredCoverage }) {
  const [src, setSrc] = useState("todas");
  const bySrc = (s: string) => a.reglas.filter((r) => r.sobre === s).length;
  const notRun = new Set(measured?.no_ejecutadas ?? []);
  const rules = a.reglas.filter((r) => src === "todas" || (src === "no-ejecutadas" ? notRun.has(r.id) : r.sobre === src));
  const reads = a.adabas.filter((d) => !["STORE", "UPDATE", "DELETE"].includes(d.sentencia));
  const writes = a.adabas.filter((d) => ["STORE", "UPDATE", "DELETE"].includes(d.sentencia));
  return (
    <>
      <div className={a.revision ? "" : "cols"}>
        {!a.revision && <div>
          <div className="card">
            <h2>Tipo: {TYPE_LABEL[a.tipo] ?? a.tipo}</h2>
            <p className="small muted">{a.tipo_motivo}</p>
          </div>
          <div className="card">
            <h2>Qué recibe</h2>
            <div className="io-list">
              {a.work_files_entrada.map((w) => (
                <div className="io" key={w.numero}>
                  <b>Work file {w.numero} <span className="muted small">· CMWKF{String(w.numero).padStart(2, "0")} · {w.lrecl} bytes · línea {w.linea}</span></b>
                  <span className="mono">{w.campos.join(", ")}</span>
                </div>
              ))}
              {a.pantallas.map((s, i) => (
                <div className="io" key={i}>
                  <b>{s.mapa ? `Mapa ${s.mapa}` : "Pantalla (INPUT)"} <span className="muted small">· línea {s.linea}</span></b>
                  <span className="mono">{s.campos.length ? s.campos.join(", ") : "solo texto y teclas"}</span>
                </div>
              ))}
              {a.parametros.length > 0 && <div className="io"><b>Parámetros</b><span className="mono">{a.parametros.join(", ")}</span></div>}
              {!a.work_files_entrada.length && !a.pantallas.length && !a.parametros.length && <span className="muted small">No se detectaron entradas.</span>}
            </div>
          </div>
          <div className="card">
            <h2>Qué produce</h2>
            <div className="io-list">
              {a.work_files_salida.map((w) => (
                <div className="io" key={`${w.numero}-${w.linea}`}>
                  <b>Work file {w.numero} <span className="muted small">· {w.lrecl} bytes · línea {w.linea}</span></b>
                  <span className="mono">{w.campos.join(", ")}</span>
                </div>
              ))}
              {a.reportes.map((r) => (
                <div className="io" key={r.numero}><b>Reporte {r.numero} <span className="muted small">· {r.numero === 0 ? "CMPRINT" : `CMPRT${String(r.numero).padStart(2, "0")}`}</span></b><span className="mono">líneas {r.lineas.join(", ")}</span></div>
              ))}
              {!a.work_files_salida.length && !a.reportes.length && <span className="muted small">No graba archivos ni reportes.</span>}
            </div>
          </div>
          <div className="card">
            <h2>Adabas</h2>
            {writes.length > 0 && <Notice kind="warn">Graba en la base. Las pruebas lo <b>simulan</b> por defecto: no se toca Adabas.</Notice>}
            <ul className="plain small">
              {[...reads, ...writes].map((d, i) => (
                <li key={i}><span className="faint">L{d.linea}</span> <b>{d.sentencia}</b> {d.vista}{d.ddm && <span className="muted"> ({d.ddm})</span>}{d.descriptor && <> con <span className="mono">{d.descriptor}{d.valor ? ` = ${d.valor}` : ""}</span></>}</li>
              ))}
              {!a.adabas.length && <li className="muted">No accede a Adabas.</li>}
            </ul>
            {a.llamadas.length > 0 && (
              <>
                <h3>Llama a</h3>
                <ul className="plain small">{a.llamadas.map((c, i) => <li key={i}><span className="faint">L{c.linea}</span> {c.tipo} <span className="mono">{c.nombre}</span></li>)}</ul>
              </>
            )}
          </div>
        </div>}

        <div>
          <div className="card">
            <div className="card-head">
              <h2 className="section-title"><span className="ico"><Icon name="list" size={16} /></span>Reglas del programa</h2>
              <Segmented value={src} onChange={setSrc} options={[
                { value: "todas", label: "Todas", count: a.reglas.length },
                { value: "entrada", label: "Sobre la entrada", count: bySrc("entrada") },
                { value: "adabas", label: "Sobre Adabas", count: bySrc("adabas") },
                { value: "interno", label: "Internas", count: bySrc("interno") },
                ...(measured ? [{ value: "no-ejecutadas", label: "No ejecutadas", count: notRun.size }] : []),
              ]} />
            </div>
            <p className="hint">Cada IF, DECIDE, ACCEPT/REJECT con lo que provoca. Las de <b>entrada</b> generan casos solos; las de <b>Adabas</b> indican qué datos tiene que haber en la base; las <b>internas</b> dependen de cálculos del programa y se verifican con la corrida.</p>
            <div className="table-wrap" style={{ margin: "0 -1.5rem -1.35rem" }}>
              <table>
                <thead><tr><th>Regla</th><th>Condición</th><th>Sobre</th><th>Qué provoca</th>{measured && <th title="Según las sondas de la última corrida que midió cobertura">¿Se ejecutó?</th>}</tr></thead>
                <tbody>
                  {rules.map((r) => (
                    <tr key={r.id}>
                      <td className="nowrap"><b>{r.id}</b><div className="faint xsmall">línea {r.linea}{r.dentro_de && ` · dentro de ${r.dentro_de}`}</div></td>
                      <td className="mono small">{r.texto}</td>
                      <td><SourceTag src={r.sobre} /></td>
                      <td className="small" style={{ width: "42%" }}><Effects list={r.efectos} /></td>
                      {measured && <td className="small nowrap"><Executed m={measured} id={r.id} /></td>}
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          </div>
        </div>
      </div>

      {a.campos_entrada?.length ? (
        <div className="card">
          <h2 className="section-title" style={{ marginBottom: "0.4rem" }}><span className="ico"><Icon name="shield" size={16} /></span>Campos de entrada y qué valida el programa</h2>
          <p className="hint">Los campos con <span className="pending">▲</span> pueden romper el programa (se usan en cuentas, comparaciones o búsquedas en Adabas sin validarlos): se generan casos de <b>robustez</b> con datos inválidos para ver qué pasa.</p>
          <div className="table-wrap" style={{ margin: "0 -1.5rem -1.35rem" }}>
            <table>
              <thead><tr><th>Campo</th><th>Formato</th><th>Viene de</th><th>Controla el valor</th><th>Controla el formato</th><th>Se usa en cuentas</th><th>Riesgo</th></tr></thead>
              <tbody>
                {a.campos_entrada.map((f) => (
                  <tr key={f.campo + f.origen}>
                    <td className="mono nowrap">{f.riesgo && <span className="pending">▲ </span>}{f.campo}{f.clave_adabas && <span className="tag">clave Adabas</span>}</td>
                    <td className="mono">{f.formato}</td>
                    <td className="small">{f.origen}</td>
                    <td className="small">{f.valida_valor ? <span className="ok-text">✔ {(f.reglas ?? []).join(", ")}</span> : <span className="faint">no</span>}</td>
                    <td className="small">{f.valida_formato ? <span className="ok-text">✔</span> : <span className="faint">no</span>}</td>
                    <td className="small">{f.calculos?.length ? `líneas ${f.calculos.join(", ")}` : <span className="faint">—</span>}</td>
                    <td className="small">{f.riesgo ? <span className="error-text">{f.riesgo}</span> : <span className="faint">{f.sin_uso ? "no lo usa" : "—"}</span>}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        </div>
      ) : null}

      {driver && (
        <div className="card">
          <h2>Programa conductor</h2>
          <p className="hint">Para probar el subprograma: catalogalo en la biblioteca de pruebas. Lee los parámetros del work file 1, hace el CALLNAT y graba los parámetros devueltos en el work file 2.</p>
          <pre className="code">{driver}</pre>
        </div>
      )}
    </>
  );
}

function Executed({ m, id }: { m: MeasuredCoverage; id: string }) {
  const cases = m.casos_por_regla?.[id];
  if (cases?.length) {
    return <span className="ok-text" title={`Casos: ${cases.join(", ")}`}>✔ sí <span className="muted">({cases.length > 3 ? `${cases.slice(0, 3).join(", ")}…` : cases.join(", ")})</span></span>;
  }
  const why = m.sin_sonda?.[id];
  if (why) return <span className="faint" title={why}>sin sonda</span>;
  return <span className="error-text">✖ ningún caso</span>;
}

function DataView({ fields, missing }: { fields: Field[]; missing?: string[] }) {
  const rows: { f: Field; depth: number }[] = [];
  const walk = (fs: Field[], d: number) => fs.forEach((f) => { rows.push({ f, depth: d }); if (f.hijos) walk(f.hijos, d + 1); });
  walk(fields, 0);
  return (
    <>
      {missing?.length ? <Notice kind="warn">Faltan data areas: <b className="mono">{missing.join(", ")}</b>. Cargalas junto con el fuente para completar el análisis.</Notice> : null}
      <div className="card flush table-wrap">
        <table>
          <thead><tr><th>Campo</th><th>Formato</th><th>Sección</th><th>Origen</th></tr></thead>
          <tbody>
            {rows.map(({ f, depth }, i) => (
              <tr key={i}>
                <td className="mono" style={{ paddingLeft: 12 + depth * 20 }}><span className="faint">{f.nivel}</span> {f.nombre}</td>
                <td className="mono">
                  {f.formato ? `${f.formato}${f.largo ?? ""}${f.decimales ? `.${f.decimales}` : ""}` : f.ddm ? `VIEW OF ${f.ddm}` : <span className="faint">grupo</span>}
                  {f.ocurrencias ? ` (1:${f.ocurrencias})` : ""}
                </td>
                <td className="small">{f.seccion}</td>
                <td className="small">{f.origen ?? (f.vista ? `vista ${f.vista}` : "")}</td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
    </>
  );
}

// ---------- impacto ----------

function ImpactView({ im }: { im: Impact }) {
  const list = (title: string, xs?: string[]) =>
    xs?.length ? <li><b>{title}:</b><ul>{xs.map((x) => <li key={x} className="mono small">{x}</li>)}</ul></li> : null;
  const rules = [
    ...(im.reglas_modificadas ?? []).map((r) => `~ ${r.id} (línea ${r.linea}): ${r.antes} → ${r.despues}`),
    ...(im.reglas_nuevas ?? []).map((r) => `+ ${r.id} (línea ${r.linea}): ${r.despues}`),
    ...(im.reglas_quitadas ?? []).map((r) => `- ${r.id}: ${r.antes}`),
  ];
  const empty = !rules.length && ![im.campos_nuevos, im.campos_quitados, im.campos_modificados, im.registros_modificados, im.casos_nuevos, im.casos_quitados, im.casos_a_revisar, im.lineas_base_viejas].some((x) => x?.length);
  const urgent = !!im.lineas_base_viejas?.length || !!im.casos_a_revisar?.length;
  return (
    <Notice kind={urgent ? "warn" : "info"}>
      <details open={urgent}>
        <summary>
          <b>Cambió el fuente</b> <span className="muted small">({fmtDate(im.fecha)}, versión anterior {im.fuente_anterior.slice(0, 10)})</span>
          {im.lineas_base_viejas?.length ? <span className="error-text"> · {im.lineas_base_viejas.length} líneas base ya no corresponden</span> : null}
        </summary>
        {empty ? <p className="small">No cambian reglas, campos ni casos.</p> : (
          <ul className="small">
            {list("Reglas", rules)}
            {list("Campos nuevos", im.campos_nuevos)}
            {list("Campos quitados", im.campos_quitados)}
            {list("Campos modificados", im.campos_modificados)}
            {list("Registros modificados", im.registros_modificados)}
            {list("Casos nuevos", im.casos_nuevos)}
            {list("Casos quitados", im.casos_quitados)}
            {list("Casos manuales a revisar", im.casos_a_revisar)}
            {list("Líneas base que ya no corresponden (volvé a ejecutar y fijá la línea base)", im.lineas_base_viejas)}
          </ul>
        )}
      </details>
    </Notice>
  );
}

// ---------- plan para el mainframe ----------

function HostPlan({ plan, writes, adabas, running, onCancel, onConfirm }: {
  plan: { ids: string[]; data: Plan }; writes: boolean; adabas: string; running: boolean; onCancel: () => void; onConfirm: () => void;
}) {
  const jobs = plan.data.casos.filter((c) => !c.omitido).length;
  const sample = plan.data.casos.find((c) => c.jcl);
  return (
    <div className="modal-back" onClick={onCancel}>
      <div className="modal" role="dialog" aria-modal="true" aria-label="Plan de ejecución en el mainframe" onClick={(e) => e.stopPropagation()}>
        <div className="modal-head">
          <h2>Revisá antes de ejecutar en el mainframe</h2>
          <button className="icon" onClick={onCancel} aria-label="Cerrar"><Icon name="x" size={18} /></button>
        </div>
        <Notice kind={writes && adabas === "real" ? "bad" : "info"}>
          Se van a crear y someter <b>{jobs}</b> job{jobs !== 1 ? "s" : ""} en <b>{plan.data.entorno}</b>, uno por caso.
          {writes && <> Adabas: <b>{adabas === "real" ? "REAL — graba en la base" : "simulado (no graba)"}</b>.</>}
          {" "}Revisá los datasets y el JCL.
        </Notice>
        <div className="table-wrap">
          <table className="small">
            <thead><tr><th>Caso</th><th>Entradas que se suben</th><th>Salidas que se crean</th></tr></thead>
            <tbody>
              {plan.data.casos.map((c) => (
                <tr key={c.caso}>
                  <td className="mono">{c.caso}</td>
                  {c.omitido ? <td colSpan={2} className="muted">{c.omitido}</td> : <>
                    <td>{(c.entradas ?? []).map((f) => <div key={f.dd} className="mono">{f.que.split(" → ")[1] ?? f.dd}</div>)}</td>
                    <td>{(c.salidas ?? []).map((f) => <div key={f.dd} className="mono">{f.que.split(" → ")[1] ?? f.dd}</div>)}</td>
                  </>}
                </tr>
              ))}
            </tbody>
          </table>
        </div>
        {sample && (
          <details open>
            <summary className="small"><b>JCL del caso {sample.caso}</b> <span className="muted">(los demás son iguales, con sus datasets)</span></summary>
            <pre className="code">{sample.jcl}</pre>
          </details>
        )}
        <div className="modal-foot">
          <button onClick={onCancel}>Cancelar</button>
          <button className="primary" onClick={onConfirm} disabled={running}><Icon name="play" size={14} /> Confirmar y ejecutar</button>
        </div>
      </div>
    </div>
  );
}

// ---------- precondiciones ----------

function PreconditionsView({ prog, host }: { prog: string; host: boolean }) {
  const [plan, setPlan] = useState<PreconditionsPlan | null>(null);
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const url = `${progUrl(prog)}/precondiciones`;
  useEffect(() => {
    api.get<PreconditionsPlan>(url).then(setPlan).catch((e: Error) => setError(e.message));
  }, [url]);

  async function verify() {
    if (host && !confirm(`Se va a ejecutar ${plan?.programa} en el mainframe: solo lee Adabas (FIND NUMBER), no graba. Tiene que estar catalogado en la librería de prueba. ¿Confirmás?`)) return;
    setBusy(true);
    setError("");
    try {
      const v = await api.post<Verification>(url, { confirmar_host: host });
      setPlan((p) => (p ? { ...p, ultima: v } : p));
    } catch (e) {
      setError((e as Error).message);
    } finally {
      setBusy(false);
    }
  }

  if (!plan) return error ? <Notice kind="bad">{error}</Notice> : null;
  const last = plan.ultima;
  const rows = last?.chequeos ?? plan.chequeos ?? [];
  return (
    <div className="card">
      <div className="card-head">
        <h2 className="section-title"><span className="ico"><Icon name="db" size={16} /></span>Datos que tiene que haber en la base de prueba</h2>
        {!plan.error && <button onClick={verify} disabled={busy}><Icon name="db" size={14} /> {busy ? "Verificando…" : "Verificar en la base"}</button>}
      </div>
      <p className="hint">
        Lo que los casos necesitan en Adabas (que exista o que no exista un registro). Se verifica con un programa de <b>solo lectura</b> ({plan.programa}, FIND NUMBER) antes de correr los casos.
      </p>
      {plan.error ? <p className="muted small">{plan.error}</p> : (
        <>
          <div className="table-wrap">
            <table>
              <thead><tr><th>#</th><th>Qué se busca</th><th>Lo usan</th><th>Resultado</th></tr></thead>
              <tbody>
                {rows.map((r) => (
                  <tr key={r.nro}>
                    <td>{r.nro}</td>
                    <td className="small"><span className="mono">{r.chequeo.ddm} {r.chequeo.descriptor} = {r.chequeo.valor}</span> <span className={r.chequeo.debe_existir ? "tag" : "tag tag-edit"}>{r.chequeo.debe_existir ? "debe existir" : "NO debe existir"}</span></td>
                    <td className="small mono">{r.casos.join(", ")}</td>
                    <td className="small">{last ? (r.encontrados === undefined ? <span className="faint">sin dato</span> : r.ok ? <span className="ok-text">✔ hay {r.encontrados}</span> : <span className="error-text">✖ hay {r.encontrados}</span>) : <span className="faint">sin verificar</span>}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
          {last && <p className="hint">Última verificación: {fmtDate(last.fecha)} en {last.entorno}{last.error && <span className="error-text"> · {last.error}</span>}</p>}
          {error && <p className="error">{error}</p>}
          <details><summary className="small">Ver el programa de verificación</summary><pre className="code">{plan.fuente}</pre></details>
        </>
      )}
    </div>
  );
}
