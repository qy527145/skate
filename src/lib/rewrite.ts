import type { RewriteAction, RewriteRule, RewriteStatus } from "../mygo";

export const METHODS = ["GET", "POST", "PUT", "PATCH", "DELETE", "HEAD", "OPTIONS"] as const;

export const SCRIPT_EXAMPLE = `# 请求阶段：按条件放行，可改请求头或请求体
def match(req):
    return True

def pre(req):
    req.headers.set("x-skate", "1")

# 响应阶段：拿到状态码、响应头和 body
def post(req, res):
    if res.status == 200 and "json" in res.content_type:
        res.body.text = res.body.text.replace('"newUI":false', '"newUI":true')
`;

export function escapeRegExp(input: string): string {
  return input.replace(/[.*+?^${}()|[\]\\]/g, "\\$&");
}

export interface ParsedTarget {
  raw: string;
  scheme: string;
  host: string;
  port: string;
  path: string;
  pathRegex: string;
  hasQuery: boolean;
  hasFragment: boolean;
  name: string;
}

/**
 * Parse a user-facing URL into the two values the rule model needs: the host
 * that decides decryption scope and a path regex that decides whether the
 * rule acts. A bare host is accepted; query strings are ignored for matching
 * so cache-busting parameters do not defeat the rule.
 */
export function parseTargetURL(raw: string): ParsedTarget | null {
  let text = raw.trim();
  if (!text || /\s/.test(text)) return null;
  if (!/^[a-zA-Z][a-zA-Z0-9+.-]*:\/\//.test(text)) {
    text = "https://" + text.replace(/^\/+/, "");
  }
  let url: URL;
  try {
    url = new URL(text);
  } catch {
    return null;
  }
  if (url.protocol !== "http:" && url.protocol !== "https:") return null;
  if (!url.hostname) return null;
  const path = url.pathname || "/";
  const hasQuery = url.search.length > 1;
  const pathRegex = path === "/" && !hasQuery ? "" : `^${escapeRegExp(path)}(\\?|$)`;
  const segments = path.split("/").filter(Boolean);
  let name = segments.length ? segments[segments.length - 1]! : "";
  try {
    name = decodeURIComponent(name);
  } catch {
    // keep the encoded segment
  }
  if (!name) name = url.hostname;
  return {
    raw: url.toString(),
    scheme: url.protocol.replace(":", ""),
    host: url.hostname.toLowerCase(),
    port: url.port,
    path,
    pathRegex,
    hasQuery,
    hasFragment: Boolean(url.hash),
    name,
  };
}

/** Parse only when the text looks like a complete URL, not a bare domain. */
export function parseSingleURL(raw: string): ParsedTarget | null {
  const text = raw.trim();
  if (!text || /\s/.test(text)) return null;
  if (!text.includes("://") && !text.includes("/")) return null;
  return parseTargetURL(text);
}

export function cloneRule(rule: RewriteRule): RewriteRule {
  return JSON.parse(JSON.stringify(rule)) as RewriteRule;
}

export function emptyRule(): RewriteRule {
  return {
    id: "",
    name: "",
    enabled: true,
    dryRun: false,
    position: 0,
    match: {
      hosts: { type: "suffix", values: [] },
      methods: [],
      pathRegex: "",
      contentTypes: [],
      statuses: [],
    },
    actions: [{ type: "removeResponseHeader", name: "content-security-policy", value: "" }],
  };
}

export function newAction(type: string, scriptExample = SCRIPT_EXAMPLE): RewriteAction {
  switch (type) {
    case "setRequestHeader":
      return { type, name: "", value: "" };
    case "removeRequestHeader":
      return { type, name: "" };
    case "setResponseHeader":
      return { type, name: "", value: "" };
    case "removeResponseHeader":
      return { type, name: "" };
    case "replaceBody":
      return { type, pattern: "", replacement: "", regex: true, all: true, maxBodyBytes: 2 * 1024 * 1024 };
    case "mock":
      return { type, status: 200, headers: { "content-type": "application/json" }, body: "{}" };
    case "redirect":
      return { type, status: 302, url: "https://" };
    case "block":
      return { type, status: 403 };
    case "script":
      return {
        type,
        script: {
          lang: "python",
          source: scriptExample,
          phases: ["request", "response"],
          timeoutMs: 1500,
          body: "text",
        },
      };
    default:
      return { type };
  }
}

export function actionLabel(a: RewriteAction): string {
  switch (a.type) {
    case "setRequestHeader":
      return `请求头 ${a.name || "…"}`;
    case "removeRequestHeader":
      return `删请求头 ${a.name || "…"}`;
    case "setResponseHeader":
      return `响应头 ${a.name || "…"}`;
    case "removeResponseHeader":
      return `删响应头 ${a.name || "…"}`;
    case "replaceBody":
      return a.regex ? "正则替换响应体" : "文本替换响应体";
    case "mock":
      return `返回 ${a.status || 200}`;
    case "redirect":
      return `重定向 ${a.status || 302}`;
    case "block":
      return `阻断 ${a.status || 403}`;
    case "script":
      return "Python 脚本";
    default:
      return a.type;
  }
}

