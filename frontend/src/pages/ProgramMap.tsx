import { useEffect, useMemo, useState } from "react";
import { api, prog as progURL } from "../api";
import type { Field, FieldTrace, Graph } from "../types";
import GraphView from "../components/Graph";
import { Empty, Icon, Notice, Section } from "../components/UI";

/** Árbol de llamadas: quién llama al programa, qué llama, qué archivos tocan y en qué jobs corre. */
export function CallTreeView({ prog }: { prog: string }) {
  const [up, setUp] = useState(2);
  const [down, setDown] = useState(3);
  const [files, setFiles] = useState(true);
  const [g, setG] = useState<Graph | null>(null);
  const [error, setError] = useState("");

  useEffect(() => {
    setError("");
    api.get<Graph>(`${progURL(prog)}/arbol?arriba=${up}&abajo=${down}&archivos=${files ? 1 : 0}`).then(setG).catch((e: Error) => setError(e.message));
  }, [prog, up, down, files]);

  const columns = (l: number) => {
    if (!g) return "";
    const kinds = new Set(g.nodos.filter((n) => n.nivel === l).map((n) => n.tipo));
    if (kinds.has("job") && kinds.size === 1) return "Jobs";
    if (kinds.has("adabas") && kinds.size === 1) return "Archivos Adabas";
    if (l === 0) return "Programa";
    if (l < 0) return l === -1 ? "Lo llaman" : `Llaman (${-l} niveles)`;
    const files = kinds.has("adabas") ? " y archivos" : "";
    return (l === 1 ? "Llama a" : `Nivel ${l}`) + files;
  };
  const callers = g?.nodos.filter((n) => n.nivel < 0 && n.tipo !== "job").length ?? 0;
  const callees = g?.nodos.filter((n) => n.nivel > 0 && n.tipo !== "adabas").length ?? 0;
  const adabas = g?.nodos.filter((n) => n.tipo === "adabas").length ?? 0;
  const missing = g?.nodos.filter((n) => n.tipo === "no cargado").length ?? 0;

  return (
    <Section title="Árbol de llamadas" icon="link" sub="Quién llama a este programa (izquierda), qué llama él (derecha), los archivos Adabas que se tocan en toda la cadena y los jobs donde corre. Pasá el mouse por una caja para ver sus relaciones; clic para abrirla.">
      <div className="card">
        <div className="toolbar" style={{ marginTop: 0 }}>
          <label className="check small" style={{ margin: 0 }}>Niveles hacia arriba
            <select value={up} onChange={(e) => setUp(+e.target.value)}>{[0, 1, 2, 3, 4, 5].map((n) => <option key={n}>{n}</option>)}</select>
          </label>
          <label className="check small" style={{ margin: 0 }}>Niveles hacia abajo
            <select value={down} onChange={(e) => setDown(+e.target.value)}>{[1, 2, 3, 4, 5, 6].map((n) => <option key={n}>{n}</option>)}</select>
          </label>
          <label className="check small" style={{ margin: 0 }}><input type="checkbox" checked={files} onChange={(e) => setFiles(e.target.checked)} /> Archivos Adabas</label>
        </div>
        {error && <Notice kind="bad">{error}</Notice>}
        {g && (
          <>
            <div className="kpis compact">
              <div className="kpi"><b>{callers}</b><span>lo llaman</span></div>
              <div className="kpi"><b>{callees}</b><span>objetos que usa</span></div>
              <div className="kpi"><b>{adabas}</b><span>archivos Adabas</span></div>
              <div className="kpi"><b className={missing ? "warning-text" : ""}>{missing}</b><span>no cargados</span></div>
            </div>
            {g.nodos.length <= 1 ? <Empty icon="link" title="No llama a nada ni lo llama nadie de lo cargado">Cargá la biblioteca completa para ver las relaciones.</Empty> : <GraphView graph={g} columns={columns} title={`arbol-${prog}`} />}
          </>
        )}
      </div>
    </Section>
  );
}

function flatten(fs: Field[], out: string[] = []): string[] {
  for (const f of fs) {
    if (!f.nombre.startsWith("FILLER")) out.push(f.nombre);
    if (f.hijos) flatten(f.hijos, out);
  }
  return out;
}

const WHAT_ORDER = ["definición", "entra por pantalla", "entra por work file", "se lee de Adabas", "recibe un valor", "se limpia (RESET)", "se compara", "clave de búsqueda Adabas", "se usa para calcular o mover", "sale en el reporte", "sale por work file", "se graba en Adabas", "se pasa a otro objeto", "aparece"];

