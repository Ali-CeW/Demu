# Demu: runs once when Windows starts for the first time.
# Windows restarts by itself five minutes after a driver has asked for it. On a slow computer that
# is in the middle of the first setup, which then does not finish. So the first run, before anyone
# is signed in, turns this off, and the run at the first sign-in turns it on again.
$first = [Security.Principal.WindowsIdentity]::GetCurrent().IsSystem
& "$env:WINDIR\System32\schtasks.exe" /Change /TN '\Microsoft\Windows\Plug and Play\Device Install Reboot Required' $(if ($first) { '/Disable' } else { '/Enable' }) 2>&1 | Out-Null
$done = "$env:WINDIR\Setup\Scripts\demu-done.txt"
if (Test-Path $done) { exit }
$log = "$env:WINDIR\Setup\Scripts\demu-first.log"
Start-Transcript $log -Append | Out-Null
$ok = $true
if ('@CIDR@') {
    $ip, $len = '@CIDR@' -split '/'; $nic = $null
    foreach ($i in 1..60) {
        $nic = Get-NetAdapter -Physical -ErrorAction SilentlyContinue | Where-Object { $_.Status -eq 'Up' -and $_.MediaType -eq '802.3' } | Sort-Object ifIndex | Select-Object -First 1
        if ($nic) { break }; Start-Sleep 2
    }
    if ($nic) {
        try {
            Get-NetIPAddress -InterfaceIndex $nic.ifIndex -AddressFamily IPv4 -ErrorAction SilentlyContinue | Remove-NetIPAddress -Confirm:$false -ErrorAction SilentlyContinue
            Get-NetRoute -InterfaceIndex $nic.ifIndex -DestinationPrefix 0.0.0.0/0 -ErrorAction SilentlyContinue | Remove-NetRoute -Confirm:$false -ErrorAction SilentlyContinue
            Set-NetIPInterface -InterfaceIndex $nic.ifIndex -AddressFamily IPv4 -Dhcp Disabled
            New-NetIPAddress -InterfaceIndex $nic.ifIndex -IPAddress $ip -PrefixLength ([int]$len) -DefaultGateway '@GW@' -ErrorAction Stop
            Set-DnsClientServerAddress -InterfaceIndex $nic.ifIndex -ServerAddresses '@DNS@'
        } catch { $_; $ok = $false }
    } else { 'No network card with a connected cable found'; $ok = $false }
}
if ('@RDP@' -eq '1') {
    Set-ItemProperty 'HKLM:\SYSTEM\CurrentControlSet\Control\Terminal Server' fDenyTSConnections 0
    # A computer that sleeps cannot be reached.
    powercfg.exe /change standby-timeout-ac 0; powercfg.exe /change hibernate-timeout-ac 0
    Get-NetFirewallRule -Group '@FirewallAPI.dll,-28752' -ErrorAction SilentlyContinue | Enable-NetFirewallRule
}
Remove-Item "$env:WINDIR\Panther\unattend.xml" -Force -ErrorAction SilentlyContinue
# Without a network card it tries again at the next sign-in.
if ($ok) { Get-Date | Out-File $done }
Stop-Transcript | Out-Null
