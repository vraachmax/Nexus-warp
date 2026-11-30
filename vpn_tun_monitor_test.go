package main
import("testing";"time")
func TestTunRouteFreshness(t *testing.T){
 now:=time.Now()
 s:=&tunSession{routeChecked:now,routeHealthy:true,routes:routeSamples{IPv4:true,IPv6:true}}
 if !freshTunRoutes(s,now){t.Fatal("fresh dual-stack route rejected")}
 if freshTunRoutes(s,now.Add(routeSampleFreshness+time.Second)){t.Fatal("stale route marked healthy")}
 if freshTunRoutes(s,now.Add(-time.Second)){t.Fatal("future sample marked healthy")}
 s.routes.IPv6=false
 if freshTunRoutes(s,now){t.Fatal("missing IPv6 marked healthy")}
 s.routes.IPv6=true;s.routeHealthy=false
 if freshTunRoutes(s,now){t.Fatal("failed check marked healthy")}
}
