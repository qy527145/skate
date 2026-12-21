package ruleengine

import (
	"fmt"

	"skate/internal/model"
	"skate/internal/node"
	"skate/internal/strategy"
)

// LiveGroup is the running kernel's view of one proxy group.
type LiveGroup struct {
	NowNodeID string `json:"nowNodeId,omitempty"`
	NowName   string `json:"nowName,omitempty"`
}

// LiveNode is the running kernel's health state of one node.
type LiveNode struct {
	Alive    bool `json:"alive"`
	DelayMs  int  `json:"delayMs,omitempty"`
	HasDelay bool `json:"hasDelay,omitempty"`
}

// LiveState is the kernel state used to resolve exits while running. It is
// nil when the kernel is not running or the strategy under test is not the
// one currently applied.
type LiveState struct {
	Groups map[string]LiveGroup `json:"groups,omitempty"`
	Nodes  map[string]LiveNode  `json:"nodes,omitempty"`
}

// Candidate is one node in a resolved group.
type Candidate struct {
	NodeID   string `json:"nodeId"`
	Name     string `json:"name"`
	Protocol string `json:"protocol"`
	DelayMs  int    `json:"delayMs,omitempty"`
	HasDelay bool   `json:"hasDelay,omitempty"`
	Alive    *bool  `json:"alive,omitempty"`
}

// Exit describes where traffic ends up for a resolved action.
type Exit struct {
	// ActionType is direct | reject | proxy | missing | empty | unbalanced.
	ActionType string `json:"actionType"`
	GroupID    string `json:"groupId,omitempty"`
	GroupName  string `json:"groupName,omitempty"`
	// GroupKind is the logical kind of the group: select | auto | fallback.
	GroupKind  string `json:"groupKind,omitempty"`
	NodeID     string `json:"nodeId,omitempty"`
	NodeName   string `json:"nodeName,omitempty"`
	NodeSource string `json:"nodeSource,omitempty"`
	Note       string `json:"note,omitempty"`
	// Path lists the chain of group names from the referenced group down to
	// the group that decides the exit (for fallback composition groups).
	Path       []string    `json:"path,omitempty"`
	Candidates []Candidate `json:"candidates,omitempty"`
}

// ResolveOptions carries per-strategy selection state and runtime data.
type ResolveOptions struct {
	// Selections maps group ID to the node ID the user picked for select groups.
	Selections map[string]string
	// Live is the running kernel state for the active strategy, or nil.
	Live *LiveState
	// StoredDelays maps node ID to the latest stored delay in milliseconds.
	StoredDelays map[string]int
}

