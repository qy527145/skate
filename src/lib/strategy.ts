import type { Action, Match, Rule } from "../mygo";
import { t } from "./i18n";

export type GroupKind = "select" | "auto" | "fallback";

export const KIND_META: Record<GroupKind, { label: string; desc: string }> = {
  select: { label: "手动选择", desc: "由你指定组内的一个节点或引用的代理组作为出口，不会自动切换。" },
  auto: { label: "自动测优", desc: "定时测试组内节点的延迟，自动使用延迟最低的节点；节点来源可以用正则、订阅、协议筛选，也可以引用其它组。" },
  fallback: { label: "故障转移", desc: "把其它组按顺序排成一条链，流量走第一个可用的来源组里的当前节点。" },
};

export const KIND_ORDER: GroupKind[] = ["select", "auto", "fallback"];

/** kindOf maps a persisted mode to the logical group kind. */
export function kindOf(mode?: string): GroupKind {
  if (mode === "fallback") return "fallback";
  if (mode === "url-test" || mode === "load-balance") return "auto";
  return "select";
}

/** modeForKind maps a logical group kind to the persisted mode value. */
export function modeForKind(kind: GroupKind): string {
  return kind === "auto" ? "url-test" : kind;
}

export const MODE_META: Record<string, { label: string; desc: string }> = {
  select: KIND_META.select,
  "url-test": KIND_META.auto,
  "load-balance": KIND_META.auto,
  fallback: KIND_META.fallback,
};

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
  { type: "domain_wildcard", label: "域名通配符", kind: "values", placeholder: "*.example.com", hint: "支持 * （任意多个字符，可跨 .）与 ?（单个字符），每行一个，例如 *.example.com、ads?.example.com" },
  { type: "ip_cidr", label: "IP 段", kind: "values", placeholder: "10.0.0.0/8", hint: "CIDR 写法，每行一个；单个 IP 请写成 /32 或 /128" },
  { type: "ip_suffix", label: "IP 前缀通配", kind: "values", placeholder: "172.16.0.*", hint: "按 IP 从前到后的前缀匹配，每行一个；例如 172.16.0.* 或 172.16.0（等价于 172.16.0.0/24）。只支持末尾的 *，星号可省略" },
  { type: "ip_wildcard", label: "IP 通配符", kind: "values", placeholder: "192.168.52.*", hint: "4 段写法，每段可以是 *（任意 0-255）、具体数字或范围如 100-150；例如 192.168.52.*、192.168.48-55.*、10.*.3.*，每行一个" },
  { type: "ip_port", label: "IP + 端口", kind: "values", placeholder: "192.168.145.16:80", hint: "同时匹配目标 IP（精确 IP、CIDR 或通配符）和端口，每行一条；例如 192.168.145.16:80、192.168.145.0/24:8000-9000、192.168.20.*:80,443，IPv6 写成 [::1]:443" },
  { type: "geosite", label: "GeoSite 分类", kind: "value", placeholder: "cn", hint: "内置 GeoSite 分类名，例如 cn、geolocation-!cn、category-ads-all" },
  { type: "geoip", label: "GeoIP 地区", kind: "value", placeholder: "cn", hint: "国家或地区代码，例如 cn、us" },
  { type: "port", label: "目标端口", kind: "values", placeholder: "80", hint: "单个端口或端口段（8000-9000）混写均可，每行一个" },
  { type: "port_range", label: "端口段", kind: "values", placeholder: "8000-9000", hint: "形如 8000-9000，每行一个" },
  { type: "network", label: "网络协议", kind: "network" },
  { type: "process_name", label: "进程名", kind: "values", placeholder: "curl", hint: "桌面端按发起连接的进程名匹配，每行一个" },
  { type: "process_path", label: "进程路径", kind: "values", placeholder: "/Applications/Safari.app/Contents/MacOS/Safari", hint: "按可执行文件的完整路径精确匹配，每行一个" },
  { type: "process_path_regex", label: "进程路径正则", kind: "values", placeholder: "^/Applications/Google Chrome\\.app/", hint: "按完整路径匹配正则，可一次覆盖同一个应用目录下的所有进程，每行一条" },
  { type: "rule_set", label: "自定义规则集", kind: "value", placeholder: "规则集 ID", hint: "选择「规则集」页中创建或内置的规则集" },
  { type: "logical", label: "逻辑组合", kind: "logical" },
];

