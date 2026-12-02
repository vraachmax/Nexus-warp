package main
import ("strings";"testing")
func TestControllerRejectsUnknownOperation(t *testing.T){
 for _,r:=range []controllerRequest{{Path:"api/bootstrap",Method:"GET"},{Path:"api/sandbox/launch",Method:"POST"},{Path:"api/desktop-space",Method:"POST",Body:[]byte(`{"action":"pick-image"}`)}}{
  got:=controllerDispatch(nil,r);if got.Status<400{t.Fatal("unexpected allowed operation")}
 }
}
func TestControllerReadRejectsUnknownField(t *testing.T){
 if _,err:=readControllerRequest(strings.NewReader(`{"path":"api/status","method":"GET","command":"bad"}`));err==nil{t.Fatal("unknown field allowed")}
}
