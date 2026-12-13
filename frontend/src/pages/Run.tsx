import { useEffect, useState } from "react";
import { api, fmtDate, prog as progUrl } from "../api";
import type { CaseFiles, CaseResult, Config, FileDiff, MeasuredCoverage, Run, Status } from "../types";
import { Icon, Legend, measuredSegments, Notice, OutputView, Segmented, StackedBar, Stat, StatusBadge, STATUS_HELP } from "../components/UI";

type Filter = "todos" | "problemas" | "nuevos" | "pasaron" | "omitidos";
const IN_FILTER: Record<Filter, (s: Status) => boolean> = {
  todos: () => true,
  problemas: (s) => s === "FALLO" || s === "ERROR",
  nuevos: (s) => s === "NUEVO",
  pasaron: (s) => s === "PASO",
  omitidos: (s) => s === "OMITIDO",
};

export default function RunPage({ prog, runId, config }: { prog: string; runId: string; config: Config | null }) {
  const [run, setRun] = useState<Run | null>(null);
  const [error, setError] = useState("");
  const [open, setOpen] = useState<string | null>(null);
  const [filter, setFilter] = useState<Filter>("todos");
  const url = `${progUrl(prog)}/corridas/${encodeURIComponent(runId)}`;

  useEffect(() => {
    api.get<Run>(url).then((r) => {
      setRun(r);
      const first = r.resultados?.find((x) => x.estado !== "PASO" && x.estado !== "OMITIDO");
      setOpen(first?.caso ?? null);
      const s = r.resumen;
      setFilter(s.fallo + s.error > 0 ? "problemas" : "todos");
    }).catch((e: Error) => setError(e.message));
  }, [url]);

  if (error) return <Notice kind="bad">{error}</Notice>;
  if (!run) return <p className="muted">Cargando…</p>;
  const results = run.resultados ?? [];
  const s = run.resumen;
  const segs = [
    { value: s.paso, cls: "seg-good", label: "Pasaron" },
    { value: s.fallo + s.error, cls: "seg-bad", label: "Fallaron o error" },
    { value: s.nuevo, cls: "seg-new", label: "Nuevos (sin línea base)" },
    { value: s.omitido, cls: "seg-neutral", label: "Omitidos" },
  ];
  const count = (f: Filter) => results.filter((r) => IN_FILTER[f](r.estado)).length;
  const shown = results.filter((r) => IN_FILTER[filter](r.estado));
  const firstError = results.find((r) => r.estado === "ERROR")?.error;
  const verdict = s.error > 0 && s.paso + s.fallo + s.nuevo === 0
    ? { kind: "bad" as const, text: `Ningún caso llegó a ejecutarse, así que no hay nada que comparar. ${firstError ?? ""}` }
    : s.fallo + s.error > 0
    ? { kind: "bad" as const, text: `${s.fallo + s.error} caso(s) con diferencias o errores: revisalos abajo.` }
    : s.nuevo > 0
      ? { kind: "info" as const, text: `${s.nuevo} caso(s) sin línea base: revisá sus salidas y, si están bien, fijá la línea base.` }
      : { kind: "info" as const, text: "Todos los casos dieron igual que la línea base." };

  return (
    <section>
      <div className="page-head">
        <div>
          <a className="crumb" href={`#/p/${encodeURIComponent(prog)}/corridas`}><Icon name="back" size={14} /> {prog}</a>
          <h1>Corrida <span className="mono">{run.id}</span></h1>
          <p className="lead small">
            {fmtDate(run.inicio)} · {run.entorno} · {run.formato}{run.code_page ? ` (${run.code_page})` : ""} · versión <span className="mono">{run.fuente_sha256.slice(0, 10)}</span>
            {run.adabas === "simulado" && " · Adabas simulado"}
            {run.adabas === "real" && <b className="error-text"> · Adabas REAL (grabó en la base)</b>}
          </p>
        </div>
        <div className="actions">
          <a className="button" href={`${url}/reporte.md`}><Icon name="download" size={14} /> Reporte .md</a>
          <a className="button" href={`${url}/paquete.zip`} title="Reporte + entradas y salidas de cada caso"><Icon name="download" size={14} /> Paquete .zip</a>
        </div>
      </div>

      <div className="stats" style={{ gridTemplateColumns: "minmax(0, 2fr) minmax(260px, 1fr)" }}>
        <Stat label="Resultado" icon="check">
          <span className="stat-value">{s.paso}/{s.total} <small>pasaron</small></span>
          <StackedBar segments={segs} />
          <Legend segments={segs} />
        </Stat>
        <BaselinePanel run={run} url={url} onDone={setRun} byHeader={!!config?.usuario_por_header} />
      </div>

      <Notice kind={verdict.kind}>{verdict.text}</Notice>

      {run.cobertura_medida && <MeasuredPanel m={run.cobertura_medida} />}

      <div className="card">
        <div className="card-head">
          <h2>Casos</h2>
          <Segmented<Filter> value={filter} onChange={setFilter} options={[
            { value: "todos", label: "Todos", count: results.length },
            { value: "problemas", label: "Fallaron", count: count("problemas") },
            { value: "nuevos", label: "Nuevos", count: count("nuevos") },
            { value: "pasaron", label: "Pasaron", count: count("pasaron") },
            ...(count("omitidos") ? [{ value: "omitidos" as Filter, label: "Omitidos", count: count("omitidos") }] : []),
          ]} />
        </div>
        {shown.length === 0 && <p className="muted small">No hay casos con este filtro.</p>}
        {shown.map((r) => (
          <div key={r.caso} className={`case ${open === r.caso ? "open" : ""}`}>
            <button className="case-head" onClick={() => setOpen(open === r.caso ? null : r.caso)} aria-expanded={open === r.caso}>
              <StatusBadge status={r.estado} />
              <b className="mono">{r.caso}</b>
              <span className="grow">{r.titulo}</span>
              <span className="muted xsmall nowrap">RC {r.rc}{r.abend && ` · ABEND ${r.abend}`}{r.jobid && ` · ${r.jobid}`} · {(r.duracion_ms / 1000).toFixed(1)} s</span>
              <span aria-hidden="true" className="faint">{open === r.caso ? "▾" : "▸"}</span>
            </button>
            {open === r.caso && <CaseDetail url={url} r={r} />}
          </div>
        ))}
      </div>
    </section>
  );
}

