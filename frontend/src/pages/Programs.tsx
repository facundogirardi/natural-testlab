import { useEffect, useState } from "react";
import { api, fmtDate } from "../api";
import type { ProgramDetail, ProgramSummary } from "../types";

export default function Programs() {
  const [list, setList] = useState<ProgramSummary[] | null>(null);
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);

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

  return (
    <section>
      <h1>Programas</h1>
      <div className="card">
        <h2>Cargar un programa</h2>
        <p className="small">
          Elegí el fuente (<span className="mono">.NSP</span> programa, <span className="mono">.NSN</span> subprograma) junto con sus data areas
          (<span className="mono">.NSL</span>, <span className="mono">.NSA</span>, <span className="mono">.NSG</span>). Se analiza, se generan los casos de prueba
          y se guardan. Si el programa ya existía, se reemplaza el fuente y se conservan los casos editados a mano.
        </p>
        <input type="file" multiple accept=".nsp,.nsn,.nss,.nsl,.nsa,.nsg,.nsh,.txt,.NSP,.NSN,.NSS,.NSL,.NSA,.NSG" disabled={busy} onChange={(e) => upload(e.target.files)} />
        {busy && <span className="muted"> Analizando…</span>}
        {error && <p className="error">{error}</p>}
      </div>

      {list && list.length > 0 && (
        <div className="card table-wrap">
          <table>
            <thead>
              <tr><th>Programa</th><th>Tipo</th><th className="num">Casos</th><th className="num">Con línea base</th><th className="num" title="Reglas con caso listo + campos de entrada validados o probados con datos inválidos">Cobertura</th><th>Última corrida</th><th></th></tr>
            </thead>
            <tbody>
              {list.map((p) => {
                const r = p.ultima_corrida;
                return (
                  <tr key={p.programa} className="clickable" onClick={() => (location.hash = `#/p/${encodeURIComponent(p.programa)}`)}>
                    <td><a className="mono strong" href={`#/p/${encodeURIComponent(p.programa)}`}>{p.programa}</a></td>
                    <td>{p.tipo}</td>
                    <td className="num">{p.casos}{p.pendientes > 0 && <span className="muted"> ({p.pendientes} a completar)</span>}</td>
                    <td className="num">{p.con_linea_base} / {p.casos}</td>
                    <td className="num">{p.cobertura ?? "—"}%</td>
                    <td>
                      {r ? (
                        <>
                          {fmtDate(r.inicio)} · ✔ {r.resumen.paso} ✖ {r.resumen.fallo + r.resumen.error} ● {r.resumen.nuevo}
                          {r.aprobaciones?.length ? <span className="tag">{r.aprobaciones[r.aprobaciones.length - 1].decision}</span> : null}
                        </>
                      ) : <span className="muted">sin corridas</span>}
                    </td>
                    <td>{p.advertencias > 0 && <span className="small" title="Advertencias del análisis">▲ {p.advertencias}</span>}</td>
                  </tr>
                );
              })}
            </tbody>
          </table>
        </div>
      )}
      {list && list.length === 0 && <p className="muted">Todavía no hay programas. Cargá uno, o probá con los ejemplos de <span className="mono">ejemplos/fuentes</span>.</p>}

      <div className="card">
        <h2>Cómo funciona</h2>
        <ol className="small steps">
          <li><b>Análisis:</b> se lee el DEFINE DATA (con sus data areas), las entradas (work files, INPUT/mapas, parámetros), las salidas, los accesos a Adabas y cada regla (IF, DECIDE, ACCEPT/REJECT) con lo que provoca (REINPUT, TERMINATE, rechazos).</li>
          <li><b>Casos:</b> un camino normal, un caso por regla, los valores límite, archivo vacío y lote completo. Lo esperado se deriva del fuente (el mensaje del REINPUT, el RC del TERMINATE, los textos que se graban).</li>
          <li><b>Ejecución:</b> se arman los archivos de entrada y se ejecuta el programa en el entorno configurado (mainframe con Zowe, o un comando local).</li>
          <li><b>Línea base:</b> cuando las salidas son correctas, se fijan como <b>línea base</b>. La conformidad del usuario se gestiona por mail con el reporte .md y el .zip.</li>
          <li><b>Regresión:</b> después de un cambio se vuelve a ejecutar: cada caso se compara campo por campo con la línea base y cualquier diferencia queda marcada.</li>
        </ol>
      </div>
    </section>
  );
}
