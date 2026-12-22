package app

import (
	"strings"
	"testing"

	"skate/internal/node"
)

func TestAddNodeTypedForm(t *testing.T) {
	svc, _ := newTestNodesService(t)

	vless, err := svc.AddNode(AddNodeRequest{
		Name: "内网-kotei", Protocol: "vless", Server: "192.168.145.16", Port: 80,
		UUID: "c8fd485a-5918-4ab6-abcf-5961ca2d4732", Transport: "ws", Path: "/sdw",
	})
	if err != nil {
		t.Fatalf("add vless: %v", err)
	}
	if vless.Protocol != node.ProtoVLESS || vless.Transport.Type != "ws" || vless.Transport.Path != "/sdw" {
		t.Fatalf("vless = %+v", vless)
	}

	socks, err := svc.AddNode(AddNodeRequest{Protocol: "socks5", Server: "47.97.189.132", Port: 8859, Username: "u", Password: "p"})
	if err != nil {
		t.Fatalf("add socks: %v", err)
	}
	if socks.Protocol != node.ProtoSocks || socks.Name != "47.97.189.132" || socks.Password != "p" {
		t.Fatalf("socks = %+v", socks)
	}
	if got, _ := socks.Extra["username"]; got != "u" {
		t.Fatalf("username extra = %v", socks.Extra)
	}

	// Duplicate manual nodes are rejected by fingerprint.
	if _, err := svc.AddNode(AddNodeRequest{Protocol: "socks", Server: "47.97.189.132", Port: 8859, Username: "u", Password: "p"}); err == nil {
		t.Fatal("expected duplicate error")
	}

	// Missing credentials are reported per protocol.
	if _, err := svc.AddNode(AddNodeRequest{Protocol: "vless", Server: "a.test", Port: 443}); err == nil || !strings.Contains(err.Error(), "UUID") {
		t.Fatalf("vless uuid error = %v", err)
	}
	if _, err := svc.AddNode(AddNodeRequest{Protocol: "socks", Server: "a.test", Port: 70000}); err == nil {
		t.Fatal("expected port error")
	}
	if _, err := svc.AddNode(AddNodeRequest{Protocol: "socks", Server: "a.test", Port: 1080, Transport: "ws"}); err == nil {
		t.Fatal("socks should reject custom transport")
	}

	nodes, err := svc.ListNodes()
	if err != nil {
		t.Fatal(err)
	}
	if len(nodes) != 2 {
		t.Fatalf("nodes = %d, want 2", len(nodes))
	}
}
