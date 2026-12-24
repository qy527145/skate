package subscription

import "testing"

func TestCandidateUserAgents(t *testing.T) {
	got := CandidateUserAgents("clash.meta")
	if len(got) == 0 || got[0] != "clash.meta" {
		t.Fatalf("primary should come first: %v", got)
	}
	if len(got) != len(KnownUserAgents)+1 {
		t.Fatalf("unexpected candidates: %v", got)
	}
	// A primary already present in the known list is not duplicated.
	dup := CandidateUserAgents("Shadowrocket/2110")
	if len(dup) != len(KnownUserAgents) || dup[0] != "Shadowrocket/2110" {
		t.Fatalf("duplicate primary: %v", dup)
	}
	// Blank primary just yields the known list.
	if blank := CandidateUserAgents("  "); len(blank) != len(KnownUserAgents) {
		t.Fatalf("blank primary: %v", blank)
	}
}
