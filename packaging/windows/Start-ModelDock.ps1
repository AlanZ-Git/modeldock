# Foreground launcher only. No service, autostart, daemon or restart loop.
$ErrorActionPreference = 'Stop'
$Exe = Join-Path $PSScriptRoot 'modeldock.exe'
$Config = Join-Path $PSScriptRoot 'config\modeldock.yaml'
if (-not (Test-Path -LiteralPath $Exe -PathType Leaf)) { throw 'modeldock.exe is missing beside this launcher.' }
if (-not (Test-Path -LiteralPath $Config -PathType Leaf)) {
    throw 'Create config\modeldock.yaml from config\modeldock.example.yaml and configure private authentication, paths, ports and GPU selection first. No fallback config is used.'
}
$PreviousConfig = $env:LLAMACTL_CONFIG_PATH
$Code = 1
Push-Location -LiteralPath $PSScriptRoot
try {
    # Process-local environment only; never modify user/system configuration.
    $env:LLAMACTL_CONFIG_PATH = $Config
    Write-Host 'ModelDock foreground manager. Fixed config: config\modeldock.yaml'
    Write-Host 'Exit normally in the authenticated Web UI (or Ctrl+C), then relaunch to apply config changes. Do not close the console during owned work.'
    & $Exe
    $Code = $LASTEXITCODE
} finally {
    $env:LLAMACTL_CONFIG_PATH = $PreviousConfig
    Pop-Location
}
exit $Code
