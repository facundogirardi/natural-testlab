import { useEffect, useState } from "react";
import { api } from "./api";
import type { Config } from "./types";
import Programs from "./pages/Programs";
import ProgramPage from "./pages/Program";
import RunPage from "./pages/Run";

function useHash() {
  const [hash, setHash] = useState(location.hash || "#/");
  useEffect(() => {
    const on = () => setHash(location.hash || "#/");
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
  else if (parts[0] === "p" && parts[1]) page = <ProgramPage prog={parts[1]} tab={parts[2] || "casos"} config={config} />;
  else page = <Programs />;

  return (
    <>
      <header className="topbar">
        <a className="brand" href="#/"><span className="brand-mark">⚗</span> natural-testlab</a>
        <span className="muted small">Pruebas de programas Natural / Adabas</span>
        {config && <span className="env" title={config.raiz}>Entorno: {config.entorno} · {config.formato}</span>}
      </header>
      <main className="content">{page}</main>
    </>
  );
}
