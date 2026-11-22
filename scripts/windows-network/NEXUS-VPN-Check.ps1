# NEXUS Windows VPN Pilot. Read-only local observations by default.
# No configuration changes, drivers, admin privileges, file writes or telemetry.
# Optional requests to ipify require an explicit numeric confirmation.
[CmdletBinding()]
param([switch]$SelfTest,[switch]$SnapshotTest)
Set-StrictMode -Version Latest
$ErrorActionPreference = 'Stop'
$script:Snapshots = @{}
$script:PublicSamples = @{}
$script:ProbeUrls = @('https://api.ipify.org?format=json','https://api6.ipify.org?format=json')

function Get-SelectedRoute {
    param([string]$Destination)
    try {
        $found = @(Find-NetRoute -RemoteIPAddress $Destination -ErrorAction Stop)
        $route = @($found | Where-Object {
            $_.PSObject.Properties['DestinationPrefix'] -and
            $_.PSObject.Properties['InterfaceIndex'] -and
            $_.DestinationPrefix
        } | Select-Object -First 1)
        if ($route.Count -ne 1) { return [pscustomobject]@{ Route='unknown'; IfIndex=$null; Prefix='unknown' } }
        return [pscustomobject]@{
            Route = ('index:' + [string]$route[0].InterfaceIndex + ';prefix:' + [string]$route[0].DestinationPrefix)
            IfIndex = [int]$route[0].InterfaceIndex
            Prefix = [string]$route[0].DestinationPrefix
        }
    } catch {
        return [pscustomobject]@{ Route='unknown'; IfIndex=$null; Prefix='unknown' }
    }
}

function Get-LocalSnapshot {
    $r1=Get-SelectedRoute -Destination '1.1.1.1'
    $r2=Get-SelectedRoute -Destination '9.9.9.9'
    $r6=Get-SelectedRoute -Destination '2606:4700:4700::1111'
    $dnsStatus='unknown'
    $dnsNames=@()
    $dnsAddresses=@()
    try {
        $allDns = @(Get-DnsClientServerAddress -ErrorAction Stop)
        $indices = @(@($r1.IfIndex,$r2.IfIndex,$r6.IfIndex) | Where-Object { $null -ne $_ } | Sort-Object -Unique)
        foreach ($item in $allDns) {
            if (@($indices | Where-Object { $_ -eq $item.InterfaceIndex }).Count -gt 0) {
                $dnsNames += [string]$item.InterfaceIndex
                $dnsAddresses += @($item.ServerAddresses | Where-Object { $_ })
            }
        }
        $dnsAddresses = @($dnsAddresses | Sort-Object -Unique)
        $dnsStatus = 'available'
    } catch {
        $dnsStatus='unknown'
    }
    return [pscustomobject]@{
        IPv4a=$r1.Route
        IPv4b=$r2.Route
        IPv6=$r6.Route
        DNS=if($dnsStatus -eq 'available'){ @($dnsAddresses) -join '|' }else{ 'unknown' }
        DNSCount=if($dnsStatus -eq 'available'){$dnsAddresses.Count}else{-1}
        AdapterIds=@(@($r1.IfIndex,$r2.IfIndex,$r6.IfIndex) | Where-Object { $null -ne $_ } | Sort-Object -Unique)
        Prefixes=@($r1.Prefix,$r2.Prefix,$r6.Prefix)
    }
}

function Get-Delta {
    param($Before,$After)
    function ChangeState([string]$a,[string]$b) {
        if ($a -eq 'unknown' -or $b -eq 'unknown') { return 'НЕИЗВЕСТНО' }
        if ($a -eq $b) { return 'без изменений' }
        return 'ИЗМЕНИЛОСЬ'
    }
    return [pscustomobject]@{
        IPv4a=ChangeState ([string]$Before.IPv4a) ([string]$After.IPv4a)
        IPv4b=ChangeState ([string]$Before.IPv4b) ([string]$After.IPv4b)
        IPv6=ChangeState ([string]$Before.IPv6) ([string]$After.IPv6)
        DNS=ChangeState ([string]$Before.DNS) ([string]$After.DNS)
    }
}

