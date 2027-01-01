# Demu: applies a Windows image to a disk. The parameters come from a JSON file.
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
# Runs dism.exe and passes its progress on.
function Dism-Run([string]$a) {
    $p = New-Object Diagnostics.ProcessStartInfo "$sys\Dism.exe", "/English $a /LogPath:`"$($c.scratch)\dism.log`""
    $p.UseShellExecute = $false; $p.RedirectStandardOutput = $true; $p.CreateNoWindow = $true
    $d = [Diagnostics.Process]::Start($p); $sb = New-Object Text.StringBuilder; $last = ''
    while (($ch = $d.StandardOutput.Read()) -ge 0) {
        if ($ch -in 10, 13) {
            $l = $sb.ToString(); $null = $sb.Clear()
            if ($l -match '([\d.]+)%') { if ($Matches[1] -ne $last) { $last = $Matches[1]; [Console]::Out.WriteLine("P $last") } } elseif ($l.Trim()) { Info $l.Trim() }
        } else { $null = $sb.Append([char]$ch) }
    }
    $d.WaitForExit(); [Console]::Out.WriteLine('P -1')
    if ($d.ExitCode -ne 0) { throw "DISM error $($d.ExitCode)" }
}

# The clean-up levels: 1 light, 2 standard, 3 aggressive, 4 max. Every level includes the ones before it.
# The DISM PowerShell commands fail with "invalid parameter" on some computers, so dism.exe is used.
function Dism-Image([string]$root, [string[]]$a) { Native "$sys\Dism.exe" (@('/English', "/Image:$root", "/ScratchDir:$($c.scratch)", "/LogPath:$($c.scratch)\dism.log") + $a) }
function Clear-Apps([string]$root, [int]$level) {
    Phase 'Removing unneeded apps'
    $runtime = 'VCLibs|NET\.Native|UI\.Xaml|WindowsAppRuntime|SecHealthUI|LanguageExperiencePack|ApplicationCompatibilityEnhancements'
    $basic = "$runtime|DesktopAppInstaller|WindowsStore|StorePurchaseApp|WindowsNotepad|WindowsCalculator|Microsoft\.Paint|ScreenSketch|Windows\.Photos|WindowsTerminal|HEIFImageExtension|HEVCVideoExtension|VP9VideoExtensions|WebMediaExtensions|WebpImageExtension|RawImageExtension|AV1VideoExtension|AVCEncoder|MPEG2VideoExtension"
    $keep = switch ($level) {
        1 { "^(?!.*(Bing|Solitaire|Clipchamp|Xbox|GamingApp|LinkedIn|SkypeApp|MSTeams|MicrosoftTeams|GetHelp|Getstarted|FeedbackHub|OfficeHub|MixedReality|3DViewer|Print3D|MSPaint|Copilot|MicrosoftFamily|DevHome|549981C3F5F10|Wallet|OneConnect|PowerAutomate))" }
        2 { "$basic|WindowsCamera|WindowsSoundRecorder|ZuneMusic|WindowsAlarms|CrossDevice|WebExperience" }
        3 { $basic }
        default { $runtime }
    }
    $fail = 0
    try {
        $apps = @(); $dn = ''
        $list = try { Dism-Image $root '/Get-ProvisionedAppxPackages' } catch { if ("$($_.Exception.Message)" -notmatch 'option is unknown') { throw } } # Windows Server Core has no apps
        foreach ($l in $list) {
            if ($l -match '^DisplayName : (.+)$') { $dn = $Matches[1].Trim() }
            elseif ($l -match '^PackageName : (.+)$') { $apps += [pscustomobject]@{ n = $dn; p = $Matches[1].Trim() } }
        }
        $drop = @($apps | Where-Object { $_.n -notmatch $keep }); $i = 0
        Info "Built-in apps: $($apps.Count), to remove: $($drop.Count)"
        foreach ($a in $drop) {
            try { $null = Dism-Image $root '/Remove-ProvisionedAppxPackage', "/PackageName:$($a.p)"; Info "Removed: $($a.n)" }
            catch {
                # 15610: a policy of this Windows version protects the app, for example the App Installer of Windows 10.
                if ("$($_.Exception.Message)" -match 'error 15610') { Info "Kept by Windows: $($a.n)" } else { $fail++; Info "Could not remove: $($a.n) ($($_.Exception.Message))" }
            }
            $i++; [Console]::Out.WriteLine('P ' + (100 * $i / $drop.Count).ToString('0.0', [Globalization.CultureInfo]::InvariantCulture))
        }
    } catch {
        if ($c.mode -eq 'iso') { throw "cannot read the apps of the image ($($_.Exception.Message))" } # no ISO file that is not what its name says
        $fail++; Info "Could not read the app list: $($_.Exception.Message)"
    }
    if ($fail) {
        [Console]::Out.WriteLine('U Some built-in apps could not be removed, Windows works anyway.')
        Get-Content "$($c.scratch)\dism.log" -ErrorAction SilentlyContinue | Where-Object { $_ -match ', Error' } | Select-Object -Last 15 | ForEach-Object { Info $_ }
    }
    [Console]::Out.WriteLine('P -1')
}
function Remove-Protected([string]$path) {
    if (-not (Test-Path -LiteralPath $path)) { return }
    try { Remove-Item -LiteralPath $path -Recurse -Force -ErrorAction Stop; Info "Removed: $(Split-Path $path -Leaf)"; return } catch { }
    # One file at a time, because the answer that takeown wants for folders depends on the language of Windows.
    foreach ($x in @(Get-Item -LiteralPath $path -Force) + @(Get-ChildItem -LiteralPath $path -Recurse -Force -ErrorAction SilentlyContinue)) {
        Quiet "$sys\takeown.exe" @('/F', $x.FullName, '/A')
        Quiet "$sys\icacls.exe" @($x.FullName, '/grant', '*S-1-5-32-544:F', '/Q')
    }
    try { Remove-Item -LiteralPath $path -Recurse -Force -ErrorAction Stop; Info "Removed: $(Split-Path $path -Leaf)" } catch { Info "Could not remove: $path ($($_.Exception.Message))" }
}
function Clear-Extras([string]$root, [int]$level) {
    Phase 'Removing extra parts of Windows'
    foreach ($d in 'System32', 'SysWOW64') { Remove-Protected (Join-Path $root "Windows\$d\OneDriveSetup.exe") }
    Get-ChildItem (Join-Path $root 'Users\Default\AppData\Roaming\Microsoft\Windows\Start Menu\Programs') -Filter 'OneDrive*.lnk' -ErrorAction SilentlyContinue | Remove-Item -Force
    # Optional parts that can be added again in the Windows settings. OpenSSH, network drivers and fonts stay.
    $drop = 'AzureArcSetup'
    if ($level -ge 3) { $drop += '|App\.StepsRecorder|Browser\.InternetExplorer|MathRecognizer|Microsoft\.Windows\.WordPad|Hello\.Face|Print\.Fax\.Scan|OneCoreUAP\.OneSync|App\.Support\.QuickAssist|XPS\.Viewer|Wallpapers\.Extended' }
    if ($level -ge 4) { $drop += '|Media\.WindowsMediaPlayer|PowerShell\.ISE|Language\.(Handwriting|Speech|TextToSpeech|OCR)|Microsoft\.Windows\.MSPaint|Microsoft\.Windows\.SnippingTool' }
    try {
        $id = ''; $l2 = @()
        foreach ($l in (Dism-Image $root '/Get-Capabilities')) { if ($l -match '^Capability Identity : (.+)$') { $id = $Matches[1].Trim() } elseif ($l -match '^State : Installed' -and $id -match $drop) { $l2 += $id } }
        $i = 0
        foreach ($x in $l2) {
            try { $null = Dism-Image $root '/Remove-Capability', "/CapabilityName:$x"; Info "Removed: $x" } catch { Info "Could not remove: $x ($($_.Exception.Message))" }
            $i++; [Console]::Out.WriteLine('P ' + (100 * $i / $l2.Count).ToString('0.0', [Globalization.CultureInfo]::InvariantCulture))
        }
    } catch { Info "Could not read the list of optional parts: $($_.Exception.Message)" }
    [Console]::Out.WriteLine('P -1')
    if ($level -lt 3) { return }
    # Old and unsafe (SMB 1, PowerShell 2) or only for special cases.
    $off = @('SMB1Protocol', 'MicrosoftWindowsPowerShellV2Root')
    if ($level -ge 4) { $off += 'WorkFolders-Client', 'Printing-XPSServices-Features', 'WindowsMediaPlayer', 'Internet-Explorer-Optional-amd64', 'FaxServicesClientPackage' }
    try {
        $on = @(Dism-Image $root '/Get-Features', '/Format:Table' | Where-Object { $_ -match '^(\S+)\s+\| Enabled' } | ForEach-Object { ($_ -split '\|')[0].Trim() })
        foreach ($x in $off) { if ($on -contains $x) { try { $null = Dism-Image $root '/Disable-Feature', "/FeatureName:$x"; Info "Turned off: $x" } catch { Info "Could not turn off: $x ($($_.Exception.Message))" } } }
    } catch { Info "Could not read the list of features: $($_.Exception.Message)" }
    if ($level -ge 4) {
        # WebView2 stays, because other programs show their windows with it, and so does its updater.
        foreach ($d in 'Edge', 'EdgeCore') { Remove-Protected (Join-Path $root "Program Files (x86)\Microsoft\$d") }
        foreach ($d in 'ProgramData\Microsoft\Windows\Start Menu\Programs\Microsoft Edge.lnk', 'Users\Public\Desktop\Microsoft Edge.lnk') { Remove-Protected (Join-Path $root $d) }
    }
    # Only the file manager is pinned to the taskbar; the start menu begins empty.
    $shell = Join-Path $root 'Users\Default\AppData\Local\Microsoft\Windows\Shell'; $null = New-Item -ItemType Directory -Force $shell
    [IO.File]::WriteAllText("$shell\LayoutModification.xml", '<?xml version="1.0" encoding="utf-8"?><LayoutModificationTemplate xmlns="http://schemas.microsoft.com/Start/2014/LayoutModification" xmlns:defaultlayout="http://schemas.microsoft.com/Start/2014/FullDefaultLayout" xmlns:start="http://schemas.microsoft.com/Start/2014/StartLayout" xmlns:taskbar="http://schemas.microsoft.com/Start/2014/TaskbarLayout" Version="1"><LayoutOptions StartTileGroupCellWidth="6" /><DefaultLayoutOverride><StartLayoutCollection><defaultlayout:StartLayout GroupCellWidth="6" /></StartLayoutCollection></DefaultLayoutOverride><CustomTaskbarLayoutCollection PinListPlacement="Replace"><defaultlayout:TaskbarLayout><taskbar:TaskbarPinList><taskbar:DesktopApp DesktopApplicationID="Microsoft.Windows.Explorer" /></taskbar:TaskbarPinList></defaultlayout:TaskbarLayout></CustomTaskbarLayoutCollection></LayoutModificationTemplate>', (New-Object Text.UTF8Encoding $false))
}

$k = "OLFE_SW_$PID"; $k2 = "OLFE_SY_$PID"; $k3 = "OLFE_DU_$PID" # several disks can be installed at the same time
function Open-Hives([string]$root) {
    foreach ($h in @($k, 'Windows\System32\config\SOFTWARE'), @($k2, 'Windows\System32\config\SYSTEM'), @($k3, 'Users\Default\NTUSER.DAT')) {
        $null = Native "$sys\reg.exe" @('load', "HKLM\$($h[0])", (Join-Path $root $h[1])); $script:hives += $h[0]
    }
}
function Close-Hives {
    [GC]::Collect(); [GC]::WaitForPendingFinalizers()
    foreach ($h in @($script:hives)) { foreach ($i in 1..20) { try { $null = Native "$sys\reg.exe" @('unload', "HKLM\$h"); $script:hives = @($script:hives | Where-Object { $_ -ne $h }); break } catch { if ($i -eq 20) { throw }; Start-Sleep -Milliseconds 500 } } }
}
# Some keys belong to TrustedInstaller; a setting that cannot be written is logged and does not stop the work.
function Dw($key, $name, $v, $type = 'REG_DWORD') {
    try { $null = Native "$sys\reg.exe" @('add', "HKLM\$key", '/v', $name, '/t', $type, '/d', "$v", '/f') }
    catch { Info "Setting skipped: $($key -replace '^[^\\]+\\', '')\$name" }
}
function Clear-Registry([int]$level) {
    if ($level -lt 1) { return }
    Dw "$k\Policies\Microsoft\Windows\CloudContent" 'DisableWindowsConsumerFeatures' 1
    Dw "$k\Policies\Microsoft\Windows\CloudContent" 'DisableConsumerAccountStateContent' 1
    Dw "$k\Policies\Microsoft\Windows\DataCollection" 'AllowTelemetry' 1
    Dw "$k\Policies\Microsoft\Dsh" 'AllowNewsAndInterests' 0
    Dw "$k\Policies\Microsoft\Windows\Windows Feeds" 'EnableFeeds' 0
    Dw "$k\Policies\Microsoft\Windows\WindowsCopilot" 'TurnOffWindowsCopilot' 1
    Dw "$k\Policies\Microsoft\Windows\WindowsAI" 'DisableAIDataAnalysis' 1
    Dw "$k\Policies\Microsoft\Windows\Windows Search" 'AllowCortana' 0
    Dw "$k\Microsoft\Windows\CurrentVersion\Communications" 'ConfigureChatAutoInstall' 0
    foreach ($u in 'OutlookUpdate', 'DevHomeUpdate') { Quiet "$sys\reg.exe" @('delete', "HKLM\$k\Microsoft\WindowsUpdate\Orchestrator\UScheduler_Oobe\$u", '/f') }
    $cdm = "$k3\Software\Microsoft\Windows\CurrentVersion\ContentDeliveryManager"
    foreach ($v in 'ContentDeliveryAllowed', 'FeatureManagementEnabled', 'OemPreInstalledAppsEnabled', 'PreInstalledAppsEnabled', 'PreInstalledAppsEverEnabled', 'SilentInstalledAppsEnabled', 'SoftLandingEnabled', 'SubscribedContentEnabled', 'SystemPaneSuggestionsEnabled') { Dw $cdm $v 0 }
    Dw "$k3\Software\Microsoft\Windows\CurrentVersion\AdvertisingInfo" 'Enabled' 0
    Dw "$k3\Software\Policies\Microsoft\Windows\Explorer" 'DisableSearchBoxSuggestions' 1
    Dw "$k\Microsoft\ServerManager" 'DoNotOpenServerManagerAtLogon' 1 # only Windows Server reads it
    if ($level -lt 2) { return }
    Quiet "$sys\reg.exe" @('delete', "HKLM\$k\Microsoft\Windows\CurrentVersion\Run", '/v', 'AzureArcSetup', '/f')
    Dw "$k\Policies\Microsoft\Windows\OneDrive" 'DisableFileSyncNGSC' 1
    Quiet "$sys\reg.exe" @('delete', "HKLM\$k3\Software\Microsoft\Windows\CurrentVersion\Run", '/v', 'OneDriveSetup', '/f')
    if ($level -lt 3) { return }
    Dw "$k\Policies\Microsoft\Windows\DataCollection" 'AllowTelemetry' 0
    Dw "$k\Policies\Microsoft\Windows\DataCollection" 'DoNotShowFeedbackNotifications' 1
    Dw "$k\Policies\Microsoft\Windows\Windows Search" 'DisableWebSearch' 1
    Dw "$k\Policies\Microsoft\Windows\Windows Search" 'ConnectedSearchUseWeb' 0
    Dw "$k\Policies\Microsoft\Windows\AppPrivacy" 'LetAppsRunInBackground' 2
    Dw "$k\Policies\Microsoft\Windows\DeliveryOptimization" 'DODownloadMode' 0
    Dw "$k\Policies\Microsoft\Edge" 'HideFirstRunExperience' 1
    Dw "$k\Policies\Microsoft\Edge" 'BackgroundModeEnabled' 0
    Dw "$k\Policies\Microsoft\Edge" 'StartupBoostEnabled' 0
    Dw "$k\Microsoft\PolicyManager\current\device\Start" 'ConfigureStartPins' '{"pinnedList":[]}' 'REG_SZ'
    Dw "$k3\Software\Microsoft\Windows\CurrentVersion\Explorer\Advanced" 'HideFileExt' 0
    Dw "$k3\Software\Microsoft\Windows\CurrentVersion\Explorer\Advanced" 'ShowTaskViewButton' 0
    Dw "$k2\ControlSet001\Control\Power" 'HibernateEnabled' 0
    $svc = @('DiagTrack', 'dmwappushservice', 'RetailDemo', 'MapsBroker', 'XblAuthManager', 'XblGameSave', 'XboxNetApiSvc', 'XboxGipSvc', 'WMPNetworkSvc')
    if ($level -ge 4) {
        $svc += 'Fax', 'PhoneSvc', 'WalletService', 'wisvc'
        Dw "$k\Microsoft\EdgeUpdate" 'DoNotUpdateToEdgeWithChromium' 1
        foreach ($x in 'WOW6432Node\Microsoft\Windows\CurrentVersion\Uninstall\Microsoft Edge', 'Clients\StartMenuInternet\Microsoft Edge', 'Microsoft\Active Setup\Installed Components\{9459C573-B17A-45AE-9F64-1857B5D58CEE}', 'WOW6432Node\Microsoft\EdgeUpdate\Clients\{56EB18F8-B008-4CBD-B6D2-8C97FE7E9062}') { Quiet "$sys\reg.exe" @('delete', "HKLM\$k\$x", '/f') }
    }
    foreach ($x in $svc) { if (Test-Path "HKLM:\$k2\ControlSet001\Services\$x") { Dw "$k2\ControlSet001\Services\$x" 'Start' 4 } }
}
# DISM gives a captured image only a name. Without the other texts Windows Setup shows
# an empty line in its list and does not go on, so they are added to the image file:
# the new description goes to the end of the file, and the header points to it.
function Set-ImageText([string]$file, [string]$title, [string]$text, [string]$edition) {
    $f = [IO.File]::Open($file, 'Open', 'ReadWrite', 'None')
    try {
        $h = New-Object byte[] 208
        if ($f.Read($h, 0, 208) -ne 208 -or [Text.Encoding]::ASCII.GetString($h, 0, 5) -ne 'MSWIM' -or [BitConverter]::ToInt32($h, 44) -ne 1) { throw 'the Windows image was not saved correctly' }
        $n = [BitConverter]::ToInt64($h, 72) -band 0xFFFFFFFFFFFFFF; $b = New-Object byte[] $n
        $f.Position = [BitConverter]::ToInt64($h, 80); $at = 0
        while ($at -lt $n) { $r = $f.Read($b, $at, $n - $at); if ($r -le 0) { throw 'the Windows image was not saved correctly' }; $at += $r }
        $xml = [Text.Encoding]::Unicode.GetString($b, 2, $n - 2) -replace '<(DESCRIPTION|FLAGS|DISPLAYNAME|DISPLAYDESCRIPTION)>[^<]*</\1>', ''
        $e = { param($t) [Security.SecurityElement]::Escape($t) }
        $add = "<DESCRIPTION>$(& $e $title)</DESCRIPTION><FLAGS>$(& $e $edition)</FLAGS><DISPLAYNAME>$(& $e $title)</DISPLAYNAME><DISPLAYDESCRIPTION>$(& $e $text)</DISPLAYDESCRIPTION>"
        $i = $xml.LastIndexOf('</IMAGE>'); if ($i -lt 0) { throw 'the Windows image was not saved correctly' }
        $b = [byte[]](0xFF, 0xFE) + [Text.Encoding]::Unicode.GetBytes($xml.Insert($i, $add))
        $at = $f.Seek(0, 'End'); $f.Write($b, 0, $b.Length); $f.Flush($true)
        $kind = $h[79]
        [BitConverter]::GetBytes([long]$b.Length).CopyTo($h, 72); $h[79] = $kind
        [BitConverter]::GetBytes([long]$at).CopyTo($h, 80); [BitConverter]::GetBytes([long]$b.Length).CopyTo($h, 88)
        $f.Position = 0; $f.Write($h, 0, 208); $f.Flush($true)
    } finally { $f.Dispose() }
}
# Writes a folder as an ISO file that starts with BIOS and UEFI, using the disc writer built into Windows.
function New-Iso([string]$dir, [string]$out, [string]$label) {
    Add-Type -TypeDefinition @'
using System; using System.IO; using System.Runtime.InteropServices; using System.Runtime.InteropServices.ComTypes; using System.Security.Cryptography;
public static class DemuIso {
  public static string Save(object com, string path) {
    var s = (IStream)com; System.Runtime.InteropServices.ComTypes.STATSTG st; s.Stat(out st, 1);
    var b = new byte[4 << 20]; var p = Marshal.AllocHGlobal(4); long done = 0; int last = -1;
    using (var h = SHA256.Create()) using (var f = new FileStream(path, FileMode.Create, FileAccess.Write, FileShare.Read, 1 << 20)) {
      for (;;) { s.Read(b, b.Length, p); int n = Marshal.ReadInt32(p); if (n == 0) break; f.Write(b, 0, n); h.TransformBlock(b, 0, n, null, 0); done += n;
        int now = (int)(done * 100 / Math.Max(1, st.cbSize)); if (now != last) { last = now; Console.Out.WriteLine("P " + now); } }
      f.Flush(true); h.TransformFinalBlock(b, 0, 0); Marshal.FreeHGlobal(p);
      if (done != st.cbSize) throw new IOException("the ISO file is incomplete");
      return BitConverter.ToString(h.Hash).Replace("-", "").ToLowerInvariant(); } } }
'@
    $fs = New-Object -ComObject IMAPI2FS.MsftFileSystemImage
    $fs.FileSystemsToCreate = 4; $fs.UDFRevision = 0x102; $fs.VolumeName = $label # UDF, because the image can be larger than 4 GB
    $fs.FreeMediaBlocks = [int]((Get-ChildItem $dir -Recurse -Force -File | Measure-Object Length -Sum).Sum / 2048 * 1.02 + 200000)
    $boot = @(); $streams = @()
    foreach ($b in @(0, 'boot\etfsboot.com'), @(0xEF, 'efi\microsoft\boot\efisys.bin')) {
        $file = Join-Path $dir $b[1]; if (-not (Test-Path $file)) { throw "$($b[1]) is missing in the ISO" }
        $st = New-Object -ComObject ADODB.Stream; $st.Open(); $st.Type = 1; $st.LoadFromFile($file); $streams += $st
        $o = New-Object -ComObject IMAPI2FS.BootOptions; $o.AssignBootImage($st); $o.PlatformId = $b[0]; $o.Emulation = 0; $o.Manufacturer = 'Microsoft'; $boot += $o
    }
    # The array must hold the bare objects, without the wrapper that PowerShell puts around them.
    $list = New-Object object[] $boot.Count; foreach ($i in 0..($boot.Count - 1)) { $list[$i] = $boot[$i].PSObject.BaseObject }
    $fs.BootImageOptionsArray = $list
    $fs.Root.AddTree($dir, $false)
    $res = $fs.CreateResultImage(); $img = $res.ImageStream
    try { $sum = [DemuIso]::Save($img, $out) }
    finally {
        # The disc writer keeps every file of the folder open until its objects are gone.
        foreach ($x in @($img, $res) + $boot + $streams + @($fs)) { $null = [Runtime.InteropServices.Marshal]::FinalReleaseComObject($x) }
        $img = $res = $fs = $boot = $streams = $list = $o = $st = $null; [GC]::Collect(); [GC]::WaitForPendingFinalizers()
    }
    [Console]::Out.WriteLine('P -1')
    $sum
}
# The script of the first start and the command that Windows runs at the end of Setup.
function Write-First([string]$root) {
    $scr = Join-Path $root 'Windows\Setup\Scripts'; $null = New-Item -ItemType Directory -Force $scr
    [IO.File]::WriteAllText("$scr\demu-first.ps1", $c.first, (New-Object Text.UTF8Encoding $true))
    [IO.File]::WriteAllText("$scr\SetupComplete.cmd", "@echo off`r`npowershell.exe -NoProfile -ExecutionPolicy Bypass -File %WINDIR%\Setup\Scripts\demu-first.ps1`r`n", [Text.Encoding]::ASCII)
}
# Other installations may use the same ISO, so windows.go closes it; "M" tells that it was opened here.
function Open-Iso { if (-not (Get-DiskImage -ImagePath $c.iso).Attached) { $null = Mount-DiskImage -ImagePath $c.iso -Access ReadOnly; [Console]::Out.WriteLine('M 1') } }
$sys = "$env:SystemRoot\System32"; $script:hives = @(); $letters = @(); $vhd = ''
try {
    if ($c.mode -ne 'list') { Phase 'Opening the Windows ISO' }
    Open-Iso
    $src = $null
    foreach ($i in 1..40) { $src = (Get-DiskImage -ImagePath $c.iso | Get-Volume).DriveLetter; if ($src) { break }; Start-Sleep -Milliseconds 250 }
    if (-not $src) { throw 'cannot mount the ISO' }
    $wim = @("$($src):\sources\install.wim", "$($src):\sources\install.esd") | Where-Object { Test-Path -LiteralPath $_ } | Select-Object -First 1
    if (-not $wim) { throw 'the ISO has no Windows installation image (install.wim or install.esd)' }

    if ($c.mode -eq 'list') {
        $l = @(Get-WindowsImage -ImagePath $wim | ForEach-Object {
            $d = Get-WindowsImage -ImagePath $wim -Index $_.ImageIndex
            [pscustomobject]@{ index = [int]$_.ImageIndex; name = [string]$_.ImageName; size = [long]$_.ImageSize; build = [int]$d.Build; update = [int]$d.SPBuild; arch = [int]$d.Architecture; server = ($d.InstallationType -like 'Server*'); core = ($d.InstallationType -eq 'Server Core'); edition = [string]$d.EditionId; lang = [string](@($d.Languages)[0] -replace ' .*', '') } })
        [Console]::Out.WriteLine('J ' + (ConvertTo-Json -Compress -InputObject $l))
        return
    }

    if ($c.mode -eq 'iso') {
        $dir = "$($c.scratch)\iso"
        Phase 'Copying the files of the ISO'
        $null = New-Item -ItemType Directory -Force $dir
        & "$sys\robocopy.exe" "$($src):\" $dir /E /A-:R /XF install.wim install.esd install*.swm /R:2 /W:2 /NFL /NDL /NJH /NJS /NP | Out-Null
        if ($LASTEXITCODE -ge 8) { throw "cannot copy the files of the ISO (robocopy $LASTEXITCODE)" }
        Phase 'Taking the edition out of the image'
        # Windows is unpacked to a virtual disk, as it is on a real one. Mounting the image instead hangs on some computers.
        $v = "$($c.scratch)\work.vhdx"
        [IO.File]::WriteAllText("$($c.scratch)\vhd.txt", "create vdisk file=`"$v`" maximum=65536 type=expandable`r`n", [Text.Encoding]::Default)
        $null = Native "$sys\diskpart.exe" @('/s', "$($c.scratch)\vhd.txt")
        $vhd = $v; $null = Mount-DiskImage -ImagePath $v -Access ReadWrite -NoDriveLetter
        $n = $null; foreach ($i in 1..40) { $n = (Get-DiskImage -ImagePath $v).Number; if ($null -ne $n) { break }; Start-Sleep -Milliseconds 250 }
        if ($null -eq $n -or (Get-Disk -Number $n).BusType -ne 'File Backed Virtual') { throw 'cannot open the virtual disk' }
        Initialize-Disk -Number $n -PartitionStyle GPT
        $part = New-Partition -DiskNumber $n -UseMaximumSize -AssignDriveLetter
        $null = $part | Format-Volume -FileSystem NTFS -NewFileSystemLabel 'Windows' -Confirm:$false
        $m = (Get-Partition -DiskNumber $n | Where-Object Offset -eq $part.Offset).DriveLetter
        if (-not $m) { throw 'cannot assign a drive letter' }
        $m = "$($m):\"
        Dism-Run "/Apply-Image /ImageFile:`"$wim`" /Index:$([int]$c.edition) /ApplyDir:$m /EA /ScratchDir:`"$($c.scratch)`""
        Write-First $m
        $img = @(Get-ChildItem $dir -Filter 'sources' | ForEach-Object { $_.FullName })[0]; if (-not $img) { throw 'the ISO has no folder named sources' }
        [IO.File]::WriteAllText("$dir\Autounattend.xml", $c.unattend, (New-Object Text.UTF8Encoding $false))
        if ($c.client) { [IO.File]::WriteAllText("$img\ei.cfg", "[Channel]`r`nRetail`r`n[VL]`r`n0`r`n", [Text.Encoding]::ASCII) }
        $sets = @($c.sets | Sort-Object level)
        foreach ($x in $sets) { # each level adds to the one before it
            if ($sets.Count -gt 1) { Info "Level $($x.level)" }
            if ($x.level) { Clear-Apps $m ([int]$x.level) }
            if ($x.level -ge 2) { Clear-Extras $m ([int]$x.level) }
            Phase 'Writing settings'
            Open-Hives $m
            Dw "$k\Microsoft\Windows\CurrentVersion\OOBE" 'BypassNRO' 1 # a local account also works without internet
            if ($c.rdp) { Dw "$k2\ControlSet001\Control\Terminal Server" 'fDenyTSConnections' 0 }
            Clear-Registry ([int]$x.level)
            Close-Hives
            Phase 'Saving the image'
            if (Test-Path "$img\install.wim") { Remove-Item "$img\install.wim" -Force -ErrorAction Stop }
            Write-VolumeCache -DriveLetter $m[0]
            Dism-Run "/Capture-Image /ImageFile:`"$img\install.wim`" /CaptureDir:$m /Name:`"$($c.name)`" /Compress:max /EA /ScratchDir:`"$($c.scratch)`""
            Set-ImageText "$img\install.wim" $x.title $x.text $c.flags
            Phase 'Writing the ISO file'
            $sum = New-Iso $dir $x.out $x.label
            [Console]::Out.WriteLine('J ' + (ConvertTo-Json -Compress -InputObject ([pscustomobject]@{ path = $x.out; sha256 = "$sum" })))
        }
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
    try { Dism-Run "/Apply-Image /ImageFile:`"$wim`" /Index:$([int]$c.edition) /ApplyDir:$($W):\ /ScratchDir:`"$($c.scratch)`"" }
    catch { throw "cannot copy Windows to the disk ($($_.Exception.Message)); the ISO or the disk may be damaged" }

    if ($c.level) { Clear-Apps "$($W):\" ([int]$c.level) }
    if ($c.level -ge 2) { Clear-Extras "$($W):\" ([int]$c.level) }

    Phase 'Writing settings'
    Open-Hives "$($W):\"
    # The disk moves to another computer, so automatic encryption is off.
    Dw "$k2\ControlSet001\Control\BitLocker" 'PreventDeviceEncryption' 1
    # Older Windows versions do not know every time zone, and Setup stops at an unknown one.
    $ua = $c.unattend
    try { $null = Native "$sys\reg.exe" @('query', "HKLM\$k\Microsoft\Windows NT\CurrentVersion\Time Zones\$($c.timezone)") }
    catch { $ua = $ua.Replace("<TimeZone>$($c.timezone)</TimeZone>", '<TimeZone>UTC</TimeZone>'); [Console]::Out.WriteLine('U This Windows version does not know the chosen time zone, so it was set to UTC.') }
    Clear-Registry ([int]$c.level)
    Close-Hives

    $pan = "$($W):\Windows\Panther"; $null = New-Item -ItemType Directory -Force $pan
    [IO.File]::WriteAllText("$pan\unattend.xml", $ua, (New-Object Text.UTF8Encoding $false))
    # Only administrators may read the password in the answer file.
    $null = Native "$sys\icacls.exe" @("$pan\unattend.xml", '/inheritance:r', '/grant', '*S-1-5-18:F', '*S-1-5-32-544:F')
    Write-First "$($W):\"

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
    foreach ($h in $script:hives) { Quiet "$sys\reg.exe" @('unload', "HKLM\$h") }
    if ($vhd) { $null = Dismount-DiskImage -ImagePath $vhd -ErrorAction SilentlyContinue }
}
if ($script:bad) { exit 1 }
