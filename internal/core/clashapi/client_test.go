package clashapi

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os/user"
	"testing"
)

func TestConnectionsStripsSingBoxProcessOwnerSuffix(t *testing.T) {
	current, err := user.Current()
	if err != nil || current.Username == "" {
		t.Skip("cannot determine current user for process owner suffix test")
	}
	username := current.Username
	helper := "/Applications/Google Chrome.app/Contents/Frameworks/Google Chrome Framework.framework/Versions/1/Helpers/Google Chrome Helper (Aperitif).app/Contents/MacOS/Google Chrome Helper (Aperitif)"
	plain := "/Applications/Lark.app/Contents/MacOS/Feishu"

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{
			"connections": [
				{"id": "c1", "metadata": {"network": "tcp", "processPath": "`+helper+` (`+username+`)"}},
				{"id": "c2", "metadata": {"network": "tcp", "processPath": "`+plain+` (root)"}},
				{"id": "c3", "metadata": {"network": "tcp", "processPath": "`+plain+` (501)"}},
				{"id": "c4", "metadata": {"network": "tcp", "processPath": "`+helper+`"}}
			]
		}`)
	}))
	defer srv.Close()

	client := New(srv.Listener.Addr().String(), "")
	snap, err := client.Connections(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(snap.Connections) != 4 {
		t.Fatalf("connections = %d, want 4", len(snap.Connections))
	}
	if got := snap.Connections[0].ProcessPath; got != helper {
		t.Fatalf("current-user suffix: processPath = %q, want %q", got, helper)
	}
	if got := snap.Connections[1].ProcessPath; got != plain {
		t.Fatalf("root suffix: processPath = %q, want %q", got, plain)
	}
	if got := snap.Connections[2].ProcessPath; got != plain {
		t.Fatalf("numeric uid suffix: processPath = %q, want %q", got, plain)
	}
	if got := snap.Connections[3].ProcessPath; got != helper {
		t.Fatalf("real parenthesized executable name changed: %q", got)
	}
}
