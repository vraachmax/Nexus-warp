foreach ($site in 'https://chatgpt.com/','https://claude.ai/') {
    try {
        $r = Invoke-WebRequest $site -Method Get -Proxy 'http://192.168.231.1:7898' -UseBasicParsing -TimeoutSec 12
        Write-Output "$site HTTP $([int]$r.StatusCode)"
    } catch { if ($_.Exception.Response) { Write-Output "$site HTTP $([int]$_.Exception.Response.StatusCode)" } else {Write-Output "$site unavailable"} }
}
Write-Output 'HTTP reachability only. Account access and service-side telemetry are separate.'
if ((Read-Host 'Показать выходной IP? Запрос через шлюз получит api.ipify.org. Y/N') -eq 'Y') {
    try {
        $observed = Invoke-RestMethod 'https://api.ipify.org?format=json' -Proxy 'http://192.168.231.1:7898' -TimeoutSec 10
        Write-Output "IP, полученный сервисом проверки: $($observed.ip)"
    } catch { Write-Output 'Не удалось определить внешний IP через шлюз.' }
}
Read-Host 'Enter to close'
