"""Skate's rewrite executor for mitmproxy.

The app compiles user rules to rules.json and writes the Python hooks next to
it. This addon only executes that document: matching, declarative actions and
the match/pre/post script hooks. Rule semantics live in Go, so a mitmproxy
upgrade rarely needs a change here.

Environment:
  SKATE_REWRITE_RULES         compiled rules.json
  SKATE_REWRITE_STATUS        status.json written by this addon
  SKATE_REWRITE_ADDON_VERSION content hash of this file, reported in status

Failure policy: a bad rule, script or action is logged and skipped, and the
flow continues untouched. The addon never takes the proxy down.
"""

from __future__ import annotations

import json
import os
import re
import signal
import threading
import time
from urllib.parse import parse_qsl, urlsplit

from mitmproxy import ctx, http

try:
    from mitmproxy import version as mitmproxy_version

    MITMPROXY_VERSION = mitmproxy_version.VERSION
except Exception:  # pragma: no cover - very old mitmproxy
    MITMPROXY_VERSION = "unknown"

RULES_PATH = os.environ.get("SKATE_REWRITE_RULES", "")
STATUS_PATH = os.environ.get("SKATE_REWRITE_STATUS", "")
ADDON_VERSION = os.environ.get("SKATE_REWRITE_ADDON_VERSION", "dev")
SCHEMA_VERSION = 1
RELOAD_INTERVAL = 1.0
STATUS_INTERVAL = 2.0
MAX_SCRIPT_BODY = 16 << 20

REQUEST_HEADERS = {"setRequestHeader", "removeRequestHeader"}
RESPONSE_HEADERS = {"setResponseHeader", "removeResponseHeader"}
TERMINAL = {"mock", "redirect", "block"}
SKIP_BODY_TYPES = ("text/event-stream", "application/grpc")
SCRIPT_STORES: dict[str, dict] = {}


def _now() -> int:
    return int(time.time())


def _is_text_type(content_type: str) -> bool:
    ct = content_type.lower()
    return (
        ct.startswith("text/")
        or "json" in ct
        or "javascript" in ct
        or "xml" in ct
        or "x-www-form-urlencoded" in ct
    )


class Headers:
    """Case-insensitive header view with a small, explicit API."""

    def __init__(self, headers):
        self._headers = headers

    def get(self, name, default=None):
        return self._headers.get(name, default)

    def set(self, name, value):
        self._headers[str(name)] = str(value)

    def remove(self, name):
        if name in self._headers:
            del self._headers[name]

    def items(self):
        return list(self._headers.items())

    def __getitem__(self, name):
        return self._headers[name]

    def __setitem__(self, name, value):
        self.set(name, value)

    def __delitem__(self, name):
        self.remove(name)

    def __contains__(self, name):
        return name in self._headers

    def __iter__(self):
        return iter(self._headers)

    def __len__(self):
        return len(self._headers)


class Body:
    """Lazy body access. `mode` is none, text or bytes (declared by script)."""

    def __init__(self, message, mode: str):
        self._message = message
        self._mode = mode or "none"

    def _check(self):
        if self._mode == "none":
            raise ValueError("脚本未声明 body：请在脚本动作里把请求体/响应体设为 text 或 bytes")
        if len(self._message.raw_content or b"") > MAX_SCRIPT_BODY:
            raise ValueError("body 超过 16 MiB，已跳过")

    @property
    def text(self):
        self._check()
        return self._message.get_text(strict=False)

    @text.setter
    def text(self, value):
        self._check()
        self._message.set_text(str(value))

    @property
    def bytes(self):
        self._check()
        return self._message.raw_content

    @bytes.setter
    def bytes(self, value):
        self._check()
        self._message.set_content(bytes(value))


class Request:
    def __init__(self, flow, body_mode):
        self._flow = flow
        self.headers = Headers(flow.request.headers)
        self.body = Body(flow.request, body_mode)

    @property
    def method(self):
        return self._flow.request.method

    @method.setter
    def method(self, value):
        self._flow.request.method = str(value)

    @property
    def url(self):
        return self._flow.request.url

    @url.setter
    def url(self, value):
        self._flow.request.url = str(value)

    @property
    def host(self):
        return self._flow.request.pretty_host

    @host.setter
    def host(self, value):
        self._flow.request.host = str(value)

    @property
    def path(self):
        return self._flow.request.path

    @path.setter
    def path(self, value):
        self._flow.request.path = str(value)

    @property
    def query(self):
        return dict(parse_qsl(urlsplit(self._flow.request.url).query))

    @property
    def scheme(self):
        return self._flow.request.scheme


