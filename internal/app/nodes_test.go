package app

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"skate/internal/node"
)

const twoLinks = "trojan://pw1@a.example.com:443?sni=a.example.com#A\nvless://11111111-2222-3333-4444-555555555555@b.example.com:8443?security=tls&sni=b.example.com#B\n"

func newTestNodesService(t *testing.T) (*NodesService, *Core) {
	t.Helper()
	core := NewCore(t.TempDir())
	if err := core.Open(); err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(core.Close)
	return NewNodesService(core), core
}

func TestPreviewLinks(t *testing.T) {
	svc, _ := newTestNodesService(t)
	res := svc.PreviewLinks(twoLinks + "garbage\n")
	if len(res.Nodes) != 2 || len(res.Errors) != 1 {
		t.Fatalf("preview = %+v", res)
	}
}

func TestImportLinksAndList(t *testing.T) {
	svc, _ := newTestNodesService(t)
	if _, err := svc.ImportLinks(twoLinks); err != nil {
		t.Fatal(err)
	}
	nodes, err := svc.ListNodes()
	if err != nil || len(nodes) != 2 {
		t.Fatalf("list = %d, %v", len(nodes), err)
	}
	// Pasting the same links again adds new standalone nodes, no dedupe.
	if _, err := svc.ImportLinks(twoLinks); err != nil {
		t.Fatal(err)
	}
	nodes, _ = svc.ListNodes()
	if len(nodes) != 4 {
		t.Fatalf("after reimport nodes = %d", len(nodes))
	}
	if _, err := svc.ImportLinks("bad link"); err == nil {
		t.Fatal("expected error for bad links")
	}
}

func TestNodeEnableRenameDelete(t *testing.T) {
	svc, _ := newTestNodesService(t)
	if _, err := svc.ImportLinks(twoLinks); err != nil {
		t.Fatal(err)
	}
	nodes, _ := svc.ListNodes()
	id := nodes[0].ID
	if err := svc.SetNodeEnabled(id, false); err != nil {
		t.Fatal(err)
	}
	if err := svc.RenameNode(id, " 新名字 "); err != nil {
		t.Fatal(err)
	}
	if err := svc.RenameNode(id, ""); err == nil {
		t.Fatal("empty rename should fail")
	}
	nodes, _ = svc.ListNodes()
	for _, n := range nodes {
		if n.ID == id {
			if n.Enabled || n.Name != "新名字" {
				t.Fatalf("node = %+v", n)
			}
		}
	}
	if err := svc.DeleteNode(id); err != nil {
		t.Fatal(err)
	}
	if err := svc.DeleteNode(id); err == nil {
		t.Fatal("second delete should fail")
	}
}

func TestDeleteNodesBatch(t *testing.T) {
	svc, _ := newTestNodesService(t)
	if _, err := svc.ImportLinks(twoLinks); err != nil {
		t.Fatal(err)
	}
	nodes, _ := svc.ListNodes()
	if len(nodes) != 2 {
		t.Fatalf("nodes = %d", len(nodes))
	}
	if n, err := svc.DeleteNodes(nil); err != nil || n != 0 {
		t.Fatalf("empty delete = %d, %v", n, err)
	}
	// Deleting a stale id alongside a live one removes the live node and
	// counts only the rows that existed.
	if n, err := svc.DeleteNodes([]string{nodes[0].ID, "missing"}); err != nil || n != 1 {
		t.Fatalf("delete = %d, %v", n, err)
	}
	left, _ := svc.ListNodes()
	if len(left) != 1 || left[0].ID != nodes[1].ID {
		t.Fatalf("left = %+v", left)
	}
	if n, err := svc.DeleteNodes([]string{nodes[1].ID}); err != nil || n != 1 {
		t.Fatalf("delete = %d, %v", n, err)
	}
	if left, _ := svc.ListNodes(); len(left) != 0 {
		t.Fatalf("left = %d", len(left))
	}
}

