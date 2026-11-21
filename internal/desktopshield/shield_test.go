package desktopshield

import (
	"encoding/xml"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func has(args []string, pattern ...string) bool {
	for i := 0; i+len(pattern) <= len(args); i++ {
		if reflect.DeepEqual(args[i:i+len(pattern)], pattern) {
			return true
		}
	}
	return false
}
func TestLinuxOfflineDenyByDefault(t *testing.T) {
	a, err := BuildLinuxArgs(LaunchOptions{Command: []string{"/usr/bin/env", "--help"}})
	if err != nil {
		t.Fatal(err)
	}
	for _, seq := range [][]string{{"--unshare-all"}, {"--clearenv"}, {"--tmpfs", "/home"}, {"--new-session"}, {"--", "/usr/bin/env", "--help"}} {
		if !has(a, seq...) {
			t.Fatalf("отсутствует %q: %v", seq, a)
		}
	}
	if has(a, "--share-net") {
		t.Fatal("offline неожиданно разрешает сеть")
	}
	if has(a, "--ro-bind", "/home", "/home") {
		t.Fatal("host home доступен")
	}
	if has(a, "--ro-bind", "/etc", "/etc") {
		t.Fatal("host /etc доступен")
	}
}
func TestOnlineExplicitOnly(t *testing.T) {
	a, err := BuildLinuxArgs(LaunchOptions{Online: true, Command: []string{"/usr/bin/true"}})
	if err != nil {
		t.Fatal(err)
	}
	if !has(a, "--share-net") {
		t.Fatal("online network missing")
	}
}
func TestNarrowWorkspace(t *testing.T) {
	d := t.TempDir()
	sub := filepath.Join(d, "selected")
	if err := os.Mkdir(sub, 0700); err != nil {
		t.Fatal(err)
	}
	a, err := BuildLinuxArgs(LaunchOptions{Workspace: sub, Command: []string{"/usr/bin/true"}})
	if err != nil {
		t.Fatal(err)
	}
	if !has(a, "--ro-bind", sub, "/workspace") {
		t.Fatal("workspace not readonly")
	}
	a, err = BuildLinuxArgs(LaunchOptions{Workspace: sub, WriteWorkspace: true, Command: []string{"/usr/bin/true"}})
	if err != nil {
		t.Fatal(err)
	}
	if !has(a, "--bind", sub, "/workspace") {
		t.Fatal("write not selected")
	}
}
func TestUnsafeWorkspace(t *testing.T) {
	for _, p := range []string{"/", "/etc", "/usr"} {
		if _, err := BuildLinuxArgs(LaunchOptions{Workspace: p, Command: []string{"id"}}); err == nil {
			t.Fatalf("unsafe root allowed %s", p)
		}
	}
	if _, err := BuildLinuxArgs(LaunchOptions{WriteWorkspace: true, Command: []string{"id"}}); err == nil {
		t.Fatal("write without root")
	}
	if _, err := BuildLinuxArgs(LaunchOptions{}); err == nil {
		t.Fatal("empty command")
	}
}
func TestNoShellInterpolation(t *testing.T) {
	input := "$(touch /tmp/should-not-exist);echo XYZ"
	a, err := BuildLinuxArgs(LaunchOptions{Command: []string{"echo", input}})
	if err != nil {
		t.Fatal(err)
	}
	if a[len(a)-1] != input {
		t.Fatal("modified argv")
	}
}
func TestWindowsTemplates(t *testing.T) {
	for _, on := range []bool{false, true} {
		s := WindowsSandboxTemplate(on)
		var doc struct {
			XMLName    xml.Name `xml:"Configuration"`
			Networking string   `xml:"Networking"`
			Clipboard  string   `xml:"ClipboardRedirection"`
			Protected  string   `xml:"ProtectedClient"`
		}
		if err := xml.Unmarshal([]byte(s), &doc); err != nil {
			t.Fatal(err)
		}
		expected := "Disable"
		if on {
			expected = "Enable"
		}
		if doc.Networking != expected || doc.Clipboard != "Disable" || doc.Protected != "Enable" {
			t.Fatalf("incorrect template: %+v", doc)
		}
		if strings.Contains(s, "MappedFolder") {
			t.Fatal("unexpected host mapping")
		}
	}
}
func TestDedicatedHomeNotHostHome(t *testing.T) {
	root := t.TempDir()
	a, e := BuildLinuxArgs(LaunchOptions{IsolatedHome: root, Command: []string{"/usr/bin/env"}})
	if e != nil {
		t.Fatal(e)
	}
	if !has(a, "--bind", root, "/home/nexus") {
		t.Fatalf("isolated home not mounted: %q", a)
	}
	home, _ := os.UserHomeDir()
	if _, e := BuildLinuxArgs(LaunchOptions{IsolatedHome: home, Command: []string{"/usr/bin/env"}}); e == nil {
		t.Fatal("host HOME allowed")
	}
}
