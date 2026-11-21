# NEXUS — local read-only Windows route diagnostic.
# Does not modify firewall, VPN, routes, adapters, privacy settings or files.
# Optional -ExternalProbe contacts ipify over HTTPS (ipify sees your exit IP).
param([switch]$ExternalProbe)

$ErrorActionPreference = "Continue"
Write-Host "NEXUS Windows diagnostic (read-only)"
Write-Host "No VPN, firewall or system settings are changed."
try {
    $os = Get-CimInstance Win32_OperatingSystem -ErrorAction Stop
    Write-Host ("Windows: " + $os.Caption + " / build " + $os.BuildNumber)
} catch { Write-Warning "Could not read Windows edition" }

Write-Host "`nEnabled adapters (names only):"
try {
    Get-NetAdapter -ErrorAction Stop | Where-Object Status -eq "Up" |
        Select-Object -ExpandProperty Name
} catch { Write-Warning "Could not read adapters" }

Write-Host "`nIPv4 default route(s):"
try {
    Get-NetRoute -AddressFamily IPv4 -ErrorAction Stop |
        Where-Object DestinationPrefix -eq '0.0.0.0/0' |
        Sort-Object RouteMetric |
        Select-Object InterfaceAlias,RouteMetric | Format-Table -AutoSize
} catch { Write-Warning "Could not read IPv4 routes" }

Write-Host "`nIPv6 default route(s):"
try {
    Get-NetRoute -AddressFamily IPv6 -ErrorAction Stop |
        Where-Object DestinationPrefix -eq '::/0' |
        Sort-Object RouteMetric |
        Select-Object InterfaceAlias,RouteMetric | Format-Table -AutoSize
} catch { Write-Warning "Could not read IPv6 routes" }

Write-Host "`nConfigured DNS adapter names (not a DNS-leak test):"
try {
    Get-DnsClientServerAddress -ErrorAction Stop |
        Where-Object { $_.ServerAddresses.Count -gt 0 } |
        Select-Object -ExpandProperty InterfaceAlias -Unique
} catch { Write-Warning "Could not inspect DNS client settings" }

if ($ExternalProbe) {
    Write-Warning "External requests are enabled: api.ipify.org and api6.ipify.org will observe the exit IP."
    foreach ($url in @('https://api.ipify.org?format=json','https://api6.ipify.org?format=json')) {
        try {
            $r = Invoke-RestMethod -Uri $url -TimeoutSec 10 -ErrorAction Stop
            Write-Host ($url + " => " + $r.ip)
        } catch {
            Write-Host ($url + " => unavailable/blocked (not proof of leak protection)")
        }
    }
}
Write-Host "`nDiagnostic complete. No results saved to disk or uploaded to NEXUS."
Write-Host "Do not post raw output publicly. Routes/DNS config do NOT prove leak prevention."
