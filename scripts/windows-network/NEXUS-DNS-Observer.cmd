@echo off
setlocal
title NEXUS DNS Wire Observer
echo NEXUS DNS diagnostics: HOST Windows with Sota VPN enabled.
powershell.exe -NoProfile -ExecutionPolicy Bypass -File "%~dp0NEXUS-DNS-Observer.ps1"
echo.
pause
endlocal