function MeasuredPanel({ m }: { m: MeasuredCoverage }) {
  if (m.casos_medidos === 0) {
    return (
      <Notice kind="info">
        <b>Cobertura sin medir:</b> ningún caso devolvió el work file de las sondas (CMWKF{String(m.work_file).padStart(2, "0")}).
        Para medirla, los casos tienen que correr la copia instrumentada del programa (en el mainframe, catalogada en la librería de prueba).
      </Notice>
    );
  }
  const segs = measuredSegments(m);
  const noProbe = Object.entries(m.sin_sonda ?? {});
  return (
    <div className="card">
      <div className="card-head">
        <h2>Cobertura medida: <span className={m.porcentaje >= 80 ? "ok-text" : m.porcentaje >= 50 ? "pending" : "error-text"}>{m.porcentaje}%</span></h2>
        <span className="muted small">{m.ejecutadas.length} de {m.con_sonda} reglas ejecutadas · {m.casos_medidos} casos medidos · {m.porcentaje_total}% de todas las reglas</span>
      </div>
      <p className="hint">Lo que el programa ejecutó de verdad: cada regla tiene una sonda que graba su id cuando el programa entra en esa rama.</p>
      <StackedBar segments={segs} />
      <Legend segments={segs.filter((s) => s.value > 0)} />
      {m.no_ejecutadas.length > 0 && (
        <p className="small" style={{ marginTop: 10 }}>
          <b>Ningún caso las ejecutó</b> (faltan casos o datos para llegar ahí): <span className="mono">{m.no_ejecutadas.join(", ")}</span>
        </p>
      )}
      {noProbe.length > 0 && (
        <details>
          <summary className="small">{noProbe.length} regla{noProbe.length > 1 ? "s" : ""} sin sonda (no se pudieron medir sin cambiar el programa)</summary>
          <ul className="plain small">{noProbe.map(([id, why]) => <li key={id}><b>{id}</b>: {why}</li>)}</ul>
        </details>
      )}
    </div>
  );
}

function BaselinePanel({ run, url, onDone, byHeader }: { run: Run; url: string; onDone: (r: Run) => void; byHeader: boolean }) {
  const [by, setBy] = useState(() => localStorage.getItem("ntl-usuario") ?? "");
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const s = run.resumen;
  const blocking = s.fallo + s.error;
  const fixed = run.aprobaciones?.filter((ap) => ap.decision === "aprobado") ?? [];

  async function setBaseline() {
    if (blocking > 0 &&
      !confirm(`Hay ${blocking} caso(s) que fallaron o dieron error. Si fijás la línea base, sus salidas actuales pasan a ser lo esperado (por ejemplo, porque el cambio de comportamiento es correcto). ¿Seguir?`)) return;
    setBusy(true);
    setError("");
    try {
      if (!byHeader) localStorage.setItem("ntl-usuario", by);
      onDone(await api.post<Run>(`${url}/aprobacion`, { decision: "aprobado", por: by, comentario: "", casos: [] }));
    } catch (e) {
      setError((e as Error).message);
    } finally {
      setBusy(false);
    }
  }

  return (
    <Stat label="Línea base" icon="shield" note={<>Las salidas de esta corrida pasan a ser lo esperado: las próximas se comparan contra ellas.{s.omitido > 0 && ` No incluye los ${s.omitido} omitidos.`}</>}>
      {fixed.map((ap, i) => (
        <div key={i} className="decision aprobado"><b className="ok-text">✔ Fijada</b> por {ap.por} · {fmtDate(ap.fecha)} · {ap.casos.length} caso(s)</div>
      ))}
      <div className="row" style={{ margin: 0 }}>
        {!byHeader && <label className="narrow" style={{ margin: 0, flex: 1 }}>Quién la fija<input value={by} onChange={(e) => setBy(e.target.value)} placeholder="Nombre y apellido" /></label>}
        <button className="primary" disabled={busy || (!byHeader && !by.trim())} onClick={setBaseline}><Icon name="check" size={14} /> Fijar línea base</button>
      </div>
      {error && <p className="error">{error}</p>}
    </Stat>
  );
}