// ResolveExit resolves a proxy action through the strategy's groups into an
// exit node (or direct/reject).
//
// A fallback (composition) group does not have nodes of its own: it orders
// its sources by list position and uses the first one that is usable in the
// running kernel. Live kernel state is the source of truth while running;
// offline the exit is reported as undecided with the ordered candidates.
func ResolveExit(s model.Strategy, action model.Action, nodes []node.Node, opts ResolveOptions) Exit {
	switch action.Type {
	case model.ActionDirect:
		return Exit{ActionType: "direct", Note: "直接连接，不经过代理"}
	case model.ActionReject:
		return Exit{ActionType: "reject", Note: "连接被拒绝"}
	case model.ActionProxy:
	default:
		return Exit{ActionType: "missing", Note: fmt.Sprintf("不支持的动作类型「%s」", action.Type)}
	}

	byID := make(map[string]model.Group, len(s.Groups))
	for _, g := range s.Groups {
		byID[g.ID] = g
	}
	root, ok := byID[action.GroupID]
	if !ok {
		return Exit{ActionType: "missing", Note: "引用的代理组不存在"}
	}
	lookup := func() []model.Group { return s.Groups }

	g := root
	path := []string{groupName(root)}
	// Follow composition (fallback) groups to the group that actually decides
	// the exit. A cycle is a validation error, but guard against it here too.
	visited := map[string]bool{root.ID: true}
	for strategy.IsFallbackMode(g.Mode) {
		next, ok := firstUsableSource(g, byID, opts.Live)
		if !ok {
			exit := Exit{
				ActionType: "empty",
				GroupID:    root.ID,
				GroupName:  groupName(root),
				GroupKind:  strategy.GroupKind(root),
				Note:       "该代理组没有可用的来源组（不会生效）",
				Path:       path,
			}
			return exit
		}
		if visited[next.ID] {
			break
		}
		visited[next.ID] = true
		g = next
		path = append(path, groupName(g))
	}

	members, err := strategy.ResolveGroup(g, nodes, lookup)
	if err != nil {
		return Exit{ActionType: "empty", GroupID: root.ID, GroupName: groupName(root), GroupKind: strategy.GroupKind(root), Note: "代理组来源无法解析：" + err.Error(), Path: path}
	}
	if len(members) == 0 {
		return Exit{ActionType: "empty", GroupID: root.ID, GroupName: groupName(root), GroupKind: strategy.GroupKind(root), Note: "该代理组当前没有节点（不会生效）", Path: path}
	}

	exit := Exit{
		ActionType: "proxy",
		GroupID:    root.ID,
		GroupName:  groupName(root),
		GroupKind:  strategy.GroupKind(root),
		Path:       path,
	}
	if len(path) > 1 {
		// The deciding group is a nested source; report it for the note.
		exit.GroupID = root.ID
	}

	liveGroup := LiveGroup{}
	hasLiveGroup := false
	if opts.Live != nil {
		liveGroup, hasLiveGroup = opts.Live.Groups[g.ID]
	}

	exit.Candidates = make([]Candidate, 0, len(members))
	memberIDs := make(map[string]bool, len(members))
	for _, n := range members {
		memberIDs[n.ID] = true
		c := Candidate{NodeID: n.ID, Name: n.Name, Protocol: n.Protocol}
		if opts.Live != nil {
			if ln, ok := opts.Live.Nodes[n.ID]; ok {
				alive := ln.Alive
				c.Alive = &alive
				if ln.HasDelay {
					c.DelayMs = ln.DelayMs
					c.HasDelay = true
				}
			}
		}
		if !c.HasDelay {
			if d, ok := opts.StoredDelays[n.ID]; ok && d > 0 {
				c.DelayMs = d
				c.HasDelay = true
			}
		}
		exit.Candidates = append(exit.Candidates, c)
	}

	choose := func(nodeID, source, note string) Exit {
		for _, m := range members {
			if m.ID == nodeID {
				exit.NodeID = m.ID
				exit.NodeName = m.Name
				exit.NodeSource = source
				exit.Note = note
				return exit
			}
		}
		return exit
	}

	switch {
	case strategy.IsAutoMode(g.Mode):
		if hasLiveGroup && memberIDs[liveGroup.NowNodeID] {
			return choose(liveGroup.NowNodeID, "auto", "运行时按延迟自动选择")
		}
		exit.Note = "运行时按延迟自动选择（离线仅展示候选）"
		return exit
	case g.Mode == model.GroupModeSelect || g.Mode == "":
		// Running kernel state is the source of truth while the strategy is
		// applied; otherwise use the persisted selection and default.
		if hasLiveGroup && memberIDs[liveGroup.NowNodeID] {
			if opts.Selections[g.ID] == liveGroup.NowNodeID {
				return choose(liveGroup.NowNodeID, "manual", "当前手动选择")
			}
			return choose(liveGroup.NowNodeID, "manual", "内核当前选择")
		}
		if sel, ok := opts.Selections[g.ID]; ok && sel != "" {
			if memberIDs[sel] {
				return choose(sel, "manual", "已手动选择")
			}
			// The chosen node is no longer in the group (disabled/removed).
			exit = choose(members[0].ID, "first", fmt.Sprintf("已选节点不可用，默认使用 %s", members[0].Name))
			return exit
		}
		if g.DefaultNodeID != "" && memberIDs[g.DefaultNodeID] {
			return choose(g.DefaultNodeID, "default", "默认选中")
		}
		return choose(members[0].ID, "first", fmt.Sprintf("未手动选择，默认使用 %s", members[0].Name))
	case strategy.IsFallbackMode(g.Mode):
		// A fallback source chain reaching itself; offline there is nothing
		// to select from.
		exit.Note = "故障转移组按来源顺序选择第一个可用来源（离线仅展示顺序候选）"
		return exit
	case g.Mode == model.GroupModeLoadBalance:
		exit.ActionType = "unbalanced"
		exit.Note = "按负载均衡策略分发到组内节点"
		return exit
	default:
		exit.Note = fmt.Sprintf("不支持的组模式「%s」", g.Mode)
		return exit
	}
}

func groupName(g model.Group) string {
	if g.Name == "" {
		return "未命名组"
	}
	return g.Name
}

// firstUsableSource picks the first source of a fallback group that can be
// used: when the running kernel reports a source with a live node, use its
// NowNodeID to tell whether it is healthy; sources the kernel does not report
// are assumed available; when offline the first source is used.
func firstUsableSource(g model.Group, byID map[string]model.Group, live *LiveState) (model.Group, bool) {
	for _, srcID := range g.Options.Sources {
		src, ok := byID[srcID]
		if !ok {
			continue
		}
		if live != nil {
			if lg, ok := live.Groups[src.ID]; ok && lg.NowNodeID == "" {
				continue
			}
		}
		return src, true
	}
	return model.Group{}, false
}
