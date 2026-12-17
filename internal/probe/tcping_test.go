package probe

import (
	"context"
	"net"
	"strconv"
	"testing"
	"time"
)

func TestTCPingOpenAndClosedPort(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			c.Close()
		}
	}()
	port := ln.Addr().(*net.TCPAddr).Port
	if r := TCPing(context.Background(), "127.0.0.1", port, time.Second); r.Error != "" {
		t.Fatalf("open port failed: %+v", r)
	}
	ln2, _ := net.Listen("tcp", "127.0.0.1:0")
	closedPort := ln2.Addr().(*net.TCPAddr).Port
	ln2.Close()
	if r := TCPing(context.Background(), "127.0.0.1", closedPort, 500*time.Millisecond); r.Error == "" {
		t.Fatalf("closed port unexpectedly succeeded: %+v", r)
	}
}

func TestTCPingAllConcurrencyAndCancel(t *testing.T) {
	ln, _ := net.Listen("tcp", "127.0.0.1:0")
	defer ln.Close()
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			c.Close()
		}
	}()
	port := ln.Addr().(*net.TCPAddr).Port
	var targets []Target
	for i := 0; i < 20; i++ {
		targets = append(targets, Target{Key: "k" + strconv.Itoa(i), Host: "127.0.0.1", Port: port})
	}
	res := TCPingAll(context.Background(), targets, 4, time.Second)
	if len(res) != 20 {
		t.Fatalf("results = %d", len(res))
	}
	for k, r := range res {
		if r.Error != "" {
			t.Fatalf("%s: %+v", k, r)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	res = TCPingAll(ctx, targets, 2, time.Second)
	for k, r := range res {
		if r.Error == "" {
			t.Fatalf("%s: expected cancel error", k)
		}
	}
}
