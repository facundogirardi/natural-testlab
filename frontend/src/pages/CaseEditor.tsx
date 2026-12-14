import { useState } from "react";
import { api, prog as progUrl } from "../api";
import type { Analysis, Case, Field, Values } from "../types";

const lines = (s: string) => s.split("\n").map((x) => x.trim()).filter(Boolean);

/** Formato de cada campo del DEFINE DATA (A10, N7.2, P9...), para mostrarlo junto al nombre. */
function formats(fields: Field[]): Record<string, string> {
  const out: Record<string, string> = {};
  const walk = (fs: Field[]) => fs.forEach((x) => {
    if (x.formato) out[x.nombre] = `${x.formato}${x.largo ?? ""}${x.decimales ? "," + x.decimales : ""}${x.ocurrencias ? ` (${x.ocurrencias})` : ""}`;
    if (x.hijos) walk(x.hijos);
  });
  walk(fields);
  return out;
}

// Editor de un caso: registros de cada work file, pantallas (online), parámetros y lo esperado.
export default function CaseEditor({ prog, analysis: a, initial, onClose, onSaved }: {
  prog: string; analysis: Analysis; initial: Case | null; onClose: () => void; onSaved: () => void;
}) {
  const blank: Case = {
    id: "", titulo: "", que_prueba: "", tipo: "nominal", esperado: {}, origen: "manual",
    work_files: a.work_files_entrada.length ? Object.fromEntries(a.work_files_entrada.map((w) => [String(w.numero), [{}]])) : undefined,
    pantallas: a.pantallas.length ? [{ _TECLA: "ENTER" }, { _TECLA: "PF3" }] : undefined,
    parametros: a.parametros.length ? {} : undefined,
  };
  const [c, setC] = useState<Case>(() => structuredClone(initial ?? blank));
  const [rc, setRc] = useState(c.esperado.rc === undefined || c.esperado.rc === null ? "" : String(c.esperado.rc));
  const [texts, setTexts] = useState((c.esperado.textos ?? []).join("\n"));
  const [notTexts, setNotTexts] = useState((c.esperado.textos_ausentes ?? []).join("\n"));
  const [pre, setPre] = useState((c.precondiciones ?? []).join("\n"));
  const [error, setError] = useState("");
  const [saving, setSaving] = useState(false);

  const writes = a.adabas.filter((d) => ["STORE", "UPDATE", "DELETE"].includes(d.sentencia));
  const screenFields = [...new Set(a.pantallas.flatMap((s) => s.campos))];
  const fmt = formats(a.datos.campos);

  const setWF = (wf: string, rows: Values[]) => setC({ ...c, work_files: { ...c.work_files, [wf]: rows } });
  const setScreens = (s: Values[]) => setC({ ...c, pantallas: s });

  async function save() {
    setSaving(true);
    setError("");
    const body: Case = {
      ...c,
      esperado: {
        ...c.esperado,
        rc: rc.trim() === "" ? undefined : Number(rc),
        textos: lines(texts),
        textos_ausentes: lines(notTexts),
      },
      precondiciones: lines(pre),
    };
    if (c.adabas_real && !c.adabas_motivo?.trim()) {
      setError("Para escribir en Adabas de verdad hay que poner el motivo.");
      setSaving(false);
      return;
    }
    if (rc.trim() !== "" && !Number.isInteger(Number(rc))) {
      setError("El RC tiene que ser un número entero.");
      setSaving(false);
      return;
    }
    try {
      if (initial) await api.put(`${progUrl(prog)}/casos/${initial.id}`, body);
      else await api.post(`${progUrl(prog)}/casos`, body);
      onSaved();
    } catch (e) {
      setError((e as Error).message);
      setSaving(false);
    }
  }

  return (
    <div className="modal-back" onClick={onClose}>
      <div className="modal" role="dialog" aria-modal="true" aria-label="Editar caso" onClick={(e) => e.stopPropagation()}>
        <div className="modal-head">
          <h2>{initial ? `Editar caso ${initial.id}` : "Nuevo caso"}</h2>
          <button className="link" onClick={onClose} aria-label="Cerrar">✕</button>
        </div>
        {initial?.origen === "generado" && (
          <p className="small muted">Al guardarlo queda como <b>editado</b>: si se vuelve a analizar el programa, este caso se conserva tal cual.</p>
        )}

        <label>Título<input value={c.titulo} onChange={(e) => setC({ ...c, titulo: e.target.value })} /></label>
        <label>Qué prueba<textarea rows={2} value={c.que_prueba} onChange={(e) => setC({ ...c, que_prueba: e.target.value })} /></label>

        {c.pendiente && (
          <div className="pending-box">
            <b>▲ A completar:</b> {c.pendiente}
            <div><button onClick={() => setC({ ...c, pendiente: undefined })}>Ya lo completé: habilitar el caso</button></div>
          </div>
        )}

        {a.work_files_entrada.map((w) => {
          const key = String(w.numero);
          const rows = c.work_files?.[key] ?? [];
          return (
            <fieldset key={key}>
              <legend>Work file {w.numero} (entrada) · {rows.length} registro(s)</legend>
              <Records noun="Registro" fields={w.campos} fmt={fmt} rows={rows} onChange={(r) => setWF(key, r)} />
              <button onClick={() => setWF(key, [...rows, rows.length ? { ...rows[rows.length - 1] } : {}])}>+ Registro</button>
            </fieldset>
          );
        })}

        {a.pantallas.length > 0 && (
          <fieldset>
            <legend>Pantallas, en orden (cada fila es un INPUT que completa el usuario)</legend>
            <Records noun="Pantalla" fields={["_TECLA", ...screenFields]} labels={{ _TECLA: "Tecla" }} fmt={fmt} rows={c.pantallas ?? []} onChange={setScreens} />
            <button onClick={() => setScreens([...(c.pantallas ?? []), { _TECLA: "ENTER" }])}>+ Pantalla</button>
            <p className="small muted">Tecla: ENTER, PF1…PF24 o PA1. Terminá con la tecla de salida del programa (por ejemplo PF3) para que no quede esperando datos.</p>
          </fieldset>
        )}

        {a.parametros.length > 0 && (
          <fieldset>
            <legend>Parámetros</legend>
            <Records noun="Parámetros" fields={a.parametros} fmt={fmt} rows={[c.parametros ?? {}]} onChange={(r) => setC({ ...c, parametros: r[0] ?? {} })} fixed />
          </fieldset>
        )}

        <fieldset>
          <legend>Resultado esperado</legend>
          <div className="row">
            <label className="narrow">RC<input value={rc} onChange={(e) => setRc(e.target.value)} placeholder="0" inputMode="numeric" /></label>
            <p className="small muted">Vacío: no se controla el RC (solo que no cancele). Siempre se compara contra la línea base aprobada.</p>
          </div>
          <div className="row">
            <label>Textos que deben aparecer (uno por línea)<textarea rows={3} value={texts} onChange={(e) => setTexts(e.target.value)} /></label>
            <label>Textos que NO deben aparecer<textarea rows={3} value={notTexts} onChange={(e) => setNotTexts(e.target.value)} /></label>
          </div>
          <label>Precondiciones en Adabas (una por línea; quien ejecuta la prueba las tiene que garantizar)<textarea rows={2} value={pre} onChange={(e) => setPre(e.target.value)} /></label>
        </fieldset>

        {writes.length > 0 && (
          <fieldset>
            <legend>Adabas</legend>
            <p className="small muted">
              El programa graba ({[...new Set(writes.map((w) => `${w.sentencia} ${w.ddm ?? w.vista ?? ""}`.trim()))].join(", ")}).
              Por defecto la prueba lo <b>simula</b>: corre una copia que no graba y muestra lo que habría grabado.
            </p>
            <label className="check">
              <input type="checkbox" checked={!!c.adabas_real} onChange={(e) => setC({ ...c, adabas_real: e.target.checked })} />
              Escribir en Adabas de verdad (solo si hace falta, p. ej. el caso depende de leer lo que grabó)
            </label>
            {c.adabas_real && (
              <label>Motivo (queda en el reporte)<input value={c.adabas_motivo ?? ""} onChange={(e) => setC({ ...c, adabas_motivo: e.target.value })} /></label>
            )}
          </fieldset>
        )}

        {error && <p className="error">{error}</p>}
        <div className="modal-foot">
          <button onClick={onClose}>Cancelar</button>
          <button className="primary" onClick={save} disabled={saving || !c.titulo.trim()}>{saving ? "Guardando…" : "Guardar caso"}</button>
        </div>
      </div>
    </div>
  );
}

