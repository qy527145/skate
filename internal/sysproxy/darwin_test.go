//go:build darwin

package sysproxy

import (
	"path/filepath"
	"strings"
	"testing"
)

type fakeProxyState struct {
	Service           string
	Web, Secure, Sock Endpoint
	Auto              bool
	Bypass            []string
}

type fakeRunner struct {
	services map[string]*fakeProxyState
	order    []string
	calls    []string
	failOn   string
}

func newFakeRunner() *fakeRunner {
	r := &fakeRunner{services: map[string]*fakeProxyState{}}
	r.addService("Wi-Fi", Endpoint{Enabled: true, Server: "127.0.0.1", Port: 9980}, Endpoint{}, Endpoint{}, []string{"localhost"}, false)
	r.addService("USB 10/100/1000 LAN", Endpoint{}, Endpoint{Enabled: true, Server: "10.0.0.1", Port: 3128}, Endpoint{Enabled: true, Server: "10.0.0.2", Port: 1080}, []string{"*.local"}, true)
	return r
}

func (r *fakeRunner) addService(name string, web, secure, socks Endpoint, bypass []string, auto bool) {
	r.order = append(r.order, name)
	r.services[name] = &fakeProxyState{Service: name, Web: web, Secure: secure, Sock: socks, Bypass: bypass, Auto: auto}
}

func epOutput(e Endpoint) string {
	enabled := "No"
	if e.Enabled {
		enabled = "Yes"
	}
	server := e.Server
	port := e.Port
	if !e.Enabled {
		server = ""
		port = 0
	}
	return "Enabled: " + enabled + "\nServer: " + server + "\nPort: " + itoa(port) + "\nAuthenticated Proxy Enabled: 0\n"
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var b []byte
	for n > 0 {
		b = append([]byte{byte('0' + n%10)}, b...)
		n /= 10
	}
	if neg {
		b = append([]byte{'-'}, b...)
	}
	return string(b)
}

func (r *fakeRunner) Run(name string, args ...string) (string, error) {
	line := name + " " + strings.Join(args, " ")
	r.calls = append(r.calls, line)
	if r.failOn != "" && strings.Contains(line, r.failOn) {
		return "fake failure", errFake
	}
	if len(args) == 0 {
		return "", nil
	}
	switch args[0] {
	case "-listallnetworkservices":
		return "An asterisk (*) denotes that a network service is disabled.\nWi-Fi\n*Disabled Service\nUSB 10/100/1000 LAN\n", nil
	case "-getwebproxy", "-getsecurewebproxy", "-getsocksfirewallproxy":
		st := r.services[args[1]]
		if st == nil {
			return "", nil
		}
		switch args[0] {
		case "-getwebproxy":
			return epOutput(st.Web), nil
		case "-getsecurewebproxy":
			return epOutput(st.Secure), nil
		default:
			return epOutput(st.Sock), nil
		}
	case "-getautoproxyurl":
		st := r.services[args[1]]
		if st != nil && st.Auto {
			return "URL: http://auto.local\nEnabled: Yes\n", nil
		}
		return "URL: (null)\nEnabled: No\n", nil
	case "-getproxybypassdomains":
		st := r.services[args[1]]
		if st == nil || len(st.Bypass) == 0 {
			return "There aren't any bypass domains set on " + args[1] + ".\n", nil
		}
		return strings.Join(st.Bypass, "\n") + "\n", nil
	case "-setwebproxy", "-setsecurewebproxy", "-setsocksfirewallproxy":
		st := r.services[args[1]]
		if st == nil {
			return "", nil
		}
		ep := Endpoint{Enabled: true, Server: args[2], Port: atoi(args[3])}
		switch args[0] {
		case "-setwebproxy":
			st.Web = ep
		case "-setsecurewebproxy":
			st.Secure = ep
		default:
			st.Sock = ep
		}
	case "-setwebproxystate", "-setsecurewebproxystate", "-setsocksfirewallproxystate":
		st := r.services[args[1]]
		if st == nil {
			return "", nil
		}
		on := args[2] == "on"
		switch args[0] {
		case "-setwebproxystate":
			st.Web.Enabled = on
		case "-setsecurewebproxystate":
			st.Secure.Enabled = on
		default:
			st.Sock.Enabled = on
		}
	case "-setproxybypassdomains":
		st := r.services[args[1]]
		if st != nil {
			st.Bypass = append([]string(nil), args[2:]...)
		}
	case "-setautoproxystate":
		st := r.services[args[1]]
		if st != nil {
			st.Auto = args[2] == "on"
		}
	}
	return "", nil
}

type fakeError string

func (e fakeError) Error() string { return string(e) }

const errFake = fakeError("fake failure")

func atoi(s string) int {
	n := 0
	for _, c := range s {
		if c < '0' || c > '9' {
			return 0
		}
		n = n*10 + int(c-'0')
	}
	return n
}

func TestParseEndpointAndBypass(t *testing.T) {
	e := parseEndpoint("Enabled: Yes\nServer: 127.0.0.1\nPort: 7890\nAuthenticated Proxy Enabled: 0\n")
	if !e.Enabled || e.Server != "127.0.0.1" || e.Port != 7890 {
		t.Fatalf("endpoint = %+v", e)
	}
	if got := parseBypass("There aren't any bypass domains set on Wi-Fi.\n"); len(got) != 0 {
		t.Fatalf("bypass = %v", got)
	}
	if got := parseBypass("localhost\n*.local\n"); len(got) != 2 {
		t.Fatalf("bypass = %v", got)
	}
}

