import type { Action, Match, Rule } from "../mygo";
import { t } from "./i18n";

export const MODE_META: Record<string, { label: string; desc: string }> = {
  select: { label: "手动选择", desc: "你自己从组内节点中挑一个，不会自动切换。" },
  "url-test": { label: "自动测优", desc: "定期测试组内节点的延迟，自动选用延迟最低的节点。" },
  fallback: { label: "故障转移", desc: "按顺序使用第一个可用节点，不可用时自动切到下一个。" },
  "load-balance": { label: "负载均衡", desc: "把连接分散到组内多个节点（实验性）。" },
};

export const MODE_ORDER = ["select", "url-test", "fallback", "load-balance"];

export type MatchKind = "values" | "value" | "network" | "logical";

export interface MatchTypeMeta {
  type: string;
  label: string;
  kind: MatchKind;
  placeholder?: string;
  hint?: string;
}

export const MATCH_TYPES: MatchTypeMeta[] = [
  { type: "domain_suffix", label: "域名后缀", kind: "values", placeholder: "example.com", hint: "匹配该域名及其所有子域名，每行一个" },
  { type: "domain", label: "精确域名", kind: "values", placeholder: "www.example.com", hint: "只匹配完全相同的域名，每行一个" },
  { type: "domain_keyword", label: "域名关键词", kind: "values", placeholder: "google", hint: "域名中包含该关键词即命中，每行一个" },
  { type: "domain_regex", label: "域名正则", kind: "values", placeholder: "^.*\\.example\\.com$", hint: "Go RE2 正则，每行一条" },
  { type: "ip_cidr", label: "IP 段", kind: "values", placeholder: "10.0.0.0/8", hint: "CIDR 写法，每行一个；单个 IP 请写成 /32 或 /128" },
  { type: "geosite", label: "GeoSite 分类", kind: "value", placeholder: "cn", hint: "内置 GeoSite 分类名，例如 cn、geolocation-!cn、category-ads-all" },
  { type: "geoip", label: "GeoIP 地区", kind: "value", placeholder: "cn", hint: "国家或地区代码，例如 cn、us" },
  { type: "port", label: "目标端口", kind: "values", placeholder: "80", hint: "单个端口或端口段（8000-9000）混写均可，每行一个" },
  { type: "port_range", label: "端口段", kind: "values", placeholder: "8000-9000", hint: "形如 8000-9000，每行一个" },
  { type: "network", label: "网络协议", kind: "network" },
  { type: "process_name", label: "进程名", kind: "values", placeholder: "curl", hint: "桌面端按发起连接的进程名匹配，每行一个" },
  { type: "logical", label: "逻辑组合", kind: "logical" },
];

export function matchTypeMeta(type: string): MatchTypeMeta {
  return MATCH_TYPES.find((m) => m.type === type) ?? { type, label: type || t("未知条件"), kind: "values" };
}

export const PROTOCOLS: { id: string; label: string }[] = [
  { id: "vless", label: "VLESS" },
  { id: "vmess", label: "VMess" },
  { id: "trojan", label: "Trojan" },
  { id: "ss", label: "Shadowsocks" },
  { id: "hysteria2", label: "Hysteria2" },
  { id: "tuic", label: "TUIC" },
  { id: "anytls", label: "AnyTLS" },
  { id: "socks", label: "SOCKS" },
  { id: "http", label: "HTTP" },
];

export function protocolLabel(proto: string): string {
  return PROTOCOLS.find((p) => p.id === proto)?.label ?? proto;
}

export type GroupRef = { id: string; name: string };

export function actionLabel(action: Action, groups: GroupRef[]): string {
  switch (action.type) {
    case "proxy": {
      const g = groups.find((x) => x.id === action.groupId);
      return g ? t("走「{name}」", { name: g.name || t("未命名组") }) : t("走代理组");
    }
    case "direct":
      return t("直连");
    case "reject":
      return t("拒绝");
    default:
      return action.type || t("未设置");
  }
}