func TestSubscriptionAddRefreshPreservesOverrides(t *testing.T) {
	body := twoLinks
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("subscription-userinfo", "upload=10; download=20; total=100; expire=99")
		w.Write([]byte(body))
	}))
	defer srv.Close()

	svc, _ := newTestNodesService(t)
	sub, err := svc.AddSubscription("我的订阅", srv.URL, "ag", false, 0)
	if err != nil {
		t.Fatal(err)
	}
	if sub.NodeCount != 2 || sub.Info.Total != 100 || !sub.Enabled {
		t.Fatalf("sub = %+v", sub)
	}
	nodes, _ := svc.ListNodes()
	renameID := nodes[0].ID
	if err := svc.RenameNode(renameID, "自定义名"); err != nil {
		t.Fatal(err)
	}
	if err := svc.SetNodeEnabled(renameID, false); err != nil {
		t.Fatal(err)
	}
	// Subscription update removes one node and adds another.
	body = "trojan://pw1@a.example.com:443?sni=a.example.com#A-renamed-upstream\n" +
		"vless://22222222-2222-3333-4444-555555555555@c.example.com:443?security=tls#C\n"
	sub, err = svc.RefreshSubscription(sub.ID)
	if err != nil {
		t.Fatal(err)
	}
	if sub.NodeCount != 2 {
		t.Fatalf("node count = %d", sub.NodeCount)
	}
	nodes, _ = svc.ListNodes()
	byName := map[string]int{}
	for _, n := range nodes {
		byName[n.Name]++
	}
	if byName["自定义名"] != 1 || byName["C"] != 1 {
		t.Fatalf("names = %+v", byName)
	}
	if nodes[0].ID == "" {
		t.Fatal("missing node ids")
	}
	subs, _ := svc.ListSubscriptions()
	if len(subs) != 1 || subs[0].NodeCount != 2 {
		t.Fatalf("subs = %+v", subs)
	}
	if err := svc.DeleteSubscription(sub.ID); err != nil {
		t.Fatal(err)
	}
	if nodes, _ := svc.ListNodes(); len(nodes) != 0 {
		t.Fatalf("nodes after delete = %d", len(nodes))
	}
}

func TestSubscriptionErrors(t *testing.T) {
	svc, _ := newTestNodesService(t)
	if _, err := svc.AddSubscription("x", "", "", false, 0); err == nil {
		t.Fatal("empty url should fail")
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("nothing useful"))
	}))
	defer srv.Close()
	if _, err := svc.AddSubscription("x", srv.URL, "", false, 0); err == nil {
		t.Fatal("unparseable body should fail")
	}
	if _, err := svc.AddSubscription("x", "http://example.com", "", true, 0); err == nil {
		t.Fatal("proxy fetch should fail as unsupported")
	}
	if _, err := svc.RefreshSubscription("missing"); err == nil {
		t.Fatal("missing subscription should fail")
	}
	if err := svc.DeleteSubscription("missing"); err == nil {
		t.Fatal("deleting missing subscription should fail")
	}
}

