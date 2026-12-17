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
	// ActionType is direct | reject | proxy | missing | empty.
	ActionType string `json:"actionType"`
	GroupID    string `json:"groupId,omitempty"`
	GroupName  string `json:"groupName,omitempty"`
	Mode       string `json:"mode,omitempty"`
	NodeID     string `json:"nodeId,omitempty"`
	NodeName   string `json:"nodeName,omitempty"`
	// NodeSource explains where the final node came from: manual | default |
	// first | auto.
	NodeSource string      `json:"nodeSource,omitempty"`
	Note       string      `json:"note,omitempty"`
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

	idx := -1
	for i := range s.Groups {
		if s.Groups[i].ID == action.GroupID {
			idx = i
			break
		}
	}
	if idx < 0 {
		return Exit{ActionType: "missing", Note: "引用的代理组不存在"}
	}
	g := s.Groups[idx]
	name := g.Name
	if name == "" {
		name = "未命名组"
	}
	exit := Exit{
		ActionType: "proxy",
		GroupID:    g.ID,
		GroupName:  name,
		Mode:       g.Mode,
	}
	members, err := strategy.ResolveGroup(g, nodes)
	if err != nil {
		exit.ActionType = "empty"
		exit.Note = "代理组来源无法解析：" + err.Error()
		return exit
	}
	if len(members) == 0 {
		exit.ActionType = "empty"
		exit.Note = "该代理组当前没有节点（不会生效）"
		return exit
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

	switch g.Mode {
	case model.GroupModeSelect:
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

	case model.GroupModeURLTest:
		if hasLiveGroup && memberIDs[liveGroup.NowNodeID] {
			return choose(liveGroup.NowNodeID, "auto", "运行时按延迟自动选择")
		}
		exit.Note = "运行时按延迟自动选择（离线仅展示候选）"
		return exit

	case model.GroupModeFallback:
		if hasLiveGroup && memberIDs[liveGroup.NowNodeID] {
			return choose(liveGroup.NowNodeID, "auto", "自动选用顺序中第一个可用节点")
		}
		exit.Note = "按顺序选用第一个可用节点（离线仅展示顺序候选）"
		return exit

	case model.GroupModeLoadBalance:
		exit.Note = "按负载均衡策略分发到组内节点"
		return exit

	default:
		exit.Note = fmt.Sprintf("不支持的组模式「%s」", g.Mode)
		return exit
	}
}