class Response:
    def __init__(self, flow, body_mode):
        self._flow = flow
        self.headers = Headers(flow.response.headers)
        self.body = Body(flow.response, body_mode)

    @property
    def status(self):
        return self._flow.response.status_code

    @status.setter
    def status(self, value):
        self._flow.response.status_code = int(value)

    @property
    def content_type(self):
        return self._flow.response.headers.get("content-type", "")


class FlowContext:
    def __init__(self, flow):
        self.id = flow.id
        self.meta = flow.metadata.setdefault("skate.script", {})


class ScriptContext:
    def __init__(self, name: str, flow, dry_run: bool):
        self.script = name
        self.flow = FlowContext(flow)
        self.store = SCRIPT_STORES.setdefault(name, {})
        self.dry_run = dry_run

    def log(self, message, level="info"):
        line = f"skate-script[{self.script}]: {message}"
        fn = getattr(ctx.log, level, ctx.log.info)
        fn(line)


class Script:
    def __init__(self, action: dict):
        self.path = action.get("scriptPath", "")
        self.name = action.get("scriptName") or os.path.basename(self.path)
        self.phases = set(action.get("phases") or ["request", "response"])
        self.timeout = max(0.1, min(10.0, int(action.get("timeoutMs") or 1500) / 1000.0))
        self.body_mode = action.get("bodyMode") or "none"
        self.post_on_short_circuit = bool(action.get("postOnShortCircuit"))
        self.error = ""
        self.match_hook = None
        self.pre_hook = None
        self.post_hook = None
        self._load()

    def _load(self):
        try:
            with open(self.path, encoding="utf-8") as f:
                source = f.read()
            code = compile(source, self.path, "exec")
            namespace = {"__name__": f"skate_script_{self.name}", "__file__": self.path}
            exec(code, namespace)  # noqa: S102 - user-installed local hook
            self.match_hook = namespace.get("match")
            self.pre_hook = namespace.get("pre")
            self.post_hook = namespace.get("post")
            for hook in ("match_hook", "pre_hook", "post_hook"):
                fn = getattr(self, hook)
                if fn is not None and not callable(fn):
                    raise TypeError(f"{hook} 不是函数")
        except Exception as e:  # keep the rest of the ruleset working
            self.error = str(e)

    def _call(self, fn, args):
        if not callable(fn):
            return None
        if threading.current_thread() is threading.main_thread() and hasattr(signal, "SIGALRM"):
            def _alarm(_signum, _frame):
                raise TimeoutError(f"脚本执行超过 {self.timeout:.2f}s")

            previous = signal.signal(signal.SIGALRM, _alarm)
            signal.setitimer(signal.ITIMER_REAL, self.timeout)
            try:
                return fn(*args)
            finally:
                signal.setitimer(signal.ITIMER_REAL, 0)
                signal.signal(signal.SIGALRM, previous)
        return fn(*args)

    def match(self, flow, req):
        if self.match_hook is None:
            return True
        return bool(self._call(self.match_hook, (req,)))

    def pre(self, flow, req, dry_run: bool):
        if dry_run or self.pre_hook is None:
            return None
        return self._call(self.pre_hook, (req,))

    def post(self, flow, req, res, dry_run: bool):
        if dry_run or self.post_hook is None:
            return None
        return self._call(self.post_hook, (req, res))


