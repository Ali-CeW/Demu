<#
.SYNOPSIS
Writes the address of your GitHub repository into the documents and the website.

.DESCRIPTION
The files contain OWNER/REPO until you know where the project will live. Run this once.
With -Video the README and the website also link to your video.

.EXAMPLE
scripts\set-repo.ps1 -Repo olfe/demu
.EXAMPLE
scripts\set-repo.ps1 -Repo olfe/demu -Video https://youtu.be/abc123
#>
param([string]$Repo = '', [string]$Video = '')
$ErrorActionPreference = 'Stop'
if ($Repo -and $Repo -notmatch '^[A-Za-z0-9-]+/[A-Za-z0-9._-]+$') { throw 'Write the repository as owner/name, for example olfe/demu' }
if ($Video -and $Video -notmatch '^https://[^\s"<>()]+$') { throw 'The video address must start with https://' }
$root = Split-Path $PSScriptRoot
$site = 'https://' + ($Repo -split '/')[0].ToLower() + '.github.io/' + ($Repo -split '/')[-1] + '/'
$files = 'README.md', 'CONTRIBUTING.md', 'SECURITY.md', 'docs\index.html', 'docs\index.tr.html'
foreach ($f in $files) {
    $p = Join-Path $root $f
    $old = $t = [IO.File]::ReadAllText($p)
    if ($Repo) { $t = $t.Replace('https://OWNER.github.io/REPO/', $site).Replace('OWNER/REPO', $Repo).Replace('cd REPO', 'cd ' + ($Repo -split '/')[1]) }
    if ($Video) {
        $link = switch ($f) {
            'README.md' { "[Watch the video (Turkish)]($Video)" }
            'docs\index.html' { "<p><a href=`"$Video`">Watch the video (Turkish)</a></p>" }
            'docs\index.tr.html' { "<p><a href=`"$Video`">Kullan&#305;m videosunu izle</a></p>" }
        }
        if ($link) { $t = $t.Replace('<!-- video -->', $link) }
    }
    if ($t -ne $old) { [IO.File]::WriteAllText($p, $t, (New-Object Text.UTF8Encoding $false)); Write-Host "changed $f" }
}
