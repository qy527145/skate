package mihomo

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestConnectionsParsing(t *testing.T) {
	var gotAuth string
	var deleted string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		if r.Method == http.MethodDelete {
			deleted = r.URL.Path
			w.WriteHeader(http.StatusNoContent)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{
			"uploadTotal": 12,
			"downloadTotal": 34,
			"connections": [{
				"id": "c1",
				"upload": 5,
				"download": 6,
				"start": "2026-01-01T00:00:00Z",
				"chains": ["节点 A", "代理"],
				"rule": "DomainSuffix",
				"rulePayload": "example.com",
				"metadata": {
					"network": "tcp",
					"type": "HTTP",
					"host": "api.example.com",
					"sourceIP": "127.0.0.1",
					"sourcePort": "50000",
					"destinationIP": "1.2.3.4",
					"destinationPort": "443",
					"processPath": "/usr/bin/curl"
				}
			}]
		}`))
	}))
	defer srv.Close()
	r := &Runtime{controller: srv.Listener.Addr().String(), secret: "sec", client: srv.Client()}
	snap, err := r.Connections(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if gotAuth != "Bearer sec" {
		t.Fatalf("auth = %q", gotAuth)
	}
	if snap.UploadTotal != 12 || snap.DownloadTotal != 34 || len(snap.Connections) != 1 {
		t.Fatalf("snapshot = %+v", snap)
	}
	c := snap.Connections[0]
	if c.Host != "api.example.com" || c.Network != "tcp" || c.SourcePort != "50000" || c.Rule != "DomainSuffix" || len(c.Chains) != 2 {
		t.Fatalf("connection = %+v", c)
	}
	if err := r.CloseAllConnections(context.Background()); err != nil {
		t.Fatal(err)
	}
	if deleted != "/connections" {
		t.Fatalf("delete path = %q", deleted)
	}
	if err := r.CloseConnection(context.Background(), "c1"); err != nil {
		t.Fatal(err)
	}
	if deleted != "/connections/c1" {
		t.Fatalf("close one path = %q", deleted)
	}
}
