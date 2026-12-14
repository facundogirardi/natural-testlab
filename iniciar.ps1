<#
.SYNOPSIS
  Levanta natural-testlab (backend + interfaz web) con un solo comando y abre el navegador.

.DESCRIPTION
  Compila lo que haga falta (solo si cambió algo), arranca el servidor y abre http://127.0.0.1:PUERTO.
  Ctrl+C lo detiene.

.EXAMPLE
  .\iniciar.ps1                      # raíz de trabajo ./pruebas, puerto 8080
  .\iniciar.ps1 -Demo                # carga la biblioteca de ejemplo (ficticia) en ./pruebas-demo
  .\iniciar.ps1 -Raiz D:\testlab     # otra raíz de trabajo (programas, casos, corridas, ntl.json)
  .\iniciar.ps1 -Puerto 9090
  .\iniciar.ps1 -Desarrollo          # además levanta Vite con recarga en caliente (para tocar el front)
  .\iniciar.ps1 -Recompilar          # fuerza la compilación de front y back
#>
param(
  [int]$Puerto = 8080,
  [string]$Raiz = "",
  [switch]$Demo,
  [switch]$Desarrollo,
  [switch]$Recompilar,
  [switch]$SinNavegador
)

$ErrorActionPreference = "Stop"
$repo = $PSScriptRoot
$front = Join-Path $repo "frontend"
$back = Join-Path $repo "backend"
$bin = Join-Path $repo "bin"
$exe = Join-Path $bin "ntl.exe"

function Write-Paso($texto) { Write-Host "» $texto" -ForegroundColor Cyan }
function Stop-ConError($texto) { Write-Host "✖ $texto" -ForegroundColor Red; exit 1 }

function Test-Comando($nombre) { return [bool](Get-Command $nombre -ErrorAction SilentlyContinue) }

function Get-UltimoCambio($carpeta, $filtro) {
  $f = Get-ChildItem -Path $carpeta -Recurse -File -Filter $filtro -ErrorAction SilentlyContinue |
    Where-Object { $_.FullName -notmatch '\\node_modules\\|\\dist\\' } |
    Sort-Object LastWriteTime -Descending | Select-Object -First 1
  if ($null -eq $f) { return [datetime]::MinValue }
  return $f.LastWriteTime
}

function Test-Puerto($p) {
  $c = New-Object System.Net.Sockets.TcpClient
  try { $c.Connect("127.0.0.1", $p); return $true } catch { return $false } finally { $c.Close() }
}

# ---------- requisitos ----------
if (-not (Test-Comando "go")) { Stop-ConError "No se encontró Go. Instalalo desde https://go.dev/dl/ (versión 1.27 o superior)." }

# ---------- ¿ya está corriendo? ----------
if (Test-Puerto $Puerto) {
  try {
    $r = Invoke-WebRequest -UseBasicParsing -TimeoutSec 3 "http://127.0.0.1:$Puerto/healthz"
    if ($r.Content -eq "ok") {
      Write-Host "natural-testlab ya está corriendo en http://127.0.0.1:$Puerto/" -ForegroundColor Green
      if (-not $SinNavegador) { Start-Process "http://127.0.0.1:$Puerto/" }
      exit 0
    }
  } catch {}
  Stop-ConError "El puerto $Puerto está ocupado por otro programa. Probá con -Puerto 9090."
}

# ---------- front ----------
$dist = Join-Path $front "dist\index.html"
$necesitaFront = $Recompilar -or -not (Test-Path $dist)
if (-not $necesitaFront) {
  $necesitaFront = (Get-UltimoCambio (Join-Path $front "src") "*.*") -gt (Get-Item $dist).LastWriteTime
}
if ($necesitaFront -or $Desarrollo) {
  if (-not (Test-Comando "npm")) {
    if (Test-Path $dist) { Write-Host "  (no está npm: se usa la interfaz ya compilada)" -ForegroundColor Yellow; $necesitaFront = $false }
    else { Stop-ConError "No se encontró Node/npm para compilar la interfaz web. Instalalo desde https://nodejs.org (versión 24 o superior)." }
  } elseif (-not (Test-Path (Join-Path $front "node_modules"))) {
    Write-Paso "Instalando dependencias de la interfaz (solo la primera vez)…"
    Push-Location $front; try { npm ci --no-audit --no-fund; if ($LASTEXITCODE -ne 0) { Stop-ConError "npm ci falló" } } finally { Pop-Location }
  }
}
if ($necesitaFront -and -not $Desarrollo) {
  Write-Paso "Compilando la interfaz web…"
  Push-Location $front; try { npm run build; if ($LASTEXITCODE -ne 0) { Stop-ConError "La compilación de la interfaz falló" } } finally { Pop-Location }
}

