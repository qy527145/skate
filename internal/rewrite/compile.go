package rewrite

import (
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

// The addon is shipped with the app and written to the data directory before
// mitmweb starts. It stays small on purpose: all rule semantics live in the
// compiled JSON, so mitmproxy upgrades rarely require addon changes.
//
//go:embed addon/skate_rewrite.py
var addonFS embed.FS

var (
	addonOnce    sync.Once
	addonBytes   []byte
	addonVersion string
)

// AddonSource returns the embedded addon script.
func AddonSource() []byte {
	loadAddon()
	return addonBytes
}

// AddonVersion is a short content hash of the embedded addon. The addon
// reports it back in status.json so the app can tell whether the running
// process uses the current script.
func AddonVersion() string {
	loadAddon()
	return addonVersion
}

func loadAddon() {
	addonOnce.Do(func() {
		b, err := addonFS.ReadFile("addon/skate_rewrite.py")
		if err != nil {
			addonBytes = []byte("# skate rewrite addon missing\n")
		} else {
			addonBytes = b
		}
		sum := sha256.Sum256(addonBytes)
		addonVersion = hex.EncodeToString(sum[:])[:12]
	})
}

// Paths are the files shared between the app and the managed mitmweb process.
type Paths struct {
	Dir     string
	Addon   string
	Rules   string
	Status  string
	Scripts string
}

// PathsFor returns the rewrite paths under the app data directory.
func PathsFor(dataDir string) Paths {
	dir := filepath.Join(dataDir, "rewrite")
	return Paths{
		Dir:     dir,
		Addon:   filepath.Join(dir, "skate_rewrite.py"),
		Rules:   filepath.Join(dir, "rules.json"),
		Status:  filepath.Join(dir, "status.json"),
		Scripts: filepath.Join(dir, "scripts"),
	}
}

// Document is the JSON contract consumed by the addon. It is an artifact:
// users edit rules, never this file.
type Document struct {
	SchemaVersion int            `json:"schemaVersion"`
	AddonVersion  string         `json:"addonVersion"`
	GeneratedAt   int64          `json:"generatedAt"`
	Rules         []CompiledRule `json:"rules"`
}

// CompiledRule is one executable rule with defaults filled in.
type CompiledRule struct {
	ID      string           `json:"id"`
	Name    string           `json:"name"`
	DryRun  bool             `json:"dryRun"`
	Match   CompiledMatch    `json:"match"`
	Actions []CompiledAction `json:"actions"`
}

// CompiledMatch flattens the host family for the addon.
type CompiledMatch struct {
	HostType     string   `json:"hostType"`
	Hosts        []string `json:"hosts"`
	Methods      []string `json:"methods,omitempty"`
	PathRegex    string   `json:"pathRegex,omitempty"`
	ContentTypes []string `json:"contentTypes,omitempty"`
	Statuses     []int    `json:"statuses,omitempty"`
}

// CompiledAction is one executable action. Scripts carry a path to the source
// file written next to rules.json, never the source itself.
type CompiledAction struct {
	Type string `json:"type"`

	Name  string `json:"name,omitempty"`
	Value string `json:"value,omitempty"`

	Pattern      string `json:"pattern,omitempty"`
	Replacement  string `json:"replacement,omitempty"`
	Regex        bool   `json:"regex"`
	All          bool   `json:"all"`
	MaxBodyBytes int    `json:"maxBodyBytes,omitempty"`

	Status  int               `json:"status,omitempty"`
	Body    string            `json:"body,omitempty"`
	Headers map[string]string `json:"headers,omitempty"`
	URL     string            `json:"url,omitempty"`

	ScriptPath         string   `json:"scriptPath,omitempty"`
	ScriptName         string   `json:"scriptName,omitempty"`
	Phases             []string `json:"phases,omitempty"`
	TimeoutMs          int      `json:"timeoutMs,omitempty"`
	BodyMode           string   `json:"bodyMode,omitempty"`
	PostOnShortCircuit bool     `json:"postOnShortCircuit,omitempty"`
}

// WriteAll writes the embedded addon, every script and the compiled rules
// document. Enabled rules are included; disabled rules are skipped. The rules
// document is replaced atomically and last, so the addon never observes a
// half-written ruleset.
func WriteAll(dataDir string, rules []RewriteRule) (Paths, error) {
	paths := PathsFor(dataDir)
	if err := os.MkdirAll(paths.Scripts, 0o700); err != nil {
		return paths, fmt.Errorf("创建改写目录失败：%w", err)
	}
	if err := writeIfChanged(paths.Addon, AddonSource(), 0o600); err != nil {
		return paths, fmt.Errorf("写入改写脚本失败：%w", err)
	}

	enabled := make([]RewriteRule, 0, len(rules))
	for _, r := range rules {
		if r.Enabled {
			enabled = append(enabled, r)
		}
	}
	sort.SliceStable(enabled, func(i, j int) bool { return enabled[i].Position < enabled[j].Position })

	// Replace the scripts directory so scripts deleted or disabled by the
	// user do not linger and get picked up by a future rule with the same id.
	if err := os.RemoveAll(paths.Scripts); err != nil {
		return paths, fmt.Errorf("清理脚本目录失败：%w", err)
	}
	if err := os.MkdirAll(paths.Scripts, 0o700); err != nil {
		return paths, fmt.Errorf("创建脚本目录失败：%w", err)
	}

	doc := Document{
		SchemaVersion: SchemaVersion,
		AddonVersion:  AddonVersion(),
		GeneratedAt:   time.Now().Unix(),
		Rules:         make([]CompiledRule, 0, len(enabled)),
	}
	for i := range enabled {
		compiled, err := compileRule(paths, &enabled[i])
		if err != nil {
			return paths, err
		}
		doc.Rules = append(doc.Rules, compiled)
	}
	raw, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return paths, fmt.Errorf("序列化改写规则失败：%w", err)
	}
	if err := writeAtomic(paths.Rules, raw, 0o600); err != nil {
		return paths, fmt.Errorf("写入改写规则失败：%w", err)
	}
	return paths, nil
}

