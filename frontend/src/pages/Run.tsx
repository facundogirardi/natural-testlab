import { useEffect, useState } from "react";
import { api, fmtDate, prog as progUrl } from "../api";
import type { CaseFiles, CaseResult, Config, FileDiff, Run } from "../types";
import { OutputView, StatusBadge, SummaryTiles } from "../components/UI";

export default function RunPage({ prog, runId, config }: { prog: string; runId: string; config: Config | null }) {
  const [run, setRun] = useState<Run | null>(null);
  const [error, setError] = useState("");
  const [open, setOpen] = useState<string | null>(null);
  const url = `${progUrl(prog)}/corridas/${encodeURIComponent(runId)}`;

  useEffect(() => {
    api.get<Run>(url).then((r) => {
      setRun(r);
      const first = r.resultados?.find((x) => x.estado !== "PASO");
      setOpen(first?.caso ?? null);
    }).catch((e: Error) => setError(e.message));
  }, [url]);

  if (error) return <p className="error">{error}</p>;
  if (!run) return <p className="muted">Cargando…</p>;
  const results = run.resultados ?? [];

  return (
    <section>
      <div className="page-head">
        <div>
          <a className="small" href={`#/p/${encodeURIComponent(prog)}/corridas`}>← {prog}</a>
          <h1>Corrida <span className="mono">{run.id}</span></h1>
          <p className="muted small">
            {fmtDate(run.inicio)} · entorno {run.entorno} · formato {run.formato}{run.code_page ? ` (${run.code_page})` : ""} · fuente <span className="mono">{run.fuente_sha256.slice(0, 12)}</span>{run.adabas === "simulado" && " · Adabas simulado"}{run.adabas === "real" && <b className="error-text"> · Adabas REAL (grabó en la base)</b>}
          </p>
        </div>
        <div className="actions">
          <a className="button" href={`${url}/reporte.md`}>Descargar reporte (.md)</a>
          <a className="button" href={`${url}/reporte.html`} target="_blank" rel="noopener">Ver reporte (HTML)</a>
          <a className="button" href={`${url}/paquete.zip`}>Paquete .zip (reporte + archivos)</a>
        </div>
      </div>

      <SummaryTiles s={run.resumen} />

      <ApprovalPanel run={run} url={url} onDone={setRun} byHeader={!!config?.usuario_por_header} />

      <div className="card">
        <h2>Casos</h2>
        {results.map((r) => (
          <div key={r.caso} className={`case ${open === r.caso ? "open" : ""}`}>
            <button className="case-head" onClick={() => setOpen(open === r.caso ? null : r.caso)} aria-expanded={open === r.caso}>
              <StatusBadge status={r.estado} />
              <b className="mono">{r.caso}</b>
              <span className="grow">{r.titulo}</span>
              <span className="muted small nowrap">RC {r.rc}{r.abend && ` · ABEND ${r.abend}`}{r.jobid && ` · ${r.jobid}`} · {(r.duracion_ms / 1000).toFixed(1)} s</span>
              <span aria-hidden="true">{open === r.caso ? "▾" : "▸"}</span>
            </button>
            {open === r.caso && <CaseDetail url={url} r={r} />}
          </div>
        ))}
      </div>
    </section>
  );
}

