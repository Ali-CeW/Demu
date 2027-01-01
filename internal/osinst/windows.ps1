# Olfe Disk Sentinel: applies a Windows image to a disk. The parameters come from a JSON file.
# Output lines: "A <phase>", "P <percent>", "I <log>", "U <warning>", "J <json>", "E <error>"; exit code 1 on error.
# windows.go reads these prefixes.
param([Parameter(Mandatory)][string]$Config)
$ErrorActionPreference = 'Stop'; $ProgressPreference = 'SilentlyContinue'
[Console]::OutputEncoding = New-Object Text.UTF8Encoding $false
$c = Get-Content -LiteralPath $Config -Raw -Encoding UTF8 | ConvertFrom-Json
function Phase($t) { [Console]::Out.WriteLine("A $t") }
function Info($t) { [Console]::Out.WriteLine("I $t") }
function Native([string]$exe, [string[]]$a) {
    # Windows PowerShell 5.1 turns native stderr into exceptions; only look at the exit code.
    $old = $ErrorActionPreference; $ErrorActionPreference = 'Continue'
    try { $o = & $exe @a 2>&1 | ForEach-Object { "$_" } } finally { $ErrorActionPreference = $old }
    if ($LASTEXITCODE -ne 0) { throw "$(Split-Path $exe -Leaf) $($a[0]) error $LASTEXITCODE`: $(($o | Where-Object { $_.Trim() } | Select-Object -Last 3) -join ' ')" }
    $o
}
function Quiet([string]$exe, [string[]]$a) { try { $null = Native $exe $a } catch { } } # a missing key is not an error
$sys = "$env:SystemRoot\System32"; $mounted = $false; $hives = @(); $letters = @()
try {
    if ($c.mode -eq 'list') {
        $was = (Get-DiskImage -ImagePath $c.iso).Attached
        if (-not $was) { $null = Mount-DiskImage -ImagePath $c.iso -Access ReadOnly -NoDriveLetter:$false; $mounted = $true }
    }
    else {
        Phase 'Opening the Windows ISO'
        $was = (Get-DiskImage -ImagePath $c.iso).Attached
        if (-not $was) { $null = Mount-DiskImage -ImagePath $c.iso -Access ReadOnly; $mounted = $true }
    }
    $src = $null
    foreach ($i in 1..40) { $src = (Get-DiskImage -ImagePath $c.iso | Get-Volume).DriveLetter; if ($src) { break }; Start-Sleep -Milliseconds 250 }
    if (-not $src) { throw 'cannot mount the ISO' }
    $wim = @("$($src):\sources\install.wim", "$($src):\sources\install.esd") | Where-Object { Test-Path -LiteralPath $_ } | Select-Object -First 1
    if (-not $wim) { throw 'the ISO has no Windows installation image (install.wim or install.esd)' }

    if ($c.mode -eq 'list') {
        $l = @(Get-WindowsImage -ImagePath $wim | ForEach-Object {
            $d = Get-WindowsImage -ImagePath $wim -Index $_.ImageIndex
            [pscustomobject]@{ index = [int]$_.ImageIndex; name = [string]$_.ImageName; size = [long]$_.ImageSize; build = [int]$d.Build; arch = [int]$d.Architecture; server = ($d.InstallationType -like 'Server*'); core = ($d.InstallationType -eq 'Server Core'); edition = [string]$d.EditionId; lang = [string](@($d.Languages)[0] -replace ' .*', '') } })
        [Console]::Out.WriteLine('J ' + (ConvertTo-Json -Compress -InputObject $l))
        return
    }

    $n = [int]$c.disk; $size = (Get-Disk -Number $n).Size
    if ($size -ne [long]$c.size) { throw 'the disk has changed' }
    Phase 'Partitioning the disk'
    if ((Get-Disk -Number $n).PartitionStyle -ne 'RAW') { Clear-Disk -Number $n -RemoveData -RemoveOEM -Confirm:$false }
    if ($c.bios) {
        Initialize-Disk -Number $n -PartitionStyle MBR
        $boot = New-Partition -DiskNumber $n -Size 500MB -IsActive -AssignDriveLetter
        $null = $boot | Format-Volume -FileSystem NTFS -NewFileSystemLabel 'System' -Confirm:$false
    } else {
        Initialize-Disk -Number $n -PartitionStyle GPT
        Get-Partition -DiskNumber $n -ErrorAction SilentlyContinue | Remove-Partition -Confirm:$false
        $boot = New-Partition -DiskNumber $n -Size 300MB -GptType '{ebd0a0a2-b9e5-4433-87c0-68b6b72699c7}' -AssignDriveLetter
        $null = $boot | Format-Volume -FileSystem FAT32 -NewFileSystemLabel 'EFI' -Confirm:$false
        $null = New-Partition -DiskNumber $n -Size 16MB -GptType '{e3c9e316-0b5c-4db8-817d-f92df00215ae}'
    }
    $win = New-Partition -DiskNumber $n -UseMaximumSize -AssignDriveLetter
    $null = $win | Format-Volume -FileSystem NTFS -NewFileSystemLabel 'Windows' -Confirm:$false
    $S = (Get-Partition -DiskNumber $n | Where-Object Offset -eq $boot.Offset).DriveLetter
    $W = (Get-Partition -DiskNumber $n | Where-Object Offset -eq $win.Offset).DriveLetter
    if (-not $S -or -not $W) { throw 'cannot assign a drive letter' }
    $letters = @(@($boot.Offset, $S), @($win.Offset, $W))

    Phase 'Copying Windows to the disk'
    $p = New-Object Diagnostics.ProcessStartInfo "$sys\Dism.exe", "/English /Apply-Image /ImageFile:`"$wim`" /Index:$([int]$c.edition) /ApplyDir:$($W):\ /ScratchDir:`"$($c.scratch)`" /LogPath:`"$($c.scratch)\dism.log`""
    $p.UseShellExecute = $false; $p.RedirectStandardOutput = $true; $p.CreateNoWindow = $true
    $d = [Diagnostics.Process]::Start($p); $sb = New-Object Text.StringBuilder; $last = ''
    while (($ch = $d.StandardOutput.Read()) -ge 0) {
        if ($ch -in 10, 13) {
            $l = $sb.ToString(); $null = $sb.Clear()
            if ($l -match '([\d.]+)%') { if ($Matches[1] -ne $last) { $last = $Matches[1]; [Console]::Out.WriteLine("P $last") } } elseif ($l.Trim()) { Info $l.Trim() }
        } else { $null = $sb.Append([char]$ch) }
    }
    $d.WaitForExit(); if ($d.ExitCode -ne 0) { throw "cannot copy Windows to the disk (DISM error $($d.ExitCode)); the ISO or the disk may be damaged" }
    [Console]::Out.WriteLine('P -1')

    if ($c.debloat) {
        Phase 'Removing unneeded apps'
        $keep = 'DesktopAppInstaller|WindowsStore|StorePurchaseApp|VCLibs|NET\.Native|UI\.Xaml|WindowsAppRuntime|WindowsNotepad|WindowsCalculator|Paint|ScreenSketch|Windows\.Photos|WindowsTerminal|SecHealthUI|HEIFImageExtension|HEVCVideoExtension|VP9VideoExtensions|WebMediaExtensions|WebpImageExtension|RawImageExtension|AV1VideoExtension|AVCEncoder|MPEG2VideoExtension|WindowsCamera|WindowsSoundRecorder|ZuneMusic|WindowsAlarms|LanguageExperiencePack|ApplicationCompatibilityEnhancements|CrossDevice|WebExperience'
        # WebExperience: Windows 11 widgets are turned off by policy, removing the package can break the shell.
        # The DISM PowerShell commands fail with "invalid parameter" on some computers, so dism.exe is used.
        $da = @('/English', "/Image:$($W):\", "/ScratchDir:$($c.scratch)", "/LogPath:$($c.scratch)\dism.log"); $fail = 0
        try {
            $apps = @(); $dn = ''
            foreach ($l in (Native "$sys\Dism.exe" ($da + '/Get-ProvisionedAppxPackages'))) {
                if ($l -match '^DisplayName : (.+)$') { $dn = $Matches[1].Trim() }
                elseif ($l -match '^PackageName : (.+)$') { $apps += [pscustomobject]@{ n = $dn; p = $Matches[1].Trim() } }
            }
            Info "Built-in apps: $($apps.Count)"
            $drop = @($apps | Where-Object { $_.n -notmatch $keep }); $i = 0
            foreach ($a in $drop) {
                try { $null = Native "$sys\Dism.exe" ($da + '/Remove-ProvisionedAppxPackage' + "/PackageName:$($a.p)"); Info "Removed: $($a.n)" }
                catch { $fail++; Info "Could not remove: $($a.n) ($($_.Exception.Message))" }
                $i++; [Console]::Out.WriteLine('P ' + (100 * $i / $drop.Count).ToString('0.0', [Globalization.CultureInfo]::InvariantCulture))
            }
        } catch { $fail++; Info "Could not read the app list: $($_.Exception.Message)" }
        if ($fail) {
            [Console]::Out.WriteLine('U Some built-in apps could not be removed, Windows works anyway.')
            Get-Content "$($c.scratch)\dism.log" -ErrorAction SilentlyContinue | Where-Object { $_ -match ', Error' } | Select-Object -Last 15 | ForEach-Object { Info $_ }
        }
        [Console]::Out.WriteLine('P -1')
    }

    Phase 'Writing settings'
    $k = 'OLFE_SW'; $null = Native "$sys\reg.exe" @('load', "HKLM\$k", "$($W):\Windows\System32\config\SOFTWARE"); $hives += $k
    $k2 = 'OLFE_SY'; $null = Native "$sys\reg.exe" @('load', "HKLM\$k2", "$($W):\Windows\System32\config\SYSTEM"); $hives += $k2
    $k3 = 'OLFE_DU'; $null = Native "$sys\reg.exe" @('load', "HKLM\$k3", "$($W):\Users\Default\NTUSER.DAT"); $hives += $k3
    # Some keys belong to TrustedInstaller; a setting that cannot be written is logged and does not stop the installation.
    function Dw($key, $name, $v) {
        try { $null = Native "$sys\reg.exe" @('add', "HKLM\$key", '/v', $name, '/t', 'REG_DWORD', '/d', "$v", '/f') }
        catch { Info "Setting skipped: $($key -replace '^[^\\]+\\', '')\$name" }
    }
    # The disk moves to another computer, so automatic encryption is off.
    Dw "$k2\ControlSet001\Control\BitLocker" 'PreventDeviceEncryption' 1
    # Older Windows versions do not know every time zone, and Setup stops at an unknown one.
    $ua = $c.unattend
    try { $null = Native "$sys\reg.exe" @('query', "HKLM\$k\Microsoft\Windows NT\CurrentVersion\Time Zones\$($c.timezone)") }
    catch { $ua = $ua.Replace("<TimeZone>$($c.timezone)</TimeZone>", '<TimeZone>UTC</TimeZone>'); [Console]::Out.WriteLine('U This Windows version does not know the chosen time zone, so it was set to UTC.') }
    if ($c.debloat) {
        Dw "$k\Policies\Microsoft\Windows\CloudContent" 'DisableWindowsConsumerFeatures' 1
        Dw "$k\Policies\Microsoft\Windows\CloudContent" 'DisableConsumerAccountStateContent' 1
        Dw "$k\Policies\Microsoft\Windows\DataCollection" 'AllowTelemetry' 1
        Dw "$k\Policies\Microsoft\Dsh" 'AllowNewsAndInterests' 0
        Dw "$k\Policies\Microsoft\Windows\Windows Feeds" 'EnableFeeds' 0
        Dw "$k\Policies\Microsoft\Windows\WindowsCopilot" 'TurnOffWindowsCopilot' 1
        Dw "$k\Policies\Microsoft\Windows\WindowsAI" 'DisableAIDataAnalysis' 1
        Dw "$k\Policies\Microsoft\Windows\OneDrive" 'DisableFileSyncNGSC' 1
        Dw "$k\Policies\Microsoft\Windows\Windows Search" 'AllowCortana' 0
        Dw "$k\Microsoft\Windows\CurrentVersion\Communications" 'ConfigureChatAutoInstall' 0
        foreach ($u in 'OutlookUpdate', 'DevHomeUpdate') { Quiet "$sys\reg.exe" @('delete', "HKLM\$k\Microsoft\WindowsUpdate\Orchestrator\UScheduler_Oobe\$u", '/f') }
        $cdm = "$k3\Software\Microsoft\Windows\CurrentVersion\ContentDeliveryManager"
        foreach ($v in 'ContentDeliveryAllowed', 'FeatureManagementEnabled', 'OemPreInstalledAppsEnabled', 'PreInstalledAppsEnabled', 'PreInstalledAppsEverEnabled', 'SilentInstalledAppsEnabled', 'SoftLandingEnabled', 'SubscribedContentEnabled', 'SystemPaneSuggestionsEnabled') { Dw $cdm $v 0 }
        Dw "$k3\Software\Microsoft\Windows\CurrentVersion\AdvertisingInfo" 'Enabled' 0
        Dw "$k3\Software\Policies\Microsoft\Windows\Explorer" 'DisableSearchBoxSuggestions' 1
        Quiet "$sys\reg.exe" @('delete', "HKLM\$k3\Software\Microsoft\Windows\CurrentVersion\Run", '/v', 'OneDriveSetup', '/f')
    }
    [GC]::Collect(); [GC]::WaitForPendingFinalizers()
    foreach ($h in @($hives)) { foreach ($i in 1..20) { try { $null = Native "$sys\reg.exe" @('unload', "HKLM\$h"); $hives = @($hives | Where-Object { $_ -ne $h }); break } catch { if ($i -eq 20) { throw }; Start-Sleep -Milliseconds 500 } } }

    $utf8 = New-Object Text.UTF8Encoding $true
    $pan = "$($W):\Windows\Panther"; $null = New-Item -ItemType Directory -Force $pan
    [IO.File]::WriteAllText("$pan\unattend.xml", $ua, (New-Object Text.UTF8Encoding $false))
    # Only administrators may read the password in the answer file.
    $null = Native "$sys\icacls.exe" @("$pan\unattend.xml", '/inheritance:r', '/grant', '*S-1-5-18:F', '*S-1-5-32-544:F')
    $scr = "$($W):\Windows\Setup\Scripts"; $null = New-Item -ItemType Directory -Force $scr
    [IO.File]::WriteAllText("$scr\olfe-first.ps1", $c.first, $utf8)
    [IO.File]::WriteAllText("$scr\SetupComplete.cmd", "@echo off`r`npowershell.exe -NoProfile -ExecutionPolicy Bypass -File %WINDIR%\Setup\Scripts\olfe-first.ps1`r`n", [Text.Encoding]::ASCII)

    Phase 'Preparing startup'
    $fw = if ($c.bios) { 'BIOS' } else { 'UEFI' }
    $bb = "$($W):\Windows\System32\bcdboot.exe"; if (-not (Test-Path $bb)) { $bb = "$sys\bcdboot.exe" }
    try { $null = Native $bb @("$($W):\Windows", '/s', "$($S):", '/f', $fw) } catch { $null = Native "$sys\bcdboot.exe" @("$($W):\Windows", '/s', "$($S):", '/f', $fw) }
    if ($c.bios) { $null = Native "$sys\bootsect.exe" @('/nt60', "$($S):", '/mbr', '/force') }
    else {
        $b = "$($S):\EFI\Boot\bootx64.efi"
        if (-not (Test-Path $b)) { $null = New-Item -ItemType Directory -Force "$($S):\EFI\Boot"; Copy-Item "$($S):\EFI\Microsoft\Boot\bootmgfw.efi" $b }
        if (-not (Test-Path "$($S):\EFI\Microsoft\Boot\BCD")) { throw 'the boot record was not created' }
    }
    foreach ($f in 'Windows\System32\ntoskrnl.exe', 'Windows\System32\config\SYSTEM', 'Windows\Panther\unattend.xml') { if (-not (Test-Path "$($W):\$f")) { throw "$f is missing" } }
    Write-VolumeCache -DriveLetter $W; Write-VolumeCache -DriveLetter $S
    foreach ($x in $letters) { Get-Partition -DiskNumber $n | Where-Object Offset -eq $x[0] | Remove-PartitionAccessPath -AccessPath "$($x[1]):\" }
    $letters = @()
    if (-not $c.bios) { Get-Partition -DiskNumber $n | Where-Object Offset -eq $boot.Offset | Set-Partition -GptType '{c12a7328-f81f-11d2-ba4b-00a0c93ec93b}' }
    Phase 'Finished'
}
catch { [Console]::Out.WriteLine("E $($_.Exception.Message)"); $script:bad = $true }
finally {
    [GC]::Collect()
    foreach ($h in $hives) { Quiet "$sys\reg.exe" @('unload', "HKLM\$h") }
    if ($mounted) { $null = Dismount-DiskImage -ImagePath $c.iso -ErrorAction SilentlyContinue }
}
if ($script:bad) { exit 1 }