export function actionTone(a: RewriteAction): "neutral" | "accent" | "cyan" | "warn" | "danger" {
  switch (a.type) {
    case "script":
      return "cyan";
    case "mock":
      return "accent";
    case "redirect":
      return "warn";
    case "block":
      return "danger";
    case "replaceBody":
      return "accent";
    default:
      return "neutral";
  }
}

export function actionIcon(a: RewriteAction): string {
  switch (a.type) {
    case "script":
      return "terminal";
    case "mock":
      return "database";
    case "redirect":
      return "route";
    case "block":
      return "shield";
    case "replaceBody":
      return "edit";
    default:
      return "sliders";
  }
}

export function hostLabel(rule: RewriteRule): string {
  const values = rule.match.hosts.values ?? [];
  if (values.length === 0) return "未填写域名";
  if (values.length === 1) return values[0]!;
  return `${values[0]} +${values.length - 1}`;
}

export function ruleSummary(rule: RewriteRule): string {
  const parts: string[] = [];
  const hosts = rule.match.hosts.values ?? [];
  if (hosts.length) {
    parts.push(`${rule.match.hosts.type === "exact" ? "精确" : "后缀"} ${hosts.join("、")}`);
  }
  if (rule.match.methods?.length) parts.push(rule.match.methods.join("/"));
  if (rule.match.pathRegex) parts.push(`路径 ${rule.match.pathRegex}`);
  if (rule.match.contentTypes?.length) parts.push(`响应 ${rule.match.contentTypes.join("、")}`);
  if (rule.match.statuses?.length) parts.push(`状态 ${rule.match.statuses.join("、")}`);
  return parts.join(" · ") || "尚未设置匹配条件";
}

export function ruleStat(status: RewriteStatus | null, id: string) {
  return status?.stats?.[id];
}

export function templateRules(scriptExample = SCRIPT_EXAMPLE): { id: string; title: string; description: string; rule: RewriteRule }[] {
  const base = emptyRule();
  return [
    {
      id: "ads",
      title: "去掉广告字段",
      description: "把 JSON 响应里的 ads 数组清空，并删掉广告标记头。",
      rule: {
        ...cloneRule(base),
        name: "去掉信息流广告",
        match: {
          hosts: { type: "suffix", values: ["example.com"] },
          methods: ["GET"],
          pathRegex: "^/api/(feed|timeline)",
          contentTypes: ["application/json"],
          statuses: [200],
        },
        actions: [
          { type: "removeResponseHeader", name: "x-ad" },
          {
            type: "replaceBody",
            pattern: '"ads"\\s*:\\s*\\[[^\\]]*\\]',
            replacement: '"ads":[]',
            regex: true,
            all: true,
            maxBodyBytes: 2 * 1024 * 1024,
          },
        ],
      },
    },
    {
      id: "headers",
      title: "删除限制性响应头",
      description: "去掉 CSP 与 X-Frame-Options，用于自己的调试环境。",
      rule: {
        ...cloneRule(base),
        name: "去掉页面限制",
        match: {
          hosts: { type: "suffix", values: ["example.com"] },
          methods: ["GET"],
          pathRegex: "",
          contentTypes: [],
          statuses: [],
        },
        actions: [
          { type: "removeResponseHeader", name: "content-security-policy" },
          { type: "removeResponseHeader", name: "x-frame-options" },
        ],
      },
    },
    {
      id: "mock",
      title: "固定接口返回",
      description: "让某个接口直接返回固定 JSON，不请求上游。",
      rule: {
        ...cloneRule(base),
        name: "固定功能开关",
        match: {
          hosts: { type: "exact", values: ["api.example.com"] },
          methods: ["GET"],
          pathRegex: "^/api/feature-flags$",
          contentTypes: [],
          statuses: [],
        },
        actions: [
          {
            type: "mock",
            status: 200,
            headers: { "content-type": "application/json" },
            body: '{"newUI":false}',
          },
        ],
      },
    },
    {
      id: "script",
      title: "Python 脚本",
      description: "需要按 header、body 做复杂判断时，用脚本 hook。",
      rule: {
        ...cloneRule(base),
        name: "脚本改写响应",
        match: {
          hosts: { type: "suffix", values: ["example.com"] },
          methods: [],
          pathRegex: "",
          contentTypes: [],
          statuses: [],
        },
        actions: [newAction("script", scriptExample)],
      },
    },
  ];
}
