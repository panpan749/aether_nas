[CmdletBinding()]
param([int]$Port = 8787, [switch]$NoBrowser)
$ErrorActionPreference = 'Stop'
$project = (Resolve-Path (Join-Path $PSScriptRoot '..')).Path
$binary = Join-Path $project 'dist/aether-nas.exe'
if (!(Test-Path -LiteralPath $binary) -or !(Test-Path -LiteralPath (Join-Path $project 'web/dist/index.html'))) {
    throw '请先在项目根目录运行 npm install 和 npm run build。'
}
$stateDir = Join-Path $project '.aether'
New-Item -Path $stateDir -ItemType Directory -Force | Out-Null
$listener = Get-NetTCPConnection -State Listen -LocalPort $Port -ErrorAction SilentlyContinue | Select-Object -First 1
if ($listener) {
    $running = Get-Process -Id $listener.OwningProcess
    if ($running.Path -ne $binary) { throw "端口 $Port 已被其他程序占用。" }
} else {
    & $binary -setup -home $stateDir
    if ($LASTEXITCODE -ne 0) { throw '账号初始化未完成。' }
    $server = Start-Process -FilePath $binary -WorkingDirectory $project -ArgumentList @('-listen',"127.0.0.1:$Port") -WindowStyle Hidden -PassThru -RedirectStandardOutput (Join-Path $stateDir 'server.log') -RedirectStandardError (Join-Path $stateDir 'server-error.log')
}
$url = "http://127.0.0.1:$Port"
$ready = $false
for ($attempt = 0; $attempt -lt 50; $attempt++) {
    try { $ready = (Invoke-WebRequest -UseBasicParsing -Uri $url -TimeoutSec 2).StatusCode -eq 200 } catch { $ready = $false }
    if ($ready) { break }
    if ($server -and $server.HasExited) { throw "服务启动失败。请查看 .aether/server-error.log。" }
    Start-Sleep -Milliseconds 200
}
if (!$ready) { throw '等待服务就绪超时。' }
if (!$NoBrowser) {
    Start-Process $url
}
Write-Output "Aether NAS  $url"