func compileRule(paths Paths, r *RewriteRule) (CompiledRule, error) {
	out := CompiledRule{
		ID:     r.ID,
		Name:   r.Name,
		DryRun: r.DryRun,
		Match: CompiledMatch{
			HostType:     r.Match.Hosts.Type,
			Hosts:        append([]string(nil), r.Match.Hosts.Values...),
			Methods:      append([]string(nil), r.Match.Methods...),
			PathRegex:    r.Match.PathRegex,
			ContentTypes: append([]string(nil), r.Match.ContentTypes...),
			Statuses:     append([]int(nil), r.Match.Statuses...),
		},
		Actions: make([]CompiledAction, 0, len(r.Actions)),
	}
	for i := range r.Actions {
		a := &r.Actions[i]
		ca := CompiledAction{
			Type:         a.Type,
			Name:         a.Name,
			Value:        a.Value,
			Pattern:      a.Pattern,
			Replacement:  a.Replacement,
			MaxBodyBytes: a.MaxBodyBytes,
			Status:       a.Status,
			Body:         a.Body,
			Headers:      a.Headers,
			URL:          a.URL,
		}
		if a.Regex != nil {
			ca.Regex = *a.Regex
		}
		if a.All != nil {
			ca.All = *a.All
		}
		if a.Type == ActionScript && a.Script != nil {
			name := fmt.Sprintf("%s-%d.py", r.ID, i)
			if err := writeAtomic(filepath.Join(paths.Scripts, name), []byte(a.Script.Source), 0o600); err != nil {
				return out, fmt.Errorf("写入脚本 %s 失败：%w", r.Name, err)
			}
			ca.ScriptPath = filepath.Join(paths.Scripts, name)
			ca.ScriptName = r.Name
			ca.Phases = append([]string(nil), a.Script.Phases...)
			ca.TimeoutMs = a.Script.TimeoutMs
			ca.BodyMode = a.Script.Body
			ca.PostOnShortCircuit = a.Script.PostOnShortCircuit
		}
		out.Actions = append(out.Actions, ca)
	}
	return out, nil
}

func writeAtomic(path string, data []byte, mode os.FileMode) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".tmp-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Chmod(mode); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		// Windows cannot replace an existing file with Rename. The addon
		// reads the rules file atomically enough for a local file, so a
		// brief gap is acceptable there.
		_ = os.Remove(path)
		return os.Rename(tmpName, path)
	}
	return nil
}

func writeIfChanged(path string, data []byte, mode os.FileMode) error {
	if old, err := os.ReadFile(path); err == nil && string(old) == string(data) {
		return nil
	}
	return writeAtomic(path, data, mode)
}

// AddonStatus mirrors status.json written by the addon. The app reads it to
// show whether the running mitmweb loaded the current ruleset, and the hit
// counters for each rule.
type AddonStatus struct {
	AddonVersion  string          `json:"addonVersion"`
	SchemaVersion int             `json:"schemaVersion"`
	Rules         int             `json:"rules"`
	Scripts       int             `json:"scripts"`
	LoadedAt      int64           `json:"loadedAt"`
	Generation    int             `json:"generation"`
	Error         string          `json:"error,omitempty"`
	Mitmproxy     string          `json:"mitmproxy,omitempty"`
	Stats         map[string]Stat `json:"stats,omitempty"`
}

// Stat is the per-rule hit and error counter maintained by the addon.
type Stat struct {
	Hits    int64 `json:"hits"`
	Errors  int64 `json:"errors"`
	LastHit int64 `json:"lastHit"`
}

// ReadAddonStatus reads status.json. A missing file is not an error: the
// managed mitmweb may never have run.
func ReadAddonStatus(path string) (AddonStatus, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return AddonStatus{}, err
	}
	var st AddonStatus
	if err := json.Unmarshal(raw, &st); err != nil {
		return AddonStatus{}, err
	}
	return st, nil
}

// EnabledDomains returns the deduplicated capture scope of the enabled rules.
func EnabledDomains(rules []RewriteRule) []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(rules))
	for _, r := range rules {
		for _, d := range r.Domains() {
			if d == "" || seen[d] {
				continue
			}
			seen[d] = true
			out = append(out, d)
		}
	}
	sort.Strings(out)
	return out
}

// ScriptCount counts script actions across the given rules.
func ScriptCount(rules []RewriteRule) int {
	n := 0
	for _, r := range rules {
		if r.Enabled {
			n += r.ScriptCount()
		}
	}
	return n
}

// normalizeHostList is shared by preview and tests.
func normalizeHostList(values []string) []string {
	out := make([]string, 0, len(values))
	for _, v := range values {
		if h := normalizeHost(v); h != "" {
			out = append(out, h)
		}
	}
	return out
}

func hostMatches(host string, r RewriteRule) bool {
	host = strings.ToLower(host)
	values := normalizeHostList(r.Match.Hosts.Values)
	if len(values) == 0 {
		return false
	}
	for _, v := range values {
		switch r.Match.Hosts.Type {
		case HostExact:
			if host == v {
				return true
			}
		case HostKeyword:
			if strings.Contains(host, v) {
				return true
			}
		case HostRegex:
			// Validation rejects this type, but keep preview honest for old
			// documents: a bad regex simply does not match.
			if re, err := regexp.Compile(v); err == nil && re.MatchString(host) {
				return true
			}
		default:
			if host == v || strings.HasSuffix(host, "."+v) {
				return true
			}
		}
	}
	return false
}