func TestTestTCPing(t *testing.T) {
	svc, _ := newTestNodesService(t)
	if _, err := svc.ImportLinks("trojan://pw@127.0.0.1:1#local\n"); err != nil {
		t.Fatal(err)
	}
	res, err := svc.TestTCPing(nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(res) != 1 {
		t.Fatalf("results = %+v", res)
	}
	for _, tr := range res {
		if tr.Kind != "tcping" || tr.Error == "" {
			t.Fatalf("port 1 should fail: %+v", tr)
		}
	}
	stored, err := svc.ListTests()
	if err != nil || len(stored) != 1 {
		t.Fatalf("stored = %+v, %v", stored, err)
	}
}

func TestSubscriptionDue(t *testing.T) {
	now := int64(1_000_000)
	if subscriptionDue(now, now, 0) {
		t.Fatal("interval 0 should never be due")
	}
	if subscriptionDue(now, now, 60) {
		t.Fatal("fresh subscription should not be due")
	}
	if !subscriptionDue(now-3600, now, 60) {
		t.Fatal("old subscription should be due")
	}
	if !subscriptionDue(0, now, 10) {
		t.Fatal("never-updated subscription should be due")
	}
}

func TestSubscriptionSettingsAndScheduledRefresh(t *testing.T) {
	var lastUA string
	var body = twoLinks
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		lastUA = r.Header.Get("User-Agent")
		w.Write([]byte(body))
	}))
	defer srv.Close()

	svc, core := newTestNodesService(t)
	if err := core.setSetting(settingSubscriptionUA, "global-ua/1.0"); err != nil {
		t.Fatal(err)
	}
	sub, err := svc.AddSubscription("定时订阅", srv.URL, "", false, 0)
	if err != nil {
		t.Fatal(err)
	}
	if lastUA != "global-ua/1.0" {
		t.Fatalf("global UA = %q", lastUA)
	}
	if err := svc.UpdateSubscription(sub.ID, "改名订阅", srv.URL, "custom-ua/2.0", false, true, 30); err != nil {
		t.Fatal(err)
	}
	subs, _ := svc.ListSubscriptions()
	if len(subs) != 1 || subs[0].Name != "改名订阅" || subs[0].UserAgent != "custom-ua/2.0" || subs[0].RefreshMinutes != 30 {
		t.Fatalf("subs = %+v", subs)
	}
	if err := svc.SetSubscriptionEnabled(sub.ID, false); err != nil {
		t.Fatal(err)
	}
	res, err := svc.RefreshSubscriptions(false)
	if err != nil {
		t.Fatal(err)
	}
	if len(res) != 0 {
		t.Fatalf("disabled subscription refreshed: %+v", res)
	}
	if err := svc.SetSubscriptionEnabled(sub.ID, true); err != nil {
		t.Fatal(err)
	}
	// Per-subscription interval configured (30 min) and subscription just
	// updated: not due.
	res, err = svc.RefreshSubscriptions(true)
	if err != nil {
		t.Fatal(err)
	}
	if len(res) != 0 {
		t.Fatalf("fresh subscription should not refresh: %+v", res)
	}
	// Backdate updated_at so it becomes due.
	if _, err := core.db(); err != nil {
		t.Fatal(err)
	}
	st, _ := core.db()
	if _, err := st.DB().Exec(`UPDATE subscriptions SET updated_at=? WHERE id=?`, 1000, sub.ID); err != nil {
		t.Fatal(err)
	}
	body = "trojan://pw9@z.example.com:443?sni=z.example.com#Z\n"
	res, err = svc.RefreshSubscriptions(true)
	if err != nil {
		t.Fatal(err)
	}
	if len(res) != 1 || !res[0].OK || res[0].NodeCount != 1 {
		t.Fatalf("scheduled refresh = %+v", res)
	}
	if lastUA != "custom-ua/2.0" {
		t.Fatalf("per-sub UA = %q", lastUA)
	}
	subs, _ = svc.ListSubscriptions()
	if subs[0].UpdatedAt <= 1000 {
		t.Fatalf("updated_at not refreshed: %+v", subs[0])
	}
}

func TestPreviewSubscriptionUseProxyWhileStopped(t *testing.T) {
	svc, _ := newTestNodesService(t)
	if _, err := svc.PreviewSubscription("http://example.com/sub", "", true); err == nil {
		t.Fatal("proxy preview should fail while stopped")
	}
}

