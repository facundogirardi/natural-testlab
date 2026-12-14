import { useMemo, useRef, useState } from "react";
import type { Graph, GraphNode } from "../types";
import { Icon } from "./UI";

/** Colores por tipo de caja: variables del tema (sirven en claro y oscuro). */
const STYLE: Record<string, { fill: string; stroke: string; label: string; dash?: boolean }> = {
  prog: { fill: "var(--surface)", stroke: "var(--primary)", label: "Programa cargado" },
  root: { fill: "var(--primary-soft)", stroke: "var(--primary)", label: "El que estás viendo" },
  missing: { fill: "var(--surface-2)", stroke: "var(--neutral-bar)", label: "Llamado pero no cargado", dash: true },
  adabas: { fill: "var(--good-bg)", stroke: "var(--good-bar)", label: "Archivo Adabas" },
  job: { fill: "#f1ebfd", stroke: "#7c4dcc", label: "Job (JCL)" },
  paso: { fill: "#f1ebfd", stroke: "#7c4dcc", label: "Paso del job" },
  dataset: { fill: "var(--warning-bg)", stroke: "var(--warning-bar)", label: "Dataset" },
  temporal: { fill: "var(--warning-bg)", stroke: "var(--warning-bar)", label: "Dataset temporal (&&)", dash: true },
  campo: { fill: "var(--primary-soft)", stroke: "var(--primary)", label: "El campo" },
  entrada: { fill: "var(--new-bg)", stroke: "var(--new)", label: "Le llega de afuera" },
  asignacion: { fill: "var(--surface)", stroke: "var(--neutral-bar)", label: "Movimientos y cálculos" },
  condicion: { fill: "var(--warning-bg)", stroke: "var(--warning-bar)", label: "Decisiones" },
  salida: { fill: "var(--good-bg)", stroke: "var(--good-bar)", label: "Sale del programa" },
  llamada: { fill: "#f1ebfd", stroke: "#7c4dcc", label: "Se pasa a otro objeto" },
  programa: { fill: "var(--surface)", stroke: "var(--primary)", label: "Otro programa" },
};

function styleKey(n: GraphNode): string {
  if (n.raiz && (n.tipo === "batch" || n.tipo === "online" || n.tipo === "subprograma" || n.tipo === "subrutina")) return "root";
  if (n.tipo === "no cargado") return "missing";
  if (STYLE[n.tipo]) return n.tipo;
  return "prog";
}

const W = 182, H = 50, GAP_X = 70, GAP_Y = 14, PAD = 24, HEAD = 30;

const cut = (s: string, n: number) => (s.length > n ? s.slice(0, n - 1) + "…" : s);

type Placed = GraphNode & { x: number; y: number; col: number };

/** Ordena las cajas en columnas (por nivel) y, dentro de cada columna, cerca de sus vecinas para que
 * las flechas se crucen lo menos posible. Una columna con flechas internas (los pasos de un job)
 * conserva su orden. */
function layout(g: Graph) {
  const levels = [...new Set(g.nodos.map((n) => n.nivel))].sort((a, b) => a - b);
  const colOf = new Map(levels.map((l, i) => [l, i]));
  const cols: GraphNode[][] = levels.map(() => []);
  for (const n of g.nodos) cols[colOf.get(n.nivel)!].push(n);
  const fixed = new Set<number>();
  const level = new Map(g.nodos.map((n) => [n.id, n.nivel]));
  for (const e of g.flechas) if (level.get(e.de) === level.get(e.a)) fixed.add(colOf.get(level.get(e.de)!)!);
  const nbrs = new Map<string, string[]>();
  for (const e of g.flechas) {
    nbrs.set(e.de, [...(nbrs.get(e.de) ?? []), e.a]);
    nbrs.set(e.a, [...(nbrs.get(e.a) ?? []), e.de]);
  }
  const pos = new Map<string, number>();
  const index = () => cols.forEach((c) => c.forEach((n, i) => pos.set(n.id, i / Math.max(1, c.length - 1 || 1))));
  index();
  for (let it = 0; it < 6; it++) {
    const order = it % 2 === 0 ? cols.map((_, i) => i) : cols.map((_, i) => cols.length - 1 - i);
    for (const ci of order) {
      if (fixed.has(ci)) continue;
      const bc = (n: GraphNode) => {
        const ns = (nbrs.get(n.id) ?? []).filter((x) => level.get(x) !== n.nivel).map((x) => pos.get(x) ?? 0.5);
        return ns.length ? ns.reduce((a, b) => a + b, 0) / ns.length : pos.get(n.id) ?? 0.5;
      };
      const keyed = cols[ci].map((n) => [bc(n), n] as const);
      keyed.sort((a, b) => a[0] - b[0]);
      cols[ci] = keyed.map((k) => k[1]);
      index();
    }
  }
  const tallest = Math.max(...cols.map((c) => c.length));
  const height = tallest * (H + GAP_Y) - GAP_Y;
  const placed = new Map<string, Placed>();
  cols.forEach((c, ci) => {
    const h = c.length * (H + GAP_Y) - GAP_Y;
    const top = PAD + HEAD + (height - h) / 2;
    c.forEach((n, i) => placed.set(n.id, { ...n, col: ci, x: PAD + ci * (W + GAP_X), y: top + i * (H + GAP_Y) }));
  });
  return { placed, levels, width: PAD * 2 + levels.length * W + (levels.length - 1) * GAP_X, height: PAD * 2 + HEAD + height };
}

