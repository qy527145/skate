package ruleengine

import (
	"strings"

	"skate/internal/model"
)

// DescribeMatch renders a natural-language summary of a condition, matching
// the wording used by the strategy editor.
func DescribeMatch(m model.Match) string {
	typeLabel := func() string {
		switch m.Type {
		case model.MatchDomainSuffix:
			return "域名后缀"
		case model.MatchDomain:
			return "域名"
		case model.MatchDomainKeyword:
			return "域名包含"
		case model.MatchDomainRegex:
			return "域名匹配正则"
		case model.MatchDomainWildcard:
			return "域名通配符"
		case model.MatchIPCIDR:
			return "目标 IP 属于"
		case model.MatchIPSuffix:
			return "目标 IP 前缀"
		case model.MatchIPWildcard:
			return "目标 IP 通配符"
		case model.MatchIPPort:
			return "目标 IP:端口"
		case model.MatchPort, model.MatchPortRange:
			return "目标端口"
		case model.MatchNetwork:
			return "网络协议"
		case model.MatchProcessName:
			return "进程名"
		case model.MatchProcessPath:
			return "进程路径"
		case model.MatchProcessPathRegex:
			return "进程路径匹配正则"
		}
		return m.Type
	}()
	valuesText := func() string {
		vals := cleanValues(m.Values)
		if len(vals) == 0 {
			return "（未填写）"
		}
		if len(vals) <= 3 {
			parts := make([]string, len(vals))
			for i, v := range vals {
				parts[i] = "`" + v + "`"
			}
			return strings.Join(parts, "、")
		}
		parts := make([]string, 3)
		for i := 0; i < 3; i++ {
			parts[i] = "`" + vals[i] + "`"
		}
		return strings.Join(parts, "、") + " 等 " + itoa(len(vals)) + " 项"
	}()

	switch m.Type {
	case model.MatchRuleSet:
		if strings.TrimSpace(m.Value) != "" {
			return "规则集 `" + strings.TrimSpace(m.Value) + "`"
		}
		return "规则集（未选择）"
	case model.MatchGeoSite:
		return "GeoSite 分类 `" + valueOr(m.Value, "未填写") + "`"
	case model.MatchGeoIP:
		return "GeoIP 地区 `" + valueOr(m.Value, "未填写") + "`"
	case model.MatchIPSuffix:
		return typeLabel + " " + valuesText
	case model.MatchIPWildcard:
		return typeLabel + " " + valuesText
	case model.MatchIPCIDR:
		suffix := ""
		if m.NoResolve {
			suffix = "（不解析域名）"
		}
		return typeLabel + " " + valuesText + suffix
	case model.MatchLogical:
		op := strings.ToLower(strings.TrimSpace(m.Op))
		parts := make([]string, 0, len(m.Rules))
		for _, sub := range m.Rules {
			parts = append(parts, DescribeMatch(sub))
		}
		joined := strings.Join(parts, "、")
		switch op {
		case "and":
			return "同时满足：" + joined
		case "or":
			return "满足任一：" + joined
		case "not":
			if len(parts) == 0 {
				return "不满足：（未添加子条件）"
			}
			return "不满足：" + parts[0]
		default:
			return "逻辑组合（" + op + "）：" + joined
		}
	default:
		return typeLabel + " " + valuesText
	}
}

func valueOr(v, def string) string {
	v = strings.TrimSpace(v)
	if v == "" {
		return def
	}
	return v
}

// DescribeAction renders a natural-language summary of an action.
func DescribeAction(a model.Action, groups []model.Group) string {
	switch strings.ToLower(strings.TrimSpace(a.Type)) {
	case model.ActionProxy:
		for _, g := range groups {
			if g.ID == a.GroupID {
				name := strings.TrimSpace(g.Name)
				if name == "" {
					name = "未命名组"
				}
				return "走「" + name + "」"
			}
		}
		return "走代理组"
	case model.ActionDirect:
		return "直连"
	case model.ActionReject:
		return "拒绝"
	default:
		if a.Type == "" {
			return "未设置"
		}
		return a.Type
	}
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var buf [20]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}