func TestUpdateNodeParams(t *testing.T) {
	svc, _ := newTestNodesService(t)
	if _, err := svc.ImportLinks(twoLinks); err != nil {
		t.Fatal(err)
	}
	nodes, _ := svc.ListNodes()
	var vlessID string
	for _, n := range nodes {
		if n.Protocol == "vless" {
			vlessID = n.ID
		}
	}
	str := func(s string) *string { return &s }
	port := 9443
	ok := true
	sec := "reality"
	updated, err := svc.UpdateNode(vlessID, NodePatch{
		Name:      str("新名字"),
		Port:      &port,
		Transport: &TransportPatch{Type: str("grpc"), ServiceName: str("svc")},
		TLS:       &TLSPatch{Enabled: &ok, SNI: str("cdn.example.com"), ALPN: str("h2, http/1.1"), Fingerprint: str(sec)},
	})
	if err != nil {
		t.Fatal(err)
	}
	if updated.Name != "新名字" || updated.Port != 9443 || updated.Transport.Type != "grpc" || updated.Transport.ServiceName != "svc" {
		t.Fatalf("updated = %+v", updated)
	}
	if !updated.Renamed || updated.TLS.SNI != "cdn.example.com" || len(updated.TLS.ALPN) != 2 {
		t.Fatalf("tls = %+v", updated)
	}
	// Stored copy matches.
	list, _ := svc.ListNodes()
	for _, n := range list {
		if n.ID == vlessID && (n.Name != "新名字" || n.TLS.SNI != "cdn.example.com") {
			t.Fatalf("stored = %+v", n)
		}
	}
	// Invalid edits are rejected and leave the node unchanged.
	if _, err := svc.UpdateNode(vlessID, NodePatch{Port: &[]int{0}[0]}); err == nil {
		t.Fatal("port 0 accepted")
	}
	if _, err := svc.UpdateNode(vlessID, NodePatch{Name: str("   ")}); err == nil {
		t.Fatal("blank name accepted")
	}
	if _, err := svc.UpdateNode(vlessID, NodePatch{Transport: &TransportPatch{Type: str("websocket-typo")}}); err == nil {
		t.Fatal("bad transport accepted")
	}
	after, _ := svc.ListNodes()
	for _, n := range after {
		if n.ID == vlessID && (n.Port != 9443 || n.Name != "新名字" || n.Transport.Type != "grpc") {
			t.Fatalf("rejected edits changed node: %+v", n)
		}
	}
}

func TestSubscriptionImportManyNodesUniqueIDs(t *testing.T) {
	var sb strings.Builder
	for i := 0; i < 80; i++ {
		fmt.Fprintf(&sb, "trojan://pw%d@h%d.example.com:443?sni=h%d.example.com#N%d\n", i, i, i, i)
	}
	// Same endpoint twice within one subscription: should be deduplicated.
	fmt.Fprintf(&sb, "trojan://pw0@h0.example.com:443?sni=h0.example.com#N0-dup\n")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(sb.String()))
	}))
	defer srv.Close()

	svc, _ := newTestNodesService(t)
	sub, err := svc.AddSubscription("大订阅", srv.URL, "clash.meta", false, 0)
	if err != nil {
		t.Fatal(err)
	}
	if sub.NodeCount != 80 {
		t.Fatalf("node count = %d, want 80", sub.NodeCount)
	}
	nodes, _ := svc.ListNodes()
	ids := map[string]bool{}
	for _, n := range nodes {
		if n.ID == "" || ids[n.ID] {
			t.Fatalf("duplicate or empty node id %q", n.ID)
		}
		ids[n.ID] = true
	}
}

func TestSubscriptionImportReusesPreview(t *testing.T) {
	hits := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		w.Header().Set("subscription-userinfo", "upload=1; download=2; total=100; expire=99")
		w.Write([]byte(twoLinks))
	}))
	defer srv.Close()

	svc, _ := newTestNodesService(t)
	pv, err := svc.PreviewSubscription(srv.URL, "clash.meta", false)
	if err != nil {
		t.Fatal(err)
	}
	if hits != 1 || len(pv.Nodes) != 2 {
		t.Fatalf("preview hits=%d nodes=%d", hits, len(pv.Nodes))
	}
	sub, err := svc.AddSubscription("复用预览", srv.URL, "clash.meta", false, 0)
	if err != nil {
		t.Fatal(err)
	}
	if hits != 1 {
		t.Fatalf("import re-fetched the subscription: hits=%d", hits)
	}
	if sub.NodeCount != 2 || sub.Info.Total != 100 {
		t.Fatalf("sub = %+v", sub)
	}
	// Different parameters must not reuse the cached preview.
	if _, err := svc.AddSubscription("另一个", srv.URL, "other-ua", false, 0); err != nil {
		t.Fatal(err)
	}
	if hits != 2 {
		t.Fatalf("mismatched params reused preview: hits=%d", hits)
	}
}