export function matchTypeMeta(type: string): MatchTypeMeta {
  return MATCH_TYPES.find((m) => m.type === type) ?? { type, label: type || t("未知条件"), kind: "values" };
}

export const PROTOCOLS: { id: string; label: string; short: string }[] = [
  { id: "vless", label: "VLESS", short: "VLESS" },
  { id: "vmess", label: "VMess", short: "VMess" },
  { id: "trojan", label: "Trojan", short: "Trojan" },
  { id: "ss", label: "Shadowsocks", short: "SS" },
  { id: "hysteria2", label: "Hysteria2", short: "Hy2" },
  { id: "tuic", label: "TUIC", short: "TUIC" },
  { id: "anytls", label: "AnyTLS", short: "AnyTLS" },
  { id: "socks", label: "SOCKS", short: "SOCKS" },
  { id: "http", label: "HTTP", short: "HTTP" },
];

export function protocolLabel(proto: string): string {
  return PROTOCOLS.find((p) => p.id === proto)?.label ?? proto;
}

/** Compact protocol tag for tight badges, e.g. SS instead of Shadowsocks. */
export function protocolShortLabel(proto: string): string {
  return PROTOCOLS.find((p) => p.id === proto)?.short ?? proto;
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

export function describeMatch(m: Match, depth = 0, ruleSetNames?: Record<string, string>): string {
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
    case "domain_wildcard":
      return t("域名通配符 {values}", { values: valuesText(m) });
    case "ip_cidr":
      return `${t("目标 IP 属于 {values}", { values: valuesText(m) })}${m.noResolve ? t("（不解析域名）") : ""}`;
    case "ip_suffix":
      return t("目标 IP 前缀 {values}", { values: valuesText(m) });
    case "ip_wildcard":
      return t("目标 IP 通配符 {values}", { values: valuesText(m) });
    case "ip_port":
      return `${t("目标 IP 与端口 {values}", { values: valuesText(m) })}${m.noResolve ? t("（不解析域名）") : ""}`;
    case "geosite":
      return t("GeoSite 分类 `{value}`", { value: m.value || t("未填写") });
    case "geoip":
      return t("GeoIP 地区 `{value}`", { value: m.value || t("未填写") });
    case "rule_set": {
      if (!m.value) return t("规则集 `{value}`", { value: t("未选择") });
      const name = ruleSetNames?.[m.value];
      return name ? t("规则集「{name}」", { name }) : t("规则集 `{value}`", { value: m.value });
    }
    case "port":
      return t("目标端口 {values}", { values: valuesText(m) });
    case "port_range":
      return t("目标端口段 {values}", { values: valuesText(m) });
    case "network":
      return t("网络协议 {values}", { values: valuesText(m) });
    case "process_name":
      return t("进程名 {values}", { values: valuesText(m) });
    case "process_path":
      return t("进程路径 {values}", { values: valuesText(m) });
    case "process_path_regex":
      return t("进程路径匹配 {values}", { values: valuesText(m) });
    case "logical": {
      const op = (m.op || "and").toLowerCase();
      const opLabel = op === "and" ? t("同时满足") : op === "or" ? t("满足任一") : t("不满足");
      const parts = (m.rules ?? []).map((sub) => describeMatch(sub, depth + 1, ruleSetNames));
      if (parts.length === 0) return t("{op}（未添加子条件）", { op: opLabel });
      if (op === "not") return t("不满足：{part}", { part: parts[0] ?? "" });
      return `${opLabel}${t("：")}${parts.join(t(" 且 "))}`;
    }
    default:
      return `${t(meta.label)}`;
  }
}

export function describeRule(rule: Rule, groups: GroupRef[], ruleSetNames?: Record<string, string>): string {
  return `${describeMatch(rule.match, 0, ruleSetNames)} → ${actionLabel(rule.action, groups)}`;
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
    case "rule_set":
      return { type, value: "" };
    case "network":
      return { type, values: ["tcp"] };
    case "logical":
      return { type, op: "and", rules: [emptyMatch("domain_suffix"), emptyMatch("domain_suffix")] };
    case "ip_cidr":
    case "ip_suffix":
    case "ip_wildcard":
    case "ip_port":
    case "domain_wildcard":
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
  if (nextType !== "geosite" && nextType !== "geoip" && nextType !== "rule_set") {
    nm.values = [...(m.values ?? [])];
  }
  return nm;
}