class SkateRewrite:
    def __init__(self):
        self.rules = []
        self.scripts = {}
        self.stamp = None
        self.checked = 0.0
        self.flushed = 0.0
        self.generation = 0
        self.error = ""
        self.stats = {}

    # ---- lifecycle ---------------------------------------------------
    def load(self, loader):
        self._reload(force=True)
        self._write_status()

    def done(self):
        self._write_status()

    def _reload(self, force=False):
        now = time.monotonic()
        if not force and now - self.checked < RELOAD_INTERVAL:
            return
        self.checked = now
        if not RULES_PATH:
            return
        try:
            st = os.stat(RULES_PATH)
        except OSError:
            return
        stamp = (st.st_mtime_ns, st.st_size)
        if stamp == self.stamp:
            return
        try:
            with open(RULES_PATH, encoding="utf-8") as f:
                doc = json.load(f)
            if doc.get("schemaVersion") != SCHEMA_VERSION:
                raise ValueError(f"不支持的 schemaVersion {doc.get('schemaVersion')!r}")
            rules = []
            scripts = {}
            for raw in doc.get("rules") or []:
                rule = self._compile_rule(raw, scripts)
                if rule:
                    rules.append(rule)
            self.rules = rules
            self.scripts = scripts
            self.stamp = stamp
            self.generation += 1
            self.error = ""
            ctx.log.info(f"skate-rewrite: loaded {len(rules)} rule(s), {len(scripts)} script(s)")
        except Exception as e:  # keep last good ruleset
            self.error = str(e)
            ctx.log.warn(f"skate-rewrite: reload failed, keeping previous rules: {e}")
        self._write_status()

    def _compile_rule(self, raw, scripts):
        if not isinstance(raw, dict):
            return None
        m = raw.get("match") or {}
        hosts = [str(v).lower() for v in m.get("hosts") or []]
        path = None
        if m.get("pathRegex"):
            try:
                path = re.compile(m["pathRegex"])
            except re.error as e:
                raise ValueError(f"规则 {raw.get('name')!r} 的路径正则无效：{e}")
        rule = {
            "id": str(raw.get("id") or ""),
            "name": str(raw.get("name") or "rule"),
            "dry": bool(raw.get("dryRun")),
            "hostType": str(m.get("hostType") or "suffix"),
            "hosts": hosts,
            "methods": [str(v).upper() for v in m.get("methods") or []],
            "path": path,
            "contentTypes": [str(v).lower() for v in m.get("contentTypes") or []],
            "statuses": [int(v) for v in m.get("statuses") or []],
            "actions": [],
            "counted": False,
        }
        for action in raw.get("actions") or []:
            if not isinstance(action, dict):
                continue
            action = dict(action)
            if action.get("type") == "script":
                script = Script(action)
                scripts[script.path] = script
                action["_script"] = script
                if script.error:
                    self._error_rule(rule["id"], f"脚本 {script.name} 加载失败：{script.error}")
            rule["actions"].append(action)
        return rule

    # ---- matching ----------------------------------------------------
    def _host_ok(self, host, rule):
        t = rule["hostType"]
        if not rule["hosts"]:
            return True
        for v in rule["hosts"]:
            if t == "exact" and host == v:
                return True
            if t == "suffix" and (host == v or host.endswith("." + v)):
                return True
            if t == "keyword" and v in host:
                return True
            if t == "regex" and re.search(v, host):
                return True
        return False

    def _match(self, flow, rule, phase):
        req = flow.request
        if not self._host_ok(req.pretty_host.lower(), rule):
            return False
        if rule["methods"] and req.method.upper() not in rule["methods"]:
            return False
        if rule["path"] and not rule["path"].search(req.path):
            return False
        if phase == "response":
            res = flow.response
            if res is None:
                return False
            if rule["statuses"] and res.status_code not in rule["statuses"]:
                return False
            if rule["contentTypes"]:
                ct = (res.headers.get("content-type") or "").lower()
                if not any(v in ct for v in rule["contentTypes"]):
                    return False
        return True

    # ---- actions -----------------------------------------------------
    def _replace_body(self, msg, action):
        ct = (msg.headers.get("content-type") or "").lower()
        if any(v in ct for v in SKIP_BODY_TYPES):
            return False
        if not _is_text_type(ct):
            return False
        raw = msg.raw_content
        if raw is None or len(raw) > int(action.get("maxBodyBytes") or (2 << 20)):
            return False
        text = msg.get_text(strict=False)
        if text is None:
            return False
        pattern = str(action.get("pattern", ""))
        replacement = str(action.get("replacement", ""))
        count = 0 if action.get("all", True) else 1
        if action.get("regex", True):
            new = re.sub(pattern, replacement, text, count=count)
        else:
            new = text.replace(pattern, replacement, -1 if count == 0 else count)
        if new == text:
            return False
        msg.set_text(new)  # keeps content-encoding, recomputes content-length
        return True

    def _apply_action(self, flow, action, phase):
        """Apply one declarative action. Returns True when it terminates."""
        kind = action.get("type")
        msg = flow.request if phase == "request" else flow.response
        if kind in REQUEST_HEADERS or kind in RESPONSE_HEADERS:
            name = str(action.get("name", ""))
            if kind.startswith("set"):
                msg.headers[name] = str(action.get("value", ""))
            elif name in msg.headers:
                del msg.headers[name]
            return False
        if kind == "replaceBody" and phase == "response":
            self._replace_body(msg, action)
            return False
        if kind == "mock":
            body = str(action.get("body", "")).encode("utf-8")
            headers = {str(k): str(v) for k, v in (action.get("headers") or {}).items()}
            flow.response = http.Response.make(int(action.get("status") or 200), body, headers)
            return True
        if kind == "redirect":
            flow.response = http.Response.make(
                int(action.get("status") or 302), b"", {"Location": str(action.get("url", ""))}
            )
            return True
        if kind == "block":
            flow.response = http.Response.make(
                int(action.get("status") or 403), b"blocked by skate rewrite"
            )
            return True
        return False

    def _to_response(self, value):
        if isinstance(value, http.Response):
            return value
        if not isinstance(value, dict):
            return None
        body = value.get("body", "")
        if isinstance(body, str):
            body = body.encode("utf-8")
        headers = {str(k): str(v) for k, v in (value.get("headers") or {}).items()}
        return http.Response.make(int(value.get("status") or 200), body or b"", headers)

    # ---- execution ---------------------------------------------------
    def _script_for_phase(self, action, phase):
        script = action.get("_script")
        if script is None or script.error:
            return None
        if phase not in script.phases:
            return None
        return script

    def _request_actions(self, rule):
        out = []
        for action in rule["actions"]:
            kind = action.get("type")
            if kind in REQUEST_HEADERS or kind in TERMINAL:
                out.append(action)
            elif kind in RESPONSE_HEADERS or kind == "replaceBody":
                continue
            elif kind == "script":
                script = self._script_for_phase(action, "request")
                if script and (script.pre_hook or script.match_hook):
                    out.append(action)
        return out

    def _response_actions(self, rule):
        out = []
        for action in rule["actions"]:
            kind = action.get("type")
            if kind in RESPONSE_HEADERS or kind == "replaceBody":
                out.append(action)
            elif kind in REQUEST_HEADERS or kind in TERMINAL:
                continue
            elif kind == "script":
                script = self._script_for_phase(action, "response")
                if script and script.post_hook:
                    out.append(action)
        return out

    def _match_gate(self, flow, rule):
        """Run every script match hook once per flow for this rule."""
        cache = flow.metadata.setdefault("skate.matched", {})
        if rule["id"] in cache:
            return cache[rule["id"]]
        ok = True
        for action in rule["actions"]:
            if action.get("type") != "script":
                continue
            script = action.get("_script")
            if script is None or script.error or script.match_hook is None:
                continue
            req = Request(flow, script.body_mode)
            try:
                if not script.match(flow, req):
                    ok = False
                    break
            except Exception as e:
                self._error_rule(rule["id"], f"脚本 {script.name} match 失败：{e}")
                ok = False
                break
        cache[rule["id"]] = ok
        return ok

    def _count_hit(self, flow, rule):
        counted = flow.metadata.setdefault("skate.counted", {})
        if counted.get(rule["id"]):
            return False
        counted[rule["id"]] = True
        stat = self.stats.setdefault(rule["id"], {"hits": 0, "errors": 0, "lastHit": 0})
        stat["hits"] += 1
        stat["lastHit"] = _now()
        return True

    def _mark_error(self, rule_id, message):
        self._error_rule(rule_id, message)

    def _error_rule(self, rule_id, message):
        stat = self.stats.setdefault(rule_id, {"hits": 0, "errors": 0, "lastHit": 0})
        stat["errors"] += 1
        ctx.log.warn(f"skate-rewrite: {message}")

    def _comment(self, flow):
        hits = flow.metadata.get("skate.hits") or []
        dry = flow.metadata.get("skate.dry") or []
        if not hits and not dry:
            return
        label = "skate(dry): " if dry and not hits else "skate: "
        parts = list(hits)
        if dry:
            parts.extend(f"{name}（试运行）" for name in dry)
        flow.comment = label + ", ".join(parts)

    def _run(self, flow, phase):
        hits = []
        dry_hits = []
        for rule in self.rules:
            if phase == "request":
                if not self._match(flow, rule, "request"):
                    continue
                if not self._match_gate(flow, rule):
                    continue
                actions = self._request_actions(rule)
                if not actions:
                    continue
                if rule["dry"]:
                    if self._count_hit(flow, rule):
                        dry_hits.append(rule["name"])
                    continue
                if self._count_hit(flow, rule):
                    hits.append(rule["name"])
                terminal = self._run_request_actions(flow, rule, actions)
                if terminal:
                    break
            else:
                if not self._match(flow, rule, "response"):
                    continue
                if not self._match_gate(flow, rule):
                    continue
                actions = self._response_actions(rule)
                if not actions:
                    continue
                if rule["dry"]:
                    if self._count_hit(flow, rule):
                        dry_hits.append(rule["name"])
                    continue
                if self._count_hit(flow, rule):
                    hits.append(rule["name"])
                self._run_response_actions(flow, rule, actions)
        if hits:
            flow.metadata.setdefault("skate.hits", []).extend(hits)
        if dry_hits:
            flow.metadata.setdefault("skate.dry", []).extend(dry_hits)
        self._comment(flow)
        self._flush_if_due()

    def _run_request_actions(self, flow, rule, actions):
        for action in actions:
            try:
                if action.get("type") == "script":
                    script = action.get("_script")
                    req = Request(flow, script.body_mode)
                    result = script.pre(flow, req, False)
                    if result is not None:
                        response = self._to_response(result)
                        if response is not None:
                            flow.response = response
                            flow.metadata["skate.terminal"] = True
                            return True
                    continue
                if self._apply_action(flow, action, "request"):
                    flow.metadata["skate.terminal"] = True
                    return True
            except Exception as e:
                self._mark_error(rule["id"], f"{rule['name']}：{e}")
        return False

    def _run_response_actions(self, flow, rule, actions):
        for action in actions:
            try:
                if action.get("type") == "script":
                    script = action.get("_script")
                    req = Request(flow, script.body_mode)
                    res = Response(flow, script.body_mode)
                    script.post(flow, req, res, False)
                    continue
                self._apply_action(flow, action, "response")
            except Exception as e:
                self._mark_error(rule["id"], f"{rule['name']}：{e}")

    def request(self, flow):
        self._reload()
        if self.rules and not flow.metadata.get("skate.terminal"):
            self._run(flow, "request")

    def response(self, flow):
        if flow.metadata.get("skate.terminal"):
            return
        self._reload()
        if self.rules:
            self._run(flow, "response")

    # ---- status ------------------------------------------------------
    def _flush_if_due(self):
        now = time.monotonic()
        if now - self.flushed >= STATUS_INTERVAL:
            self.flushed = now
            self._write_status()

    def _write_status(self):
        if not STATUS_PATH:
            return
        data = {
            "addonVersion": ADDON_VERSION,
            "schemaVersion": SCHEMA_VERSION,
            "rules": len(self.rules),
            "scripts": len(self.scripts),
            "loadedAt": _now(),
            "generation": self.generation,
            "error": self.error,
            "mitmproxy": MITMPROXY_VERSION,
            "stats": self.stats,
        }
        tmp = STATUS_PATH + ".tmp"
        try:
            with open(tmp, "w", encoding="utf-8") as f:
                json.dump(data, f, ensure_ascii=False)
            os.replace(tmp, STATUS_PATH)
        except OSError as e:
            ctx.log.warn(f"skate-rewrite: 写状态文件失败：{e}")


addons = [SkateRewrite()]
