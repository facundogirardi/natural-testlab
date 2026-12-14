import { useEffect, useState } from "react";
import { api } from "../api";
import type { DatasetInfo, DSSummary, DSUse, JobDetail, JobSummary } from "../types";
import GraphView from "../components/Graph";
import { Empty, Icon, Notice, Search, Section } from "../components/UI";

const plink = (p: string) => `#/p/${encodeURIComponent(p)}/mapa`;
const jlink = (j: string) => `#/sistema/jobs/${encodeURIComponent(j)}`;
const dlink = (d: string) => `#/sistema/datasets/${encodeURIComponent(d)}`;

const ROLE_CLASS: Record<string, string> = { crea: "role-w", agrega: "role-w", actualiza: "role-w", lee: "role-r" };

/** Lista de jobs y de datasets (pestaña del Sistema). */
export function JobsView() {
  const [jobs, setJobs] = useState<JobSummary[] | null>(null);
  const [ds, setDs] = useState<DSSummary[] | null>(null);
  const [jq, setJq] = useState("");
  const [dq, setDq] = useState("");
  const [error, setError] = useState("");
  useEffect(() => {
    api.get<JobSummary[]>("/api/sistema/jobs").then(setJobs).catch((e: Error) => setError(e.message));
    api.get<DSSummary[]>("/api/sistema/datasets").then(setDs).catch((e: Error) => setError(e.message));
  }, []);
  if (error) return <Notice kind="bad">{error}</Notice>;
  if (!jobs || !ds) return <p className="muted">Cargando…</p>;
  if (jobs.length === 0) return <div className="card"><Empty icon="batch" title="No hay JCL cargados">Cargá la biblioteca con la carpeta de JCL (Programas → «Elegir carpeta»): los miembros .jcl, .JCL o .txt de una carpeta JCL se leen solos.</Empty></div>;
  const J = jq.trim().toUpperCase(), D = dq.trim().toUpperCase();
  const fj = jobs.filter((j) => !J || j.job.includes(J) || j.programas.some((p) => p.includes(J)) || (j.comentario ?? "").toUpperCase().includes(J));
  const fd = ds.filter((d) => !D || d.dsn.includes(D));

  return (
    <div className="cols" style={{ gridTemplateColumns: "minmax(0, 1fr) minmax(0, 1fr)" }}>
      <Section title={`Jobs (${jobs.length})`} icon="batch" sub="Cada job con sus pasos. Abrilo para ver la cadena: qué lee y qué deja cada paso." actions={<Search value={jq} onChange={setJq} placeholder="Job o programa" />}>
        <div className="card flush table-wrap" style={{ maxHeight: 620 }}>
          <table>
            <thead><tr><th>Job</th><th className="num">Pasos</th><th>Natural</th><th className="num">Datasets</th></tr></thead>
            <tbody>
              {fj.slice(0, 300).map((j) => (
                <tr key={j.job + j.archivo}>
                  <td className="nowrap"><a className="mono strong" href={jlink(j.job)}>{j.job}</a>{j.comentario && <div className="xsmall muted">{j.comentario.slice(0, 60)}</div>}</td>
                  <td className="num">{j.pasos}</td>
                  <td><span className="names">{j.programas.slice(0, 5).map((p) => <a key={p} href={plink(p)}>{p}</a>)}{j.programas.length > 5 && <span className="faint">+{j.programas.length - 5}</span>}</span></td>
                  <td className="num">{j.datasets}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      </Section>
      <Section title={`Datasets (${ds.length})`} icon="file" sub="Cuántos pasos graban y cuántos leen cada dataset. Abrilo para ver quién lo crea y quién lo usa." actions={<Search value={dq} onChange={setDq} placeholder="Parte del nombre" />}>
        <div className="card flush table-wrap" style={{ maxHeight: 620 }}>
          <table>
            <thead><tr><th>Dataset</th><th className="num">Graban</th><th className="num">Leen</th></tr></thead>
            <tbody>
              {fd.slice(0, 300).map((d) => (
                <tr key={d.dsn}>
                  <td><a className="mono strong" href={dlink(d.dsn)}>{d.dsn}</a> {d.gdg && <span className="chip">GDG</span>}{d.graban === 0 && <span className="chip warn" title="Ningún JCL cargado lo graba: viene de otro sistema o de un job que no está cargado">origen externo</span>}</td>
                  <td className="num">{d.graban}</td>
                  <td className="num">{d.leen}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      </Section>
    </div>
  );
}

/** Un job: diagrama de la cadena y detalle de cada paso. */
export function JobPage({ name }: { name: string }) {
  const [j, setJ] = useState<JobDetail | null>(null);
  const [error, setError] = useState("");
  useEffect(() => { api.get<JobDetail>(`/api/sistema/jobs/${encodeURIComponent(name)}`).then(setJ).catch((e: Error) => setError(e.message)); }, [name]);
  if (error) return <Notice kind="bad">{error}</Notice>;
  if (!j) return <p className="muted">Cargando…</p>;
  const columns = (l: number) => (l < 0 ? "Lee" : l === 0 ? "Pasos (en orden)" : "Crea o graba");
  return (
    <section>
      <a className="back" href="#/sistema/jobs"><Icon name="back" size={14} /> Jobs y datasets</a>
      <div className="page-head">
        <div>
          <h1 className="mono">{j.job}</h1>
          <p className="lead">{j.comentario || "Job"} · miembro {j.archivo} · {j.pasos.length} paso{j.pasos.length === 1 ? "" : "s"}</p>
        </div>
      </div>
      <Section title="Cadena del job" icon="map" sub="Los pasos de arriba hacia abajo. A la izquierda los datasets que lee cada paso; a la derecha los que crea o graba (en rojo). Los punteados son temporales (&&): viven solo durante el job.">
        <div className="card"><GraphView graph={j.flujo} columns={columns} title={`job-${j.job}`} height={720} /></div>
      </Section>
      <Section title="Pasos" icon="list">
        <div className="steps">
          {j.pasos.map((s, i) => (
            <div className="card job-step" key={i}>
              <div className="row" style={{ justifyContent: "space-between", flexWrap: "wrap" }}>
                <div>
                  <span className="step-n">{i + 1}</span> <b className="mono">{s.paso || "(sin nombre)"}</b> <span className="chip">{s.proc ? `PROC ${s.pgm}` : s.pgm}</span>
                  {s.cond && <span className="chip warn" title="El paso se saltea según el código de retorno de los anteriores">COND={s.cond}</span>}
                  {s.programas?.length ? <> → {s.programas.map((p) => <a key={p} className="mono strong" href={plink(p)} style={{ marginRight: 6 }}>{p}</a>)}</> : null}
                  {s.biblioteca && <span className="muted small"> (LOGON {s.biblioteca})</span>}
                </div>
                {s.comentario && <span className="small muted">{s.comentario}</span>}
              </div>
              {s.dds.length > 0 && (
                <table className="dd-table">
                  <tbody>
                    {s.dds.map((d, k) => (
                      <tr key={k}>
                        <td className="mono nowrap">{d.concatenado ? <span className="faint">  +</span> : d.dd}</td>
                        <td>
                          {d.dsn ? (d.temporal ? <span className="mono">{d.dsn}</span> : <a className="mono" href={dlink(d.dsn)}>{d.dsn}</a>) : d.sysout ? <span className="muted">SYSOUT={d.sysout}</span> : d.en_linea ? <span className="muted">datos en línea</span> : d.dummy ? <span className="muted">DUMMY</span> : null}
                          {d.generacion && <span className="chip">gen {d.generacion}</span>}
                        </td>
                        <td className="nowrap">{d.rol && <span className={`role ${ROLE_CLASS[d.rol] ?? ""}`}>{d.rol}</span>} {d.disp && <span className="xsmall faint">{d.disp}</span>}</td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              )}
            </div>
          ))}
        </div>
      </Section>
    </section>
  );
}

function UseRow({ u }: { u: DSUse }) {
  return (
    <tr>
      <td className="nowrap"><a className="mono strong" href={jlink(u.job)}>{u.job}</a> <span className="muted">· {u.paso}</span></td>
      <td className="mono small">{u.pgm}{u.programas?.length ? <> → {u.programas.map((p) => <a key={p} href={plink(p)} style={{ marginRight: 4 }}>{p}</a>)}</> : null}</td>
      <td className="mono small">{u.dd}</td>
      <td className="nowrap"><span className={`role ${ROLE_CLASS[u.rol] ?? ""}`}>{u.rol}</span>{u.generacion && <span className="chip">gen {u.generacion}</span>}</td>
    </tr>
  );
}

/** Un dataset: quién lo deja y quién lo usa. */
export function DatasetPage({ dsn }: { dsn: string }) {
  const [d, setD] = useState<DatasetInfo | null>(null);
  const [error, setError] = useState("");
  useEffect(() => { api.get<DatasetInfo>(`/api/sistema/datasets/${encodeURIComponent(dsn)}`).then(setD).catch((e: Error) => setError(e.message)); }, [dsn]);
  if (error) return <Notice kind="bad">{error}</Notice>;
  if (!d) return <p className="muted">Cargando…</p>;
  return (
    <section>
      <a className="back" href="#/sistema/jobs"><Icon name="back" size={14} /> Jobs y datasets</a>
      <div className="page-head">
        <div>
          <h1 className="mono" style={{ wordBreak: "break-all" }}>{d.dsn}</h1>
          <p className="lead">{d.graban.length} paso{d.graban.length === 1 ? "" : "s"} lo crea{d.graban.length === 1 ? "" : "n"} o graba{d.graban.length === 1 ? "" : "n"} · {d.leen.length} lo lee{d.leen.length === 1 ? "" : "n"}{d.graban.length === 0 && " · ningún JCL cargado lo graba: viene de afuera"}</p>
        </div>
      </div>
      <Section title="Quién lo deja y quién lo usa" icon="map" sub="A la izquierda los pasos que lo crean o graban, a la derecha los que lo leen. Clic en un paso para abrir su job.">
        <div className="card"><GraphView graph={d.flujo} columns={(l) => (l < 0 ? "Lo crean o graban" : l === 0 ? "Dataset" : "Lo leen")} title={`dataset-${d.dsn}`} /></div>
      </Section>
      <div className="cols" style={{ gridTemplateColumns: "minmax(0, 1fr) minmax(0, 1fr)" }}>
        <Section title="Lo crean o graban" icon="edit">
          <div className="card flush table-wrap">{d.graban.length ? <table><tbody>{d.graban.map((u, i) => <UseRow key={i} u={u} />)}</tbody></table> : <Empty icon="file" title="Ningún paso cargado" />}</div>
        </Section>
        <Section title="Lo leen" icon="search">
          <div className="card flush table-wrap">{d.leen.length ? <table><tbody>{d.leen.map((u, i) => <UseRow key={i} u={u} />)}</tbody></table> : <Empty icon="file" title="Ningún paso cargado" />}</div>
        </Section>
      </div>
    </section>
  );
}