function Test-Synthetic {
    $a=[pscustomobject]@{IPv4a='index:1;prefix:0.0.0.0/0';IPv4b='index:1;prefix:0.0.0.0/0';IPv6='unknown';DNS='1.1.1.1'}
    $b=[pscustomobject]@{IPv4a='index:3;prefix:0.0.0.0/1';IPv4b='index:3;prefix:0.0.0.0/1';IPv6='unknown';DNS='10.0.0.1'}
    $d=Get-Delta $a $b
    if ($d.IPv4a -ne 'ИЗМЕНИЛОСЬ' -or $d.IPv4b -ne 'ИЗМЕНИЛОСЬ' -or $d.IPv6 -ne 'НЕИЗВЕСТНО' -or $d.DNS -ne 'ИЗМЕНИЛОСЬ') { throw 'Synthetic comparison failed' }
    $same=Get-Delta $b $b
    if ($same.IPv4a -ne 'без изменений' -or $same.DNS -ne 'без изменений') { throw 'Synthetic equality failed' }
    Write-Host 'PASS: synthetic route/DNS comparison, including unknown states.'
    Write-Host 'NO actual network diagnostics or external requests performed in self-test.'
}
if ($SelfTest) { Test-Synthetic; exit 0 }

function Show-LocalSnapshot {
    param([string]$Label,$Data)
    Write-Host ''
    Write-Host ('  Снимок: ' + $Label) -ForegroundColor Cyan
    Write-Host ('  IPv4 до 1.1.1.1: ' + $Data.IPv4a)
    Write-Host ('  IPv4 до 9.9.9.9: ' + $Data.IPv4b)
    Write-Host ('  IPv6 маршрут: ' + $Data.IPv6)
    if ($Data.DNSCount -ge 0) {
        Write-Host ('  DNS-адресов у выбранных интерфейсов: ' + $Data.DNSCount)
    } else {
        Write-Host '  DNS: не удалось прочитать'
    }
    if ($Data.IPv4a -eq 'unknown' -or $Data.IPv4b -eq 'unknown') {
        Write-Host '  ВНИМАНИЕ: маршрут определить не удалось, вывод о защите невозможен.' -ForegroundColor Yellow
    } elseif ($Data.IPv4a -ne $Data.IPv4b) {
        Write-Host '  IPv4 маршруты отличаются. Возможен split tunneling / разные политики.' -ForegroundColor Yellow
    }
    Write-Host '  Это маршрутные настройки, НЕ доказательство отсутствия утечек.' -ForegroundColor Yellow
}
if ($SnapshotTest) {
    $one = Get-LocalSnapshot
    Show-LocalSnapshot -Label 'Windows runner local smoke check' -Data $one
    Write-Host 'PASS: Windows route/DNS diagnostic commands executed locally (no external probes).'
    Write-Host 'NOT TESTED: end-user Sota, Amnezia, DNS leaks or VPN effectiveness.'
    exit 0
}
function Take-Snapshot {
    param([string]$Label)
    Write-Host ('Проверяю локальные сетевые настройки: ' + $Label)
    $data=Get-LocalSnapshot
    $script:Snapshots[$Label]=$data
    Show-LocalSnapshot -Label $Label -Data $data
    Write-Host 'Данные хранятся только в памяти окна PowerShell; на диск ничего не сохраняем.'
}
function Compare-Snapshots {
    $names=@($script:Snapshots.Keys | Sort-Object)
    if ($names.Count -lt 2) { Write-Host 'Нужно минимум два снимка (например, Amnezia и Sota).' -ForegroundColor Yellow; return }
    for ($i=0; $i -lt $names.Count; $i++) {
        for ($j=$i+1; $j -lt $names.Count; $j++) {
            $left=$names[$i]; $right=$names[$j]
            $d=Get-Delta $script:Snapshots[$left] $script:Snapshots[$right]
            Write-Host ''
            Write-Host ('  Сравнение: ' + $left + ' ↔ ' + $right) -ForegroundColor Cyan
            Write-Host ('  IPv4 (1.1.1.1): ' + $d.IPv4a)
            Write-Host ('  IPv4 (9.9.9.9): ' + $d.IPv4b)
            Write-Host ('  IPv6 (маршрут): ' + $d.IPv6)
            Write-Host ('  DNS-адреса: ' + $d.DNS)
        }
    }
    Write-Host ''
    Write-Host 'Изменение маршрута не гарантирует, что приложение не обходит VPN.' -ForegroundColor Yellow
}
function Probe-PublicIp {
    Write-Host ''
    Write-Host 'ВНЕШНЯЯ ПРОВЕРКА: запрос на api.ipify.org и api6.ipify.org.'
    Write-Host 'Они увидят ваш публичный IP. При отключенном VPN увидят обычный IP!' -ForegroundColor Yellow
    Write-Host 'PowerShell может использовать системный прокси. Ответ НЕ доказывает VPN-маршрут.'
    $agree=Read-Host 'Согласны? Введите 9 для продолжения (любое другое значение отмена)'
    if ($agree -ne '9') { Write-Host 'Отменено. Внешних запросов нет.'; return }
    foreach ($family in @('IPv4','IPv6')) {
        $url=if($family -eq 'IPv4'){$script:ProbeUrls[0]}else{$script:ProbeUrls[1]}
        try {
            $r=Invoke-RestMethod -Uri $url -TimeoutSec 9 -ErrorAction Stop
            $ip = [string]$r.ip
            $parsed = $null
            if (-not [System.Net.IPAddress]::TryParse($ip, [ref]$parsed)) { throw 'Invalid address response' }
            $wanted=if($family -eq 'IPv4'){$parsed.AddressFamily -eq [System.Net.Sockets.AddressFamily]::InterNetwork}else{$parsed.AddressFamily -eq [System.Net.Sockets.AddressFamily]::InterNetworkV6}
            if (-not $wanted) { throw 'Wrong address family' }
            if ($script:PublicSamples.ContainsKey($family)) {
                if ($script:PublicSamples[$family] -eq $ip) { Write-Host ($family + ': получен тот же публичный адрес, что в прошлой проверке.') }
                else { Write-Host ($family + ': публичный адрес ИЗМЕНИЛСЯ с прошлой проверки.') }
            } else {
                Write-Host ($family + ': получен адрес; это первая проверка этого протокола.')
            }
            $script:PublicSamples[$family]=$ip
            # Never print or persist raw IP.
        } catch {
            Write-Host ($family + ': запрос не удался / недоступен. Это НЕ доказывает отсутствие утечки.') -ForegroundColor Yellow
        }
    }
    Write-Host 'Внешние IP в этом окне не отображаются и нигде не записываются.'
}
Write-Host '=====================================================' -ForegroundColor Cyan
Write-Host 'NEXUS Windows VPN Pilot · Amnezia / Sota · ПРОВЕРКА'
Write-Host '=====================================================' -ForegroundColor Cyan
Write-Host 'Запускайте на ОСНОВНОЙ Windows, не внутри Windows Sandbox.'
Write-Host 'Никакие VPN, драйверы, маршруты и настройки DNS не меняются.'
Write-Host 'Внешних запросов по умолчанию НЕТ.'
try {
    $os=(Get-CimInstance Win32_OperatingSystem -ErrorAction Stop).Caption
    Write-Host ('Операционная система: '+$os)
} catch { Write-Host 'ОС: не удалось определить' }
while ($true) {
    Write-Host ''
    Write-Host '1 — Снять состояние без VPN (локально)'
    Write-Host '2 — Снять состояние с Amnezia (локально)'
    Write-Host '3 — Снять состояние с Sota (локально)'
    Write-Host '4 — Сравнить снимки'
    Write-Host '5 — Необязательная внешняя IP-проверка (явное согласие)'
    Write-Host '0 — Выход'
    $choice = Read-Host 'Выберите номер'
    try {
        switch ($choice) {
            '1' { Take-Snapshot -Label 'Без VPN' }
            '2' { Take-Snapshot -Label 'Amnezia' }
            '3' { Take-Snapshot -Label 'Sota' }
            '4' { Compare-Snapshots }
            '5' { Probe-PublicIp }
            '0' { Write-Host 'Готово. Все снимки удалятся из памяти при закрытии окна.'; return }
            default { Write-Host 'Введите число из меню.' }
        }
    } catch {
        Write-Host ('Диагностика недоступна: ' + $_.Exception.GetType().Name) -ForegroundColor Yellow
        Write-Host 'Работа VPN не изменялась.'
    }
}
