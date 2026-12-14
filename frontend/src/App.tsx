import { useEffect, useState } from "react";
import { api } from "./api";
import type { Config } from "./types";
import { Icon } from "./components/UI";
import Programs from "./pages/Programs";
import ProgramPage from "./pages/Program";
import RunPage from "./pages/Run";
import SystemPage from "./pages/System";
import SearchPage from "./pages/SearchPage";
import { DatasetPage, JobPage, JobsView } from "./pages/Jobs";

function TopSearch({ current }: { current: string }) {
  const [q, setQ] = useState(current);
  useEffect(() => setQ(current), [current]);
  return (
    <form className="top-search" role="search" onSubmit={(e) => { e.preventDefault(); if (q.trim()) location.hash = "#/buscar/" + encodeURIComponent(q.trim()); }}>
      <Icon name="search" size={15} />
      <input value={q} onChange={(e) => setQ(e.target.value)} placeholder="Buscar programa, campo, archivo, mensaje, job, dataset…" aria-label="Buscar en todo" />
    </form>
  );
}

function useHash() {
  const [hash, setHash] = useState(location.hash || "#/");
  useEffect(() => {
    const on = () => { setHash(location.hash || "#/"); scrollTo(0, 0); };
    addEventListener("hashchange", on);
    return () => removeEventListener("hashchange", on);
  }, []);
  return hash;
}

export default function App() {
  const hash = useHash();
  const [config, setConfig] = useState<Config | null>(null);
  useEffect(() => {
    api.get<Config>("/api/config").then(setConfig).catch(() => {});
  }, []);

  // #/p/PROG , #/p/PROG/corrida/ID
  const parts = hash.slice(2).split("/").map(decodeURIComponent);
  let page;
  if (parts[0] === "p" && parts[1] && parts[2] === "corrida" && parts[3]) page = <RunPage prog={parts[1]} runId={parts[3]} config={config} />;
  else if (parts[0] === "p" && parts[1]) page = <ProgramPage prog={parts[1]} tab={parts[2] ?? ""} sub={parts[3]} config={config} />;
  else if (parts[0] === "buscar") page = <SearchPage q={parts.slice(1).join("/")} />;
  else if (parts[0] === "sistema" && parts[1] === "jobs" && parts[2]) page = <JobPage name={parts[2]} />;
  else if (parts[0] === "sistema" && parts[1] === "datasets" && parts[2]) page = <DatasetPage dsn={parts[2]} />;
  else if (parts[0] === "sistema") page = <SystemPage tab={parts[1] === "jobs" ? "jobs" : "resumen"} jobs={<JobsView />} />;
  else page = <Programs config={config} />;
  const section = parts[0] === "sistema" ? "sistema" : "programas";

  return (
    <>
      <header className="topbar">
        <div className="topbar-in">
          <a className="brand" href="#/">
            <span className="brand-logo"><Icon name="flask" size={18} /></span>
            <span className="stack" style={{ gap: 0 }}>
              natural-testlab
              <span className="brand-sub">Pruebas de programas Natural / Adabas</span>
            </span>
          </a>
          <nav className="nav" aria-label="Secciones">
            <a className={section === "programas" ? "active" : ""} href="#/"><Icon name="file" size={15} /> Programas</a>
            <a className={section === "sistema" ? "active" : ""} href="#/sistema"><Icon name="grid" size={15} /> Sistema</a>
          </nav>
          <TopSearch current={parts[0] === "buscar" ? parts.slice(1).join("/") : ""} />
          {config && (
            <span className={`env ${config.en_host ? "host" : ""}`} title={`Datos en ${config.raiz}`}>
              <span className="dot" />
              {config.en_host ? "Ejecuta en el mainframe" : "Ejecuta en local"} · {config.entorno} · {config.formato}
            </span>
          )}
        </div>
      </header>
      <main className="content">{page}</main>
    </>
  );
}