# ---------- back ----------
$necesitaBack = $Recompilar -or -not (Test-Path $exe)
if (-not $necesitaBack) {
  $necesitaBack = (Get-UltimoCambio $back "*.go") -gt (Get-Item $exe).LastWriteTime
}
if ($necesitaBack) {
  Write-Paso "Compilando el backend…"
  New-Item -ItemType Directory -Force $bin | Out-Null
  Push-Location $back
  try {
    go build -o $exe ./cmd/ntl
    if ($LASTEXITCODE -ne 0) { Stop-ConError "La compilación del backend falló (¿hay otro ntl.exe abierto? cerralo y probá de nuevo)." }
  } finally { Pop-Location }
}

# ---------- raíz de trabajo ----------
if ($Demo) { $Raiz = Join-Path $repo "pruebas-demo" }
elseif ($Raiz -eq "") { if ($env:NTL_RAIZ) { $Raiz = $env:NTL_RAIZ } else { $Raiz = Join-Path $repo "pruebas" } }
$Raiz = [System.IO.Path]::GetFullPath($Raiz)
$env:NTL_RAIZ = $Raiz
if ($Demo -and -not (Test-Path (Join-Path $Raiz "programas"))) {
  Write-Paso "Cargando la biblioteca de ejemplo en $Raiz…"
  & $exe biblioteca (Join-Path $repo "ejemplos\biblioteca")
  if ($LASTEXITCODE -ne 0) { Stop-ConError "No se pudo cargar la biblioteca de ejemplo" }
}

# ---------- arrancar ----------
$env:PORT = "$Puerto"
$env:NTL_PUERTO = "$Puerto"
$env:STATIC_DIR = Join-Path $front "dist"
Write-Paso "Levantando natural-testlab (raíz $Raiz)…"
$server = Start-Process -FilePath $exe -ArgumentList "servir" -NoNewWindow -PassThru
$vite = $null
try {
  $listo = $false
  for ($i = 0; $i -lt 60; $i++) {
    if ($server.HasExited) { Stop-ConError "El servidor terminó al arrancar (mirá el mensaje de arriba)." }
    try {
      $r = Invoke-WebRequest -UseBasicParsing -TimeoutSec 2 "http://127.0.0.1:$Puerto/healthz"
      if ($r.Content -eq "ok") { $listo = $true; break }
    } catch {}
    Start-Sleep -Milliseconds 500
  }
  if (-not $listo) { Stop-ConError "El servidor no respondió en el puerto $Puerto." }

  $url = "http://127.0.0.1:$Puerto/"
  if ($Desarrollo) {
    Write-Paso "Levantando Vite (recarga en caliente)…"
    $vite = Start-Process -FilePath "cmd.exe" -ArgumentList "/c", "npm run dev" -WorkingDirectory $front -NoNewWindow -PassThru
    $url = "http://localhost:5173/"
    Start-Sleep -Seconds 2
  }
  Write-Host ""
  Write-Host "  natural-testlab listo: $url" -ForegroundColor Green
  Write-Host "  Raíz de trabajo:       $Raiz"
  Write-Host "  Ctrl+C para detenerlo."
  Write-Host ""
  if (-not $SinNavegador) { Start-Process $url }
  Wait-Process -Id $server.Id
} finally {
  if ($vite -and -not $vite.HasExited) { & taskkill /PID $vite.Id /T /F | Out-Null }
  if ($server -and -not $server.HasExited) { Stop-Process -Id $server.Id -Force }
}