function edgePath(a: Placed, b: Placed) {
  if (a.col === b.col) {
    // dentro de la columna (pasos de un job): de abajo de una caja a arriba de la otra
    const x = a.x + W / 2, y1 = a.y + H, y2 = b.y;
    if (y2 > y1) return { d: `M${x},${y1} L${x},${y2 - 2}`, mx: x, my: (y1 + y2) / 2 };
    const rx = a.x + W + 26;
    return { d: `M${a.x + W},${a.y + H / 2} C${rx},${a.y + H / 2} ${rx},${b.y + H / 2} ${b.x + W + 2},${b.y + H / 2}`, mx: rx, my: (a.y + b.y + H) / 2 };
  }
  const fwd = b.col > a.col;
  const x1 = fwd ? a.x + W : a.x, x2 = fwd ? b.x - 2 : b.x + W + 2;
  const y1 = a.y + H / 2, y2 = b.y + H / 2;
  const dx = (x2 - x1) / 2;
  return { d: `M${x1},${y1} C${x1 + dx},${y1} ${x2 - dx},${y2} ${x2},${y2}`, mx: (x1 + x2) / 2, my: (y1 + y2) / 2 };
}

/** Diagrama de cajas y flechas en columnas. Pasá el mouse por una caja para resaltar sus flechas;
 * hacé clic para ir a ella. */
