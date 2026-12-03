# Test fixture only. Run on a disposable GitHub-hosted Windows runner.
function Start-ScmProbeFixture([string]$Iso, [string]$Evidence, [switch]$RetryDns) {
    $fixture = [pscustomobject]@{
        Name = "NexusScmProbe-$PID"
        Evidence = $Evidence
        Address = [Net.IPAddress]::Parse('198.19.64.2')
        Port = 18080
        InterfaceIndex = 0
        Switch = $false
        Vm = $false
        Filter = $false
        Capture = $false
        Serial = $null
        SerialLog = $null
        SerialCopy = $null
    }
    try {
        $null = New-Item -ItemType Directory -Force $Evidence
        $null = New-VMSwitch -Name $fixture.Name -SwitchType Internal
        $fixture.Switch = $true
        $nic = Get-NetAdapter -Name "vEthernet ($($fixture.Name))"
        $fixture.InterfaceIndex = $nic.ifIndex
        $null = New-NetIPAddress -InterfaceIndex $nic.ifIndex -IPAddress '198.19.64.1' -PrefixLength 24
        if ($RetryDns) {
            $null = New-NetIPAddress -InterfaceIndex $nic.ifIndex -AddressFamily IPv6 -IPAddress 'fd23:4e58:53::1' -PrefixLength 64 -PolicyStore ActiveStore
        }
        # Scope the fixture addresses to this switch. If Windows cannot select
        # that interface, never send a test connection through the default NIC.
        foreach ($address in @('198.19.64.2', '198.19.64.3')) {
            $null = New-NetRoute -DestinationPrefix "$address/32" -InterfaceIndex $nic.ifIndex -NextHop '0.0.0.0' -PolicyStore ActiveStore
            $null = New-NetNeighbor -InterfaceIndex $nic.ifIndex -IPAddress $address -LinkLayerAddress '00-15-5D-7E-64-02' -State Permanent -PolicyStore ActiveStore
        }
        $null = New-VM -Name $fixture.Name -Generation 1 -MemoryStartupBytes 768MB -SwitchName $fixture.Name -NoVHD
        $fixture.Vm = $true
        Set-VMNetworkAdapter -VMName $fixture.Name -StaticMacAddress '00155D7E6402'
        $dvd = Get-VMDvdDrive -VMName $fixture.Name
        if ($dvd) { $dvd | Set-VMDvdDrive -Path $Iso }
        else { Add-VMDvdDrive -VMName $fixture.Name -Path $Iso }
        Set-VMBios -VMName $fixture.Name -StartupOrder @('CD','IDE','LegacyNetworkAdapter','Floppy')
        Set-VMComPort -VMName $fixture.Name -Number 1 -Path "\\.\pipe\$($fixture.Name)-serial"
        Start-VM -Name $fixture.Name
        $fixture.Serial = [IO.Pipes.NamedPipeClientStream]::new('.', "$($fixture.Name)-serial", [IO.Pipes.PipeDirection]::In, [IO.Pipes.PipeOptions]::Asynchronous)
        $fixture.Serial.Connect(5000)
        $fixture.SerialLog = [IO.File]::Create((Join-Path $Evidence 'peer-boot.txt'))
        $fixture.SerialCopy = $fixture.Serial.CopyToAsync($fixture.SerialLog)
        $filterList = (pktmon filter list | Out-String)
        $filterExit = $LASTEXITCODE
        $filterList | Out-File (Join-Path $Evidence 'initial-filters.txt') -Encoding utf8
        $emptyFilters = [string]::IsNullOrWhiteSpace($filterList) -or
            $filterList.Trim() -match '(?i)^(?:no (?:packet )?filters(?: (?:are )?(?:configured|present|registered|found))?\.?|filter list is empty\.?|(?:packet )?filters:\s*(?:none|0))$'
        if ($filterExit -ne 0 -or !$emptyFilters) {
            throw "Expected no existing Packet Monitor filters (exit $filterExit): $($filterList.Trim())"
        }
        $transport = 'TCP'
        $capturePort = $fixture.Port
        if ($RetryDns) {
            $transport = 'UDP'
            $capturePort = 53
        }
        pktmon filter add $fixture.Name -i $fixture.Address.IPAddressToString -t $transport -p $capturePort | Out-Host
        if ($LASTEXITCODE) { throw 'Cannot add SCM probe capture filter' }
        $fixture.Filter = $true
        if ($RetryDns) {
            pktmon filter add "$($fixture.Name)-IPv6" -i 'fd23:4e58:53::2' -t UDP -p 53 | Out-Host
            if ($LASTEXITCODE) { throw 'Cannot add isolated IPv6 DNS capture filter' }
        }
        $nic | Select-Object Name, ifIndex, MacAddress | ConvertTo-Json |
            Out-File (Join-Path $Evidence 'isolated-interface.json') -Encoding utf8
        pktmon list --all | Out-File (Join-Path $Evidence 'components.txt') -Encoding utf8
        pktmon start --capture --comp nics --pkt-size 128 --file-name (Join-Path $Evidence 'probe.etl') | Out-Host
        if ($LASTEXITCODE) { throw 'Cannot start SCM probe capture' }
        $fixture.Capture = $true
        $switchName = (Get-VMNetworkAdapter -VMName $fixture.Name).SwitchName
        if ($switchName -ne $fixture.Name) { throw 'Guest NIC is not on the isolated switch' }
        # Boot readiness is separate from the timed protected probes.
        $deadline = [DateTime]::UtcNow.AddSeconds(50)
        $lastBootProbe = 'not-attempted'
        $ready = $false
        do {
            try {
                $route = Find-NetRoute -RemoteIPAddress $fixture.Address.IPAddressToString -ErrorAction Stop |
                    Where-Object { $_.CimClass.CimClassName -eq 'MSFT_NetRoute' } | Select-Object -First 1
            } catch {
                if ($_.FullyQualifiedErrorId -ne 'Windows System Error 1232,Find-NetRoute') { throw }
                # The isolated NIC may still be coming up. Never probe until
                # Windows selects it, and keep the original readiness deadline.
                $lastBootProbe = 'Find-NetRoute: Windows System Error 1232'
                Start-Sleep -Milliseconds 250
                continue
            }
            if ($route.InterfaceIndex -ne $fixture.InterfaceIndex) {
                $lastBootProbe = 'route does not use isolated interface'
                Start-Sleep -Milliseconds 250
                continue
            }
            $client = [Net.Sockets.TcpClient]::new()
            try {
                $ready = $false
                $lastBootProbe = 'connect-timeout'
                if ($client.ConnectAsync($fixture.Address, $fixture.Port).Wait(500) -and $client.Connected) {
                    $lastBootProbe = 'connected-without-marker'
                    $stream = $client.GetStream()
                    $stream.ReadTimeout = 1000
                    $request = [Text.Encoding]::ASCII.GetBytes("GET / HTTP/1.0`r`n`r`n")
                    $stream.Write($request, 0, $request.Length)
                    $reader = [IO.StreamReader]::new($stream)
                    try { $ready = $reader.ReadToEnd().Contains('NEXUS-SCM-PROBE') }
                    finally { $reader.Dispose() }
                }
            }
            catch {
                $ready = $false
                $lastBootProbe = $_.Exception.GetBaseException().Message
            }
            finally { $client.Dispose() }
            if ($ready) { break }
            Start-Sleep -Milliseconds 250
        } while ([DateTime]::UtcNow -lt $deadline)
        if (!$ready) {
            Get-NetAdapter -InterfaceIndex $fixture.InterfaceIndex | Out-Host
            Get-NetIPAddress -InterfaceIndex $fixture.InterfaceIndex -AddressFamily IPv4 | Out-Host
            Get-NetRoute -InterfaceIndex $fixture.InterfaceIndex -AddressFamily IPv4 | Out-Host
            Get-NetNeighbor -InterfaceIndex $fixture.InterfaceIndex -IPAddress $fixture.Address.IPAddressToString -ErrorAction SilentlyContinue | Out-Host
            throw "Isolated SCM TCP peer did not return marker. Last probe: $lastBootProbe"
        }

        Write-Host "Isolated SCM probe fixture ready: HTTP marker received on interface $($fixture.InterfaceIndex)"
        return $fixture
    } catch {
        Stop-ScmProbeFixture $fixture
        throw
    }
}

