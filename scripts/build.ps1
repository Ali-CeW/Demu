<#
.SYNOPSIS
Builds dist\DiskSentinel-GUI.exe.

.DESCRIPTION
The program contains a small part of QEMU, which is not stored in the repository.
If cmd\app\assets\qemu.zip is missing, this script downloads the QEMU for Windows
installer, checks its SHA-512, unpacks it with 7-Zip (nothing is installed) and
packs the needed files with tools\pack. No administrator rights are needed.

.EXAMPLE
scripts\build.ps1
.EXAMPLE
scripts\build.ps1 -QemuDir 'C:\Program Files\qemu'
#>
param(
    [string]$Version = '',       # shown in the program, for example 3.0.0
    [string]$QemuDir = '',       # use this unpacked or installed QEMU
    [string]$QemuInstaller = '', # use this downloaded installer
    [switch]$PlaceholderQemu,    # empty QEMU package: compiles, but cannot install Linux
    [switch]$AssetsOnly          # stop before compiling the program
)
$ErrorActionPreference = 'Stop'; $ProgressPreference = 'SilentlyContinue'

# To update QEMU, change both values; the site publishes the SHA-512 next to the installer.
$qemuName = 'qemu-w64-setup-20261218.exe'
$qemuHash = 'ce9e978ccf715a9cb987c7097ce7e99eb60567af771672eb215895943e89e3e0fa86dafa21394cd4dcfcb9b3f796515c43daa3dd1bef8983917bcc0466a6d2c8'
$qemuSite = 'https://qemu.weilnetz.de/w64'

if ($QemuDir) { $QemuDir = (Resolve-Path -LiteralPath $QemuDir).ProviderPath }
if ($QemuInstaller) { $QemuInstaller = (Resolve-Path -LiteralPath $QemuInstaller).ProviderPath }
$root = Split-Path $PSScriptRoot -Parent
$asset = Join-Path $root 'cmd\app\assets\qemu.zip'

function Invoke-Tool([string]$Exe, [string[]]$Arguments) {
    & $Exe @Arguments
    if ($LASTEXITCODE -ne 0) { throw "$Exe failed with exit code $LASTEXITCODE" }
}

function Get-QemuDir([string]$Temp) {
    $file = $QemuInstaller
    if (-not $file) {
        $file = Join-Path $Temp $qemuName
        [Net.ServicePointManager]::SecurityProtocol = [Net.ServicePointManager]::SecurityProtocol -bor [Net.SecurityProtocolType]::Tls12
        # Older builds move to a folder named after the year.
        $year = $qemuName -replace '^\D*64-setup-(\d{4}).*$', '$1'
        foreach ($url in "$qemuSite/$qemuName", "$qemuSite/$year/$qemuName") {
            try { Write-Host "Downloading $url"; Invoke-WebRequest -UseBasicParsing -Uri $url -OutFile $file; break }
            catch { Write-Warning $_.Exception.Message }
        }
        if (-not (Test-Path -LiteralPath $file)) { throw 'cannot download QEMU' }
    }
    if ((Get-FileHash -LiteralPath $file -Algorithm SHA512).Hash -ne $qemuHash) { throw "$file has the wrong SHA-512" }
    $zip = @((Get-Command 7z -ErrorAction SilentlyContinue).Source, "$env:ProgramFiles\7-Zip\7z.exe") | Where-Object { $_ -and (Test-Path -LiteralPath $_) } | Select-Object -First 1
    if (-not $zip) { throw '7-Zip is needed to unpack QEMU (https://www.7-zip.org), or pass -QemuDir' }
    $dir = Join-Path $Temp 'qemu'
    Invoke-Tool $zip @('x', '-y', '-bso0', "-o$dir", $file) | Out-Host
    $dir
}

if (-not (Get-Command go -ErrorAction SilentlyContinue)) { throw 'Go is needed: https://go.dev/dl' }
$old = @{}
foreach ($v in @{ GOOS = 'windows'; GOARCH = 'amd64'; CGO_ENABLED = '0' }.GetEnumerator()) {
    $old[$v.Key] = [Environment]::GetEnvironmentVariable($v.Key)
    [Environment]::SetEnvironmentVariable($v.Key, $v.Value)
}
$temp = Join-Path ([IO.Path]::GetTempPath()) ('olfe-build-' + [Guid]::NewGuid().ToString('N'))
$null = New-Item -ItemType Directory -Path $temp
Push-Location $root
try {
    $null = New-Item -ItemType Directory -Force -Path (Split-Path $asset), (Join-Path $root 'dist')
    if ($PlaceholderQemu) {
        if (-not (Test-Path -LiteralPath $asset)) {
            Write-Warning 'Using an empty QEMU package: this build cannot install Linux or Proxmox.'
            [IO.File]::WriteAllBytes($asset, [byte[]](0x50, 0x4B, 5, 6) + (New-Object byte[] 18)) # an empty zip
        }
    }
    elseif ($QemuDir -or $QemuInstaller -or -not (Test-Path -LiteralPath $asset) -or (Get-Item -LiteralPath $asset).Length -lt 1MB) {
        $dir = if ($QemuDir) { $QemuDir } else { Get-QemuDir $temp }
        Invoke-Tool go @('run', './tools/pack', $dir, $asset)
    }

    $winres = @('run', 'github.com/tc-hib/go-winres@v0.3.3', 'make', '--in', 'res/winres.json', '--arch', 'amd64', '--out', 'cmd/app/rsrc')
    if ($Version) { $n = ($Version -replace '[^\d.].*$') + '.0'; $winres += '--product-version', $n, '--file-version', $n }
    Invoke-Tool go $winres

    # The program shows these texts.
    $texts = 'LICENSE', 'THIRD_PARTY_NOTICES.md', 'docs\licenses\GPL-2.0.txt', 'docs\licenses\LGPL-2.1.txt' | ForEach-Object { [IO.File]::ReadAllText((Join-Path $root $_)) }
    [IO.File]::WriteAllText((Join-Path $root 'cmd\app\web\licences.txt'), ($texts -join "`n`n"))
    if ($AssetsOnly) { return }

    $flags = '-s -w -H windowsgui'
    if ($Version) { $flags += " -X main.version=$Version" }
    $exe = 'dist/DiskSentinel-GUI.exe'
    Invoke-Tool go @('build', '-trimpath', '-ldflags', $flags, '-o', $exe, './cmd/app')
    $hash = (Get-FileHash -LiteralPath $exe -Algorithm SHA256).Hash.ToLower()
    [IO.File]::WriteAllText((Join-Path $root 'dist\SHA256SUMS'), "$hash *DiskSentinel-GUI.exe`n")
    Write-Host "$exe  SHA-256 $hash"
}
finally {
    Pop-Location
    foreach ($k in $old.Keys) { [Environment]::SetEnvironmentVariable($k, $old[$k]) }
    Remove-Item -LiteralPath $temp -Recurse -Force -ErrorAction SilentlyContinue
}
