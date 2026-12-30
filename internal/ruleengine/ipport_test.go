package ruleengine_test

import (
	"testing"

	"skate/internal/model"
	"skate/internal/ruleengine"
)

func TestEvaluateIPPort(t *testing.T) {
	m := model.Match{Type: model.MatchIPPort, Values: []string{"192.168.145.16:80", "192.168.145.0/24:8000-9000"}}
	in, err := ruleengine.ParseInput("192.168.145.16:80")
	if err != nil {
		t.Fatal(err)
	}
	if res := ruleengine.EvaluateMatch(m, in, nil); res.Status != ruleengine.StatusMatch {
		t.Fatalf("exact match = %+v", res)
	}
	in2, _ := ruleengine.ParseInput("192.168.145.16:81")
	if res := ruleengine.EvaluateMatch(m, in2, nil); res.Status != ruleengine.StatusMiss {
		t.Fatalf("port mismatch = %+v", res)
	}
	in3, _ := ruleengine.ParseInput("192.168.145.9:8443")
	if res := ruleengine.EvaluateMatch(m, in3, nil); res.Status != ruleengine.StatusMatch {
		t.Fatalf("range match = %+v", res)
	}
	in4, _ := ruleengine.ParseInput("192.168.145.16")
	if res := ruleengine.EvaluateMatch(m, in4, nil); res.Status != ruleengine.StatusSkipped {
		t.Fatalf("missing port = %+v", res)
	}
	in5, _ := ruleengine.ParseInput("example.com:80")
	if res := ruleengine.EvaluateMatch(m, in5, nil); res.Status != ruleengine.StatusSkipped {
		t.Fatalf("missing ip = %+v", res)
	}
	if !ruleengine.NeedsIP(m) {
		t.Fatal("NeedsIP = false")
	}
}
