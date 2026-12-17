[CmdletBinding()]
param(
    [Parameter(Mandatory=$true)][string]$Installer,
    [Parameter(Mandatory=$true, ParameterSetName="Network")][string]$ScmProbeIso,
    [Parameter(Mandatory=$true, ParameterSetName="Upgrade")][string]$PreviousInstaller,
    [Parameter(Mandatory=$true, ParameterSetName="VpnHub")][switch]$VerifyVpnHub
)
$ErrorActionPreference = 'Stop'
$installerPath = (Resolve-Path -LiteralPath $Installer).Path
$serviceName = 'NexusNativeController'
$installDir = Join-Path $env:ProgramFiles 'NEXUS Native'
if (Get-Service -Name $serviceName -ErrorAction SilentlyContinue) { throw 'Unexpected existing NEXUS service on clean test runner' }
if ($env:GITHUB_ACTIONS -ne 'true' -or $env:RUNNER_ENVIRONMENT -ne 'github-hosted') {
    throw 'Installer smoke requires a disposable GitHub-hosted runner'
}
function Invoke-Controller([string]$Path,[string]$Method,[object]$Body) {
    $pipe = New-Object IO.Pipes.NamedPipeClientStream('.', 'NexusNativeController.v1', [IO.Pipes.PipeDirection]::InOut, [IO.Pipes.PipeOptions]::Asynchronous, [Security.Principal.TokenImpersonationLevel]::Identification)
    try {
        $pipe.Connect(10000)
        $utf8 = New-Object Text.UTF8Encoding($false)
        $writer = New-Object IO.StreamWriter($pipe,$utf8,4096,$true)
        $reader = New-Object IO.StreamReader($pipe,$utf8,$false,4096,$true)
        $writer.WriteLine((@{path=$Path;method=$Method;body=$Body} | ConvertTo-Json -Compress -Depth 5))
        $writer.Flush()
        $response = $reader.ReadLineAsync()
        if (!$response.Wait(30000)) { throw 'Controller timeout' }
        if (!$response.Result) { throw 'Controller returned no data' }
        return ($response.Result | ConvertFrom-Json)
    } finally { $pipe.Dispose() }
}
function Test-NativeLaunch([int]$ServicePid) {
    $gui = Start-Process -FilePath (Join-Path $installDir 'native\NEXUS-Desktop.exe') -PassThru
    try {
        $deadline = (Get-Date).AddSeconds(25)
        do {
            Start-Sleep -Milliseconds 400
            $gui.Refresh()
            if ($gui.HasExited) { throw 'Native GUI exited during launch' }
        } until ($gui.MainWindowHandle -ne 0 -or (Get-Date) -gt $deadline)
        if ($gui.MainWindowHandle -eq 0) { throw 'Native GUI did not create a window' }
        if (!$gui.CloseMainWindow()) { throw 'Native GUI did not accept close' }
        if (!$gui.WaitForExit(10000)) { throw 'Native GUI failed to close' }
    } finally { if (!$gui.HasExited) { $gui.Kill() } }
    $afterGui = Get-CimInstance Win32_Service -Filter "Name='$serviceName'"
    if ($afterGui.ProcessId -ne $servicePid -or $afterGui.State -ne 'Running') { throw 'GUI exit stopped controller' }
    Write-Host 'PASS: native GUI launch/close and controller survival'
}

