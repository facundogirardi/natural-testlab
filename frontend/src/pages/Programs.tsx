import { useEffect, useState } from "react";
import { api, fmtDate } from "../api";
import type { BatchResult, BatchRun, Config, LibraryResult, ProgramDetail, ProgramSummary } from "../types";
import { DownloadMenu, Empty, Icon, Meter, RunMini, Search, Segmented, TYPE_ICON, TYPE_LABEL } from "../components/UI";

const PAGE = 50;
const PROGRAM_EXT = /\.(nsp|nsn)$/i;
const SOURCE_EXT = /\.(nsp|nsn|nsl|nsa|nsg|nsm|nsc|nsd|nss|nsh|jcl|job|cntl)$/i;

type Filter = "todos" | "batch" | "online" | "subprograma";

const BATCH_LABEL: Record<string, string> = { paso: "Pasó", fallo: "Falló", nuevo: "Casos nuevos", error: "No se ejecutó" };
const batchStatus = (r: BatchResult) =>
  r.error ? "error" : r.resumen.fallo + r.resumen.error > 0 ? "fallo" : r.resumen.nuevo > 0 ? "nuevo" : "paso";

export default function Programs({ config }: { config: Config | null }) {
  const [list, setList] = useState<ProgramSummary[] | null>(null);
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const [over, setOver] = useState(false);
  const [q, setQ] = useState("");
  const [filter, setFilter] = useState<Filter>("todos");
  const [limit, setLimit] = useState(PAGE);
  const [picked, setPicked] = useState<Set<string>>(new Set());
  const [parallel, setParallel] = useState(0);
  const [batch, setBatch] = useState<{ running: string[]; res?: BatchRun; started: number } | null>(null);
  const [lib, setLib] = useState<{ done: number; total: number; res: LibraryResult } | null>(null);

  const reload = () => api.get<ProgramSummary[]>("/api/programas").then(setList).catch((e: Error) => setError(e.message));
  useEffect(() => { reload(); }, []);
  useEffect(() => setLimit(PAGE), [q, filter]);

  /** Carga una carpeta entera en tandas: primero data areas, mapas, DDMs y JCL; después los programas. */
  async function uploadLibrary(files: FileList | null) {
    const all = [...(files ?? [])].filter((f) => SOURCE_EXT.test(f.name));
    if (!all.length) { setError("La carpeta no tiene fuentes Natural (.NSP, .NSN, .NSL, .NSA, .NSM, .NSD…) ni JCL."); return; }
    all.sort((x, y) => Number(PROGRAM_EXT.test(x.name)) - Number(PROGRAM_EXT.test(y.name)));
    const res: LibraryResult = { programas: [], objetos: 0, jcl: 0, errores: {}, repetidos: [], ignorados: 0 };
    setError("");
    setLib({ done: 0, total: all.length, res });
    let i = 0;
    while (i < all.length) {
      const form = new FormData();
      let size = 0, n = 0;
      // tandas chicas de programas (se analizan uno por uno) y grandes del resto
      const max = PROGRAM_EXT.test(all[i].name) ? 40 : 400;
      while (i < all.length && n < max && size < 24 << 20) {
        form.append("archivos", all[i], all[i].webkitRelativePath || all[i].name);
        size += all[i].size; n++; i++;
      }
      try {
        const r = await api.upload<LibraryResult>("/api/biblioteca", form);
        res.programas!.push(...(r.programas ?? []));
        res.objetos += r.objetos; res.jcl += r.jcl; res.ignorados! += r.ignorados ?? 0;
        Object.assign(res.errores!, r.errores ?? {});
        res.repetidos!.push(...(r.repetidos ?? []));
      } catch (e) {
        setError((e as Error).message);
        break;
      }
      setLib({ done: i, total: all.length, res: { ...res } });
    }
    reload();
  }

  async function upload(files: FileList | null) {
    if (!files?.length) return;
    const form = new FormData();
    for (const f of files) form.append("archivos", f);
    setBusy(true);
    setError("");
    try {
      const p = await api.upload<ProgramDetail>("/api/programas", form);
      location.hash = `#/p/${encodeURIComponent(p.programa)}`;
    } catch (e) {
      setError((e as Error).message);
    } finally {
      setBusy(false);
    }
  }

  const shown = (list ?? []).filter((p) => (filter === "todos" || p.tipo === filter) && p.programa.toLowerCase().includes(q.trim().toLowerCase()));
  const count = (t: Filter) => (list ?? []).filter((p) => t === "todos" || p.tipo === t).length;
  const open = (p: string) => (location.hash = `#/p/${encodeURIComponent(p)}`);
  const errs = Object.entries(lib?.res.errores ?? {});
  const pick = (p: string) => { const s = new Set(picked); if (s.has(p)) s.delete(p); else s.add(p); setPicked(s); };
  const pageRows = shown.slice(0, limit);
  const allPicked = pageRows.length > 0 && pageRows.every((p) => picked.has(p.programa));
  const running = !!batch && !batch.res;

  /** Corre todos los casos de varios programas a la vez (POST /api/corridas). */
  async function runMany(progs: string[]) {
    if (!progs.length || running) return;
    const host = !!config?.en_host;
    if (host && !confirm(`Se van a someter jobs en el MAINFRAME para ${progs.length} programa${progs.length > 1 ? "s" : ""} (todos sus casos, Adabas simulado). ¿Seguir?`)) return;
    if (!host && progs.length > 50 && !confirm(`¿Ejecutar los casos de ${progs.length} programas? Puede tardar.`)) return;
    setError("");
    setBatch({ running: progs, started: Date.now() });
    try {
      const res = await api.post<BatchRun>("/api/corridas", { programas: progs, paralelo: parallel || undefined, confirmar_host: host });
      setBatch({ running: progs, res, started: Date.now() });
      reload();
    } catch (e) {
      setError((e as Error).message);
      setBatch(null);
    }
  }

  return (
    <section>
      <div className="page-head">
        <div>
          <h1>Programas</h1>
          <p className="lead">Cargá un programa Natural: el testlab lee sus validaciones, arma los casos de prueba y los ejecuta comparando contra una línea base.</p>
        </div>
      </div>

      <div>
        <div className="card">
          <div className="card-head">
            <h2>Programas cargados</h2>
            {list && list.length > 0 && <Search value={q} onChange={setQ} placeholder="Buscar programa" />}
          </div>
          {list && list.length > 0 && (
            <div className="toolbar">
              <Segmented<Filter> value={filter} onChange={setFilter} options={[
                { value: "todos", label: "Todos", count: count("todos") },
                { value: "batch", label: "Batch", count: count("batch") },
                { value: "online", label: "Online", count: count("online") },
                { value: "subprograma", label: "Subprogramas", count: count("subprograma") },
              ]} />
              <span className="grow" />
              <label className="check" style={{ margin: 0 }} title="Cuántos programas se ejecutan a la vez">
                A la vez
                <select value={parallel} onChange={(e) => setParallel(Number(e.target.value))} disabled={running}>
                  <option value={0}>automático ({config?.en_host ? 2 : 4})</option>
                  {[1, 2, 4, 8, 16].map((n) => <option key={n} value={n}>{n}</option>)}
                </select>
              </label>
              {picked.size > 0 && <button onClick={() => runMany([...picked])} disabled={running}><Icon name="play" size={14} /> Ejecutar {picked.size} seleccionado{picked.size > 1 ? "s" : ""}</button>}
              <button className="primary" onClick={() => runMany(shown.map((p) => p.programa))} disabled={running || shown.length === 0}
                title="Ejecuta todos los casos de los programas que se ven con el filtro actual">
                <Icon name="play" size={14} /> {running ? "Ejecutando…" : `Ejecutar ${shown.length === list.length ? "todos" : "los filtrados"} (${shown.length})`}
              </button>
            </div>
          )}
          {batch && <BatchPanel b={batch} onClose={() => setBatch(null)} />}
          {!list && !error && <p className="muted">Cargando…</p>}
          {list && list.length === 0 && (
            <Empty icon="flask" title="Todavía no hay programas">
              Cargá uno con el recuadro de la derecha, o probá con los ejemplos de <code>ejemplos/fuentes</code>.
            </Empty>
          )}
          {list && list.length > 0 && shown.length === 0 && <Empty icon="search" title="No hay programas con ese filtro" />}
          {shown.length > 0 && (
            <div className="table-wrap" style={{ margin: "0 -1.5rem -1.35rem" }}>
              <table>
                <thead>
                  <tr>
                    <th style={{ width: 32 }}>
                      <input type="checkbox" checked={allPicked} aria-label="Seleccionar los programas de esta página"
                        onChange={() => { const s = new Set(picked); pageRows.forEach((p) => (allPicked ? s.delete(p.programa) : s.add(p.programa))); setPicked(s); }} />
                    </th>
                    <th>Programa</th>
                    <th className="num">Casos</th>
                    <th title="Medida: reglas que el programa ejecutó de verdad en la última corrida que midió. Estimada: reglas con caso listo según el fuente.">Cobertura</th>
                    <th>Última corrida</th>
                    <th><span className="sr-only">Análisis</span></th>
                  </tr>
                </thead>
                <tbody>
                  {pageRows.map((p) => {
                    const r = p.ultima_corrida;
                    return (
                      <tr key={p.programa} className="clickable" onClick={() => open(p.programa)}>
                        <td onClick={(e) => e.stopPropagation()}>
                          <input type="checkbox" checked={picked.has(p.programa)} onChange={() => pick(p.programa)} aria-label={`Seleccionar ${p.programa}`} />
                        </td>
                        <td>
                          <div className="prog-name">
                            <span className={`prog-icon ${p.tipo}`}><Icon name={TYPE_ICON[p.tipo] ?? "file"} size={17} /></span>
                            <span className="stack" style={{ gap: 0 }}>
                              <a className="mono strong" href={`#/p/${encodeURIComponent(p.programa)}`} onClick={(e) => e.stopPropagation()}>{p.programa}</a>
                              <span className="xsmall muted">
                                {TYPE_LABEL[p.tipo] ?? p.tipo}
                                {p.advertencias > 0 && <span className="pending"> · ▲ {p.advertencias} advertencia{p.advertencias > 1 ? "s" : ""}</span>}
                                {(p.hallazgos?.alta ?? 0) > 0 && <span className="error-text"> · {p.hallazgos!.alta} hallazgo{p.hallazgos!.alta! > 1 ? "s" : ""} grave{p.hallazgos!.alta! > 1 ? "s" : ""}</span>}
                              </span>
                              {p.comentario && <span className="xsmall faint" style={{ maxWidth: 360, overflow: "hidden", textOverflow: "ellipsis", whiteSpace: "nowrap" }} title={p.comentario}>{p.comentario}</span>}
                            </span>
                          </div>
                        </td>
                        <td className="num">
                          <b>{p.casos}</b>
                          <div className="xsmall muted">
                            {p.con_linea_base} con línea base{p.pendientes > 0 && <><br /><span className="pending">{p.pendientes} a completar</span></>}
                          </div>
                        </td>
                        <td>
                          {p.cobertura_medida !== undefined && p.cobertura_medida >= 0 ? (
                            <span className="stack" style={{ gap: 2 }}>
                              <Meter pct={p.cobertura_medida} title="Medida: reglas que el programa ejecutó en la última corrida con sondas" />
                              <span className="xsmall muted">medida · estimada {p.cobertura}%</span>
                            </span>
                          ) : (
                            <span className="stack" style={{ gap: 2 }}>
                              <Meter pct={p.cobertura} />
                              <span className="xsmall faint">estimada (sin medir)</span>
                            </span>
                          )}
                        </td>
                        <td>
                          {r ? (
                            <span className="stack" style={{ gap: 0 }}>
                              <RunMini s={r.resumen} />
                              <span className="xsmall muted">{fmtDate(r.inicio)}{r.aprobaciones?.some((a) => a.decision === "aprobado") ? " · línea base fijada" : ""}</span>
                            </span>
                          ) : <span className="faint small">sin corridas</span>}
                        </td>
                        <td className="nowrap">
                          <DownloadMenu small prog={p.programa} kind="analisis" label="Análisis" />{" "}
                          <DownloadMenu small prog={p.programa} kind="funcional" label="Funcional" icon="report" />
                        </td>
                      </tr>
                    );
                  })}
                </tbody>
              </table>
              {shown.length > limit && (
                <div className="toolbar" style={{ padding: "0.75rem 1.5rem", margin: 0 }}>
                  <span className="small muted">Mostrando {limit} de {shown.length}. Usá el buscador para ir directo a uno.</span>
                  <span className="grow" />
                  <button onClick={() => setLimit(limit + PAGE * 4)}>Ver {Math.min(PAGE * 4, shown.length - limit)} más</button>
                  <button className="link" onClick={() => setLimit(shown.length)}>ver todos</button>
                </div>
              )}
            </div>
          )}
        </div>

        <div className="cols" style={{ gridTemplateColumns: "repeat(auto-fit, minmax(320px, 1fr))", alignItems: "start" }}>
          <div className="card">
            <h2>Cargar un programa</h2>
            <label
              className={`drop ${over ? "over" : ""}`}
              onDragOver={(e) => { e.preventDefault(); setOver(true); }}
              onDragLeave={() => setOver(false)}
              onDrop={(e) => { e.preventDefault(); setOver(false); upload(e.dataTransfer.files); }}
            >
              <Icon name="upload" size={30} />
              <b>{busy ? "Analizando…" : "Soltá los archivos acá"}</b>
              <span className="small muted">o hacé clic para elegirlos</span>
              <input type="file" multiple disabled={busy} accept=".nsp,.nsn,.nss,.nsl,.nsa,.nsg,.nsm,.nsc,.nsh,.txt,.NSP,.NSN,.NSS,.NSL,.NSA,.NSG,.NSM,.NSC" onChange={(e) => upload(e.target.files)} />
            </label>
            <p className="hint">
              El fuente (<code>.NSP</code> programa, <code>.NSN</code> subprograma) junto con sus data areas (<code>.NSL</code>, <code>.NSA</code>, <code>.NSG</code>), mapas (<code>.NSM</code>) y copycodes (<code>.NSC</code>).
              Si el programa ya existía, se reemplaza el fuente y se conservan los casos editados a mano.
            </p>
            {error && <p className="error">{error}</p>}
          </div>

          <div className="card">
            <h2>Cargar una biblioteca entera</h2>
            <p className="small muted">
              Elegí la carpeta con todos los fuentes de la aplicación (programas, subprogramas, data areas, mapas, DDMs <code>.NSD</code> y JCL).
              Así el análisis encuentra las areas y los DDMs, y podés ver el <a href="#/sistema">sistema</a>: quién llama a quién, qué programas tocan cada archivo y en qué job corre cada uno.
            </p>
            <label className="button" style={{ marginTop: "0.25rem", flexDirection: "row", width: "fit-content" }}>
              <Icon name="upload" size={14} /> {lib && lib.done < lib.total ? "Cargando…" : "Elegir carpeta"}
              <input type="file" multiple hidden disabled={!!lib && lib.done < lib.total}
                ref={(el) => { if (el) { el.setAttribute("webkitdirectory", ""); el.setAttribute("directory", ""); } }}
                onChange={(e) => { uploadLibrary(e.target.files); e.target.value = ""; }} />
            </label>
            {lib && (
              <>
                <div className="progress" style={{ marginTop: "0.75rem" }} role="progressbar" aria-valuemin={0} aria-valuemax={lib.total} aria-valuenow={lib.done}>
                  <span style={{ width: `${Math.round((lib.done / lib.total) * 100)}%` }} />
                </div>
                <p className="xsmall muted" style={{ marginTop: 4 }}>{lib.done} de {lib.total} archivos{lib.done < lib.total ? " · los programas se analizan uno por uno, puede tardar" : " · listo"}</p>
                <div className="lib-result">
                  <div><b>{lib.res.programas?.length ?? 0}</b><span>programas</span></div>
                  <div><b>{lib.res.objetos}</b><span>areas, mapas, DDMs</span></div>
                  <div><b>{lib.res.jcl}</b><span>JCL</span></div>
                </div>
                {errs.length > 0 && (
                  <details className="small" style={{ marginTop: "0.5rem" }}>
                    <summary className="error-text">{errs.length} no se pudieron analizar</summary>
                    <ul className="plain">{errs.slice(0, 50).map(([k, v]) => <li key={k}><span className="mono">{k}</span>: {v}</li>)}</ul>
                  </details>
                )}
                {lib.done === lib.total && <p style={{ marginTop: "0.6rem" }}><a className="button primary" href="#/sistema"><Icon name="grid" size={14} /> Ver el sistema</a></p>}
              </>
            )}
          </div>
        </div>
      </div>

      <div className="card">
        <h2>Cómo funciona</h2>
        <div className="steps-h">
          <div className="step"><b>Análisis</b>Lee el DEFINE DATA, las entradas (work files, mapas, parámetros), las salidas, Adabas y cada regla con lo que provoca.</div>
          <div className="step"><b>Casos</b>Camino normal, una prueba por regla, límites, formatos, datos inválidos, archivo vacío y lote completo.</div>
          <div className="step"><b>Ejecución</b>Arma las entradas y corre una copia del programa con una sonda en cada regla (Adabas se simula salvo que lo pidas). Así la cobertura se <b>mide</b>: qué reglas ejecutó de verdad.</div>
          <div className="step"><b>Línea base</b>Cuando las salidas están bien, se fijan como lo esperado. El reporte .md y el .zip van por mail al usuario.</div>
          <div className="step"><b>Regresión</b>Después de un cambio se vuelve a correr y cada diferencia contra la línea base queda marcada.</div>
        </div>
      </div>
    </section>
  );
}

