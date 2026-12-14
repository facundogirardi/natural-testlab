@echo off
rem Levanta natural-testlab (backend + web) y abre el navegador. Opciones: -Demo -Puerto 9090 -Raiz CARPETA -Desarrollo -Recompilar
powershell -NoProfile -ExecutionPolicy Bypass -File "%~dp0iniciar.ps1" %*
