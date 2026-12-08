[CmdletBinding()]
param()
$ErrorActionPreference = 'Stop'
$project = (Resolve-Path (Join-Path $PSScriptRoot '..')).Path
$exe = Join-Path $project 'dist/aether-nas.exe'
$web = Join-Path $project 'web/dist'
if (!(Test-Path -LiteralPath $exe) -or !(Test-Path -LiteralPath (Join-Path $web 'index.html'))) { throw '请先运行 npm run build。' }
$portableTools = Join-Path $project '.tools/imagemagick'
$imageTools = Join-Path $project 'dist/imagemagick'
$imageFiles = @('magick.exe', 'policy.xml', 'LICENSE.txt', 'NOTICE.txt')
if (Test-Path -LiteralPath (Join-Path $portableTools 'magick.exe')) {
    New-Item -Path $imageTools -ItemType Directory -Force | Out-Null
    foreach ($name in $imageFiles) {
        Copy-Item -LiteralPath (Join-Path $portableTools $name) -Destination (Join-Path $imageTools $name) -Force
    }
}
Add-Type -AssemblyName System.IO.Compression
Add-Type -AssemblyName System.IO.Compression.FileSystem
$target = Join-Path $project 'dist/Aether-NAS-Windows-x64.zip'
$temp = Join-Path $project ('dist/package-' + [Guid]::NewGuid().ToString('N') + '.zip')
$archive = [IO.Compression.ZipFile]::Open($temp, [IO.Compression.ZipArchiveMode]::Create)
function Add-PackageFile([string]$Source, [string]$Name) {
    [IO.Compression.ZipFileExtensions]::CreateEntryFromFile($archive, $Source, $Name, [IO.Compression.CompressionLevel]::Optimal) | Out-Null
}
try {
    Add-PackageFile $exe 'dist/aether-nas.exe'
    Add-PackageFile (Join-Path $PSScriptRoot 'Open-Aether.ps1') 'scripts/Open-Aether.ps1'
    Add-PackageFile (Join-Path $project 'docs/windows.txt') '打开说明.txt'
    if (Test-Path -LiteralPath (Join-Path $imageTools 'magick.exe')) {
        foreach ($name in $imageFiles) {
            Add-PackageFile (Join-Path $imageTools $name) ('dist/imagemagick/' + $name)
        }
    }
    Get-ChildItem -LiteralPath $web -Recurse -File | ForEach-Object {
        $relative = $_.FullName.Substring($web.Length + 1).Replace('\','/')
        Add-PackageFile $_.FullName ('web/dist/' + $relative)
    }
} finally { $archive.Dispose() }
Move-Item -LiteralPath $temp -Destination $target -Force
Write-Output $target
