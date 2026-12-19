$ErrorActionPreference = 'Stop'
$web = Join-Path (Split-Path $PSScriptRoot) 'WebApp'
$release = Join-Path $PSScriptRoot ('releases/' + (Get-Date -Format 'yyyyMMdd-HHmmss'))
New-Item -ItemType Directory -Path $release | Out-Null
$previousApi = $env:VITE_API_BASE
Push-Location $web
try {
    $env:VITE_API_BASE = '/api/v1'
    npm.cmd run build
    if ($LASTEXITCODE -ne 0) { throw 'WebApp build failed' }
    Copy-Item -LiteralPath 'dist' -Destination (Join-Path $release 'web') -Recurse
    Set-Location $PSScriptRoot
    go build -buildvcs=false -trimpath -o (Join-Path $release 'vynza.exe') ./cmd/api
    if ($LASTEXITCODE -ne 0) { throw 'Backend build failed' }
    Copy-Item -LiteralPath 'serve.ps1' -Destination $release
    Write-Output $release
} finally {
    $env:VITE_API_BASE = $previousApi
    Pop-Location
}