function ApprovalPanel({ run, url, onDone, byHeader }: { run: Run; url: string; onDone: (r: Run) => void; byHeader: boolean }) {
  const [by, setBy] = useState(() => localStorage.getItem("ntl-usuario") ?? "");
  const [comment, setComment] = useState("");
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const s = run.resumen;
  const blocking = s.fallo + s.error;

  async function decide(decision: "aprobado" | "rechazado") {
    if (decision === "aprobado" && blocking > 0 &&
      !confirm(`Hay ${blocking} caso(s) que fallaron o dieron error. Si aprobás, sus salidas actuales pasan a ser la nueva línea base (por ejemplo, porque el cambio de comportamiento es el esperado). ¿Aprobar igual?`)) return;
    setBusy(true);
    setError("");
    try {
      if (!byHeader) localStorage.setItem("ntl-usuario", by);
      onDone(await api.post<Run>(`${url}/aprobacion`, { decision, por: by, comentario: comment, casos: [] }));
      setComment("");
    } catch (e) {
      setError((e as Error).message);
    } finally {
      setBusy(false);
    }
  }

  return (
    <div className="card approval">
      <h2>Revisión del usuario</h2>
      {run.aprobaciones?.map((ap, i) => (
        <div key={i} className={`decision ${ap.decision}`}>
          <b>{ap.decision === "aprobado" ? "✔ Aprobado" : "✖ Rechazado"}</b> por {ap.por} el {fmtDate(ap.fecha)}
          {ap.decision === "aprobado" && ` · ${ap.casos.length} caso(s) pasaron a línea base`}
          {ap.comentario && <div className="small">“{ap.comentario}”</div>}
        </div>
      ))}
      <p className="small muted">
        Revisá en cada caso las entradas, las salidas y las verificaciones. Al aprobar, las salidas de esta corrida pasan a ser la línea base:
        las próximas ejecuciones (por ejemplo, después de un cambio en el programa) se comparan contra ellas.
        {s.omitido > 0 && ` Los ${s.omitido} casos omitidos no se aprueban.`}
      </p>
      <div className="row">
        {!byHeader && <label className="narrow">Tu nombre<input value={by} onChange={(e) => setBy(e.target.value)} placeholder="Nombre y apellido" /></label>}
        <label className="grow">Comentario (obligatorio si rechazás)<input value={comment} onChange={(e) => setComment(e.target.value)} /></label>
      </div>
      {error && <p className="error">{error}</p>}
      <div className="row">
        <button className="primary" disabled={busy || (!byHeader && !by.trim())} onClick={() => decide("aprobado")}>✔ Doy el OK a la prueba</button>
        <button className="danger" disabled={busy || (!byHeader && !by.trim()) || !comment.trim()} onClick={() => decide("rechazado")}>✖ Rechazar</button>
      </div>
    </div>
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
      {r.adabas === "simulado" && <p className="small muted">Adabas <b>simulado</b>: no se grabó nada; lo que se habría grabado está en la salida «Adabas SIMULADO».</p>}
      {r.adabas === "real" && <p className="error">Este caso grabó en Adabas de verdad (marcado «escribir en Adabas»; el motivo está en el caso).</p>}
      {r.error && <p className="error">{r.error}</p>}
      {r.verificaciones?.length > 0 && (
        <>
          <h3>Qué se verificó</h3>
          <ul className="checks">
            {r.verificaciones.map((c, i) => (
              <li key={i} className={c.ok ? "ok" : "bad"}><span aria-hidden="true">{c.ok ? "✔" : "✖"}</span> {c.que}{c.detalle && <span className="muted"> — {c.detalle}</span>}</li>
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
      {r.estado === "NUEVO" && <p className="small muted">● Caso sin línea base: revisá las salidas y, si son correctas, aprobá la corrida.</p>}
      {error && <p className="error">{error}</p>}
      {files && (
        <div className="files">
          <div>
            <h3>Entradas</h3>
            {(files.entradas ?? []).map((o, i) => <div key={i}><h4>{o.que} <span className="muted mono small">{o.dd}</span></h4><OutputView o={o} /></div>)}
            {!files.entradas?.length && <p className="muted small">(sin archivos de entrada)</p>}
          </div>
          <div>
            <h3>Salidas</h3>
            {(files.salidas ?? []).map((o, i) => <div key={i}><h4>{o.que} <span className="muted mono small">{o.dd}</span></h4><OutputView o={o} /></div>)}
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
        <table className="grid">
          <thead><tr><th>Registro</th><th>Campo</th><th>Línea base</th><th>Ahora</th></tr></thead>
          <tbody>{d.campos.map((c, i) => <tr key={i}><td>{c.registro}</td><td>{c.campo}</td><td className="del">{c.antes || "(blanco)"}</td><td className="add">{c.despues || "(blanco)"}</td></tr>)}</tbody>
        </table>
      )}
      {d.lineas && d.lineas.length > 0 && (
        <pre className="code">{d.lineas.map((l, i) => <div key={i} className={l.op === "-" ? "del" : "add"}>{l.op} {String(l.linea).padStart(4)} {l.texto}</div>)}</pre>
      )}
      {d.recortado && <p className="muted small">Hay más diferencias; el paquete .zip trae los archivos completos.</p>}
    </div>
  );
}

const label = (d: FileDiff) => (d.que.includes(d.dd) ? d.que : `${d.que} (${d.dd})`);
