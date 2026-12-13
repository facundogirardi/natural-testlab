import type { Output, Status } from "../types";

const LABEL: Record<Status, string> = { PASO: "Pasó", FALLO: "Falló", NUEVO: "Nuevo", ERROR: "Error", OMITIDO: "Omitido" };
const ICON: Record<Status, string> = { PASO: "✔", FALLO: "✖", NUEVO: "●", ERROR: "✖", OMITIDO: "–" };

// El estado siempre lleva ícono y texto (nunca solo color).
export function StatusBadge({ status }: { status: Status }) {
  return (
    <span className={`badge st-${status.toLowerCase()}`}>
      <span aria-hidden="true">{ICON[status]}</span> {LABEL[status]}
    </span>
  );
}

export function SummaryTiles({ s }: { s: { total: number; paso: number; fallo: number; nuevo: number; error: number; omitido: number } }) {
  return (
    <div className="tiles">
      <div className="tile"><span>Casos</span><b>{s.total}</b></div>
      <div className="tile t-ok"><span>✔ Pasaron</span><b>{s.paso}</b></div>
      <div className="tile t-fail"><span>✖ Fallaron</span><b>{s.fallo}</b></div>
      <div className="tile t-fail"><span>✖ Error</span><b>{s.error}</b></div>
      <div className="tile t-new"><span>● Nuevos (a revisar)</span><b>{s.nuevo}</b></div>
      <div className="tile"><span>– Omitidos</span><b>{s.omitido}</b></div>
    </div>
  );
}

export function OutputView({ o }: { o: Output }) {
  if (o.tipo === "workfile") {
    if (o.error) return <p className="error">{o.error}</p>;
    if (!o.filas?.length) return <p className="muted small">(sin registros)</p>;
    return (
      <div className="table-wrap">
        <table className="grid">
          <thead><tr><th>#</th>{o.columnas!.map((c) => <th key={c}>{c}</th>)}</tr></thead>
          <tbody>
            {o.filas.slice(0, 200).map((r, i) => (
              <tr key={i}><td className="muted">{i + 1}</td>{r.map((v, j) => <td key={j}>{v === "" ? <span className="muted">(blanco)</span> : v}</td>)}</tr>
            ))}
          </tbody>
        </table>
        {o.filas.length > 200 && <p className="muted small">… y {o.filas.length - 200} registros más.</p>}
      </div>
    );
  }
  return <pre className="code">{o.texto || "(vacío)"}</pre>;
}
