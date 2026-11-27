# Read-only, PowerShell 5.1; never installs components or changes execution policy.
$ErrorActionPreference = 'Stop'
if (-not [Environment]::Is64BitProcess) { throw 'Use 64-bit PowerShell' }
$os = Get-CimInstance Win32_OperatingSystem
if ([int]$os.BuildNumber -lt 19045) { throw 'This package targets Windows 10 22H2 x64 or an explicitly validated host' }
$names = @('msvcp140.dll','vcruntime140.dll','vcruntime140_1.dll','ucrtbase.dll')
foreach ($name in $names) {
    $path = Join-Path $env:SystemRoot ('System32\' + $name)
    if (-not (Test-Path -LiteralPath $path)) {
        throw ('Missing ' + $name + '; use Microsoft official x64 VC runtime: https://aka.ms/vs/17/release/vc_redist.x64.exe (manual authorized installation only)')
    }
    $file = Get-Item -LiteralPath $path
    [ordered]@{name=$name;version=$file.VersionInfo.FileVersion;source='Windows/System32';sha256=(Get-FileHash -Algorithm SHA256 -LiteralPath $path).Hash} | ConvertTo-Json -Compress
}
& (Join-Path $PSScriptRoot 'portable.exe') verify
if ($LASTEXITCODE -ne 0) { throw 'Package verification failed' }
& (Join-Path $PSScriptRoot 'engines\llama-b11717-cuda-13.4\llama-server.exe') --version
if ($LASTEXITCODE -ne 0) { throw 'Engine startup failed; inspect required VC runtime and driver' }
Write-Output 'Prerequisite probe passed; model loading/inference not tested.'