func TestCloneNode(t *testing.T) {
	svc, _ := newTestNodesService(t)
	if _, err := svc.ImportLinks(twoLinks); err != nil {
		t.Fatal(err)
	}
	nodes, _ := svc.ListNodes()
	src := nodes[0]
	clone, err := svc.CloneNode(src.ID)
	if err != nil {
		t.Fatalf("clone: %v", err)
	}
	if clone.ID == src.ID || clone.SubscriptionID != "" || !clone.Enabled {
		t.Fatalf("clone identity = %+v", clone)
	}
	if clone.Name != src.Name+" 副本" {
		t.Fatalf("clone name = %q", clone.Name)
	}
	if clone.Fingerprint == src.Fingerprint || clone.Fingerprint == "" {
		t.Fatalf("clone fingerprint = %q, original = %q", clone.Fingerprint, src.Fingerprint)
	}
	if clone.Protocol != src.Protocol || clone.Server != src.Server || clone.Port != src.Port {
		t.Fatalf("clone params = %+v, src = %+v", clone, src)
	}
	clone2, err := svc.CloneNode(src.ID)
	if err != nil {
		t.Fatalf("clone2: %v", err)
	}
	if clone2.Name != src.Name+" 副本 2" || clone2.Fingerprint == clone.Fingerprint {
		t.Fatalf("clone2 = %+v", clone2)
	}
	if err := svc.SetNodeEnabled(clone.ID, false); err != nil {
		t.Fatal(err)
	}
	after, _ := svc.ListNodes()
	if len(after) != 4 {
		t.Fatalf("nodes = %d, want 4", len(after))
	}
	for _, n := range after {
		if n.ID == src.ID && !n.Enabled {
			t.Fatal("disabling clone changed the original")
		}
	}
	if _, err := svc.CloneNode("missing"); err == nil {
		t.Fatal("expected error for missing node")
	}
}

func TestNodeShareLink(t *testing.T) {
	svc, _ := newTestNodesService(t)
	if _, err := svc.ImportLinks(twoLinks); err != nil {
		t.Fatal(err)
	}
	nodes, err := svc.ListNodes()
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range nodes {
		link, err := svc.ShareLink(n.ID)
		if err != nil {
			t.Fatalf("share %s: %v", n.ID, err)
		}
		parsed, err := node.ParseLink(link)
		if err != nil {
			t.Fatalf("parse %q: %v", link, err)
		}
		if parsed.Protocol != n.Protocol || parsed.Server != n.Server || parsed.Port != n.Port || parsed.Name != n.Name {
			t.Fatalf("round trip mismatch: got %+v, want %+v", parsed, n)
		}
	}
	if _, err := svc.ShareLink("missing"); err == nil {
		t.Fatal("expected error for missing node")
	}
}

func TestSubscriptionAutoUserAgentFallback(t *testing.T) {
	var requests int
	var mu sync.Mutex
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		requests++
		mu.Unlock()
		if r.Header.Get("User-Agent") != "Shadowrocket/2110" {
			w.WriteHeader(http.StatusForbidden)
			w.Write([]byte("blocked"))
			return
		}
		w.Write([]byte(twoLinks))
	}))
	defer srv.Close()

	svc, _ := newTestNodesService(t)
	preview, err := svc.PreviewSubscription(srv.URL, "", false)
	if err != nil {
		t.Fatal(err)
	}
	if preview.UserAgent != "Shadowrocket/2110" || len(preview.Nodes) != 2 {
		t.Fatalf("preview = %+v", preview)
	}
	before := requests
	sub, err := svc.AddSubscription("自动 UA", srv.URL, preview.UserAgent, false, 0)
	if err != nil {
		t.Fatal(err)
	}
	if sub.UserAgent != "Shadowrocket/2110" || sub.NodeCount != 2 {
		t.Fatalf("sub = %+v", sub)
	}
	if requests != before {
		t.Fatalf("saving after preview should reuse it, requests %d -> %d", before, requests)
	}
	// Refresh uses the fixed UA that worked during import.
	if _, err := svc.RefreshSubscription(sub.ID); err != nil {
		t.Fatalf("refresh: %v", err)
	}
	subs, _ := svc.ListSubscriptions()
	if len(subs) != 1 || subs[0].UserAgent != "Shadowrocket/2110" {
		t.Fatalf("subs = %+v", subs)
	}
}

