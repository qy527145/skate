package model

import "testing"

func TestDomainWildcardPattern(t *testing.T) {
	cases := []struct {
		pattern string
		host    string
		want    bool
	}{
		{"*.example.com", "a.example.com", true},
		{"*.example.com", "a.b.example.com", true},
		{"*.example.com", "example.com", false},
		{"*.example.com", "badexample.com", false},
		{"*.example.com", "example.com.evil", false},
		{"a*.example.com", "api.example.com", true},
		{"a?.example.com", "ab.example.com", true},
		{"a?.example.com", "abc.example.com", false},
		{"*.kotei.com.cn", "git.kotei.com.cn", true},
		{"*.263.net", "mail.263.net", true},
		{"*.263.net", "xmail.263.net", true},
		{"*", "anything.test", true},
		{"exact.test", "exact.test", true},
		{"EXACT.test", "exact.test", true},
	}
	for _, tc := range cases {
		if got := DomainWildcardPattern(tc.pattern, tc.host); got != tc.want {
			t.Errorf("DomainWildcardPattern(%q, %q) = %v, want %v", tc.pattern, tc.host, got, tc.want)
		}
	}
}

func TestValidateDomainWildcard(t *testing.T) {
	for _, ok := range []string{"*.example.com", "a?.b.test", "*.kotei.com.cn", "exact.test"} {
		if err := ValidateDomainWildcard(ok); err != nil {
			t.Errorf("%q: unexpected error %v", ok, err)
		}
	}
	for _, bad := range []string{"", "a b.com", "a/b.com", "*.exa..mple.com", "-.test", "test.-"} {
		if err := ValidateDomainWildcard(bad); err == nil {
			t.Errorf("%q: expected error", bad)
		}
	}
}

func TestDomainWildcardRegex(t *testing.T) {
	got := DomainWildcardRegex("*.Example.COM")
	if got != `^.*\.example\.com$` {
		t.Fatalf("regex = %q", got)
	}
}
