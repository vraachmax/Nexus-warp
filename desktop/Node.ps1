param([switch]$LibraryOnly, [switch]$TimeZoneOnly)
function Test-AddressPrefix([Net.IPAddress]$address,[string]$prefix) {
    $parts = $prefix.Split('/')
    if ($parts.Count -ne 2) { throw 'Invalid prefix' }
    $network = [Net.IPAddress]::Parse($parts[0]).GetAddressBytes()
    $bytes = $address.GetAddressBytes()
    if ($network.Length -ne $bytes.Length) { return $false }
    $bits = [int]$parts[1]
    if ($bits -lt 0 -or $bits -gt 8*$bytes.Length) { throw 'Invalid prefix width' }
    for ($i = 0; $bits -gt 0; $i++) {
        $mask = (255 -shl (8-[Math]::Min(8,$bits))) -band 255
        if (($bytes[$i] -band $mask) -ne ($network[$i] -band $mask)) { return $false }
        $bits -= 8
    }
    return $true
}
function Get-DropResult([Net.IPAddress]$address,[string]$feed) {
    $rows = @($feed -split '\r?\n' | Where-Object { $_.Trim() } | ForEach-Object { ConvertFrom-Json -InputObject $_ -ErrorAction Stop })
    $meta = $rows[-1]
    $age = [DateTimeOffset]::UtcNow.ToUnixTimeSeconds() - [long]$meta.timestamp
    if ($meta.type -ne 'metadata' -or $meta.records -lt 1 -or $meta.records -ne $rows.Count-1 -or $age -lt -3600 -or $age -gt 604800) { throw 'Incomplete or expired feed' }
    foreach ($row in $rows) {
        if ($row.type -eq 'metadata') { continue }
        if (Test-AddressPrefix $address $row.cidr) { return "диапазон $($row.cidr) в списке ($($row.sblid))" }
    }
    return 'совпадений по диапазону нет'
}
if ($LibraryOnly) { return }
$ErrorActionPreference = 'Stop'
$proxy = 'http://192.168.231.1:7898'
$argsHttp = @{Proxy=$proxy;TimeoutSec=12;MaximumRedirection=0;ErrorAction='Stop'}
try {
    $geo = Invoke-RestMethod 'https://ipinfo.io/json' @argsHttp
    $ip = [Net.IPAddress]::Parse($geo.ip)
} catch { return 'Выходной IP неизвестен. Проверка недоступна, часовой пояс сохранён.' }
$timezone = 'часовой пояс неизвестен'
try {
    $mapping = Get-Content "$PSScriptRoot\Zones.json" -Raw | ConvertFrom-Json
    $id = $mapping.PSObject.Properties[[string]$geo.timezone].Value
    if (!$id) { throw 'Unknown zone' }
    if ((Get-CimInstance Win32_ComputerSystem).Model -ne 'Virtual Machine') { throw 'Guest only' }
    if ((Get-TimeZone).Id -ne $id) { Set-TimeZone -Id $id -ErrorAction Stop }
    $timezone = "$($geo.timezone) · $(Get-Date -Format HH:mm)"
} catch { $timezone = "пояс IP: $($geo.timezone); настройка времени гостя не подтверждена" }
if ($TimeZoneOnly) { return "IP $ip · $timezone" }
$shared = 'проверка Tor недоступна'
try {
    $tor = Invoke-RestMethod 'https://check.torproject.org/api/ip' @argsHttp
    if ($tor.IsTor -is [bool] -and ([Net.IPAddress]::Parse($tor.IP)).Equals($ip)) {
        if ($tor.IsTor) { $shared = 'известный публичный выход Tor' } else { $shared = 'выход Tor не обнаружен' }
    } else { $shared = 'Tor: выходной IP не подтверждён' }
} catch {}
$vpn = 'база публичных VPN недоступна'
if ($ip.AddressFamily -eq 'InterNetwork') {
    try {
        $list = Invoke-WebRequest 'https://raw.githubusercontent.com/X4BNet/lists_vpn/main/output/vpn/ipv4.txt' @argsHttp -UseBasicParsing
        $body = $list.Content
        if ($body -is [byte[]]) { $body = [Text.Encoding]::UTF8.GetString($body) }
        $ranges = @($body.Trim() -split '\r?\n')
        if ($ranges.Count -lt 1) { throw 'Empty list' }
        $found = $false
        foreach ($range in $ranges) {
            if (Test-AddressPrefix $ip $range) { $found = $true; break }
        }
        $vpn = if ($found) {'адрес в списке публичных VPN X4BNet'} else {'в списке VPN X4BNet совпадений нет'}
    } catch {}
}
$drop = 'данные недоступны' 
try {
    $family = if ($ip.AddressFamily -eq 'InterNetwork') {'v4'} else {'v6'}
    $response = Invoke-WebRequest "https://www.spamhaus.org/drop/drop_$family.json" @argsHttp -UseBasicParsing
    $content = $response.Content
    if ($content -is [byte[]]) { $content = [Text.Encoding]::UTF8.GetString($content) }
    $drop = Get-DropResult $ip $content
} catch {}
"IP $ip · $timezone · $shared`n$vpn. Spamhaus DROP: $drop. Число пользователей узла неизвестно."