/** Rastreo de un campo: de dónde saca su valor, dónde decide, a dónde va y quién más lo usa. */
export function FieldTraceView({ prog, fields, initial }: { prog: string; fields: Field[]; initial?: string }) {
  const names = useMemo(() => [...new Set(flatten(fields))].sort(), [fields]);
  const [q, setQ] = useState(initial ?? "");
  const [t, setT] = useState<FieldTrace | null>(null);
  const [error, setError] = useState("");
  const [filter, setFilter] = useState("");

  async function trace(name = q) {
    const n = name.trim();
    if (!n) return;
    setError("");
    try {
      setT(await api.get<FieldTrace>(`${progURL(prog)}/campos/${encodeURIComponent(n)}`));
      history.replaceState(null, "", `#/p/${encodeURIComponent(prog)}/mapa/${encodeURIComponent(n.toUpperCase())}`);
    } catch (e) { setError((e as Error).message); }
  }
  useEffect(() => { if (initial) trace(initial); }, [prog, initial]); // eslint-disable-line react-hooks/exhaustive-deps

  const uses = (t?.usos ?? []).filter((u) => !filter || u.que === filter);
  const columns = (l: number) => (l <= -3 ? "Lo graban" : l === -1 ? "De dónde viene" : l === 0 ? "Campo" : l === 1 ? "A dónde va" : l === 2 ? "Archivo" : "Lo leen");

  return (
    <Section title="Rastrear un campo" icon="search" sub="Elegí un campo y mirá todo su recorrido: de dónde recibe el valor, dónde se compara, a dónde sale (reporte, work file, Adabas, otro programa) y qué otros programas leen o graban el mismo dato.">
      <div className="card">
        <form className="toolbar" style={{ marginTop: 0 }} onSubmit={(e) => { e.preventDefault(); trace(); }}>
          <input list="ntl-fields" value={q} onChange={(e) => setQ(e.target.value)} placeholder="Nombre del campo, p. ej. NRO-CLIENTE" style={{ minWidth: "18rem" }} />
          <datalist id="ntl-fields">{names.map((n) => <option key={n} value={n} />)}</datalist>
          <button className="primary" type="submit"><Icon name="search" size={14} /> Rastrear</button>
        </form>
        {error && <Notice kind="bad">{error}</Notice>}
        {t && (
          <>
            <div className="trace-head">
              <span className="mono strong" style={{ fontSize: "1.1rem" }}>{t.campo}</span>
              {t.formato && <span className="chip">{t.formato}</span>}
              {t.seccion && <span className="chip">{t.seccion}</span>}
              {t.data_area && <span className="chip">data area {t.data_area}</span>}
              {t.ddm && <span className="chip good">Adabas {t.ddm}{t.vista ? ` (vista ${t.vista})` : ""}</span>}
              {t.comentario && <span className="muted small">{t.comentario}</span>}
            </div>
            {!t.usos?.length ? (
              <Notice kind="warn">
                No aparece en el programa.{t.parecidos?.length ? <> Parecidos: {t.parecidos.map((p) => <button key={p} className="link mono" onClick={() => { setQ(p); trace(p); }}>{p}</button>)}</> : null}
              </Notice>
            ) : (
              <>
                <GraphView graph={t.flujo} columns={columns} title={`campo-${prog}-${t.campo}`} height={460} />
                <div className="chips-filter">
                  <button className={!filter ? "chip active" : "chip"} onClick={() => setFilter("")}>Todo ({t.usos.length})</button>
                  {WHAT_ORDER.filter((w) => t.resumen[w]).map((w) => (
                    <button key={w} className={filter === w ? "chip active" : "chip"} onClick={() => setFilter(filter === w ? "" : w)}>{w} ({t.resumen[w]})</button>
                  ))}
                </div>
                <div className="table-wrap">
                  <table>
                    <thead><tr><th className="num">Línea</th><th>Qué pasa</th><th>Código</th></tr></thead>
                    <tbody>
                      {uses.map((u, i) => (
                        <tr key={i}>
                          <td className="num mono">{u.linea}</td>
                          <td className="nowrap"><span className={`trace-what w-${WHAT_ORDER.indexOf(u.que)}`}>{u.que}</span>{u.con && <span className="xsmall muted"> · {u.con}</span>}</td>
                          <td><code className="code-line">{u.codigo}</code></td>
                        </tr>
                      ))}
                    </tbody>
                  </table>
                </div>
              </>
            )}
            {t.otros_programas.length > 0 && (
              <details className="others" open={t.otros_programas.length <= 30}>
                <summary><b>{t.otros_programas.length}</b> programa{t.otros_programas.length > 1 ? "s" : ""} más usa{t.otros_programas.length > 1 ? "n" : ""} este dato</summary>
                <div className="hits">
                  {t.otros_programas.map((o, i) => (
                    <div className="hit" key={i}>
                      <a className="mono strong" href={`#/p/${encodeURIComponent(o.programa)}/mapa/${encodeURIComponent(t.campo)}`}>{o.programa}</a>
                      <span className="small">{o.como} <span className="muted">· {o.via}</span></span>
                    </div>
                  ))}
                </div>
              </details>
            )}
          </>
        )}
      </div>
    </Section>
  );
}