if ($VerifyVpnHub) {
    if (Test-Path -LiteralPath $installDir) { throw 'Expected a clean VPN Hub installation directory' }
    $uninstaller = Join-Path $installDir 'Uninstall.exe'
    try {
        $process = Start-Process -FilePath $installerPath -ArgumentList '/S' -Wait -PassThru
        if ($process.ExitCode -ne 0) { throw "VPN Hub installer exit: $($process.ExitCode)" }
        $status = Invoke-Controller 'api/status' 'GET' $null
        if ($status.status -ne 200 -or $status.body.platform -ne 'windows' -or
            @($status.body.profiles).Count -ne 0) { throw 'Expected a fresh VPN Hub controller with an empty profile list' }
        $guest = Invoke-Controller 'api/desktop-space' 'POST' @{action='state';guestApps=$true}
        if ($guest.status -ne 200 -or $guest.body.guest -notin @('stopped','viewer-missing','unavailable')) {
            throw 'App Manager offered a console without a prepared, running guest'
        }
        Write-Host "PASS: installed controller reports guest App Manager unavailable ($($guest.body.guest))"
        Write-Host 'PASS: fresh installed Windows controller with no profiles'
        & (Join-Path $PSScriptRoot 'installed-vpn-hub.ps1') (Join-Path $installDir 'native\NEXUS-Desktop.exe')
        $afterDecline = Invoke-Controller 'api/vpn-tun' 'POST' @{action='state'}
        if ($afterDecline.status -ne 200 -or $afterDecline.body.active -ne $false -or
            $afterDecline.body.adapter -ne $false -or $afterDecline.body.recoveryPending -ne $false -or
            (Get-Process -Name 'xray' -ErrorAction SilentlyContinue)) {
            throw 'The installed controller was not idle after declining the public probe'
        }
        Write-Host 'PASS: real Named Pipe reports idle after declining, with no Xray process or TUN'
        $savedVpc = Invoke-Controller 'api/vpn-catalog' 'POST' @{action='list'}
        if ($savedVpc.status -ne 200 -or @($savedVpc.body.nodes).Count -ne 3 -or
            @($savedVpc.body.sources).Count -ne 3) { throw 'Expected all three accepted secure VLESS nodes in DPAPI' }
        foreach ($label in @('VLESS-local-fixture', 'REALITY-local-fixture', 'UPPER-local-fixture')) {
            $saved = @($savedVpc.body.nodes | Where-Object { $_.label -like "$label*" })
            if ($saved.Count -ne 1 -or $saved[0].engine -ne 'xray' -or $saved[0].protocol -ne 'vless') {
                throw 'Expected distinct saved secure profile with Xray selected'
            }
            $vlessTarget = @{sourceID=$saved[0].sourceID;nodeID=$saved[0].id;consent=$true}
            $validation = Invoke-Controller 'api/vpn-tun' 'POST' ($vlessTarget + @{action='validate-auto'})
            $legacy = Invoke-Controller 'api/vpn-tun' 'POST' ($vlessTarget + @{action='validate'})
            if ($validation.status -ne 200 -or $validation.body.valid -ne $true -or
                $validation.body.engine -ne 'xray' -or $validation.body.active -ne $false -or $legacy.status -ne 400) {
                throw 'Packaged Xray must validate the secure fixture offline with no fallback'
            }
        }
        $tun = Invoke-Controller 'api/vpn-tun' 'POST' @{action='state'}
        if ($tun.status -ne 200 -or $tun.body.active -ne $false -or $tun.body.adapter -ne $false) {
            throw 'Secure import unexpectedly activated TUN'
        }
        Write-Host 'PASS: real Named Pipe resolved all three saved secure profiles and bundled Xray accepted TLS and REALITY offline; no TUN activated'
        $redacted = Invoke-Controller 'api/subscription-preview' 'POST' @{
            link='vless://12345678-1234-1234-1234-123456789abc@diagnostic-fixture.invalid:443?security=tls&type=grpc&mode=multi#REDACTION_SENTINEL'
            consent=$true
        }
        if ($redacted.status -ne 400 -or $redacted.body.diagnostic.malformedParameters -ne 1 -or
            ($redacted.body | ConvertTo-Json -Depth 6) -match 'REDACTION_SENTINEL|diagnostic-fixture|12345678') {
            throw 'Named Pipe did not return a fully redacted diagnostic'
        }
        $securityEvidence = @{}
        foreach ($fixture in @(
            @{name='unprotectedSecurity';query='pcs='},
            @{name='unsupportedSecurity';query='security=REDACTION_SENTINEL&pcs='},
            @{name='incompatibleCertificateOptions';query='security=tls&pcs=&pcs='}
        )) {
            $request = @{
                link=('vless://12345678-1234-1234-1234-123456789abc@diagnostic-fixture.invalid:443?' + $fixture.query + '#REDACTION_SENTINEL')
                consent=$true
            }
            $preview = Invoke-Controller 'api/subscription-preview' 'POST' $request
            $rejected = Invoke-Controller 'api/vpn-catalog' 'POST' ($request + @{action='import'})
            $fields = $preview.body.diagnostic | ConvertTo-Json -Compress
            $category = $fixture.name
            if ($preview.status -ne 400 -or $rejected.status -ne 400 -or
                $preview.body.diagnostic.$category -ne 1 -or
                $fields -cne ($rejected.body.diagnostic | ConvertTo-Json -Compress) -or
                $fields -match 'REDACTION_SENTINEL|diagnostic-fixture|12345678') {
                throw 'Installed controller secure diagnostics did not match or exposed input'
            }
            $securityEvidence[$fixture.name] = $preview.body.diagnostic
        }
        $afterRejections = Invoke-Controller 'api/vpn-catalog' 'POST' @{action='list'}
        if ($afterRejections.status -ne 200 -or
            ($afterRejections.body | ConvertTo-Json -Depth 8 -Compress) -cne ($savedVpc.body | ConvertTo-Json -Depth 8 -Compress)) {
            throw 'Rejected secure import mutated the saved catalogue'
        }
        Write-Host 'PASS: Named Pipe preview and import matched three redacted security categories and left DPAPI catalogue unchanged'
        $fixtureScreens = (New-Item -ItemType Directory -Path 'native-vless-screens' -Force).FullName
        $capture = Start-Process -FilePath (Join-Path $installDir 'native\NEXUS-Desktop.exe') -ArgumentList @('--capture-ui',('"' + $fixtureScreens + '"')) -PassThru
        if (!$capture.WaitForExit(30000)) { $capture.Kill(); throw 'Installed VLESS diagnostic capture timed out' }
        if ($capture.ExitCode -ne 0 -or !(Test-Path -LiteralPath (Join-Path $fixtureScreens 'vpn-subscription-diagnostic.png'))) {
            throw 'Installed diagnostic counts and redaction fixture failed'
        }
        Write-Host 'PASS: installed WPF rendered the combined parse, parameter, security and transport diagnostic fixture'
        @{
            importable=3; relaunchVerified=$true; engine='xray'; validatedSecureModes=@('tls','reality'); offlineConfigValid=$true
            mihomoFallbackRejected=$true; active=$false; previousCatalogPreserved=$true
            rejection=$redacted.body.diagnostic; securityRejections=$securityEvidence
            ordinaryConnect=@{
                manualSelectionAndConsentVerified=$true; consentDeclined=$true; controllerIdleVerified=$true
                blocker='mandatory-public-https-readiness'; tunnelTrafficVerified=$false
                connectedDisconnectCleanupVerified=$false
            }
        } | ConvertTo-Json -Depth 6 | Set-Content -LiteralPath 'vless-import-evidence.json' -Encoding UTF8
    } finally {
        if (Test-Path -LiteralPath $uninstaller) {
            $process = Start-Process -FilePath $uninstaller -ArgumentList '/S' -Wait -PassThru
            if ($process.ExitCode -ne 0) { throw "VPN Hub uninstaller exit: $($process.ExitCode)" }
        }
        if (Get-Service -Name $serviceName -ErrorAction SilentlyContinue) { throw 'VPN Hub service remains after uninstall' }
    }
    return
}