func TestSubscriptionAutoUserAgentLiteralSentinel(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("User-Agent") != "clash-verge/v1.7.7" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		w.Write([]byte(twoLinks))
	}))
	defer srv.Close()
	svc, _ := newTestNodesService(t)
	preview, err := svc.PreviewSubscription(srv.URL, "auto", false)
	if err != nil {
		t.Fatal(err)
	}
	if preview.UserAgent != "clash-verge/v1.7.7" {
		t.Fatalf("resolved ua = %q", preview.UserAgent)
	}
}

func TestSubscriptionExplicitUserAgentNoFallback(t *testing.T) {
	var requests int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		if r.Header.Get("User-Agent") != "Shadowrocket/2110" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		w.Write([]byte(twoLinks))
	}))
	defer srv.Close()
	svc, _ := newTestNodesService(t)
	if _, err := svc.AddSubscription("显式", srv.URL, "custom-ua/1.0", false, 0); err == nil {
		t.Fatal("explicit UA should not fall back")
	}
	if requests != 1 {
		t.Fatalf("expected one request, got %d", requests)
	}
}

func TestSubscriptionAutoUserAgentAllFail(t *testing.T) {
	var requests int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		w.WriteHeader(http.StatusForbidden)
		w.Write([]byte("blocked"))
	}))
	defer srv.Close()
	svc, _ := newTestNodesService(t)
	_, err := svc.PreviewSubscription(srv.URL, "", false)
	if err == nil {
		t.Fatal("expected error when every UA is rejected")
	}
	if !strings.Contains(err.Error(), "自动尝试") || !strings.Contains(err.Error(), "Shadowrocket/2110") || !strings.Contains(err.Error(), "403") {
		t.Fatalf("error = %v", err)
	}
	if requests <= 1 {
		t.Fatalf("expected retries, got %d request(s)", requests)
	}
}

func TestSubscriptionLegacyEmptyUARefreshResolvesFixed(t *testing.T) {
	var mu sync.Mutex
	var seen []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		seen = append(seen, r.Header.Get("User-Agent"))
		mu.Unlock()
		if r.Header.Get("User-Agent") != "Shadowrocket/2110" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		w.Write([]byte(twoLinks))
	}))
	defer srv.Close()
	svc, core := newTestNodesService(t)
	sub, err := svc.AddSubscription("旧订阅", srv.URL, "Shadowrocket/2110", false, 0)
	if err != nil {
		t.Fatal(err)
	}
	st, err := core.db()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.DB().Exec(`UPDATE subscriptions SET user_agent='' WHERE id=?`, sub.ID); err != nil {
		t.Fatal(err)
	}
	updated, err := svc.RefreshSubscription(sub.ID)
	if err != nil {
		t.Fatal(err)
	}
	if updated.UserAgent != "Shadowrocket/2110" {
		t.Fatalf("resolved UA not persisted: %+v", updated)
	}
	mu.Lock()
	n := len(seen)
	mu.Unlock()
	if n < 3 {
		t.Fatalf("expected auto retry then fixed refresh, saw %v", seen)
	}
}

