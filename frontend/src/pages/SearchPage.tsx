import { useEffect, useState, type ReactNode } from "react";
import { api } from "../api";
import type { GlobalResult } from "../types";
import { Empty, Icon, Notice, TYPE_LABEL } from "../components/UI";

const plink = (p: string, tab = "resumen") => `#/p/${encodeURIComponent(p)}/${tab}`;

function mark(text: string, q: string): ReactNode {
  const i = text.toUpperCase().indexOf(q.toUpperCase());
  if (i < 0 || !q) return text;
  return <>{text.slice(0, i)}<mark>{text.slice(i, i + q.length)}</mark>{text.slice(i + q.length)}</>;
}

function Group({ title, icon, count, children, id }: { title: string; icon: string; count: number; children: ReactNode; id: string }) {
  if (!count) return null;
  return (
    <section className="search-group" id={id}>
      <h2><Icon name={icon} size={16} /> {title} <span className="count">{count}</span></h2>
      <div className="card flush">{children}</div>
    </section>
  );
}

/** Búsqueda de todo: programas, quién usa un objeto, campos de Adabas, textos de mensajes, jobs y datasets. */
export default function SearchPage({ q }: { q: string }) {
  const [r, setR] = useState<GlobalResult | null>(null);
  const [error, setError] = useState("");
  useEffect(() => {
    setR(null);
    setError("");
    if (q.trim().length < 2) return;
    api.get<GlobalResult>(`/api/buscar?q=${encodeURIComponent(q)}`).then(setR).catch((e: Error) => setError(e.message));
  }, [q]);

  if (q.trim().length < 2) return <div className="card"><Empty icon="search" title="Escribí al menos dos letras en la búsqueda de arriba">Podés buscar un programa, un subprograma, una data area, un archivo o campo de Adabas, un texto de un mensaje, un job o un dataset.</Empty></div>;
  if (error) return <Notice kind="bad">{error}</Notice>;
  if (!r) return <p className="muted">Buscando «{q}»…</p>;
  const usedBy = new Set(r.usos.map((h) => h.programa)).size;
  const total = r.programas.length + r.usos.length + r.campos.length + r.textos.length + r.jobs.length + r.datasets.length;
  const groups = [
    ["g-usos", "Quién lo usa", r.usos.length], ["g-prog", "Programas", r.programas.length], ["g-campos", "Campos Adabas", r.campos.length],
    ["g-textos", "Textos", r.textos.length], ["g-jobs", "Jobs", r.jobs.length], ["g-ds", "Datasets", r.datasets.length],
  ] as const;

  return (
    <section>
      <div className="page-head">
        <div>
          <h1>Resultados para «{r.consulta}»</h1>
          <p className="lead">{total === 0 ? "No se encontró nada en lo cargado." : <>Encontrado en {groups.filter((g) => g[2]).map((g, i) => <span key={g[0]}>{i > 0 && " · "}<a href={`#${g[0]}`} onClick={(e) => { e.preventDefault(); document.getElementById(g[0])?.scrollIntoView({ behavior: "smooth" }); }}>{g[1].toLowerCase()} ({g[2]})</a></span>)}.</>}</p>
        </div>
      </div>
      {r.hay_mas && <Notice kind="info">Hay más resultados de los que se muestran: afiná la búsqueda.</Notice>}
      {total === 0 && <div className="card"><Empty icon="search" title="Sin resultados">Probá con una parte del nombre. Los textos se buscan dentro de los mensajes y títulos de los programas.</Empty></div>}

      <Group id="g-usos" title={`Quién usa ${r.consulta.toUpperCase()} (${usedBy} programa${usedBy === 1 ? "" : "s"})`} icon="link" count={r.usos.length}>
        <div className="hits padded">
          {r.usos.map((h, i) => (
            <div className="hit" key={i}>
              <a className="mono strong" href={plink(h.programa, "mapa")}>{h.programa}</a>
              <span className="small">{h.como}{h.detalle && <span className="muted"> · {h.detalle}</span>}{h.lineas?.length ? <span className="faint"> · línea{h.lineas.length > 1 ? "s" : ""} {h.lineas.slice(0, 6).join(", ")}{h.lineas.length > 6 ? "…" : ""}</span> : null}</span>
            </div>
          ))}
        </div>
      </Group>

      <Group id="g-prog" title="Programas" icon="file" count={r.programas.length}>
        <table>
          <thead><tr><th>Programa</th><th>Tipo</th><th>Aplicación</th><th>Qué hace</th></tr></thead>
          <tbody>
            {r.programas.map((p) => (
              <tr key={p.programa}>
                <td className="nowrap"><a className="mono strong" href={plink(p.programa)}>{mark(p.programa, r.consulta)}</a></td>
                <td>{TYPE_LABEL[p.tipo] ?? p.tipo}</td>
                <td className="mono small">{p.aplicacion ?? "—"}</td>
                <td className="small muted">{p.comentario ? mark(p.comentario, r.consulta) : "—"}</td>
              </tr>
            ))}
          </tbody>
        </table>
      </Group>

      <Group id="g-campos" title="Campos de Adabas" icon="db" count={r.campos.length}>
        <table>
          <thead><tr><th>Campo</th><th>Archivo</th><th>Programas que lo usan</th></tr></thead>
          <tbody>
            {r.campos.map((c) => (
              <tr key={c.ddm + c.campo}>
                <td className="mono strong nowrap">{mark(c.campo, r.consulta)}</td>
                <td className="mono nowrap"><a href={`#/buscar/${encodeURIComponent(c.ddm)}`}>{c.ddm}</a></td>
                <td><span className="names">{c.programas.slice(0, 14).map((p) => <a key={p} href={`#/p/${encodeURIComponent(p)}/mapa/${encodeURIComponent(c.campo)}`}>{p}</a>)}{c.programas.length > 14 && <span className="faint">+{c.programas.length - 14}</span>}</span></td>
              </tr>
            ))}
          </tbody>
        </table>
      </Group>

      <Group id="g-textos" title="Textos de mensajes y títulos" icon="list" count={r.textos.length}>
        <table>
          <thead><tr><th>Programa</th><th>Texto</th></tr></thead>
          <tbody>
            {r.textos.map((t, i) => (
              <tr key={i}>
                <td className="nowrap"><a className="mono strong" href={plink(t.programa)}>{t.programa}</a></td>
                <td><code className="code-line">'{mark(t.texto, r.consulta)}'</code></td>
              </tr>
            ))}
          </tbody>
        </table>
      </Group>

      <Group id="g-jobs" title="Jobs" icon="batch" count={r.jobs.length}>
        <table>
          <thead><tr><th>Job</th><th className="num">Pasos</th><th>Programas Natural</th><th className="num">Datasets</th></tr></thead>
          <tbody>
            {r.jobs.map((j) => (
              <tr key={j.job + j.archivo}>
                <td className="nowrap"><a className="mono strong" href={`#/sistema/jobs/${encodeURIComponent(j.job)}`}>{mark(j.job, r.consulta)}</a>{j.comentario && <div className="xsmall muted">{j.comentario}</div>}</td>
                <td className="num">{j.pasos}</td>
                <td><span className="names">{j.programas.slice(0, 10).map((p) => <a key={p} href={plink(p)}>{p}</a>)}</span></td>
                <td className="num">{j.datasets}</td>
              </tr>
            ))}
          </tbody>
        </table>
      </Group>

      <Group id="g-ds" title="Datasets" icon="file" count={r.datasets.length}>
        <table>
          <thead><tr><th>Dataset</th><th className="num">Pasos que lo graban</th><th className="num">Pasos que lo leen</th></tr></thead>
          <tbody>
            {r.datasets.map((d) => (
              <tr key={d.dsn}>
                <td className="nowrap"><a className="mono strong" href={`#/sistema/datasets/${encodeURIComponent(d.dsn)}`}>{mark(d.dsn, r.consulta)}</a> {d.gdg && <span className="chip">GDG</span>}</td>
                <td className="num">{d.graban}</td>
                <td className="num">{d.leen}</td>
              </tr>
            ))}
          </tbody>
        </table>
      </Group>
    </section>
  );
}