if ($PSCmdlet.ParameterSetName -eq "Upgrade") {
    $previousPath = (Resolve-Path -LiteralPath $PreviousInstaller).Path
    $previousHash = 'FD301D5BFB4B292832B80BD74957F384809D2C71E8A7DF64A59D02382A5F5B52'
    if ((Get-FileHash -LiteralPath $previousPath).Hash -ne $previousHash -or
        (Get-FileHash -LiteralPath $installerPath).Hash -eq $previousHash) {
        throw 'Expected the pinned d37ec9d72997 installer and a distinct upgrade installer'
    }
    $uninstallKey = 'HKLM:\Software\Microsoft\Windows\CurrentVersion\Uninstall\NexusNative'
    $shortcut = Join-Path ([Environment]::GetFolderPath('CommonPrograms')) 'NEXUS Native\NEXUS.lnk'
    $controller = Join-Path $installDir 'native\NEXUS-Connect.exe'
    $uninstaller = Join-Path $installDir 'Uninstall.exe'
    $sentinel = Join-Path $installDir 'lifecycle-unowned.txt'
    $sentinelText = 'Unrelated synthetic file at install root'
    $verifyRemoval = $false
    if ((Test-Path -LiteralPath $installDir) -or (Test-Path -LiteralPath $uninstallKey) -or
        (Test-Path -LiteralPath $shortcut)) { throw 'Expected a clean installer fixture' }

    function Install-Preview([string]$Path) {
        $process = Start-Process -FilePath $Path -ArgumentList '/S' -Wait -PassThru
        if ($process.ExitCode -ne 0) { throw "Installer exit: $($process.ExitCode)" }
        $service = Get-CimInstance Win32_Service -Filter "Name='$serviceName'"
        if (!$service -or $service.State -ne 'Running' -or $service.StartMode -ne 'Auto' -or !$service.ProcessId) {
            throw 'Installed automatic service is not running'
        }
        foreach ($installedPath in @($controller, $uninstaller, $shortcut, $uninstallKey, (Join-Path $installDir 'native\NEXUS-Desktop.exe'))) {
            if (!(Test-Path -LiteralPath $installedPath)) { throw "Missing installed file or registration: $installedPath" }
        }
        $registration = Get-ItemProperty -LiteralPath $uninstallKey
        if ($registration.UninstallString -ne ('"' + $uninstaller + '"')) { throw 'Invalid uninstall registration' }
        $status = Invoke-Controller 'api/status' 'GET' $null
        if ($status.status -ne 200 -or $status.body.platform -ne 'windows') { throw 'Invalid installed controller status' }
        return $service
    }

    try {
        $previous = Install-Preview $previousPath
        $previousControllerHash = (Get-FileHash -LiteralPath $controller).Hash
        $testLink = 'vless://12345678-1234-1234-1234-123456789abc@198.19.64.3:443?security=tls#CatalogSmoke'
        $catalog = Invoke-Controller 'api/vpn-catalog' 'POST' @{action='import';link=$testLink;consent=$true}
        if ($catalog.status -ne 200 -or $catalog.body.nodes.Count -ne 1 -or $catalog.body.sources.Count -ne 1) { throw 'Predecessor catalog import failed' }
        $catalogID = $catalog.body.sources[0].id
        $nodeID = $catalog.body.nodes[0].id
        Write-Host 'PASS: clean install and live IPC on preview d37ec9d7299796a5decf9220291884725cc1b471'

        Set-Content -LiteralPath $sentinel -Value $sentinelText
        $service = Install-Preview $installerPath
        $servicePid = $service.ProcessId
        if ($servicePid -eq $previous.ProcessId -or (Get-FileHash -LiteralPath $controller).Hash -eq $previousControllerHash) {
            throw 'Upgrade did not replace and start a different controller binary'
        }
        $catalog = Invoke-Controller 'api/vpn-catalog' 'POST' @{action='list'}
        if ($catalog.status -ne 200 -or $catalog.body.sources.Count -ne 1 -or
            $catalog.body.nodes.Count -ne 1 -or $catalog.body.sources[0].id -ne $catalogID -or
            $catalog.body.nodes[0].id -ne $nodeID -or $catalog.body.nodes[0].label -notlike 'CatalogSmoke*198.19.64.3:443') {
            throw 'Upgrade did not preserve the synthetic catalog and stable IDs'
        }
        Write-Host 'PASS: in-place upgrade replaced the controller and preserved the synthetic catalog through actual IPC'
        Test-NativeLaunch $servicePid
        $sid = [Security.Principal.WindowsIdentity]::GetCurrent().User.Value
        $sha = [Security.Cryptography.SHA256]::Create()
        try {
            $owner = [BitConverter]::ToString($sha.ComputeHash([Text.Encoding]::UTF8.GetBytes($sid))).Replace('-','').ToLowerInvariant()
        } finally { $sha.Dispose() }
        $serviceData = Join-Path $env:SystemRoot 'System32\config\systemprofile\AppData\Roaming\nexus-native-service'
        $retainedCatalog = Join-Path $serviceData "vpn-catalogs\$owner\catalog.dpapi"
        $retainedHash = (Get-FileHash -LiteralPath $retainedCatalog -ErrorAction Stop).Hash
        $verifyRemoval = $true
    } finally {
        if ($verifyRemoval -and !(Test-Path -LiteralPath $uninstaller)) { throw 'Installed uninstaller is missing' }
        if (Test-Path -LiteralPath $uninstaller) {
            $process = Start-Process -FilePath $uninstaller -ArgumentList '/S' -Wait -PassThru
            if ($process.ExitCode -ne 0) { throw "Uninstaller exit: $($process.ExitCode)" }
        }
        if (Get-Service -Name $serviceName -ErrorAction SilentlyContinue) { throw 'Service still registered after uninstall' }
        if ($verifyRemoval) {
            if ((Test-Path -LiteralPath $uninstallKey) -or (Test-Path -LiteralPath (Split-Path -Parent $shortcut))) {
                throw 'NEXUS uninstall registration or shortcut remains'
            }
            $remaining = @(Get-ChildItem -LiteralPath $installDir -Force)
            if ($remaining.Count -ne 1 -or $remaining[0].FullName -ne $sentinel -or
                (Get-Content -LiteralPath $sentinel) -cne $sentinelText) {
                throw 'Uninstall left NEXUS files or modified the unrelated fixture file'
            }
            if ((Get-FileHash -LiteralPath $retainedCatalog -ErrorAction Stop).Hash -ne $retainedHash) {
                throw 'Uninstall modified the retained encrypted catalog'
            }
            Write-Host 'PASS: uninstall removed NEXUS service, registration, shortcut and owned files; unrelated file and encrypted catalog retained'
        }
    }
    return
}