function Stop-ScmProbeFixture($Fixture) {
    if ($Fixture.Capture) {
        pktmon stop | Out-Host
        if ($LASTEXITCODE) { Write-Warning 'SCM probe capture did not stop cleanly' }
        pktmon etl2txt (Join-Path $Fixture.Evidence 'probe.etl') --out (Join-Path $Fixture.Evidence 'probe.txt') --verbose 3 | Out-Host
        if ($LASTEXITCODE) { Write-Warning 'SCM probe trace conversion failed; retained ETL' }
        else {
            $matches = @(Select-String -Path (Join-Path $Fixture.Evidence 'probe.txt') -SimpleMatch $Fixture.Address.IPAddressToString)
            Write-Host "SCM probe trace lines matching the owned peer address: $($matches.Count)"
        }
    }
    if ($Fixture.Filter) {
        $filterList = (pktmon filter list | Out-String)
        if ($LASTEXITCODE -eq 0 -and $filterList.Contains($Fixture.Name) -and
            $filterList -notmatch "(?im)^\s*\d+\s+(?!$([regex]::Escape($Fixture.Name))(?:-IPv6)?(?=\s|$))\S+") {
            pktmon filter remove | Out-Host
            if ($LASTEXITCODE) { Write-Warning 'SCM probe capture filter cleanup failed' }
        } else { Write-Warning 'Packet Monitor filter state changed during the fixture' }
    }
    if ($Fixture.Vm) {
        Stop-VM -Name $Fixture.Name -TurnOff -Force -ErrorAction Continue
        Remove-VM -Name $Fixture.Name -Force -ErrorAction Continue
    }
    if ($Fixture.Serial) { $Fixture.Serial.Dispose() }
    if ($Fixture.SerialCopy) {
        try { $null = $Fixture.SerialCopy.Wait(2000) }
        catch { Write-Verbose 'Serial pipe closed when the test VM stopped' }
    }
    if ($Fixture.SerialLog) {
        $Fixture.SerialLog.Dispose()
        $bootLog = Join-Path $Fixture.Evidence 'peer-boot.txt'
        Select-String -Path $bootLog -Pattern 'nexus-|not found|No such file|failed|Error|panic|modprobe|busybox|SCM probe peer' |
            Select-Object -Last 25 | Out-Host
    }
    if ($Fixture.Switch) { Remove-VMSwitch -Name $Fixture.Name -Force -ErrorAction Continue }
}

