#!/usr/bin/env bash
# Levanta natural-testlab (backend + interfaz web) con un solo comando y abre el navegador.
#   ./iniciar.sh                 raíz ./pruebas, puerto 8080
#   ./iniciar.sh --demo          carga la biblioteca de ejemplo (ficticia) en ./pruebas-demo
#   ./iniciar.sh --raiz DIR      otra raíz de trabajo
#   ./iniciar.sh --puerto 9090
#   ./iniciar.sh --desarrollo    además levanta Vite con recarga en caliente
#   ./iniciar.sh --recompilar    fuerza la compilación
set -euo pipefail
repo="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
puerto=8080 raiz="" demo=0 dev=0 force=0 browser=1
while [ $# -gt 0 ]; do
  case "$1" in
    --puerto) puerto="$2"; shift ;;
    --raiz) raiz="$2"; shift ;;
    --demo) demo=1 ;;
    --desarrollo) dev=1 ;;
    --recompilar) force=1 ;;
    --sin-navegador) browser=0 ;;
    -h|--help) sed -n '2,9p' "$0"; exit 0 ;;
    *) echo "opción desconocida: $1" >&2; exit 2 ;;
  esac
  shift
done
paso() { printf '\033[36m» %s\033[0m\n' "$*"; }
error() { printf '\033[31m✖ %s\033[0m\n' "$*" >&2; exit 1; }
abrir() {
  [ "$browser" = 1 ] || return 0
  if command -v xdg-open >/dev/null; then xdg-open "$1" >/dev/null 2>&1 &
  elif command -v open >/dev/null; then open "$1"
  elif command -v start >/dev/null; then start "$1"
  elif command -v cmd.exe >/dev/null; then cmd.exe /c start "" "$1"
  fi
}
salud() { curl -fs --max-time 2 "http://127.0.0.1:$puerto/healthz" 2>/dev/null | grep -q '^ok$'; }

command -v go >/dev/null || error "No se encontró Go (https://go.dev/dl/, versión 1.27 o superior)."
if salud; then echo "natural-testlab ya está corriendo en http://127.0.0.1:$puerto/"; abrir "http://127.0.0.1:$puerto/"; exit 0; fi

exe="$repo/bin/ntl"
case "$(uname -s)" in MINGW*|MSYS*|CYGWIN*) exe="$exe.exe" ;; esac

# front: solo si cambió algo
dist="$repo/frontend/dist/index.html"
need_front=$force
[ -f "$dist" ] || need_front=1
if [ "$need_front" = 0 ] && [ -n "$(find "$repo/frontend/src" -newer "$dist" -type f -print -quit)" ]; then need_front=1; fi
if [ "$need_front" = 1 ] || [ "$dev" = 1 ]; then
  command -v npm >/dev/null || { [ -f "$dist" ] && need_front=0 || error "No se encontró Node/npm (https://nodejs.org, versión 24 o superior)."; }
  if command -v npm >/dev/null && [ ! -d "$repo/frontend/node_modules" ]; then paso "Instalando dependencias de la interfaz…"; (cd "$repo/frontend" && npm ci --no-audit --no-fund); fi
fi
if [ "$need_front" = 1 ] && [ "$dev" = 0 ]; then paso "Compilando la interfaz web…"; (cd "$repo/frontend" && npm run build); fi

# back: solo si cambió algo
if [ "$force" = 1 ] || [ ! -f "$exe" ] || [ -n "$(find "$repo/backend" -name '*.go' -newer "$exe" -print -quit)" ]; then
  paso "Compilando el backend…"
  mkdir -p "$repo/bin"
  (cd "$repo/backend" && go build -o "$exe" ./cmd/ntl)
fi

# raíz de trabajo
if [ "$demo" = 1 ]; then raiz="$repo/pruebas-demo"; fi
[ -n "$raiz" ] || raiz="${NTL_RAIZ:-$repo/pruebas}"
mkdir -p "$raiz"; raiz="$(cd "$raiz" && pwd)"
export NTL_RAIZ="$raiz" PORT="$puerto" NTL_PUERTO="$puerto" STATIC_DIR="$repo/frontend/dist"
if [ "$demo" = 1 ] && [ ! -d "$raiz/programas" ]; then paso "Cargando la biblioteca de ejemplo…"; "$exe" biblioteca "$repo/ejemplos/biblioteca"; fi

paso "Levantando natural-testlab (raíz $raiz)…"
"$exe" servir & server=$!
vite=""
trap '[ -n "$vite" ] && kill $vite 2>/dev/null; kill $server 2>/dev/null; exit 0' INT TERM EXIT
for _ in $(seq 60); do salud && break; kill -0 $server 2>/dev/null || error "El servidor terminó al arrancar."; sleep 0.5; done
salud || error "El servidor no respondió en el puerto $puerto."
url="http://127.0.0.1:$puerto/"
if [ "$dev" = 1 ]; then paso "Levantando Vite…"; (cd "$repo/frontend" && npm run dev) & vite=$!; url="http://localhost:5173/"; sleep 2; fi
printf '\n  \033[32mnatural-testlab listo: %s\033[0m\n  Raíz de trabajo: %s\n  Ctrl+C para detenerlo.\n\n' "$url" "$raiz"
abrir "$url"
wait $server