export default function GraphView({ graph, columns, title, height = 560 }: { graph: Graph; columns?: (level: number) => string; title?: string; height?: number }) {
  const { placed, levels, width, height: h } = useMemo(() => layout(graph), [graph]);
  const [hover, setHover] = useState<string | null>(null);
  const [zoom, setZoom] = useState(1);
  const svgRef = useRef<SVGSVGElement>(null);
  const near = useMemo(() => {
    if (!hover) return null;
    const s = new Set([hover]);
    for (const e of graph.flechas) if (e.de === hover || e.a === hover) { s.add(e.de); s.add(e.a); }
    return s;
  }, [hover, graph]);
  const labels = graph.flechas.length <= 70;
  const kinds = [...new Set(graph.nodos.map(styleKey))];

  function download() {
    const svg = svgRef.current;
    if (!svg) return;
    const css = getComputedStyle(document.documentElement);
    const text = new XMLSerializer().serializeToString(svg).replace(/var\((--[a-z0-9-]+)\)/g, (_, v) => css.getPropertyValue(v).trim() || "#888");
    const a = document.createElement("a");
    a.href = URL.createObjectURL(new Blob([text], { type: "image/svg+xml" }));
    a.download = `${(title ?? "diagrama").replace(/[^\w.-]+/g, "_")}.svg`;
    a.click();
    URL.revokeObjectURL(a.href);
  }

  if (graph.nodos.length === 0) return <p className="muted">No hay nada para dibujar.</p>;
  return (
    <div className="graph">
      <div className="graph-bar">
        <div className="graph-legend">
          {kinds.map((k) => (
            <span key={k} className="legend-item">
              <svg width="14" height="12" aria-hidden><rect x="1" y="1" width="12" height="10" rx="3" fill={STYLE[k].fill} stroke={STYLE[k].stroke} strokeWidth="1.5" strokeDasharray={STYLE[k].dash ? "3 2" : undefined} /></svg>
              {STYLE[k].label}
            </span>
          ))}
        </div>
        <div className="row" style={{ gap: "0.3rem" }}>
          <button className="small" title="Achicar" onClick={() => setZoom((z) => Math.max(0.3, z - 0.15))}>−</button>
          <button className="small" title="Tamaño real" onClick={() => setZoom(1)}>{Math.round(zoom * 100)}%</button>
          <button className="small" title="Agrandar" onClick={() => setZoom((z) => Math.min(2, z + 0.15))}>+</button>
          <button className="small" title="Descargar el diagrama como imagen SVG" onClick={download}><Icon name="download" size={13} /> SVG</button>
        </div>
      </div>
      {graph.recortado && <p className="xsmall warning-text" style={{ margin: "0 0 0.4rem" }}>El diagrama se recortó para que se pueda leer: hay más relaciones de las que se muestran.</p>}
      <div className="graph-canvas" style={{ maxHeight: height }}>
        <svg ref={svgRef} xmlns="http://www.w3.org/2000/svg" width={width * zoom} height={h * zoom} viewBox={`0 0 ${width} ${h}`} role="img" aria-label={title ?? "Diagrama"} fontFamily="Segoe UI, system-ui, sans-serif">
          <defs>
            <marker id="arrow" viewBox="0 0 10 10" refX="9" refY="5" markerWidth="7" markerHeight="7" orient="auto-start-reverse">
              <path d="M0,0 L10,5 L0,10 z" fill="var(--muted)" />
            </marker>
          </defs>
          <rect x="0" y="0" width={width} height={h} fill="var(--surface)" />
          {columns && levels.map((l, i) => (
            <text key={l} x={PAD + i * (W + GAP_X) + W / 2} y={PAD + 8} textAnchor="middle" fontSize="11.5" fontWeight="600" fill="var(--faint)" style={{ textTransform: "uppercase", letterSpacing: "0.04em" }}>{columns(l)}</text>
          ))}
          {graph.flechas.map((e, i) => {
            const a = placed.get(e.de), b = placed.get(e.a);
            if (!a || !b) return null;
            const p = edgePath(a, b);
            const on = !near || (near.has(e.de) && near.has(e.a));
            const strong = near && on;
            const write = /graba|crea|actualiza|agrega/.test(e.tipo);
            return (
              <g key={i} opacity={on ? 1 : 0.12}>
                <path d={p.d} fill="none" stroke={write ? "var(--critical-bar)" : strong ? "var(--primary)" : "var(--border-strong)"} strokeWidth={strong ? 2.2 : 1.4} markerEnd="url(#arrow)">
                  <title>{`${a.nombre} → ${b.nombre}${e.tipo ? ` (${e.tipo})` : ""}${e.lineas?.length ? ` · línea${e.lineas.length > 1 ? "s" : ""} ${e.lineas.slice(0, 8).join(", ")}` : ""}`}</title>
                </path>
                {labels && e.tipo && a.col !== b.col && (on || !near) && (
                  <text x={p.mx} y={p.my - 4} textAnchor="middle" fontSize="10.5" fill={write ? "var(--critical)" : "var(--muted)"} stroke="var(--surface)" strokeWidth="3" paintOrder="stroke">{e.tipo}</text>
                )}
              </g>
            );
          })}
          {[...placed.values()].map((n) => {
            const st = STYLE[styleKey(n)];
            const on = !near || near.has(n.id);
            return (
              <g key={n.id} transform={`translate(${n.x},${n.y})`} opacity={on ? 1 : 0.25} style={{ cursor: n.enlace ? "pointer" : "default" }}
                onMouseEnter={() => setHover(n.id)} onMouseLeave={() => setHover(null)} onClick={() => { if (n.enlace) location.hash = n.enlace; }}>
                <title>{[n.nombre, n.tipo, n.detalle, n.graves ? `${n.graves} hallazgo(s) grave(s)` : ""].filter(Boolean).join("\n")}</title>
                <rect width={W} height={H} rx="9" fill={st.fill} stroke={st.stroke} strokeWidth={n.raiz ? 2.4 : 1.4} strokeDasharray={st.dash ? "5 3" : undefined} />
                <rect width="5" height={H} rx="2" fill={st.stroke} opacity={st.dash ? 0 : 0.9} />
                <text x="14" y="21" fontSize="13" fontWeight="650" fill="var(--text)" fontFamily="Cascadia Mono, Consolas, monospace">{cut(n.nombre, 20)}</text>
                <text x="14" y="38" fontSize="11" fill="var(--muted)">{cut(n.detalle || n.tipo, 28)}</text>
                {n.graves ? (
                  <g transform={`translate(${W - 14},10)`}>
                    <circle r="8" fill="var(--critical-bar)" />
                    <text y="3.5" textAnchor="middle" fontSize="9.5" fontWeight="700" fill="#fff">{n.graves > 99 ? "99+" : n.graves}</text>
                  </g>
                ) : null}
              </g>
            );
          })}
        </svg>
      </div>
    </div>
  );
}
