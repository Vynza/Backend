$ErrorActionPreference = 'Stop'
if (!$env:JWT_SECRET) { throw 'Set JWT_SECRET in the server environment' }
if (!$env:VYNZA_BIND) { $env:VYNZA_BIND = '127.0.0.1' }
$env:VYNZA_WEB_DIR = Join-Path $PSScriptRoot 'web'
$data = Join-Path (Split-Path $PSScriptRoot) 'data'
if (!$env:DB_PATH) { $env:DB_PATH = Join-Path $data 'catalog.db' }
if (!$env:VYNZA_UPLOAD_DIR) { $env:VYNZA_UPLOAD_DIR = Join-Path $data 'uploads' }
Push-Location $PSScriptRoot
try {
    & (Join-Path $PSScriptRoot 'vynza.exe')
    if ($LASTEXITCODE -ne 0) { throw 'VYNZA server exited with an error' }
} finally {
    Pop-Location
}
