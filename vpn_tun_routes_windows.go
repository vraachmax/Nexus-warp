//go:build windows

package main
import("context";"crypto/sha256";"fmt";"encoding/json";"errors";"os";"os/exec";"path/filepath";"strings";"time")
type routeSamples struct {IPv4,IPv6 bool}
func routePowerShell(script string)([]byte,error){
 ctx,cancel:=context.WithTimeout(context.Background(),12*time.Second);defer cancel()
 shell:=filepath.Join(os.Getenv("SystemRoot"),"System32","WindowsPowerShell","v1.0","powershell.exe")
 return exec.CommandContext(ctx,shell,"-NoProfile","-NonInteractive","-Command",script).Output()
}
// Routing-table evidence only. These addresses are not contacted.
func sampleTunRoutes()(routeSamples,error){
 b,e:=routePowerShell(`$ErrorActionPreference='Stop'; function ViaNexus($ip) { try { $r=@(Find-NetRoute -RemoteIPAddress $ip -ErrorAction Stop | Where-Object {$_.CimClass.CimClassName -eq 'MSFT_NetRoute'}); return ($r.Count -eq 1 -and $r[0].InterfaceAlias -eq 'NexusVPN') } catch { return $false } }; @{IPv4=(ViaNexus '1.1.1.1');IPv6=(ViaNexus '2606:4700:4700::1111')} | ConvertTo-Json -Compress`)
 var r routeSamples
 if e!=nil||json.Unmarshal(b,&r)!=nil{return r,errors.New("Не удалось проверить маршруты Windows")}
 return r,nil
}
func checkNoTunRoutes()error{
 b,e:=routePowerShell(`$ErrorActionPreference='Stop'; $r=@(Get-NetRoute -PolicyStore ActiveStore | Where-Object {$_.InterfaceAlias -eq 'NexusVPN' -and $_.DestinationPrefix -in @('0.0.0.0/0','::/0','0.0.0.0/1','128.0.0.0/1','::/1','8000::/1')}); [Console]::Write($r.Count)`)
 if e!=nil||strings.TrimSpace(string(b))!="0"{return errors.New("Остались маршруты NEXUS или проверка недоступна")}
 return nil
}

// Keep only a digest in the journal. Adapter GUIDs survive interface index changes.
// Preserve resolver order within each address family.
func physicalDNSDigest()(string,error){
 b,e:=routePowerShell(`$ErrorActionPreference='Stop'
 $rows=@(foreach($a in @([Net.NetworkInformation.NetworkInterface]::GetAllNetworkInterfaces() | Sort-Object Id)){
   if($a.NetworkInterfaceType -in @('Ethernet','Wireless80211') -and $a.Name -ne 'NexusVPN'){
     $servers=@($a.GetIPProperties().DnsAddresses | ForEach-Object {$_.IPAddressToString})
     $a.Id + '|' + ($servers -join ',')
   }
 })
 [Console]::Write((ConvertTo-Json -Compress -InputObject $rows))`)
 if e!=nil||len(b)==0{return "",errors.New("Не удалось проверить DNS физических интерфейсов")}
 return fmt.Sprintf("%x",sha256.Sum256(b)),nil
}

// Query only metadata for the exact numeric endpoint. No DNS or server traffic.
func guardedUplink(endpoint string) (string, error) {
 raw,err:=routePowerShell(fmt.Sprintf(`$ErrorActionPreference='Stop'
 $selection=@(Find-NetRoute -RemoteIPAddress '%s')
 $ip=@($selection | Where-Object {$_.CimClass.CimClassName -eq 'MSFT_NetIPAddress'})
 $route=@($selection | Where-Object {$_.CimClass.CimClassName -eq 'MSFT_NetRoute'})
 if ($ip.Count -ne 1 -or $route.Count -ne 1 -or $ip[0].InterfaceAlias -eq 'NexusVPN') {throw 'Expected one uplink'}
 $nic=Get-NetIPInterface -InterfaceIndex $ip[0].InterfaceIndex -AddressFamily $ip[0].AddressFamily
 if ($nic.ConnectionState -ne 'Connected') {throw 'Uplink disconnected'}
 [Console]::Write(('{0}|{1}|{2}|{3}' -f $ip[0].InterfaceIndex,$ip[0].IPAddress,$route[0].NextHop,$route[0].DestinationPrefix))`,endpoint))
 if err!=nil || len(raw)==0 {return "",errors.New("Не удалось определить исходящий маршрут к узлу")}
 return string(raw),nil
}
