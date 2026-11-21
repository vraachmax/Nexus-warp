package service

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type FakeRunner struct {
	Commands   []string
	Interfaces string
	Err        error
}

func (f *FakeRunner) Run(_ context.Context, cmd string, args ...string) (string, error) {
	f.Commands = append(f.Commands, cmd+" "+strings.Join(args, " "))
	if f.Err != nil {
		return "", f.Err
	}
	if cmd == "wg" && len(args) >= 2 && args[0] == "show" && args[1] == "interfaces" {
		return f.Interfaces, nil
	}
	return "", nil
}
func TestImportPairStatusAndDelete(t *testing.T) {
	tmp := t.TempDir()
	fake := &FakeRunner{}
	s, e := New(tmp, fake)
	if e != nil {
		t.Fatal(e)
	}
	server, e := s.Pair("test1", "example.com", 51820)
	if e != nil || !strings.Contains(server, "PrivateKey = ") {
		t.Fatal(e)
	}
	p := filepath.Join(tmp, "profiles", "test1.conf")
	st, e := os.Stat(p)
	if e != nil || st.Mode().Perm() != 0600 {
		t.Fatalf("permissions: %v %v", st, e)
	}
	if len(s.Status().Profiles) != 1 {
		t.Fatal("missing profile")
	}
	if e = s.Connect("test1"); e != nil {
		t.Fatal(e)
	}
	if len(fake.Commands) == 0 {
		t.Fatal("runner not called")
	}
	fake.Interfaces = "test1"
	if e = s.Delete("test1"); e == nil {
		t.Fatal("deleted active profile")
	}
	fake.Interfaces = ""
	if e = s.Delete("test1"); e != nil {
		t.Fatal(e)
	}
	if _, e = os.Stat(p); !errors.Is(e, os.ErrNotExist) {
		t.Fatal("profile still present")
	}
}
func TestNoTraversal(t *testing.T) {
	s, _ := New(t.TempDir(), &FakeRunner{})
	if e := s.Import("../x", "bad"); e == nil {
		t.Fatal("traversal accepted")
	}
}
