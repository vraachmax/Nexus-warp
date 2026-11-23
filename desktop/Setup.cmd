@echo off
powershell.exe -NoProfile -Command "Start-Process powershell.exe -Verb RunAs -Wait -ArgumentList '-NoExit -NoProfile -ExecutionPolicy Bypass -File %~dp0Setup.ps1'"
