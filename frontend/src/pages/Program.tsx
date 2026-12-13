import { useEffect, useState } from "react";
import { api, fmtDate, prog as progUrl } from "../api";
import type { Analysis, Case, Config, Field, ProgramDetail, Run } from "../types";
import CaseEditor from "./CaseEditor";

const KIND_LABEL: Record<string, string> = {
  nominal: "Camino normal", regla: "Regla", limite: "Límite", vacio: "Vacío", lote: "Lote", precondicion: "Precondición", salida: "Salida",
};

export default function ProgramPage({ prog, tab, config }: { prog: string; tab: string; config: Config | null }) {
  const [p, setP] = useState<ProgramDetail | null>(null);
  const [error, setError] = useState("");
  const [selected, setSelected] = useState<Set<string>>(new Set());
  const [editing, setEditing] = useState<Case | "nuevo" | null>(null);
  const [running, setRunning] = useState(false);
  const [adabas, setAdabas] = useState<"simulado" | "real">("simulado");

  const load = () =>
    api.get<ProgramDetail>(progUrl(prog)).then((d) => { setP(d); setError(""); }).catch((e: Error) => setError(e.message));
  useEffect(() => { load(); }, [prog]); // eslint-disable-line react-hooks/exhaustive-deps

  if (error) return <p className="error">{error}</p>;
  if (!p) return <p className="muted">Cargando…</p>;
  const a = p.analisis;
  const writes = a.adabas.some((d) => ["STORE", "UPDATE", "DELETE"].includes(d.sentencia));
  const base = (tab: string) => `#/p/${encodeURIComponent(prog)}/${tab}`;

  async function run(ids: string[]) {
    if (writes && adabas === "real" && !confirm("Los casos van a GRABAR en Adabas de verdad (STORE/UPDATE/DELETE). ¿Seguro?")) return;
    setRunning(true);
    setError("");
    try {
      const r = await api.post<Run>(`${progUrl(prog)}/corridas`, { casos: ids, ...(writes ? { adabas } : {}) });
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

  const toggle = (id: string) => {
    const s = new Set(selected);
    if (s.has(id)) s.delete(id); else s.add(id);
    setSelected(s);
  };

  const runnable = p.casos.filter((c) => !c.pendiente);
  const lastRun = p.corridas[0];
  const lastStatus = new Map((lastRun?.resultados ?? []).map((r) => [r.caso, r.estado]));

  return (
    <section>
      <div className="page-head">
        <div>
          <a className="small" href="#/">← Programas</a>
          <h1><span className="mono">{p.programa}</span> <span className="tag">{a.tipo}</span></h1>
          <p className="muted small">
            {a.lineas} líneas · fuente {p.archivos_fuente.join(", ")} · SHA-256 <span className="mono">{p.fuente_sha256.slice(0, 12)}</span>
          </p>
        </div>
        <div className="actions">
          {writes && (
            <label className="check" title="Por defecto la prueba simula las grabaciones: no toca la base.">
              Adabas:
              <select value={adabas} onChange={(e) => setAdabas(e.target.value as "simulado" | "real")}>
                <option value="simulado">simulado (no graba)</option>
                <option value="real">real (graba en la base)</option>
              </select>
            </label>
          )}
          <button onClick={() => run([])} disabled={running || runnable.length === 0} className="primary">
            {running ? "Ejecutando…" : `▶ Ejecutar todos (${runnable.length})`}
          </button>
          {selected.size > 0 && (
            <button onClick={() => run([...selected])} disabled={running}>▶ Ejecutar seleccionados ({selected.size})</button>
          )}
        </div>
      </div>

      {a.advertencias.length > 0 && (
        <div className="warn-box">
          <b>▲ Advertencias del análisis</b>
          <ul>{a.advertencias.map((w, i) => <li key={i}>{w}</li>)}</ul>
        </div>
      )}

      <nav className="tabs">
        <a className={tab === "casos" ? "active" : ""} href={base("casos")}>Casos ({p.casos.length})</a>
        <a className={tab === "analisis" ? "active" : ""} href={base("analisis")}>Análisis</a>
        <a className={tab === "corridas" ? "active" : ""} href={base("corridas")}>Corridas ({p.corridas.length})</a>
        <a className={tab === "fuente" ? "active" : ""} href={base("fuente")}>Datos</a>
      </nav>

      {tab === "casos" && (
        <>
          <div className="toolbar">
            <button onClick={() => setEditing("nuevo")}>+ Nuevo caso</button>
            <button onClick={regenerate}>↻ Volver a analizar</button>
            <span className="muted small">
              {Object.keys(p.linea_base).length} de {p.casos.length} casos con línea base aprobada.
            </span>
          </div>
          <div className="card table-wrap">
            <table>
              <thead>
                <tr><th></th><th>Caso</th><th>Qué prueba</th><th>Esperado</th><th>Línea base</th><th>Último resultado</th><th></th></tr>
              </thead>
              <tbody>
                {p.casos.map((c) => {
                  const b = p.linea_base[c.id];
                  const st = lastStatus.get(c.id);
                  return (
                    <tr key={c.id}>
                      <td><input type="checkbox" disabled={!!c.pendiente} checked={selected.has(c.id)} onChange={() => toggle(c.id)} aria-label={`Seleccionar ${c.id}`} /></td>
                      <td className="nowrap">
                        <b className="mono">{c.id}</b> <span className="tag">{KIND_LABEL[c.tipo] ?? c.tipo}</span>
                        {c.origen !== "generado" && <span className="tag tag-edit">{c.origen}</span>}
                        {c.adabas_real && <span className="tag tag-real" title={c.adabas_motivo}>graba en Adabas</span>}
                      </td>
                      <td>
                        <div className="strong">{c.titulo}</div>
                        <div className="muted small">{c.que_prueba}</div>
                        {c.pendiente && <div className="pending small">▲ A completar: {c.pendiente}</div>}
                        {c.precondiciones?.map((pc, i) => <div key={i} className="small">◆ Precondición: {pc}</div>)}
                      </td>
                      <td className="small"><ExpectSummary c={c} /></td>
                      <td className="small nowrap">{b ? <>✔ {b.aprobado_por}<br /><span className="muted">{fmtDate(b.fecha)}</span></> : <span className="muted">sin aprobar</span>}</td>
                      <td className="small nowrap">{st ? <span className={`st-text st-${st.toLowerCase()}`}>{st}</span> : <span className="muted">—</span>}</td>
                      <td className="nowrap">
                        <button className="link" onClick={() => setEditing(c)}>Editar</button>
                        <button className="link danger" onClick={() => remove(c)}>Borrar</button>
                      </td>
                    </tr>
                  );
                })}
              </tbody>
            </table>
          </div>
        </>
      )}

      {tab === "analisis" && <AnalysisView a={a} driver={p.conductor} />}
      {tab === "fuente" && <DataView fields={a.datos.campos} missing={a.datos.data_areas_faltantes} />}

      {tab === "corridas" && (
        <div className="card table-wrap">
          {p.corridas.length === 0 ? <p className="muted">Todavía no se ejecutó ninguna prueba.</p> : (
            <table>
              <thead><tr><th>Corrida</th><th>Entorno</th><th className="num">Casos</th><th>Resultado</th><th>Aprobación</th></tr></thead>
              <tbody>
                {p.corridas.map((r) => {
                  const ap = r.aprobaciones?.[r.aprobaciones.length - 1];
                  return (
                    <tr key={r.id} className="clickable" onClick={() => (location.hash = `#/p/${encodeURIComponent(prog)}/corrida/${r.id}`)}>
                      <td><a className="mono" href={`#/p/${encodeURIComponent(prog)}/corrida/${r.id}`}>{r.id}</a><div className="muted small">{fmtDate(r.inicio)}</div></td>
                      <td className="small">{r.entorno} · {r.formato}{r.fuente_sha256 !== p.fuente_sha256 && <div className="muted">con otra versión del fuente</div>}</td>
                      <td className="num">{r.resumen.total}</td>
                      <td className="small">✔ {r.resumen.paso} · ✖ {r.resumen.fallo + r.resumen.error} · ● {r.resumen.nuevo}{r.resumen.omitido > 0 && ` · – ${r.resumen.omitido}`}</td>
                      <td className="small">{ap ? `${ap.decision === "aprobado" ? "✔" : "✖"} ${ap.decision} por ${ap.por}` : <span className="muted">pendiente</span>}</td>
                    </tr>
                  );
                })}
              </tbody>
            </table>
          )}
        </div>
      )}

      {config && tab === "casos" && config.runner === "comando" && (
        <p className="muted small">Entorno de ejecución: comando local ({config.entorno}). Para ejecutar en el mainframe, configurá <span className="mono">runner: "zowe"</span> en ntl.json.</p>
      )}

      {editing && (
        <CaseEditor
          prog={prog}
          analysis={a}
          initial={editing === "nuevo" ? null : editing}
          onClose={() => setEditing(null)}
          onSaved={() => { setEditing(null); load(); }}
        />
      )}
    </section>
  );
}

function ExpectSummary({ c }: { c: Case }) {
  const e = c.esperado;
  const items: string[] = [];
  if (e.rc !== undefined && e.rc !== null) items.push(`RC = ${e.rc}`);
  e.textos?.forEach((t) => items.push(`aparece "${t}"`));
  if (e.min_registros) Object.entries(e.min_registros).forEach(([wf, n]) => items.push(`work file ${wf}: ≥ ${n} reg.`));
  if (e.textos_ausentes?.length) items.push(`sin mensajes de error (${e.textos_ausentes.length})`);
  e.notas?.forEach((n) => items.push(n));
  if (!items.length) return <span className="muted">sin cancelar; se compara con la línea base</span>;
  return <ul className="plain">{items.map((i, k) => <li key={k}>{i}</li>)}</ul>;
}

function AnalysisView({ a, driver }: { a: Analysis; driver?: string }) {
  return (
    <div className="cols">
      <div className="card">
        <h2>Tipo: {a.tipo}</h2>
        <p className="small muted">{a.tipo_motivo}</p>
        <h3>Entradas</h3>
        <ul className="plain small">
          {a.work_files_entrada.map((w) => <li key={w.numero}>Work file {w.numero} (CMWKF{String(w.numero).padStart(2, "0")}, línea {w.linea}, {w.lrecl} bytes): <span className="mono">{w.campos.join(", ")}</span></li>)}
          {a.pantallas.map((s, i) => <li key={i}>Pantalla {s.mapa ? `mapa ${s.mapa}` : "INPUT"} (línea {s.linea}): <span className="mono">{s.campos.join(", ")}</span></li>)}
          {a.parametros.length > 0 && <li>Parámetros: <span className="mono">{a.parametros.join(", ")}</span></li>}
          {!a.work_files_entrada.length && !a.pantallas.length && !a.parametros.length && <li className="muted">ninguna detectada</li>}
        </ul>
        <h3>Salidas</h3>
        <ul className="plain small">
          {a.work_files_salida.map((w) => <li key={w.numero}>Work file {w.numero} (línea {w.linea}, {w.lrecl} bytes): <span className="mono">{w.campos.join(", ")}</span></li>)}
          {a.reportes.map((r) => <li key={r.numero}>Reporte {r.numero} ({r.numero === 0 ? "CMPRINT" : `CMPRT${String(r.numero).padStart(2, "0")}`}), líneas {r.lineas.join(", ")}</li>)}
        </ul>
        <h3>Adabas</h3>
        <ul className="plain small">
          {a.adabas.length ? a.adabas.map((d, i) => (
            <li key={i}>Línea {d.linea}: <b>{d.sentencia}</b> {d.vista}{d.ddm && ` (DDM ${d.ddm})`}{d.descriptor && ` con ${d.descriptor}${d.valor ? ` = ${d.valor}` : ""}`}</li>
          )) : <li className="muted">sin accesos</li>}
        </ul>
        {a.llamadas.length > 0 && (
          <>
            <h3>Llamadas</h3>
            <ul className="plain small">{a.llamadas.map((c, i) => <li key={i}>Línea {c.linea}: {c.tipo} {c.nombre}</li>)}</ul>
          </>
        )}
      </div>
      <div className="card wide">
        <h2>Reglas detectadas ({a.reglas.length})</h2>
        <table>
          <thead><tr><th>Regla</th><th>Condición</th><th>Sobre</th><th>Qué provoca</th></tr></thead>
          <tbody>
            {a.reglas.map((r) => (
              <tr key={r.id}>
                <td className="nowrap"><b>{r.id}</b> <span className="muted small">línea {r.linea}</span>{r.dentro_de && <div className="muted small">dentro de {r.dentro_de}</div>}</td>
                <td className="mono small">{r.texto}</td>
                <td className="small">{r.sobre}</td>
                <td className="small">{r.efectos.length ? <ul className="plain">{r.efectos.map((e, i) => <li key={i} className="mono">{e}</li>)}</ul> : <span className="muted">—</span>}</td>
              </tr>
            ))}
          </tbody>
        </table>
        {driver && (
          <>
            <h3>Programa conductor (para probar el subprograma)</h3>
            <p className="small muted">Catalogalo en la biblioteca de pruebas: lee los parámetros del work file 1, hace el CALLNAT y graba los parámetros devueltos en el work file 2.</p>
            <pre className="code">{driver}</pre>
          </>
        )}
      </div>
    </div>
  );
}

function DataView({ fields, missing }: { fields: Field[]; missing?: string[] }) {
  const rows: { f: Field; depth: number }[] = [];
  const walk = (fs: Field[], d: number) => fs.forEach((f) => { rows.push({ f, depth: d }); if (f.hijos) walk(f.hijos, d + 1); });
  walk(fields, 0);
  return (
    <div className="card table-wrap">
      {missing?.length ? <p className="pending">▲ Faltan data areas: {missing.join(", ")}. Cargalas junto con el fuente para completar el análisis.</p> : null}
      <table>
        <thead><tr><th>Campo</th><th>Formato</th><th>Sección</th><th>Origen</th></tr></thead>
        <tbody>
          {rows.map(({ f, depth }, i) => (
            <tr key={i}>
              <td className="mono" style={{ paddingLeft: 8 + depth * 18 }}>{f.nivel} {f.nombre}</td>
              <td className="mono">
                {f.formato ? `${f.formato}${f.largo ?? ""}${f.decimales ? `.${f.decimales}` : ""}` : f.ddm ? `VIEW OF ${f.ddm}` : ""}
                {f.ocurrencias ? ` (1:${f.ocurrencias})` : ""}
              </td>
              <td className="small">{f.seccion}</td>
              <td className="small">{f.origen ?? (f.vista ? `vista ${f.vista}` : "")}</td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );
}