function valuesText(m: Match): string {
  const vals = (m.values ?? []).filter((v) => v.trim() !== "");
  if (vals.length === 0) return t("（未填写）");
  if (vals.length <= 3) return vals.map((v) => `\`${v}\``).join(t("、"));
  return `${vals
    .slice(0, 3)
    .map((v) => `\`${v}\``)
    .join(t("、"))}${t(" 等 {n} 项", { n: vals.length })}`;
}

export function describeMatch(m: Match, depth = 0): string {
  const meta = matchTypeMeta(m.type);
  switch (m.type) {
    case "domain_suffix":
      return t("域名后缀 {values}", { values: valuesText(m) });
    case "domain":
      return t("域名 {values}", { values: valuesText(m) });
    case "domain_keyword":
      return t("域名包含 {values}", { values: valuesText(m) });
    case "domain_regex":
      return t("域名匹配正则 {values}", { values: valuesText(m) });
    case "ip_cidr":
      return `${t("目标 IP 属于 {values}", { values: valuesText(m) })}${m.noResolve ? t("（不解析域名）") : ""}`;
    case "geosite":
      return t("GeoSite 分类 `{value}`", { value: m.value || t("未填写") });
    case "geoip":
      return t("GeoIP 地区 `{value}`", { value: m.value || t("未填写") });
    case "port":
      return t("目标端口 {values}", { values: valuesText(m) });
    case "port_range":
      return t("目标端口段 {values}", { values: valuesText(m) });
    case "network":
      return t("网络协议 {values}", { values: valuesText(m) });
    case "process_name":
      return t("进程名 {values}", { values: valuesText(m) });
    case "logical": {
      const op = (m.op || "and").toLowerCase();
      const opLabel = op === "and" ? t("同时满足") : op === "or" ? t("满足任一") : t("不满足");
      const parts = (m.rules ?? []).map((sub) => describeMatch(sub, depth + 1));
      if (parts.length === 0) return t("{op}（未添加子条件）", { op: opLabel });
      if (op === "not") return t("不满足：{part}", { part: parts[0] ?? "" });
      return `${opLabel}${t("：")}${parts.join(t(" 且 "))}`;
    }
    default:
      return `${t(meta.label)}`;
  }
}

export function describeRule(rule: Rule, groups: GroupRef[]): string {
  return `${describeMatch(rule.match)} → ${actionLabel(rule.action, groups)}`;
}

let seq = 0;
export function localID(prefix: string): string {
  seq += 1;
  return `${prefix}_${Date.now().toString(36)}${seq.toString(36)}`;
}

export function emptyMatch(type = "domain_suffix"): Match {
  switch (type) {
    case "geosite":
    case "geoip":
      return { type, value: "" };
    case "network":
      return { type, values: ["tcp"] };
    case "logical":
      return { type, op: "and", rules: [emptyMatch("domain_suffix"), emptyMatch("domain_suffix")] };
    case "ip_cidr":
      return { type, values: [] };
    default:
      return { type, values: [] };
  }
}

/** convertValues switches the match type while doing a best-effort carry-over. */
export function convertMatchType(m: Match, nextType: string): Match {
  if (m.type === nextType) return m;
  if (nextType === "logical") return emptyMatch("logical");
  if (m.type === "geosite" || m.type === "geoip") {
    const nm = emptyMatch(nextType);
    if (m.value) nm.values = [m.value];
    return nm;
  }
  const nm = emptyMatch(nextType);
  if (nextType === "network") {
    const vals = (m.values ?? []).map((v) => v.toLowerCase()).filter((v) => v === "tcp" || v === "udp");
    nm.values = vals.length > 0 ? vals : ["tcp"];
    return nm;
  }
  if (nextType !== "geosite" && nextType !== "geoip") {
    nm.values = [...(m.values ?? [])];
  }
  return nm;
}
