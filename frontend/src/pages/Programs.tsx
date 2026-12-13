import { useEffect, useState } from "react";
import { api, fmtDate } from "../api";
import type { ProgramDetail, ProgramSummary } from "../types";
import { Empty, Icon, Meter, RunMini, Search, Segmented, TYPE_ICON, TYPE_LABEL } from "../components/UI";

type Filter = "todos" | "batch" | "online" | "subprograma";

export default function Programs() {
  const [list, setList] = useState<ProgramSummary[] | null>(null);
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const [over, setOver] = useState(false);
  const [q, setQ] = useState("");
  const [filter, setFilter] = useState<Filter>("todos");

  useEffect(() => {
    api.get<ProgramSummary[]>("/api/programas").then(setList).catch((e: Error) => setError(e.message));
  }, []);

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

  return (
    <section>
      <div className="page-head">
        <div>
          <h1>Programas</h1>
          <p className="lead">Cargá un programa Natural: el testlab lee sus validaciones, arma los casos de prueba y los ejecuta comparando contra una línea base.</p>
        </div>
      </div>

      <div className="cols" style={{ gridTemplateColumns: "minmax(0, 2fr) minmax(280px, 1fr)" }}>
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
            </div>
          )}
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
                    <th>Programa</th>
                    <th className="num">Casos</th>
                    <th title="Medida: reglas que el programa ejecutó de verdad en la última corrida que midió. Estimada: reglas con caso listo según el fuente.">Cobertura</th>
                    <th>Última corrida</th>
                    <th><span className="sr-only">Análisis</span></th>
                  </tr>
                </thead>
                <tbody>
                  {shown.map((p) => {
                    const r = p.ultima_corrida;
                    return (
                      <tr key={p.programa} className="clickable" onClick={() => open(p.programa)}>
                        <td>
                          <div className="prog-name">
                            <span className={`prog-icon ${p.tipo}`}><Icon name={TYPE_ICON[p.tipo] ?? "file"} size={17} /></span>
                            <span className="stack" style={{ gap: 0 }}>
                              <a className="mono strong" href={`#/p/${encodeURIComponent(p.programa)}`} onClick={(e) => e.stopPropagation()}>{p.programa}</a>
                              <span className="xsmall muted">
                                {TYPE_LABEL[p.tipo] ?? p.tipo}
                                {p.advertencias > 0 && <span className="pending"> · ▲ {p.advertencias} advertencia{p.advertencias > 1 ? "s" : ""}</span>}
                              </span>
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
                          <a className="button" href={`/api/programas/${encodeURIComponent(p.programa)}/analisis.md`} download={`${p.programa}-analisis.md`}
                            onClick={(e) => e.stopPropagation()} title={`Exportar el análisis de ${p.programa} en Markdown`}>
                            <Icon name="download" size={14} /> Análisis
                          </a>{" "}
                          <a className="button" href={`/api/programas/${encodeURIComponent(p.programa)}/funcional.md`} download={`${p.programa}-funcional.md`}
                            onClick={(e) => e.stopPropagation()} title={`Documento funcional de ${p.programa} (casos de uso, reglas de negocio, plantilla de cambio) en Markdown`}>
                            <Icon name="report" size={14} /> Funcional
                          </a>
                        </td>
                      </tr>
                    );
                  })}
                </tbody>
              </table>
            </div>
          )}
        </div>

        <div>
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
