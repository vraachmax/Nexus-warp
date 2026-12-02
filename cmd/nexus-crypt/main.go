// Provider-side issuer: recipient public key is non-secret; subscription is
// read from stdin so it does not appear in process arguments.
package main
import("flag";"fmt";"io";"os";"strings";"time";"nexus-connect/internal/nexuscrypt";"nexus-connect/internal/vpnhub")
func main(){
 recipient:=flag.String("recipient","","NEXUS device public key")
 days:=flag.Int("days",30,"Invitation validity in days (1-90)")
 flag.Parse()
 if *days<1||*days>90||*recipient==""{fmt.Fprintln(os.Stderr,"recipient and 1-90 days required");os.Exit(2)}
 raw,e:=io.ReadAll(io.LimitReader(os.Stdin,11001));if e!=nil||len(raw)>11000{fmt.Fprintln(os.Stderr,"Invalid input");os.Exit(2)}
 defer clear(raw)
 link,e:=vpnhub.NormalizeImport(strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(string(raw)), "\uFEFF")))
 if e!=nil||nexuscrypt.IsLink(link)||vpnhub.IsHappEncrypted(link){fmt.Fprintln(os.Stderr,"Expected ordinary authorized subscription or node");os.Exit(2)}
 now:=time.Now()
 token,e:=nexuscrypt.Seal(*recipient,link,now,now.Add(time.Duration(*days)*24*time.Hour));if e!=nil{fmt.Fprintln(os.Stderr,e);os.Exit(2)}
 fmt.Println(token)
}