func TestUpdateNodeCredentials(t *testing.T) {
	svc, _ := newTestNodesService(t)
	if _, err := svc.ImportLinks(twoLinks); err != nil {
		t.Fatal(err)
	}
	nodes, _ := svc.ListNodes()
	var vless, trojan node.Node
	for _, n := range nodes {
		switch n.Protocol {
		case "vless":
			vless = n
		case "trojan":
			trojan = n
		}
	}
	str := func(s string) *string { return &s }
	newUUID := "aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee"
	updated, err := svc.UpdateNode(vless.ID, NodePatch{
		UUID: str(newUUID),
		Flow: str("xtls-rprx-vision"),
	})
	if err != nil {
		t.Fatal(err)
	}
	if updated.UUID != newUUID || updated.Flow != "xtls-rprx-vision" {
		t.Fatalf("vless updated = %+v", updated)
	}
	if updated.Fingerprint == vless.Fingerprint {
		t.Fatal("fingerprint did not change after credential edit")
	}
	updatedTrojan, err := svc.UpdateNode(trojan.ID, NodePatch{Password: str("new-password")})
	if err != nil {
		t.Fatal(err)
	}
	if updatedTrojan.Password != "new-password" {
		t.Fatalf("trojan password = %q", updatedTrojan.Password)
	}
	// Clearing a required credential is rejected.
	if _, err := svc.UpdateNode(vless.ID, NodePatch{UUID: str("")}); err == nil {
		t.Fatal("empty UUID accepted")
	}
	// Switching protocol applies protocol validation.
	if _, err := svc.UpdateNode(vless.ID, NodePatch{Protocol: str("ss"), Method: str("aes-128-gcm"), Password: str("pw")}); err != nil {
		t.Fatalf("switch to ss: %v", err)
	}
	list, _ := svc.ListNodes()
	for _, n := range list {
		if n.ID == vless.ID && (n.Protocol != "ss" || n.Method != "aes-128-gcm" || n.Password != "pw") {
			t.Fatalf("stored after protocol switch = %+v", n)
		}
	}
	// Username lives in Extra for socks/http nodes.
	if _, err := svc.UpdateNode(vless.ID, NodePatch{Protocol: str("socks"), Username: str("bob"), Password: str("pw")}); err != nil {
		t.Fatalf("switch to socks: %v", err)
	}
	if list, _ = svc.ListNodes(); len(list) > 0 {
		for _, n := range list {
			if n.ID == vless.ID {
				if got, _ := n.Extra["username"].(string); got != "bob" {
					t.Fatalf("username = %v", n.Extra)
				}
			}
		}
	}
	if _, err := svc.UpdateNode(vless.ID, NodePatch{Username: str("")}); err != nil {
		t.Fatal(err)
	}
	list, _ = svc.ListNodes()
	for _, n := range list {
		if n.ID == vless.ID && n.Extra != nil {
			if _, ok := n.Extra["username"]; ok {
				t.Fatalf("username not cleared: %+v", n.Extra)
			}
		}
	}
}

func TestUpdateSubscriptionURL(t *testing.T) {
	const linkA = "trojan://pw1@a.example.com:443#A\n"
	const linkB = "trojan://pw2@b.example.com:443#B\n"
	srvA := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(linkA))
	}))
	defer srvA.Close()
	srvB := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(linkB))
	}))
	defer srvB.Close()

	svc, _ := newTestNodesService(t)
	sub, err := svc.AddSubscription("订阅", srvA.URL, "", false, 0)
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.UpdateSubscription(sub.ID, "改名", srvB.URL, "", false, true, 0); err != nil {
		t.Fatal(err)
	}
	subs, _ := svc.ListSubscriptions()
	if len(subs) != 1 || subs[0].URL != srvB.URL || subs[0].Name != "改名" || subs[0].NodeCount != 1 || !subs[0].Enabled {
		t.Fatalf("subs after URL edit = %+v", subs)
	}
	nodes, _ := svc.ListNodes()
	if len(nodes) != 1 || nodes[0].Server != "b.example.com" || nodes[0].Password != "pw2" {
		t.Fatalf("nodes after URL edit = %+v", nodes)
	}
	// A failed fetch keeps the existing URL and nodes.
	if err := svc.UpdateSubscription(sub.ID, "改名", "http://127.0.0.1:1/unreachable", "", false, true, 0); err == nil {
		t.Fatal("unreachable URL accepted")
	}
	subs, _ = svc.ListSubscriptions()
	if subs[0].URL != srvB.URL || subs[0].NodeCount != 1 {
		t.Fatalf("failed update changed subscription: %+v", subs[0])
	}
}
