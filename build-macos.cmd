@echo off
powershell.exe -NoProfile -ExecutionPolicy Bypass -File "%~dp0scripts\trigger-macos-build.ps1" %*
pause
