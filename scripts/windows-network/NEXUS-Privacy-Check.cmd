@echo off
setlocal
title NEXUS Privacy Check 0.5.4
echo NEXUS Privacy Check for Windows. This is a read-only diagnostic pilot.
echo Run on the MAIN Windows desktop. VPN is never disconnected by NEXUS.
powershell.exe -NoProfile -ExecutionPolicy Bypass -File "%~dp0NEXUS-Privacy-Check.ps1"
echo.
echo Press any key to close the report window.
pause > nul
endlocal
