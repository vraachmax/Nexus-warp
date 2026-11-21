@echo off
setlocal
title NEXUS Windows Sandbox Pilot
echo NEXUS Windows Pro Sandbox pilot (offline, mock agent only).
echo This launcher does NOT change your VPN or enable Windows features.
powershell.exe -NoProfile -ExecutionPolicy Bypass -File "%~dp0Start-NexusSandbox.ps1"
if errorlevel 1 (
    echo.
    echo Could not open Sandbox. Enable Windows Sandbox via optionalfeatures.exe,
    echo verify virtualization is enabled, and retry. Details above.
    pause
)
endlocal