/**
 * Registros de entrada (o pantallas) como fichas: cada campo con su nombre y formato, en una
 * grilla que baja de línea. Con muchos campos no se sale del recuadro; con muchos registros,
 * cada ficha se puede plegar y muestra un resumen de sus valores.
 */
function Records({ noun, fields, rows, onChange, fmt, labels = {}, fixed = false }: {
  noun: string; fields: string[]; rows: Values[]; onChange: (r: Values[]) => void; fmt: Record<string, string>; labels?: Record<string, string>; fixed?: boolean;
}) {
  const set = (i: number, f: string, v: string) => onChange(rows.map((r, k) => (k === i ? { ...r, [f]: v } : r)));
  const move = (i: number, d: number) => {
    const r = [...rows];
    [r[i], r[i + d]] = [r[i + d], r[i]];
    onChange(r);
  };
  if (!rows.length) return <p className="small muted">(sin registros: el archivo queda vacío)</p>;
  const preview = (r: Values) => fields.filter((f) => (r[f] ?? "").trim()).slice(0, 4).map((f) => `${labels[f] ?? f} = ${r[f]}`).join(" · ");
  return (
    <div className="records">
      {rows.map((r, i) => (
        <details className="record" key={i} open={fixed || rows.length <= 3 || i === rows.length - 1}>
          <summary>
            <b>{fixed ? noun : `${noun} ${i + 1}`}</b>
            <span className="record-preview">{preview(r) || "sin datos"}</span>
            {!fixed && (
              <span className="record-actions" onClick={(e) => e.preventDefault()}>
                <button type="button" className="link" disabled={i === 0} onClick={() => move(i, -1)} title="Subir" aria-label={`Subir ${noun} ${i + 1}`}>↑</button>
                <button type="button" className="link" disabled={i === rows.length - 1} onClick={() => move(i, 1)} title="Bajar" aria-label={`Bajar ${noun} ${i + 1}`}>↓</button>
                <button type="button" className="link" onClick={() => onChange([...rows.slice(0, i + 1), { ...r }, ...rows.slice(i + 1)])} title="Duplicar">⧉</button>
                <button type="button" className="link danger" onClick={() => onChange(rows.filter((_, k) => k !== i))} title="Quitar" aria-label={`Quitar ${noun} ${i + 1}`}>✕</button>
              </span>
            )}
          </summary>
          <div className="record-grid">
            {fields.map((f) => (
              <label key={f} className="record-field">
                <span className="record-label"><span className="mono">{labels[f] ?? f}</span>{fmt[f] && <span className="record-fmt">{fmt[f]}</span>}</span>
                <input className="mono" value={r[f] ?? ""} onChange={(e) => set(i, f, e.target.value)} placeholder={f === "_TECLA" ? "ENTER" : ""} />
              </label>
            ))}
          </div>
        </details>
      ))}
    </div>
  );
}