/** Resultado de una corrida de varios programas: primero lo que hay que mirar. */
function BatchPanel({ b, onClose }: { b: { running: string[]; res?: BatchRun; started: number }; onClose: () => void }) {
  const [, tick] = useState(0);
  useEffect(() => {
    if (b.res) return;
    const t = setInterval(() => tick((x) => x + 1), 1000);
    return () => clearInterval(t);
  }, [b.res]);
  if (!b.res) {
    const secs = Math.round((Date.now() - b.started) / 1000);
    return (
      <div className="batch-panel">
        <b>Ejecutando {b.running.length} programa{b.running.length > 1 ? "s" : ""}…</b> <span className="muted small">{secs}s · cada uno con todos sus casos; los resultados aparecen al terminar</span>
        <div className="progress indeterminate" style={{ marginTop: "0.6rem" }}><span /></div>
      </div>
    );
  }
  const rank: Record<string, number> = { error: 0, fallo: 1, nuevo: 2, paso: 3 };
  const rows = [...b.res.programas].sort((x, y) => rank[batchStatus(x)] - rank[batchStatus(y)]);
  const by = b.res.por_estado;
  const c = b.res.casos;
  return (
    <div className="batch-panel">
      <div className="toolbar" style={{ margin: 0 }}>
        <b>{rows.length} programas ejecutados</b>
        <span className="small">
          {by.paso ? <span className="ok-text">✔ {by.paso} pasaron</span> : null}
          {by.fallo ? <span className="error-text"> · ✖ {by.fallo} fallaron</span> : null}
          {by.nuevo ? <span className="new-text"> · ● {by.nuevo} con casos nuevos</span> : null}
          {by.error ? <span className="error-text"> · {by.error} no se ejecutaron</span> : null}
        </span>
        <span className="small muted">· casos: {c.total} ({c.paso} pasaron, {c.fallo + c.error} fallaron, {c.nuevo} nuevos)</span>
        <span className="grow" />
        <button className="link" onClick={onClose}>Cerrar</button>
      </div>
      <div className="table-wrap" style={{ maxHeight: 360, overflow: "auto", marginTop: "0.6rem" }}>
        <table>
          <thead><tr><th>Programa</th><th>Resultado</th><th>Casos</th><th></th></tr></thead>
          <tbody>
            {rows.map((r) => {
              const st = batchStatus(r);
              return (
                <tr key={r.programa}>
                  <td className="mono strong">{r.programa}</td>
                  <td><span className={`tag batch-${st}`}>{BATCH_LABEL[st]}</span>{r.error && <div className="xsmall muted">{r.error}</div>}</td>
                  <td>{r.error ? <span className="faint">—</span> : <RunMini s={r.resumen} />}</td>
                  <td className="nowrap">{r.corrida && <a href={`#/p/${encodeURIComponent(r.programa)}/corrida/${r.corrida}`}>ver corrida</a>}</td>
                </tr>
              );
            })}
          </tbody>
        </table>
      </div>
      {by.nuevo ? <p className="hint">Los casos nuevos no tienen línea base: abrí la corrida, revisá las salidas y fijalas como línea base.</p> : null}
    </div>
  );
}
