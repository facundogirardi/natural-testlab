import { useEffect, useState, type ReactNode } from "react";
import { api } from "../api";
import type { Hit, SystemSummary } from "../types";
import { Empty, Icon, Notice, Search, Section, TYPE_LABEL } from "../components/UI";

const link = (p: string) => `#/p/${encodeURIComponent(p)}/resumen`;

function Names({ list, max = 12 }: { list: string[] | null | undefined; max?: number }) {
  const [all, setAll] = useState(false);
  const xs = list ?? [];
  if (!xs.length) return <span className="faint small">—</span>;
  const shown = all ? xs : xs.slice(0, max);
  return (
    <span className="names">
      {shown.map((n) => <a key={n} href={link(n)}>{n}</a>)}
      {xs.length > max && <button className="link" onClick={() => setAll(!all)}>{all ? "menos" : `+${xs.length - max}`}</button>}
    </span>
  );
}

/** La aplicación cargada como un todo: archivos Adabas, objetos más usados, faltantes y análisis de impacto. */
export default function SystemPage({ tab, jobs }: { tab: "resumen" | "jobs"; jobs: ReactNode }) {
  const [s, setS] = useState<SystemSummary | null>(null);
  const [error, setError] = useState("");
  const [q, setQ] = useState("");
  const [hits, setHits] = useState<{ q: string; list: Hit[] } | null>(null);
  const [fileQ, setFileQ] = useState("");

  useEffect(() => { api.get<SystemSummary>("/api/sistema").then(setS).catch((e: Error) => setError(e.message)); }, []);

  async function search(term = q) {
    const t = term.trim();
    if (!t) { setHits(null); return; }
    try { setHits({ q: t.toUpperCase(), list: (await api.get<Hit[] | null>(`/api/sistema/buscar?q=${encodeURIComponent(t)}`)) ?? [] }); }
    catch (e) { setError((e as Error).message); }
  }
  const ask = (t: string) => { setQ(t); search(t); scrollTo({ top: 0, behavior: "smooth" }); };

  if (tab !== "jobs" && error && !s) return <Notice kind="bad">{error}</Notice>;
  if (tab !== "jobs" && !s) return <p className="muted">Cargando…</p>;
  if (!s) return <section><nav className="tabs"><a href="#/sistema">Resumen e impacto</a><a className="active" href="#/sistema/jobs">Jobs y datasets</a></nav>{jobs}</section>;
  const ft = fileQ.trim().toUpperCase();
  const files = s.archivos.filter((f) => !ft || f.ddm.includes(ft) || String(f.file ?? "") === ft);
  const byProg = hits ? [...new Set(hits.list.map((h) => h.programa))] : [];

  return (
    <section>
      <div className="page-head">
        <div>
          <h1>Sistema</h1>
          <p className="lead">Toda la aplicación cargada: qué programas tocan cada archivo Adabas, qué objetos se usan más, qué falta cargar, a quién afecta un cambio y la cadena de jobs y datasets.</p>
        </div>
      </div>
      <nav className="tabs">
        <a className={tab === "resumen" ? "active" : ""} href="#/sistema">Resumen e impacto</a>
        <a className={tab === "jobs" ? "active" : ""} href="#/sistema/jobs">Jobs y datasets</a>
      </nav>
      {tab === "jobs" ? jobs : <>

      {s.programas === 0 ? (
        <div className="card"><Empty icon="grid" title="Todavía no hay programas cargados">Cargá la biblioteca entera desde <a href="#/">Programas</a> (botón «Elegir carpeta»).</Empty></div>
      ) : (
        <>
          <div className="kpis">
            <div className="kpi"><b>{s.programas}</b><span>programas analizados</span></div>
            {Object.entries(s.por_tipo).map(([k, n]) => <div className="kpi" key={k}><b>{n}</b><span>{(TYPE_LABEL[k] ?? k).toLowerCase()}</span></div>)}
            <div className="kpi"><b>{s.archivos.length}</b><span>archivos Adabas</span></div>
            <div className="kpi"><b>{s.con_job}</b><span>con job conocido (JCL)</span></div>
            <div className="kpi"><b className={(s.hallazgos.alta ?? 0) > 0 ? "error-text" : ""}>{s.hallazgos.alta ?? 0}</b><span>hallazgos graves</span></div>
          </div>

          <Section title="Análisis de impacto" icon="search" sub="¿Qué programas toco si cambio esto? Buscá un subprograma, subrutina, data area, mapa, archivo Adabas (nombre del DDM o número de file) o un campo de Adabas.">
            <div className="card">
              <form className="toolbar" style={{ margin: 0 }} onSubmit={(e) => { e.preventDefault(); search(); }}>
                <Search value={q} onChange={setQ} placeholder="Ej.: CLIENTES, 45, NRO-CLIENTE, CTAS020L" />
                <button className="primary" type="submit"><Icon name="search" size={14} /> Buscar</button>
              </form>
              {hits && (hits.list.length === 0 ? <p className="muted" style={{ marginTop: "0.75rem" }}>Ningún programa cargado usa <b className="mono">{hits.q}</b>.</p> : (
                <>
                  <p style={{ margin: "0.9rem 0 0.5rem" }}><b>{byProg.length}</b> programa{byProg.length > 1 ? "s" : ""} usa{byProg.length > 1 ? "n" : ""} <b className="mono">{hits.q}</b>:</p>
                  <div className="hits">
                    {hits.list.map((h, i) => (
                      <div className="hit" key={i}>
                        <a className="mono strong" href={link(h.programa)}>{h.programa}</a>
                        <span className="small">{h.como}{h.detalle && <span className="muted"> · {h.detalle}</span>}{h.lineas?.length ? <span className="faint"> · línea{h.lineas.length > 1 ? "s" : ""} {h.lineas.slice(0, 6).join(", ")}{h.lineas.length > 6 ? "…" : ""}</span> : null}</span>
                      </div>
                    ))}
                  </div>
                </>
              ))}
            </div>
          </Section>

          <Section title="Archivos Adabas" icon="db" sub="Qué programas leen y cuáles graban cada archivo. Hacé clic en el nombre para ver el impacto." actions={s.archivos.length > 8 ? <Search value={fileQ} onChange={setFileQ} placeholder="Filtrar archivo" /> : undefined}>
            <div className="card flush table-wrap">
              {files.length === 0 ? <Empty icon="db" title="Ningún archivo con ese filtro" /> : (
                <table>
                  <thead><tr><th>Archivo (DDM)</th><th>Graban</th><th>Leen</th></tr></thead>
                  <tbody>
                    {files.map((f) => (
                      <tr key={f.ddm}>
                        <td className="nowrap"><button className="link mono strong" style={{ paddingLeft: 0 }} onClick={() => ask(f.ddm)}>{f.ddm}</button>{f.file ? <div className="xsmall muted">file {f.file}</div> : null}</td>
                        <td><Names list={f.graban} /></td>
                        <td><Names list={f.leen} /></td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              )}
            </div>
          </Section>

          <div className="cols" style={{ gridTemplateColumns: "minmax(0, 1fr) minmax(0, 1fr)" }}>
            <Section title="Los más usados" icon="link" sub="Subprogramas, subrutinas y programas que llaman más programas: un cambio ahí pega en muchos lados.">
              <div className="card flush table-wrap">
                {s.mas_usados.length === 0 ? <Empty icon="link" title="Ningún objeto compartido" /> : (
                  <table>
                    <thead><tr><th>Objeto</th><th className="num">Lo usan</th></tr></thead>
                    <tbody>
                      {s.mas_usados.slice(0, 30).map((c) => (
                        <tr key={c.tipo + c.nombre}>
                          <td><button className="link mono strong" style={{ paddingLeft: 0 }} onClick={() => ask(c.nombre)}>{c.nombre}</button> <span className="chip">{c.tipo}</span></td>
                          <td className="num">{c.usos}</td>
                        </tr>
                      ))}
                    </tbody>
                  </table>
                )}
              </div>
            </Section>
            <Section title="Llamados pero no cargados" icon="alert" sub="Se usan pero su fuente no está en el testlab: cargalos para que el análisis y el impacto queden completos.">
              <div className="card flush table-wrap">
                {s.no_cargados.length === 0 ? <Empty icon="check" title="Están todos cargados" /> : (
                  <table>
                    <thead><tr><th>Objeto</th><th>Lo usan</th></tr></thead>
                    <tbody>
                      {s.no_cargados.slice(0, 50).map((c) => (
                        <tr key={c.tipo + c.nombre}>
                          <td className="nowrap"><span className="mono strong">{c.nombre}</span> <span className="chip">{c.tipo}</span></td>
                          <td><Names list={c.usado_por} max={6} /></td>
                        </tr>
                      ))}
                    </tbody>
                  </table>
                )}
              </div>
            </Section>
          </div>
        </>
      )}
      </>}
    </section>
  );
}