function CaseDetail({ url, r }: { url: string; r: CaseResult }) {
  const [files, setFiles] = useState<CaseFiles | null>(null);
  const [error, setError] = useState("");
  useEffect(() => {
    api.get<CaseFiles>(`${url}/casos/${encodeURIComponent(r.caso)}`).then(setFiles).catch((e: Error) => setError(e.message));
  }, [url, r.caso]);

  return (
    <div className="case-body">
      <p className="hint">{STATUS_HELP[r.estado]}</p>
      {r.adabas === "simulado" && <p className="hint"><Icon name="db" size={12} /> Adabas <b>simulado</b>: no se grabó nada; lo que se habría grabado está en la salida «Adabas SIMULADO».</p>}
      {r.adabas === "real" && <Notice kind="bad">Este caso grabó en Adabas de verdad (marcado «escribir en Adabas»; el motivo está en el caso).</Notice>}
      {r.error && <Notice kind="bad">{r.error}</Notice>}
      {r.cobertura_medida && (
        <p className="small">
          <Icon name="check" size={12} /> <b>Reglas que ejecutó:</b>{" "}
          {r.reglas_ejecutadas?.length ? <span className="mono">{r.reglas_ejecutadas.join(", ")}</span> : <span className="muted">ninguna</span>}
        </p>
      )}
      {r.verificaciones?.length > 0 && (
        <>
          <h3>Qué se verificó</h3>
          <ul className="checks">
            {r.verificaciones.map((c, i) => (
              <li key={i} className={c.ok ? "ok" : "bad"}><span aria-hidden="true">{c.ok ? "✔" : "✖"}</span><span>{c.que}{c.detalle && <span className="muted"> — {c.detalle}</span>}</span></li>
            ))}
          </ul>
        </>
      )}
      {r.diferencias?.length > 0 && (
        <>
          <h3>Comparación con la línea base{r.linea_base && <span className="muted small"> (corrida {r.linea_base})</span>}</h3>
          {r.diferencias.map((d, i) => <DiffView key={i} d={d} />)}
        </>
      )}
      {error && <p className="error">{error}</p>}
      {files && (
        <div className="files">
          <div>
            <h3>Entradas</h3>
            {(files.entradas ?? []).map((o, i) => <div key={i}><h4>{o.que} <span className="faint mono small">{o.dd}</span></h4><OutputView o={o} /></div>)}
            {!files.entradas?.length && <p className="muted small">(sin archivos de entrada)</p>}
          </div>
          <div>
            <h3>Salidas</h3>
            {(files.salidas ?? []).map((o, i) => <div key={i}><h4>{o.que} <span className="faint mono small">{o.dd}</span></h4><OutputView o={o} /></div>)}
            {!files.salidas?.length && <p className="muted small">(no generó salidas)</p>}
          </div>
        </div>
      )}
      {files?.log && (
        <details>
          <summary className="small">Log de ejecución</summary>
          <pre className="code">{files.log}</pre>
        </details>
      )}
    </div>
  );
}

function DiffView({ d }: { d: FileDiff }) {
  if (d.igual) return <p className="small ok-text">✔ {label(d)}: igual a la línea base ({d.registros} registros/líneas).</p>;
  return (
    <div className="diff">
      <p className="small bad-text">
        ✖ {label(d)}: {d.falta === "linea-base" ? "no existía en la línea base" : d.falta === "corrida" ? "no se generó en esta corrida" : "distinto de la línea base"}
        {" "}— línea base {d.registros_linea_base}, ahora {d.registros}.
      </p>
      {d.campos && d.campos.length > 0 && (
        <div className="table-wrap">
          <table className="grid">
            <thead><tr><th>Registro</th><th>Campo</th><th>Línea base</th><th>Ahora</th></tr></thead>
            <tbody>{d.campos.map((c, i) => <tr key={i}><td>{c.registro}</td><td>{c.campo}</td><td className="del">{c.antes || "(blanco)"}</td><td className="add">{c.despues || "(blanco)"}</td></tr>)}</tbody>
          </table>
        </div>
      )}
      {d.lineas && d.lineas.length > 0 && (
        <pre className="code">{d.lineas.map((l, i) => <div key={i} className={l.op === "-" ? "del" : "add"}>{l.op} {String(l.linea).padStart(4)} {l.texto}</div>)}</pre>
      )}
      {d.recortado && <p className="muted small">Hay más diferencias; el paquete .zip trae los archivos completos.</p>}
    </div>
  );
}

const label = (d: FileDiff) => (d.que.includes(d.dd) ? d.que : `${d.que} (${d.dd})`);