func TestEnableAndRestoreRoundTrip(t *testing.T) {
	fr := newFakeRunner()
	backupPath := filepath.Join(t.TempDir(), "sysproxy-backup.json")
	m := newWithRunner(fr, backupPath)
	nowUnix = func() int64 { return 1234 }
	defer func() { nowUnix = func() int64 { return 0 } }()

	backup, err := m.Enable("127.0.0.1", 7890)
	if err != nil {
		t.Fatal(err)
	}
	if !m.HasBackup() {
		t.Fatal("backup file should exist while enabled")
	}
	if backup.Host != "127.0.0.1" || backup.Port != 7890 || backup.SavedAt != 1234 || len(backup.Services) != 2 {
		t.Fatalf("backup = %+v", backup)
	}
	// Both services must point at the local proxy, with auto proxy disabled.
	for _, name := range []string{"Wi-Fi", "USB 10/100/1000 LAN"} {
		st := fr.services[name]
		for _, ep := range []Endpoint{st.Web, st.Secure, st.Sock} {
			if !ep.Enabled || ep.Server != "127.0.0.1" || ep.Port != 7890 {
				t.Fatalf("%s endpoint = %+v", name, ep)
			}
		}
		if st.Auto {
			t.Fatalf("%s auto proxy should be off", name)
		}
		if len(st.Bypass) != len(DefaultBypass) {
			t.Fatalf("%s bypass = %v", name, st.Bypass)
		}
	}

	cur, err := m.Current()
	if err != nil || !cur.Enabled || cur.Host != "127.0.0.1" || cur.Port != 7890 || !cur.Supported {
		t.Fatalf("current = %+v, %v", cur, err)
	}

	if err := m.Restore(backup); err != nil {
		t.Fatal(err)
	}
	if m.HasBackup() {
		t.Fatal("backup file should be removed after restore")
	}
	// Wi-Fi originally had a web proxy on 9980 and no secure/socks.
	wifi := fr.services["Wi-Fi"]
	if !wifi.Web.Enabled || wifi.Web.Server != "127.0.0.1" || wifi.Web.Port != 9980 {
		t.Fatalf("wifi web = %+v", wifi.Web)
	}
	if wifi.Secure.Enabled || wifi.Sock.Enabled {
		t.Fatalf("wifi secure/socks should be disabled: %+v %+v", wifi.Secure, wifi.Sock)
	}
	if len(wifi.Bypass) != 1 || wifi.Bypass[0] != "localhost" {
		t.Fatalf("wifi bypass = %v", wifi.Bypass)
	}
	lan := fr.services["USB 10/100/1000 LAN"]
	if lan.Web.Enabled || !lan.Secure.Enabled || lan.Secure.Port != 3128 || !lan.Sock.Enabled || lan.Sock.Port != 1080 {
		t.Fatalf("lan state = %+v", lan)
	}
	if !lan.Auto {
		t.Fatal("lan auto proxy should be restored on")
	}
	if len(lan.Bypass) != 1 || lan.Bypass[0] != "*.local" {
		t.Fatalf("lan bypass = %v", lan.Bypass)
	}
	cur, _ = m.Current()
	if !cur.Enabled || cur.Port != 9980 {
		t.Fatalf("current after restore = %+v", cur)
	}
}

func TestEnableRollsBackOnFailure(t *testing.T) {
	fr := newFakeRunner()
	fr.failOn = "-setsecurewebproxy USB"
	backupPath := filepath.Join(t.TempDir(), "backup.json")
	m := newWithRunner(fr, backupPath)
	if _, err := m.Enable("127.0.0.1", 7890); err == nil {
		t.Fatal("expected enable error")
	}
	if m.HasBackup() {
		t.Fatal("backup should be cleared after rollback")
	}
	// Wi-Fi was configured before the failure; rollback must restore it.
	wifi := fr.services["Wi-Fi"]
	if !wifi.Web.Enabled || wifi.Web.Port != 9980 {
		t.Fatalf("wifi not rolled back: %+v", wifi.Web)
	}
}

func TestRecoverRestoresFromDisk(t *testing.T) {
	fr := newFakeRunner()
	backupPath := filepath.Join(t.TempDir(), "backup.json")
	m := newWithRunner(fr, backupPath)
	if _, err := m.Enable("127.0.0.1", 7890); err != nil {
		t.Fatal(err)
	}
	// Simulate a crash: a fresh Manager finds the backup file and restores.
	fr2 := newFakeRunner()
	fr2.services["Wi-Fi"].Web = Endpoint{Enabled: true, Server: "127.0.0.1", Port: 7890}
	fr2.services["Wi-Fi"].Secure = Endpoint{Enabled: true, Server: "127.0.0.1", Port: 7890}
	fr2.services["Wi-Fi"].Sock = Endpoint{Enabled: true, Server: "127.0.0.1", Port: 7890}
	fr2.services["USB 10/100/1000 LAN"].Web = Endpoint{Enabled: true, Server: "127.0.0.1", Port: 7890}
	fr2.services["USB 10/100/1000 LAN"].Secure = Endpoint{Enabled: true, Server: "127.0.0.1", Port: 7890}
	fr2.services["USB 10/100/1000 LAN"].Sock = Endpoint{Enabled: true, Server: "127.0.0.1", Port: 7890}
	m2 := newWithRunner(fr2, backupPath)
	restored, err := m2.RecoverRestores()
	if err != nil || !restored {
		t.Fatalf("restored=%v err=%v", restored, err)
	}
	if fr2.services["Wi-Fi"].Web.Port != 9980 || fr2.services["USB 10/100/1000 LAN"].Secure.Port != 3128 {
		t.Fatalf("not restored: %+v %+v", fr2.services["Wi-Fi"], fr2.services["USB 10/100/1000 LAN"])
	}
	if m2.HasBackup() {
		t.Fatal("backup should be cleared")
	}
}
