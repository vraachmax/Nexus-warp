# NEXUS Privacy Check 0.5.4 — Windows only, non-elevated, no system changes.
# Default path uses only local APIs. Internet request requires separate numeric consent.
[CmdletBinding()]
param([switch]$SelfTest,[switch]$SnapshotTest)
Set-StrictMode -Version Latest
$ErrorActionPreference='Stop'
$script:Notes=New-Object 'System.Collections.Generic.List[string]'
$script:Records=@{}
function Record([string]$line) {
    Write-Host $line
    [void]$script:Notes.Add($line)
}
function ChosenRoute([string]$target) {
    try {
        $items=@(Find-NetRoute -RemoteIPAddress $target -ErrorAction Stop |
          Where-Object { $_.PSObject.Properties['DestinationPrefix'] -and $_.PSObject.Properties['InterfaceIndex'] -and $_.DestinationPrefix })
        if($items.Count -lt 1) { return [pscustomobject]@{ Id='unknown'; IfIndex=$null } }
        $one=$items[0]
        return [pscustomobject]@{
            Id=([string]$one.InterfaceIndex + '|' + [string]$one.DestinationPrefix)
            IfIndex=[int]$one.InterfaceIndex
        }
    } catch { return [pscustomobject]@{ Id='unknown'; IfIndex=$null } }
}
function Read-Snapshot {
    $v4a=ChosenRoute '1.1.1.1'
    $v4b=ChosenRoute '9.9.9.9'
    $v6=ChosenRoute '2606:4700:4700::1111'
    $has6default='unknown'
    try {
        $routes=@(Get-NetRoute -AddressFamily IPv6 -ErrorAction Stop |
                    Where-Object { $_.DestinationPrefix -eq '::/0' })
        $has6default=if($routes.Count -gt 0){'yes'}else{'no'}
    } catch {}
    $dnsResult='unknown'
    $dnsCount=-1
    $dnsOutside='unknown'
    try {
        $active=@(Get-NetAdapter -ErrorAction Stop | Where-Object { $_.Status -eq 'Up' } | ForEach-Object { $_.ifIndex })
        $configured=@(Get-DnsClientServerAddress -ErrorAction Stop)
        $addresses=New-Object 'System.Collections.Generic.List[string]'
        foreach($item in $configured) {
            if($active -notcontains $item.InterfaceIndex) { continue }
            foreach($server in @($item.ServerAddresses)) {
                if([string]::IsNullOrWhiteSpace($server)){continue}
                $addr=$null
                if([System.Net.IPAddress]::TryParse([string]$server,[ref]$addr)) {
                    if(-not $addresses.Contains([string]$server)){[void]$addresses.Add([string]$server)}
                }
            }
        }
        $dnsCount=$addresses.Count
        $dnsOutside='none-found'
        if($v4a.IfIndex -ne $null) {
            $dnsOutside='same-or-no-route'
            foreach($server in $addresses) {
                $parsed=$null
                [void][System.Net.IPAddress]::TryParse($server,[ref]$parsed)
                if($parsed.IsIPv6LinkLocal -or [System.Net.IPAddress]::IsLoopback($parsed)){continue}
                $dr=ChosenRoute $server
                if($dr.IfIndex -ne $null -and $dr.IfIndex -ne $v4a.IfIndex) {
                    $dnsOutside='different-interface'; break
                }
                if($dr.IfIndex -eq $null) { $dnsOutside='unknown' }
            }
        } else { $dnsOutside='unknown' }
        # Raw configured addresses remain process-memory only; no logging/export.
        $dnsResult='available'
    } catch {}
    return [pscustomobject]@{
        V4a=$v4a.Id; V4b=$v4b.Id; V6=$v6.Id
        V4Index=$v4a.IfIndex; V6Index=$v6.IfIndex
        V6Default=$has6default; DNS=$dnsResult; DNSCount=$dnsCount
        DNSOtherPath=$dnsOutside
    }
}
function Compare-RouteState([string]$a,[string]$b) {
    if($a -eq 'unknown' -or $b -eq 'unknown') {return 'НЕИЗВЕСТНО'}
    if($a -eq $b) {return 'БЕЗ ИЗМЕНЕНИЙ'}
    return 'ИЗМЕНИЛОСЬ'
}
function Review-On($s) {
    Record '--- Состояние при включённом VPN ---'
    if($s.V4a -eq 'unknown' -or $s.V4b -eq 'unknown') {
        Record '[НЕИЗВЕСТНО] Один из IPv4 маршрутов не определился.'
    } elseif($s.V4a -ne $s.V4b) {
        Record '[ВНИМАНИЕ] IPv4 маршруты различаются; возможен split tunneling.'
    } else {
        Record '[ИНФО] Два публичных IPv4 адреса выбрали одинаковый интерфейс.'
    }
    if($s.V6 -eq 'unknown') {
        if($s.V6Default -eq 'no') {
            Record '[НЕИЗВЕСТНО] Маршрут к проверяемому IPv6 не найден, default ::/0 отсутствует.'
        } else {
            Record '[НЕИЗВЕСТНО] IPv6 маршрут не удалось определить.'
        }
    } elseif($s.V4Index -ne $null -and $s.V6Index -ne $s.V4Index) {
        Record '[ВНИМАНИЕ] IPv6 выбирает другой интерфейс, чем IPv4. Возможен обход VPN.'
    } else {
        Record '[ИНФО] Проверенный IPv6 маршрут выбирает тот же интерфейс, что IPv4.'
    }
    if($s.DNS -eq 'unknown') {
        Record '[НЕИЗВЕСТНО] Настройки DNS прочитать не удалось.'
    } else {
        Record ('[ИНФО] DNS-адресов на активных адаптерах: '+$s.DNSCount)
        switch($s.DNSOtherPath) {
            'different-interface' { Record '[ВНИМАНИЕ] Хотя бы один настроенный DNS достижим по иному интерфейсу, чем IPv4. Возможно нарушение ожидаемой политики.' }
            'unknown' {Record '[НЕИЗВЕСТНО] Маршрут до одного или нескольких DNS не удалось определить.'}
            default {Record '[ИНФО] Явный отдельный интерфейс до DNS этим тестом не выявлен.'}
        }
    }
    Record '[ОГРАНИЧЕНИЕ] Таблица маршрутов не доказывает отсутствие DNS/IPv6 утечек.'
}
function Review-Off($on,$off) {
    Record '--- После ручного отключения VPN: только локальные проверки ---'
    Record ('IPv4 маршрут 1.1.1.1: '+(Compare-RouteState $on.V4a $off.V4a))
    Record ('IPv4 маршрут 9.9.9.9: '+(Compare-RouteState $on.V4b $off.V4b))
    Record ('IPv6 маршрут: '+(Compare-RouteState $on.V6 $off.V6))
    if($off.V4a -ne 'unknown' -or $off.V4b -ne 'unknown') {
        Record '[ПРЕДУПРЕЖДЕНИЕ] Без VPN Windows имеет маршрут к внешним IPv4 адресам. Реальная блокировка фаерволом НЕ проверена.'
    } else { Record '[НЕИЗВЕСТНО] Маршрут IPv4 не найден; это НЕ доказывает работу kill switch.' }
    if($off.V6 -ne 'unknown') {
        Record '[ПРЕДУПРЕЖДЕНИЕ] После отключения VPN остаётся выбранный IPv6 маршрут; доступность пакетов не проверена.'
    }
    Record '[ОГРАНИЧЕНИЕ] После отключения VPN не делали ни единого сетевого запроса.'
}
function OptIn-Probes {
    Record 'Дополнительные сетевые проверки: внешние ipify IPv4/IPv6 и DNS запрос microsoft.com.'
    Record 'Сторонние серверы и DNS-резолвер могут увидеть IP или факт запроса.'
    Record 'Если VPN отключён, НЕ подтверждайте: внешние тесты раскрывают обычный IP.'
    $consent=Read-Host 'Если VPN сейчас включён и согласны, введите 9 (иначе Enter)'
    if($consent -ne '9') { Record '[ПРОПУЩЕНО] Внешних запросов нет.'; return }
    foreach($family in @('IPv4','IPv6')) {
        $flag=if($family -eq 'IPv4'){'-4'}else{'-6'}
        $url=if($family -eq 'IPv4'){'https://api4.ipify.org?format=json'}else{'https://api6.ipify.org?format=json'}
        if(-not (Get-Command curl.exe -ErrorAction SilentlyContinue)) {
            Record ('[НЕИЗВЕСТНО] '+$family+': curl.exe отсутствует.'); continue
        }
        try {
            $response = & curl.exe $flag --noproxy '*' --connect-timeout 7 --max-time 12 -fsS $url 2>$null
            if($LASTEXITCODE -ne 0) { throw 'Request failed' }
            $data=($response -join '') | ConvertFrom-Json -ErrorAction Stop
            $address=$null
            if(-not [System.Net.IPAddress]::TryParse([string]$data.ip,[ref]$address)){throw 'Invalid IP'}
            $is4=$address.AddressFamily -eq [System.Net.Sockets.AddressFamily]::InterNetwork
            if(($family -eq 'IPv4') -ne $is4){throw 'Wrong address family'}
            Record ('[СЕТЬ] '+$family+': внешний ответ получен. Публичный IP скрыт в отчёте.')
        } catch {
            Record ('[НЕИЗВЕСТНО] '+$family+': запрос недоступен. Это не подтверждает блокировку.')
        }
    }
    try {
        $rr=@(Resolve-DnsName -Name 'www.microsoft.com' -Type A -DnsOnly -ErrorAction Stop)
        if($rr.Count -gt 0) {Record '[DNS] Разрешение имени прошло. Маршрут DNS-трафика остаётся НЕПРОВЕРЕННЫМ.'}
        else {Record '[НЕИЗВЕСТНО] DNS не вернул ответ.'}
    } catch {Record '[НЕИЗВЕСТНО] DNS-запрос не удался. Утечки этим не опровергнуты.'}
    Record '[ОГРАНИЧЕНИЕ] Внешние проверки одного процесса не подтверждают безопасность всех приложений.'
}
function Test-Fake {
    $on=[pscustomobject]@{V4a='7|0.0.0.0/1'; V4b='7|0.0.0.0/1';V6='10|::/0';V4Index=7;V6Index=10;V6Default='yes';DNS='available';DNSCount=2;DNSOtherPath='different-interface'}
    $off=[pscustomobject]@{V4a='2|0.0.0.0/0';V4b='2|0.0.0.0/0';V6='unknown';V4Index=2;V6Index=$null;V6Default='no';DNS='available';DNSCount=1;DNSOtherPath='same-or-no-route'}
    if((Compare-RouteState $on.V4a $off.V4a) -ne 'ИЗМЕНИЛОСЬ'){throw 'Mismatch change'}
    if((Compare-RouteState $on.V4b $on.V4b) -ne 'БЕЗ ИЗМЕНЕНИЙ'){throw 'Mismatch equality'}
    if((Compare-RouteState $on.V6 $off.V6) -ne 'НЕИЗВЕСТНО'){throw 'Mismatch unknown'}
    Review-On $on
    Review-Off $on $off
    if(-not (($script:Notes -join ' ') -match 'ПРЕДУПРЕЖДЕНИЕ')){throw 'No warning on fallback'}
    Record 'PASS: fake IPv4/IPv6/DNS findings and passive failover report.'
    Record 'NO network probes and no VPN changes were performed in self-test.'
}
if($SelfTest){Test-Fake;exit 0}
if($SnapshotTest) {
    $s=Read-Snapshot
    Review-On $s
    Record 'PASS: Windows local route/DNS APIs queried. No outside network calls.'
    exit 0
}
Record '=========================================================='
Record ' NEXUS PRIVACY CHECK · WINDOWS · ПРОТОТИП'
Record '=========================================================='
Record 'Этот тест не меняет VPN, настройки сети, firewall и файлы.'
Record 'Данные не отправляются NEXUS. Никаких сетевых запросов без согласия.'
Record 'ЗАПУСКАЙТЕ на основной Windows, НЕ в Windows Sandbox.'
Record 'Проверьте, что Nexus VPN уже ВКЛЮЧЁН.'
$choice=Read-Host 'Для начала нажмите 1 (0 = выход)'
if($choice -ne '1'){Record 'Тест отменён.';exit 0}
try {
    $on=Read-Snapshot
    Review-On $on
    $external=Read-Host 'Проверить внешний IPv4, IPv6 и DNS? 1 = показать согласие, 0 = пропустить'
    if($external -eq '1'){OptIn-Probes}
    Record ''
    Record 'Необязательный тест отключения VPN: возможен выход других приложений напрямую.'
    Record 'Если приватность важна, пропустите этот этап. NEXUS VPN не отключает.'
    $drop=Read-Host 'Проверить маршруты после отключения Nexus VPN? 1 = да, 0 = пропустить'
    if($drop -eq '1'){
        Record 'Отключите Nexus VPN ВРУЧНУЮ. Сетевых запросов после этого НЕ будет.'
        $ready=Read-Host 'После отключения введите 1 (любая другая клавиша = отмена)'
        if($ready -eq '1'){
            $off=Read-Snapshot
            Review-Off $on $off
            Record 'Не забудьте вручную ВКЛЮЧИТЬ Nexus VPN снова.'
        }else{Record '[ПРОПУЩЕНО] Проверка отключения VPN.'}
    }else{Record '[ПРОПУЩЕНО] Отключение VPN не проверялось.'}
} catch {
    Record '[ОШИБКА] Системная диагностика не завершена. Это НЕ является доказательством защиты.'
}
Record ''
Record '===== ИТОГ: проверка маршрутов и настроек, НЕ аудит утечек ====='
Record 'DNS через DoH, NRPT, DNS других приложений, IPv6-пакеты и firewall/kill switch не перехватывались.'
Record 'VPN и правила системы не изменены. Результат по внешним сервисам — только при согласии.'
$save=Read-Host 'Сохранить обезличенный итог в файл Downloads? 1 = да, другое = нет'
if($save -eq '1') {
    try {
        $folder=[Environment]::GetFolderPath('UserProfile')
        $downloads=Join-Path $folder 'Downloads'
        if(-not (Test-Path -LiteralPath $downloads -PathType Container)){throw 'Downloads unavailable'}
        $path=Join-Path $downloads 'NEXUS-Privacy-Report.txt'
        # Report only authored interpretations, never interface IDs, IPs, DNS server addresses, tokens.
        $script:Notes | Out-File -FilePath $path -Encoding UTF8 -Force
        Write-Host 'Отчёт сохранён в папку Загрузки: NEXUS-Privacy-Report.txt' -ForegroundColor Green
    } catch { Write-Host 'Не удалось сохранить файл. Текст остаётся в окне.' -ForegroundColor Yellow }
}
Record 'Готово. Если хотите, пришлите только итоговый текст без личных данных.'