. (Join-Path $PSScriptRoot 'scm-probe.ps1')
$probeIso = (Resolve-Path -LiteralPath $ScmProbeIso).Path
$fixture = $null
try {
    $process = Start-Process -FilePath $installerPath -ArgumentList '/S' -Wait -PassThru
    if ($process.ExitCode -ne 0) { throw "Installer exit: $($process.ExitCode)" }
    if (!(Test-Path -LiteralPath (Join-Path $installDir 'native\NEXUS-Desktop.exe'))) { throw 'Native EXE missing' }
    $service = Get-CimInstance Win32_Service -Filter "Name='$serviceName'"
    if (!$service -or $service.State -ne 'Running') { throw 'Service not running' }
    $servicePid = $service.ProcessId
    $status = Invoke-Controller 'api/status' 'GET' $null
    if ($status.status -ne 200 -or $status.body.platform -ne 'windows') { throw 'Invalid controller status' }
    $testLink = 'vless://12345678-1234-1234-1234-123456789abc@example.com:443?security=tls#CatalogSmoke'
    $catalog = Invoke-Controller 'api/vpn-catalog' 'POST' @{action='import';link=$testLink;consent=$true}
    if ($catalog.status -ne 200 -or $catalog.body.nodes.Count -ne 1 -or $catalog.body.sources.Count -ne 1) { throw 'Catalog import failed' }
    $catalogID = $catalog.body.sources[0].id
    $tunCheck = Invoke-Controller 'api/vpn-tun' 'POST' @{action='validate';sourceID=$catalogID;nodeID=$catalog.body.nodes[0].id;consent=$true}
    if ($tunCheck.status -ne 200 -or !$tunCheck.body.valid -or $tunCheck.body.active) { throw "Packaged Mihomo TUN config validation failed: $($tunCheck.status)" }
    Write-Host "PASS: packaged Mihomo parses generated TUN config without activating network"
    if ($catalog.body.nodes[0].engine -ne "xray") { throw "VLESS auto engine mismatch" }
    $auto = Invoke-Controller 'api/vpn-tun' 'POST' @{action='validate-auto';sourceID=$catalogID;nodeID=$catalog.body.nodes[0].id;consent=$true}
    if ($auto.status -ne 200 -or $auto.body.engine -ne "xray" -or !$auto.body.valid -or $auto.body.active) { throw "Automatic Xray runtime configuration validation failed" }
    foreach ($transport in @('xhttp','httpupgrade')) {
        $transportLink = "vless://12345678-1234-1234-1234-123456789abc@example.com:443?security=tls&type=$transport&path=%2Fvpn"
        $added = Invoke-Controller 'api/vpn-catalog' 'POST' @{action='import';link=$transportLink;consent=$true}
        if ($added.status -ne 200) { throw "Transport catalog import failed: $transport" }
        $entry = @($added.body.sources | Where-Object { $_.id -ne $catalogID })
        if ($entry.Count -ne 1) { throw 'Transport catalog source mismatch' }
        $row = @($added.body.nodes | Where-Object { $_.sourceID -eq $entry[0].id })
        if ($row.Count -ne 1) { throw 'Transport catalog node mismatch' }
        $checked = Invoke-Controller 'api/vpn-tun' 'POST' @{action='validate';sourceID=$entry[0].id;nodeID=$row[0].id;consent=$true}
        if ($checked.status -ne 200 -or !$checked.body.valid -or $checked.body.active) { throw "Packaged engine rejected $transport" }
        $xrayChecked = Invoke-Controller 'api/vpn-tun' 'POST' @{action='validate-xray';sourceID=$entry[0].id;nodeID=$row[0].id;consent=$true}
        if ($xrayChecked.status -ne 200 -or !$xrayChecked.body.valid -or $xrayChecked.body.active -or $xrayChecked.body.engine -ne 'xray') { throw "Packaged Xray rejected $transport" }
        Write-Host "PASS: packaged Xray parses native TUN for $transport (no activation)"
        $deleted = Invoke-Controller 'api/vpn-catalog' 'POST' @{action='remove';sourceID=$entry[0].id;consent=$true}
        if ($deleted.status -ne 200) { throw 'Transport fixture cleanup failed' }
        Write-Host "PASS: packaged engine accepts $transport configuration (no network activation)"
    }
    $ssLink = 'ss://aes-256-gcm:test-password@example.com:8388#AutoMihomo'
    $ss = Invoke-Controller 'api/vpn-catalog' 'POST' @{action='import';link=$ssLink;consent=$true}
    if ($ss.status -ne 200) { throw 'Mihomo fixture import failed' }
    $ssRow = @($ss.body.nodes | Where-Object { $_.protocol -eq 'ss' })
    if ($ssRow.Count -ne 1 -or $ssRow[0].engine -ne 'mihomo') { throw 'SS auto engine mismatch' }
    $ssCheck = Invoke-Controller 'api/vpn-tun' 'POST' @{action='validate-auto';sourceID=$ssRow[0].sourceID;nodeID=$ssRow[0].id;consent=$true}
    if ($ssCheck.status -ne 200 -or $ssCheck.body.engine -ne 'mihomo' -or $ssCheck.body.active) { throw 'Automatic Mihomo runtime config validation failed' }
    $ssRemoved = Invoke-Controller 'api/vpn-catalog' 'POST' @{action='remove';sourceID=$ssRow[0].sourceID;consent=$true}
    if ($ssRemoved.status -ne 200) { throw 'Mihomo fixture cleanup failed' }
    Write-Host 'PASS: automatic per-node Xray/Mihomo selection and installed runtime config validation'
    $cryptKey = Invoke-Controller 'api/vpn-catalog' 'POST' @{action='crypt-key';consent=$true}
    if ($cryptKey.status -ne 200 -or $cryptKey.body.publicKey.Length -ne 43) { throw 'NEXUS Crypt public key failed' }
    $cryptKeyAgain = Invoke-Controller 'api/vpn-catalog' 'POST' @{action='crypt-key';consent=$true}
    if ($cryptKeyAgain.body.publicKey -ne $cryptKey.body.publicKey) { throw 'NEXUS Crypt key changed' }
    $cryptFixture = 'vless://12345678-1234-1234-1234-123456789abc@example.com:8443?security=tls#CryptSmoke'
    $issuerDir = Join-Path $env:RUNNER_TEMP ('nexus-issuer-' + [Guid]::NewGuid().ToString('N'))
    New-Item -ItemType Directory -Path $issuerDir | Out-Null
    try {
        $issuer = Join-Path $issuerDir 'issuer.exe'
        go build -o $issuer ./cmd/nexus-crypt
        if ($LASTEXITCODE -ne 0) { throw 'Issuer build failed' }
        $inputFile = Join-Path $issuerDir 'input.txt'
        $outputFile = Join-Path $issuerDir 'output.txt'
        $errFile = Join-Path $issuerDir 'error.txt'
        [IO.File]::WriteAllText($inputFile, $cryptFixture, (New-Object Text.UTF8Encoding($false)))
        $issuerArgs = @('-recipient', $cryptKey.body.publicKey, '-days', '1')
        $issueProcess = Start-Process -FilePath $issuer -ArgumentList $issuerArgs -RedirectStandardInput $inputFile -RedirectStandardOutput $outputFile -RedirectStandardError $errFile -Wait -PassThru
        if ($issueProcess.ExitCode -ne 0) { throw 'NEXUS Crypt issuer rejected fixture' }
        $token = [IO.File]::ReadAllText($outputFile).Trim()
    } finally { Remove-Item -LiteralPath $issuerDir -Recurse -Force }
    if ($token -notlike 'nexus://crypt1/*') { throw 'NEXUS Crypt issuance failed' }
    $encrypted = Invoke-Controller 'api/vpn-catalog' 'POST' @{action='import';link=$token;consent=$true}
    if ($encrypted.status -ne 200) { throw 'NEXUS Crypt import failed' }
    $cryptSource = @($encrypted.body.sources | Where-Object {$_.label -eq 'NEXUS Crypt'})
    if ($cryptSource.Count -ne 1) { throw 'NEXUS Crypt source missing' }
    $cryptNode = @($encrypted.body.nodes | Where-Object {$_.sourceID -eq $cryptSource[0].id})
    if ($cryptNode.Count -ne 1 -or $cryptNode[0].engine -ne 'xray') { throw 'NEXUS Crypt engine mismatch' }
    $cryptRefreshed = Invoke-Controller 'api/vpn-catalog' 'POST' @{action='refresh';sourceID=$cryptSource[0].id;consent=$true}
    if ($cryptRefreshed.status -ne 200) { throw 'NEXUS Crypt refresh failed' }
    $cryptRemoved = Invoke-Controller 'api/vpn-catalog' 'POST' @{action='remove';sourceID=$cryptSource[0].id;consent=$true}
    if ($cryptRemoved.status -ne 200) { throw 'NEXUS Crypt fixture cleanup failed' }
    Write-Host 'PASS: NEXUS Crypt issue, DPAPI key, import, refresh and remove'
    $listed = Invoke-Controller 'api/vpn-catalog' 'POST' @{action='list'}
    if ($listed.status -ne 200 -or $listed.body.sources[0].id -ne $catalogID) { throw 'Catalog restore failed' }
    $rejectedCatalog = Invoke-Controller 'api/vpn-catalog' 'POST' @{
        action='import';link='fixture-unsupported-format';consent=$true
    }
    if ($rejectedCatalog.status -ne 400 -or $rejectedCatalog.body.code -ne 'catalog-input' -or
        $rejectedCatalog.body.error -like '*fixture-unsupported-format*') { throw 'Expected a safe import diagnostic' }
    $validPreview = Invoke-Controller 'api/subscription-preview' 'POST' @{
        link='vless://12345678-1234-1234-1234-123456789abc@diagnostic-fixture.invalid:443?security=tls#REDACTION_SENTINEL';consent=$true
    }
    $rejectedLink = 'vless://12345678-1234-1234-1234-123456789abc@diagnostic-fixture.invalid:443?security=tls&type=fixture-unknown#REDACTION_SENTINEL'
    $rejectedPreview = Invoke-Controller 'api/subscription-preview' 'POST' @{link=$rejectedLink;consent=$true}
    $rejectedTransport = Invoke-Controller 'api/vpn-catalog' 'POST' @{action='import';link=$rejectedLink;consent=$true}
    if ($validPreview.status -ne 200 -or $validPreview.body.diagnostic.importable -ne 1 -or $validPreview.body.connected -ne $false -or
        $rejectedPreview.status -ne 400 -or $rejectedTransport.status -ne 400 -or
        $rejectedPreview.body.diagnostic.reason -ne 'no-valid-servers' -or
        $rejectedPreview.body.diagnostic.unsupportedTransport -ne 1 -or
        $rejectedTransport.body.diagnostic.unsupportedTransport -ne 1 -or
        ($validPreview,$rejectedPreview,$rejectedTransport | ConvertTo-Json -Depth 8) -match 'REDACTION_SENTINEL|diagnostic-fixture|12345678') {
        throw 'Redacted preview/import diagnostics did not agree'
    }
    Write-Host 'PASS: installed Named Pipe preview and import agree on rejected transport; accepted preview and failure diagnostics are redacted'
    $afterRejection = Invoke-Controller 'api/vpn-catalog' 'POST' @{action='list'}
    if ($afterRejection.status -ne 200 -or $afterRejection.body.sources.Count -ne $listed.body.sources.Count -or
        $afterRejection.body.nodes.Count -ne $listed.body.nodes.Count -or
        $afterRejection.body.sources[0].id -ne $catalogID -or
        $afterRejection.body.nodes[0].id -ne $listed.body.nodes[0].id) { throw 'Rejected import changed saved catalog' }
    Write-Host 'PASS: installed authenticated IPC rejected synthetic import with a safe diagnostic and preserved the DPAPI catalog'
    $updated = Invoke-Controller 'api/vpn-catalog' 'POST' @{action='refresh';sourceID=$catalogID;consent=$true}
    if ($updated.status -ne 200 -or $updated.body.sources.Count -ne 1 -or $updated.body.sources[0].id -ne $catalogID) { throw 'Catalog refresh failed' }
    $removed = Invoke-Controller 'api/vpn-catalog' 'POST' @{action='remove';sourceID=$catalogID;consent=$true}
    if ($removed.status -ne 200 -or $removed.body.sources.Count -ne 0) { throw 'Catalog removal failed' }
    Write-Host 'PASS: authenticated catalog persistence, refresh and removal'
    $forbidden = Invoke-Controller 'api/bootstrap' 'GET' $null
    if ($forbidden.status -ne 404) { throw 'Legacy bootstrap unexpectedly exposed' }
    $guest = Invoke-Controller 'api/desktop-space' 'POST' @{action='state'}
    if ($guest.status -ne 200 -or $guest.body.connected -ne $false) { throw 'Unexpected guest state' }
    $service = Get-CimInstance Win32_Service -Filter "Name='$serviceName'"
    if ($service.ProcessId -ne $servicePid -or $service.State -ne 'Running') { throw 'Service did not survive client disconnect' }
    $screens = Join-Path (Get-Location) 'native-screens'
    New-Item -ItemType Directory -Path $screens -Force | Out-Null
    $capture = Start-Process -FilePath (Join-Path $installDir 'native\NEXUS-Desktop.exe') -ArgumentList @('--capture-ui',('"' + $screens + '"')) -PassThru
    if (!$capture.WaitForExit(30000)) { $capture.Kill(); throw 'WPF capture timed out' }
    if ($capture.ExitCode -ne 0) { throw 'WPF capture failed' }
    foreach ($screen in @('vpn.png','space.png','settings.png','vpn-fit.png','space-fit.png','settings-fit.png')) {
        if (!(Test-Path -LiteralPath (Join-Path $screens $screen))) { throw "Missing WPF screen $screen" }
    }
    foreach ($screen in @('vpn-subscription-pending.png','vpn-subscription-failure.png','vpn-subscription-large.png','vpn-subscription-diagnostic.png')) {
        if (!(Test-Path -LiteralPath (Join-Path $screens $screen))) { throw "Missing installed subscription fixture screen $screen" }
    }
    Write-Host 'PASS: installed WPF subscription DTO fixture rendered regions, kept the catalog interactive while pending, preserved selection after partial/rejected replies, and rendered 2000 entries without connecting'
    Write-Host 'PASS: installed WPF renders matching redacted preview and import diagnostics and rejects out-of-range counts'
    $layoutFailures = @()
    foreach ($page in @('vpn','space','settings')) {
        $layoutPath = Join-Path $screens "$page-layout.json"
        if (!(Test-Path -LiteralPath $layoutPath)) { throw "Missing layout report: $page" }
        $layout = Get-Content -Raw -LiteralPath $layoutPath | ConvertFrom-Json
        # Default state must fit the reference canvas. Expanded forms may scroll.
        Write-Host "Layout ${page}: viewport $($layout.viewport), overflow $($layout.overflow) logical px"
        if ($layout.overflow -gt 3) { $layoutFailures += "Reference layout overflow in ${page}: $($layout.overflow) logical px" }
        foreach ($card in $layout.cards) {
            if ($card.x -lt 0 -or $card.y -lt 0 -or ($card.x+$card.width) -gt 1536 -or ($card.y+$card.height) -gt 960) { $layoutFailures += "Off-canvas card in ${page}: $($card.name)" }
            if ($card.y -lt ($layout.viewportTop - 1) -or ($card.y+$card.height) -gt ($layout.viewportBottom + 1)) { $layoutFailures += "Clipped viewport card in ${page}: $($card.name)" }
        }
    }
    if (!(Test-Path -LiteralPath (Join-Path $screens 'space-narrow.png'))) { throw 'Missing narrow AI Space capture' }
    $spaceAdd = Get-Content -Raw -LiteralPath (Join-Path $screens 'space-add-layout.json') | ConvertFrom-Json
    foreach ($mode in @('logical','fit','narrow')) {
        $bounds = $spaceAdd.$mode
        Write-Host ("AI Space Add app {0}: x={1:F2} y={2:F2} size={3:F2}x{4:F2} viewport={5}x{6}" -f
            $mode,$bounds.x,$bounds.y,$bounds.width,$bounds.height,$bounds.viewportWidth,$bounds.viewportHeight)
    }
    if (!(Test-Path -LiteralPath (Join-Path $screens 'vpn-design-fixture.png'))) { throw 'Missing populated list visual fixture' }
    if (!(Test-Path -LiteralPath (Join-Path $screens 'vpn-import-fixture.png'))) { throw 'Missing expanded import visual fixture' }
    if ($layoutFailures.Count -gt 0) { throw ($layoutFailures -join '; ') }
    Write-Host 'PASS: default native layouts fit reference canvas'
    Test-NativeLaunch $servicePid
    # Disposable runner only. Arm through the installed service. Use a reserved
    # address and stop the actual child before the connection could succeed.
    $guard = Join-Path $installDir 'native\NexusWfpGuard.exe'
    $fixture = Start-ScmProbeFixture $probeIso (Join-Path (Get-Location) 'scm-probe-evidence')
    function Test-Probe([string]$Phase) {
        $started = [DateTime]::UtcNow
        $client = [Net.Sockets.TcpClient]::new()
        $connected = $false
        $socket = $null
        $probeError = $null
        try {
            $connected = $client.ConnectAsync($fixture.Address, $fixture.Port).Wait(2000) -and $client.Connected
            $socket = [string]$client.Client.LocalEndPoint
        } catch { $probeError = $_.Exception.GetBaseException().GetType().Name }
        finally { $client.Dispose() }
        # The ETL observes every probe. Keep normally blocked polling iterations
        # on the fast path. Snapshot unusual success before the original throw.
        Write-ScmProbeEvidence $fixture $guard $Phase $started $connected $socket $probeError ($Phase -ne 'scm-recovery' -or $connected)
        return $connected
    }
    if (!(Test-Probe 'before-arming')) { throw 'TCP control unavailable before arming' }
    $link = 'vless://12345678-1234-1234-1234-123456789abc@198.19.64.3:443?security=tls#GuardSmoke'
    $imported = Invoke-Controller 'api/vpn-catalog' 'POST' @{action='import';link=$link;consent=$true}
    $row = @($imported.body.nodes | Where-Object label -like 'GuardSmoke*198.19.64.3:443')
    if ($row.Count -ne 1) { throw 'Protected test node missing' }
    # Independent emergency cleanup if the worker loses contact with Actions.
    $rollback = Start-Process powershell.exe -ArgumentList "-NoProfile -Command `"Start-Sleep 150; & '$guard' clear`"" -PassThru
    try {
        function Start-GuardedAttempt {
            Start-Job -ArgumentList ((Get-Item Function:\Invoke-Controller).Definition),$row[0].sourceID,$row[0].id -ScriptBlock {
                param($definition,$source,$node)
                Set-Item Function:\Invoke-Controller ([scriptblock]::Create($definition))
                Invoke-Controller 'api/vpn-tun' 'POST' @{action='connect-protected';sourceID=$source;nodeID=$node;consent=$true}
            }
        }
        function Wait-GuardedCore([string[]]$expectedCounts) {
            $deadline = (Get-Date).AddSeconds(24)
            do {
                $count = & $guard status
                $engine = Get-Process -Name xray -ErrorAction SilentlyContinue | Where-Object Path -eq (Join-Path $installDir 'native\xray.exe')
                if ($engine -and $count -in $expectedCounts) { break }
                Start-Sleep -Milliseconds 100
            } until ((Get-Date) -gt $deadline)
            if (!$engine -or $count -notin $expectedCounts) { throw 'Service failed to pre-arm and launch verified Xray' }
            return $engine
        }
        $request = Start-GuardedAttempt
        $engine = Wait-GuardedCore @('5','7')
        $engine | Stop-Process -Force
        Wait-Job $request -Timeout 18 | Out-Null
        if ((Test-Probe 'after-core-exit') -or (& $guard status) -notin @('5','7')) { throw 'Guard lost after engine exit' }
        $off = Invoke-Controller 'api/vpn-tun' 'POST' @{action='disconnect';consent=$true}
        if ($off.status -ne 200 -or (& $guard status) -ne '0' -or !(Test-Probe 'after-core-owner-release')) { throw 'Owner release after core exit failed' }

        # This time the controller dies with a live core and both LUID permits.
        $request = Start-GuardedAttempt
        $engine = Wait-GuardedCore @('7')
        $childId = $engine.Id
        Write-ScmProbeEvidence $fixture $guard 'before-scm-kill' ([DateTime]::UtcNow) $null '' ''
        Stop-Process -Id $servicePid -Force
        $deadline = (Get-Date).AddSeconds(45)
        do {
            if (Test-Probe 'scm-recovery') { throw 'Direct TCP reached its destination during SCM recovery' }
            Start-Sleep -Milliseconds 250
            $restarted = Get-CimInstance Win32_Service -Filter "Name='$serviceName'"
        } until (($restarted.State -eq 'Running' -and $restarted.ProcessId -ne $servicePid) -or (Get-Date) -gt $deadline)
        if ($restarted.State -ne 'Running' -or !$restarted.ProcessId -or $restarted.ProcessId -eq $servicePid) { throw 'SCM recovery failed' }
        $state = Invoke-Controller 'api/vpn-tun' 'POST' @{action='state'}
        if ($state.status -ne 200 -or !$state.body.recoveryPending -or $state.body.active) { throw 'Protected recovery journal missing after service crash' }
        if (Get-Process -Id $childId -ErrorAction SilentlyContinue) { throw 'Orphaned core after service exit' }
        if ((Test-Probe 'after-scm-restart') -or (& $guard status) -ne '5') { throw 'Invalid protected policy after service recovery' }
        $off = Invoke-Controller 'api/vpn-tun' 'POST' @{action='disconnect';consent=$true}
        if ($off.status -ne 200 -or (& $guard status) -ne '0' -or !(Test-Probe 'after-scm-owner-release')) { throw 'Intentional disconnect failed to restore TCP' }
        Write-Host 'PASS: SCM recovered with live child terminated, LUID permits revoked and direct TCP blocked until owner release'
        # Reproduce persistent WFP objects left without their owner journal.
        Stop-Service -Name $serviceName -ErrorAction Stop
        & $guard arm (Join-Path $installDir 'native\xray.exe') '198.19.64.3' 443 tcp
        if ($LASTEXITCODE -ne 0) { throw 'Orphan policy fixture failed' }
        Start-Service -Name $serviceName -ErrorAction Stop
        $state = Invoke-Controller 'api/vpn-tun' 'POST' @{action='state'}
        if ($state.status -ne 200 -or !$state.body.recoveryPending) { throw 'Missing owner journal was treated as clean' }
        $off = Invoke-Controller 'api/vpn-tun' 'POST' @{action='disconnect';consent=$true}
        if ($off.status -ne 409 -or (& $guard status) -ne '5' -or (Test-Probe 'ownerless-guard')) { throw 'Ownerless WFP rules were released' }
        & $guard clear
        if ($LASTEXITCODE -ne 0) { throw 'Administrative release failed' }
        $off = Invoke-Controller 'api/vpn-tun' 'POST' @{action='disconnect';consent=$true}
        if ($off.status -ne 200 -or $off.body.recoveryPending -or !(Test-Probe 'after-admin-release')) { throw 'Recovery after administrative release failed' }
        Write-Host 'PASS: ownerless WFP policy retained until administrative recovery'
    } finally {
        & $guard clear
        if ($LASTEXITCODE -eq 0 -and !$rollback.HasExited) { $rollback.Kill() }
    }
    Write-Host 'PASS: installer, SCM, IPC, GUI lifecycle and service crash recovery'
} finally {
    if ($fixture) { Stop-ScmProbeFixture $fixture }
    $uninstaller = Join-Path $installDir 'Uninstall.exe'
    if (Test-Path -LiteralPath $uninstaller) {
        $process = Start-Process -FilePath $uninstaller -ArgumentList '/S' -Wait -PassThru
        if ($process.ExitCode -ne 0) { throw "Uninstaller exit: $($process.ExitCode)" }
    }
    if (Get-Service -Name $serviceName -ErrorAction SilentlyContinue) { throw 'Service still registered after uninstall' }
}
