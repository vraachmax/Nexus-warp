@echo off
setlocal
title NEXUS Windows VPN Pilot
echo NEXUS Windows VPN diagnostics. Read-only unless you opt in to an external IP check.
echo Run on the MAIN Windows desktop, not inside Windows Sandbox.
powershell.exe -NoProfile -ExecutionPolicy Bypass -File "%~dp0NEXUS-VPN-Check.ps1"
if errorlevel 1 (
 echo.
 echo Pilot reported an error. No VPN or firewall settings were changed.
)
echo.
pause
endlocal