function Write-ScmProbeEvidence($Fixture, [string]$Guard, [string]$Phase, [datetime]$Began, $Connected, [string]$Socket, [string]$ProbeError, [bool]$Snapshot = $true) {
    $finished = [DateTime]::UtcNow
    $route = $null
    $routeError = $null
    $class = 'not-sampled'
    $filterCount = $null
    $guardExit = $null
    if ($Snapshot) {
        try {
            $route = Find-NetRoute -RemoteIPAddress $Fixture.Address.IPAddressToString |
                Where-Object { $_.CimClass.CimClassName -eq 'MSFT_NetRoute' } | Select-Object -First 1
        } catch { $routeError = $_.Exception.GetType().Name }
        $class = 'unresolved'
        if ($route) {
            if ($route.InterfaceAlias -eq 'NexusVPN') { $class = 'tun' }
            elseif ($route.InterfaceIndex -eq $Fixture.InterfaceIndex) { $class = 'isolated-uplink' }
            else { $class = 'other' }
        }
        $filterCount = & $Guard status 2>$null
        $guardExit = $LASTEXITCODE
    }
    $record = [ordered]@{
        phase = $Phase
        probeStartUtc = $Began.ToString('o')
        probeEndUtc = $finished.ToString('o')
        connected = $Connected
        localSocket = $Socket
        probeError = $ProbeError
        routeClass = $class
        routeIndex = $route.InterfaceIndex
        prefix = $route.DestinationPrefix
        routeError = $routeError
        isolatedInterfaceIndex = $Fixture.InterfaceIndex
        wfpCount = $filterCount
        wfpExit = $guardExit
        snapshotEndUtc = [DateTime]::UtcNow.ToString('o')
    }
    $line = $record | ConvertTo-Json -Compress
    Add-Content -Path (Join-Path $Fixture.Evidence 'phases.jsonl') -Value $line -Encoding utf8
    Write-Host "SCM probe $line"
}
