@echo off
setlocal
powershell.exe -NoLogo -NoProfile -ExecutionPolicy Bypass -File "%~dp0Start-ModelDock.ps1"
set "MODELDOCK_EXIT=%ERRORLEVEL%"
if not "%MODELDOCK_EXIT%"=="0" pause
exit /b %MODELDOCK_EXIT%
