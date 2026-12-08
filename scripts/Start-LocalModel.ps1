[CmdletBinding()]
param([string]$Model, [ValidateSet('cpu','cuda','mps')][string]$Device = 'cpu', [int]$Port = 8790)
$ErrorActionPreference = 'Stop'
$project = (Resolve-Path (Join-Path $PSScriptRoot '..')).Path
if (!$Model) { $Model = Join-Path $project '.tools/clip' }
if (!(Test-Path -LiteralPath (Join-Path $Model 'config.json'))) { throw '请用 -Model 指定本机 CLIP 或 SigLIP 权重目录。' }
$python = Join-Path $project '.tools/ai-env/Scripts/python.exe'
if (!(Test-Path -LiteralPath $python)) { $python = (Get-Command python -CommandType Application).Source }
& $python (Join-Path $project 'models/provider.py') --model $Model --device $Device --port $Port
exit $LASTEXITCODE
