#!/usr/bin/env python3
"""生产级全链路自动化守护脚本（T57 轨道 4）。

按顺序校验 12 项生产级不变量，纯 Python 3 标准库实现。
严禁在 stdout/stderr/JSON 报告或异常信息中输出任何明文密码、JWT Token、
Cookie 原值或 Authorization 头。

示例：
  SW_SMOKE_PASSWORD=... python3 scripts/e2e_platform_guard.py --base-url http://127.0.0.1:8088
  SW_SMOKE_PASSWORD=... python3 scripts/e2e_platform_guard.py --check-docker-logs --json
"""

from __future__ import annotations

import argparse
import http.client
import json
import os
import re
import secrets
import ssl
import subprocess
import sys
import time
import urllib.parse
from dataclasses import dataclass
from typing import Any, Callable, Dict, List, Optional, Set, Tuple

REQUIRED_WAREHOUSE_TABLES: Tuple[str, ...] = (
    "dwd_wq_hour",
    "dwd_energy_hour",
    "dwd_alarm_event",
    "dws_wq_day",
    "dws_energy_day",
    "dws_ops_day",
    "ads_cockpit_kpi",
    "ads_gov_report",
    "ads_assess_score",
)

ADS_CUTOVER_ENDPOINTS: Tuple[str, ...] = (
    "/api/dashboard/group",
    "/api/biz/t50-gov-hse-esg/overview",
    "/api/ai/ads/summary",
    "/api/biz/t45-carbon/overview",
    "/api/biz/t48-budget-safety/overview",
    "/api/cockpit/business/detail?preset=this_month",
    "/api/cockpit/benchmark/ext?groupBy=process&metric=power",
)

LATENCY_THRESHOLDS_MS: Tuple[Tuple[str, float], ...] = (
    ("/api/dashboard/group", 250.0),
    ("/api/cockpit/benchmark/ext?groupBy=process&metric=power", 350.0),
)

FORBIDDEN_KEY_SUBSTRINGS: Tuple[str, ...] = (
    "password",
    "passwd",
    "dsn",
    "secret",
    "token",
    "apikey",
)

REQUIRED_RUNTIME_KEYS: Tuple[str, ...] = (
    "goroutines",
    "db",
    "cacheMode",
    "schemaVersion",
)

TILE_PROBE_PATH = "/api/tiles/10/855/417.png"
MAX_BODY_PROBE_BYTES = int(10.5 * 1024 * 1024)
CHUNK_SIZE = 256 * 1024


@dataclass
class HttpResult:
    status: int
    headers: Dict[str, List[str]]  # 小写键名 -> 值列表
    body: bytes
    latency_ms: float
    error: str = ""

    def get_header(self, name: str) -> str:
        values = self.headers.get(name.lower(), [])
        return values[0] if values else ""

    def get_headers(self, name: str) -> List[str]:
        return list(self.headers.get(name.lower(), []))

    def parse_json(self) -> Tuple[Optional[Any], str]:
        if not self.body:
            return None, "响应体为空"
        try:
            return json.loads(self.body.decode("utf-8")), ""
        except Exception:
            return None, "响应体不是合法 UTF-8 JSON"


class SecretRedactor:
    """对输出文本中的敏感凭据执行强制脱敏。"""

    def __init__(self) -> None:
        self._secrets: List[str] = []

    def add(self, value: Optional[str]) -> None:
        if not value:
            return
        cleaned = value.strip()
        if len(cleaned) >= 4 and cleaned not in self._secrets:
            self._secrets.append(cleaned)
            # 同时覆盖 URL 编码形式
            encoded = urllib.parse.quote(cleaned, safe="")
            if encoded != cleaned and encoded not in self._secrets:
                self._secrets.append(encoded)

    def scrub(self, text: str) -> str:
        if not text:
            return text
        out = text
        for s in sorted(self._secrets, key=len, reverse=True):
            if s in out:
                out = out.replace(s, "[REDACTED]")
        # 兜底脱敏常见 Authorization / Cookie / JWT / query token 片段
        out = re.sub(
            r"(?i)(authorization\s*[:=]\s*)(bearer\s+)?[^\s,;\"']+",
            r"\1[REDACTED]",
            out,
        )
        out = re.sub(
            r"(?i)(sw_session=)[^;\s,\"']+",
            r"\1[REDACTED]",
            out,
        )
        out = re.sub(
            r"(?i)(token=)[^&\s,\"']+",
            r"\1[REDACTED]",
            out,
        )
        out = re.sub(
            r"eyJ[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]{8,}",
            "[REDACTED]",
            out,
        )
        return out


class GuardClient:
    """无状态 HTTP/HTTPS 客户端，手动控制 Cookie 与请求头。"""

    def __init__(self, base_url: str, timeout: float, redactor: SecretRedactor) -> None:
        self.base_url = base_url.rstrip("/")
        parsed = urllib.parse.urlsplit(self.base_url)
        if parsed.scheme not in ("http", "https") or not parsed.hostname:
            raise ValueError("无效的 --base-url，仅支持 http:// 或 https:// 地址")
        self.scheme = parsed.scheme
        self.host = parsed.hostname
        self.port = parsed.port or (443 if self.scheme == "https" else 80)
        self.base_path = parsed.path.rstrip("/")
        self.timeout = timeout
        self.redactor = redactor

    def _build_conn(self) -> http.client.HTTPConnection:
        if self.scheme == "https":
            ctx = ssl.create_default_context()
            return http.client.HTTPSConnection(
                self.host, self.port, timeout=self.timeout, context=ctx
            )
        return http.client.HTTPConnection(self.host, self.port, timeout=self.timeout)

    def _full_path(self, path: str) -> str:
        rel = path if path.startswith("/") else "/" + path
        return f"{self.base_path}{rel}"

    def request(
        self,
        method: str,
        path: str,
        *,
        body: Optional[bytes] = None,
        headers: Optional[Dict[str, str]] = None,
        cookie: Optional[str] = None,
        chunked_send: bool = False,
    ) -> HttpResult:
        req_headers: Dict[str, str] = {}
        if headers:
            for k, v in headers.items():
                # 严禁通过本客户端意外注入 Authorization 头
                if k.lower() == "authorization":
                    continue
                req_headers[k] = v
        if cookie:
            req_headers["Cookie"] = cookie
        if body is not None:
            req_headers["Content-Length"] = str(len(body))

        full_path = self._full_path(path)
        conn: Optional[http.client.HTTPConnection] = None
        t0 = time.perf_counter()
        try:
            conn = self._build_conn()
            conn.putrequest(method, full_path, skip_accept_encoding=True)
            for k, v in req_headers.items():
                conn.putheader(k, v)
            conn.endheaders()

            if body is not None:
                if chunked_send:
                    view = memoryview(body)
                    offset = 0
                    total = len(body)
                    try:
                        while offset < total:
                            end = min(offset + CHUNK_SIZE, total)
                            conn.send(view[offset:end])
                            offset = end
                    except (BrokenPipeError, ConnectionResetError, OSError):
                        # 服务端可能在收满超限请求体前提前返回 413 并断开写端，继续尝试读取响应
                        pass
                else:
                    conn.send(body)

            resp = conn.getresponse()
            raw = resp.read()
            hdrs: Dict[str, List[str]] = {}
            for k, v in resp.getheaders():
                hdrs.setdefault(k.lower(), []).append(v)
            latency_ms = round((time.perf_counter() - t0) * 1000.0, 2)
            return HttpResult(
                status=resp.status,
                headers=hdrs,
                body=raw,
                latency_ms=latency_ms,
            )
        except Exception as exc:
            latency_ms = round((time.perf_counter() - t0) * 1000.0, 2)
            msg = self.redactor.scrub(f"{type(exc).__name__}: {exc}")
            return HttpResult(
                status=0,
                headers={},
                body=b"",
                latency_ms=latency_ms,
                error=msg,
            )
        finally:
            if conn is not None:
                try:
                    conn.close()
                except Exception:
                    pass

    def get(
        self,
        path: str,
        *,
        cookie: Optional[str] = None,
        headers: Optional[Dict[str, str]] = None,
    ) -> HttpResult:
        return self.request("GET", path, headers=headers, cookie=cookie)

    def post_json(
        self,
        path: str,
        payload: Any,
        *,
        cookie: Optional[str] = None,
    ) -> HttpResult:
        body = json.dumps(payload, ensure_ascii=False).encode("utf-8")
        return self.request(
            "POST",
            path,
            body=body,
            headers={"Content-Type": "application/json"},
            cookie=cookie,
        )


def parse_set_cookie_attrs(header_val: str) -> Tuple[str, str, Dict[str, str]]:
    """解析单条 Set-Cookie，返回 (name, value, 小写属性字典)。"""
    parts = [p.strip() for p in header_val.split(";")]
    if not parts or "=" not in parts[0]:
        return "", "", {}
    name, value = parts[0].split("=", 1)
    attrs: Dict[str, str] = {}
    for p in parts[1:]:
        if "=" in p:
            ak, av = p.split("=", 1)
            attrs[ak.strip().lower()] = av.strip()
        elif p:
            attrs[p.lower()] = ""
    return name.strip(), value.strip(), attrs


def find_session_set_cookie(headers: List[str]) -> Optional[Tuple[str, str, Dict[str, str]]]:
    for h in headers:
        name, val, attrs = parse_set_cookie_attrs(h)
        if name == "sw_session":
            return h, val, attrs
    return None


def is_number(val: Any) -> bool:
    return isinstance(val, (int, float)) and not isinstance(val, bool)


def collect_keys_recursive(obj: Any, out: Set[str]) -> None:
    if isinstance(obj, dict):
        for k, v in obj.items():
            out.add(str(k))
            collect_keys_recursive(v, out)
    elif isinstance(obj, list):
        for item in obj:
            collect_keys_recursive(item, out)


def find_forbidden_keys(obj: Any, path: str = "$") -> List[str]:
    hits: List[str] = []
    if isinstance(obj, dict):
        for k, v in obj.items():
            ks = str(k)
            kl = ks.lower()
            cur = f"{path}.{ks}"
            if any(bad in kl for bad in FORBIDDEN_KEY_SUBSTRINGS):
                hits.append(cur)
            hits.extend(find_forbidden_keys(v, cur))
    elif isinstance(obj, list):
        for idx, item in enumerate(obj):
            hits.extend(find_forbidden_keys(item, f"{path}[{idx}]"))
    return hits


def check_security_headers(res: HttpResult, label: str, require_csp: bool) -> List[str]:
    issues: List[str] = []
    if res.status != 200:
        issues.append(f"{label} HTTP 状态码异常（期望 200，实际 {res.status}）")
        return issues

    xcto = res.get_header("X-Content-Type-Options").strip().lower()
    if xcto != "nosniff":
        issues.append(f"{label} 缺少或错误的 X-Content-Type-Options（期望 nosniff）")

    for hdr in ("X-Frame-Options", "Referrer-Policy", "Permissions-Policy"):
        if not res.get_header(hdr).strip():
            issues.append(f"{label} 缺少响应头 {hdr}")

    if require_csp and not res.get_header("Content-Security-Policy").strip():
        issues.append(f"{label} 缺少响应头 Content-Security-Policy")

    for sv in res.get_headers("Server"):
        if re.search(r"nginx/\s*\d", sv, re.IGNORECASE):
            issues.append(f"{label} Server 头暴露具体版本号")
            break
    return issues


def run_guard(args: argparse.Namespace) -> Dict[str, Any]:
    password = os.environ.get("SW_SMOKE_PASSWORD", "Sw@2026")
    redactor = SecretRedactor()
    redactor.add(password)

    client = GuardClient(args.base_url, float(args.timeout), redactor)
    checks: List[Dict[str, Any]] = []

    session_cookie_header: Optional[str] = None
    jwt_token: Optional[str] = None
    logged_in = False
    logged_out = False
    cutover_latencies: Dict[str, float] = {}

    def record(
        check_id: str, name: str, fn: Callable[[], Tuple[bool, float, str]]
    ) -> None:
        t0 = time.perf_counter()
        try:
            ok, latency_ms, detail = fn()
        except Exception as exc:
            ok = False
            latency_ms = round((time.perf_counter() - t0) * 1000.0, 2)
            detail = f"检查执行异常：{type(exc).__name__}: {exc}"
        checks.append(
            {
                "id": check_id,
                "name": name,
                "ok": bool(ok),
                "latencyMs": round(float(latency_ms), 2),
                "detail": redactor.scrub(detail),
            }
        )

    # 1. health_readyz
    def chk_health_readyz() -> Tuple[bool, float, str]:
        rh = client.get("/api/healthz")
        rr = client.get("/api/readyz")
        lat = rh.latency_ms + rr.latency_ms
        if rh.error:
            return False, lat, f"/api/healthz 请求失败：{rh.error}"
        if rr.error:
            return False, lat, f"/api/readyz 请求失败：{rr.error}"
        jh, err_h = rh.parse_json()
        jr, err_r = rr.parse_json()
        if rh.status != 200 or err_h or not isinstance(jh, dict) or jh.get("code") != 0:
            return False, lat, f"/api/healthz 校验失败（HTTP {rh.status}）"
        if rr.status != 200 or err_r or not isinstance(jr, dict) or jr.get("code") != 0:
            return False, lat, f"/api/readyz 校验失败（HTTP {rr.status}）"
        data_r = jr.get("data") if isinstance(jr.get("data"), dict) else {}
        ready = data_r.get("ready") is True
        schema_ver = data_r.get("schemaVersion")
        schema_ok = isinstance(schema_ver, str) and schema_ver.strip() != ""
        if not ready or not schema_ok:
            return (
                False,
                lat,
                f"/api/readyz 未满足就绪条件（ready={data_r.get('ready')}, schemaVersion={schema_ver!r}）",
            )
        return True, lat, f"healthz 正常，readyz 就绪（schemaVersion={schema_ver}）"

    # 2. nginx_security_headers
    def chk_nginx_security_headers() -> Tuple[bool, float, str]:
        r_root = client.get("/", headers={"Accept": "text/html,*/*"})
        r_hz = client.get("/api/healthz")
        lat = r_root.latency_ms + r_hz.latency_ms
        if r_root.error:
            return False, lat, f"GET / 请求失败：{r_root.error}"
        if r_hz.error:
            return False, lat, f"GET /api/healthz 请求失败：{r_hz.error}"
        issues = check_security_headers(r_root, "GET /", require_csp=True)
        issues.extend(check_security_headers(r_hz, "GET /api/healthz", require_csp=False))
        if issues:
            return False, lat, "；".join(issues)
        return True, lat, "安全响应头齐全，CSP 已下发，Server 头未暴露版本号"

    # 3. cookie_login_and_me
    def chk_cookie_login_and_me() -> Tuple[bool, float, str]:
        nonlocal session_cookie_header, jwt_token, logged_in
        r_login = client.post_json(
            "/api/auth/login",
            {"username": args.username, "password": password},
        )
        lat = r_login.latency_ms
        if r_login.error:
            return False, lat, f"登录请求失败：{r_login.error}"
        jl, err_l = r_login.parse_json()
        if r_login.status != 200 or err_l or not isinstance(jl, dict) or jl.get("code") != 0:
            return False, lat, f"登录失败（HTTP {r_login.status}）"

        data = jl.get("data") if isinstance(jl.get("data"), dict) else {}
        tok = data.get("token")
        if isinstance(tok, str) and tok.strip():
            jwt_token = tok.strip()
            redactor.add(jwt_token)

        set_cookies = r_login.get_headers("Set-Cookie")
        found = find_session_set_cookie(set_cookies)
        if not found:
            logged_in = bool(jwt_token)
            return False, lat, "登录响应 Set-Cookie 未包含 sw_session="

        _, cookie_val, attrs = found
        if cookie_val:
            redactor.add(cookie_val)
            session_cookie_header = f"sw_session={cookie_val}"
            logged_in = True

        attr_issues: List[str] = []
        if not cookie_val:
            attr_issues.append("sw_session 值为空")
        if "httponly" not in attrs:
            attr_issues.append("缺少 HttpOnly")
        if attrs.get("samesite", "").lower() != "lax":
            attr_issues.append(f"SameSite 期望 Lax，实际 {attrs.get('samesite') or '缺失'}")
        if attrs.get("path", "") != "/":
            attr_issues.append(f"Path 期望 /，实际 {attrs.get('path') or '缺失'}")

        if attr_issues:
            return False, lat, "会话 Cookie 属性不达标：" + "、".join(attr_issues)

        r_me = client.get("/api/auth/me", cookie=session_cookie_header)
        lat += r_me.latency_ms
        if r_me.error:
            return False, lat, f"纯 Cookie 访问 /api/auth/me 请求失败：{r_me.error}"
        jm, err_m = r_me.parse_json()
        if r_me.status != 200 or err_m or not isinstance(jm, dict) or jm.get("code") != 0:
            return False, lat, f"纯 Cookie 访问 /api/auth/me 失败（HTTP {r_me.status}）"
        return (
            True,
            lat,
            "登录已下发 HttpOnly/SameSite=Lax/Path=/ 会话 Cookie，纯 Cookie /api/auth/me 返回 200",
        )

    # 4. tile_cookie_vs_query_token
    def chk_tile_cookie_vs_query_token() -> Tuple[bool, float, str]:
        if not session_cookie_header:
            return False, 0.0, "前置登录未获取到有效会话 Cookie"
        if not jwt_token:
            return False, 0.0, "前置登录响应未获取到用于负例校验的令牌"

        r_cookie = client.get(TILE_PROBE_PATH, cookie=session_cookie_header)
        encoded_tok = urllib.parse.quote(jwt_token, safe="")
        r_query = client.get(f"{TILE_PROBE_PATH}?token={encoded_tok}")
        lat = r_cookie.latency_ms + r_query.latency_ms

        if r_cookie.error:
            return False, lat, f"纯 Cookie 访问瓦片请求失败：{r_cookie.error}"
        if r_query.error:
            return False, lat, f"query token 访问瓦片请求失败：{r_query.error}"

        issues: List[str] = []
        if r_cookie.status in (401, 403):
            issues.append(f"纯 Cookie 访问瓦片被拒绝（HTTP {r_cookie.status}）")
        if r_query.status != 401:
            issues.append(f"query token 访问瓦片期望 HTTP 401，实际 {r_query.status}")
        if issues:
            return False, lat, "；".join(issues)
        return (
            True,
            lat,
            f"纯 Cookie 瓦片通过鉴权（HTTP {r_cookie.status}），query token 被拒绝（HTTP 401）",
        )

    # 5. log_query_redaction
    def chk_log_query_redaction() -> Tuple[bool, float, str]:
        sentinel = "SW_REDACT_PROBE_" + secrets.token_hex(6)
        r_probe = client.get(f"{TILE_PROBE_PATH}?token={sentinel}")
        lat = r_probe.latency_ms
        if r_probe.error:
            return False, lat, f"哨兵请求失败：{r_probe.error}"
        if r_probe.status != 401:
            return False, lat, f"哨兵 query token 访问期望 HTTP 401，实际 {r_probe.status}"

        if not args.check_docker_logs:
            return (
                True,
                lat,
                "query token 哨兵请求返回 401（未启用 --check-docker-logs，跳过容器日志脱敏校验）",
            )

        t_log = time.perf_counter()
        try:
            proc = subprocess.run(
                ["docker", "logs", "--tail=300", args.backend_container],
                capture_output=True,
                text=True,
                timeout=15,
                check=False,
            )
        except FileNotFoundError:
            lat += (time.perf_counter() - t_log) * 1000.0
            return False, lat, "未找到 docker 命令，无法校验容器日志脱敏"
        except subprocess.TimeoutExpired:
            lat += (time.perf_counter() - t_log) * 1000.0
            return False, lat, "读取后端容器日志超时"
        except Exception as exc:
            lat += (time.perf_counter() - t_log) * 1000.0
            return False, lat, f"读取后端容器日志异常：{type(exc).__name__}"

        lat += (time.perf_counter() - t_log) * 1000.0
        if proc.returncode != 0:
            return (
                False,
                lat,
                f"执行 docker logs 失败（container={args.backend_container}, rc={proc.returncode}）",
            )

        combined = (proc.stdout or "") + "\n" + (proc.stderr or "")
        sentinel_count = combined.count(sentinel)
        has_redacted = "[REDACTED]" in combined
        issues: List[str] = []
        if sentinel_count != 0:
            issues.append(f"容器日志中哨兵明文出现 {sentinel_count} 次（期望 0 次）")
        if not has_redacted:
            issues.append("容器日志中未检测到 [REDACTED] 脱敏标记")
        if issues:
            return False, lat, "；".join(issues)
        return (
            True,
            lat,
            "query token 哨兵返回 401；容器日志哨兵明文 0 次且存在 [REDACTED]",
        )

    # 6. max_body_413
    def chk_max_body_413() -> Tuple[bool, float, str]:
        prefix = b'{"pad":"'
        suffix = b'"}'
        pad_len = MAX_BODY_PROBE_BYTES - len(prefix) - len(suffix)
        payload = prefix + (b"a" * pad_len) + suffix
        res = client.request(
            "POST",
            "/api/auth/login",
            body=payload,
            headers={"Content-Type": "application/json"},
            chunked_send=True,
        )
        if res.error:
            return False, res.latency_ms, f"超大请求体探测失败：{res.error}"
        if res.status != 413:
            return (
                False,
                res.latency_ms,
                f"发送 10.5MB JSON 期望 HTTP 413，实际 {res.status}",
            )
        return True, res.latency_ms, "10.5MB 超大 JSON 请求被拦截（HTTP 413）"

    # 7. elt_warehouse_tables
    def chk_elt_warehouse_tables() -> Tuple[bool, float, str]:
        if not session_cookie_header:
            return False, 0.0, "前置登录未获取到有效会话 Cookie"
        res = client.get("/api/biz/data/elt/status", cookie=session_cookie_header)
        if res.error:
            return False, res.latency_ms, f"请求失败：{res.error}"
        j, err = res.parse_json()
        if res.status != 200 or err or not isinstance(j, dict) or j.get("code") != 0:
            return False, res.latency_ms, f"ELT 状态接口校验失败（HTTP {res.status}）"
        data = j.get("data") if isinstance(j.get("data"), dict) else {}
        tables = data.get("warehouseTables")
        if not isinstance(tables, dict):
            return False, res.latency_ms, "响应缺少 data.warehouseTables 对象"

        missing: List[str] = []
        empty: List[str] = []
        total_rows = 0
        for tbl in REQUIRED_WAREHOUSE_TABLES:
            if tbl not in tables:
                missing.append(tbl)
                continue
            cnt = tables.get(tbl)
            if not is_number(cnt) or cnt <= 0:
                empty.append(f"{tbl}={cnt}")
            else:
                total_rows += int(cnt)
        if missing or empty:
            parts: List[str] = []
            if missing:
                parts.append("缺失表：" + ",".join(missing))
            if empty:
                parts.append("行数未大于 0：" + ",".join(empty))
            return False, res.latency_ms, "；".join(parts)
        return (
            True,
            res.latency_ms,
            f"9/9 数仓物理表均存在且行数 > 0（合计 {total_rows} 行）",
        )

    # 8. ads_cutover_all_stages
    def chk_ads_cutover_all_stages() -> Tuple[bool, float, str]:
        if not session_cookie_header:
            return False, 0.0, "前置登录未获取到有效会话 Cookie"
        total_lat = 0.0
        failures: List[str] = []
        for path in ADS_CUTOVER_ENDPOINTS:
            res = client.get(path, cookie=session_cookie_header)
            total_lat += res.latency_ms
            cutover_latencies[path] = res.latency_ms
            if res.error:
                failures.append(f"{path}(请求异常)")
                continue
            j, err = res.parse_json()
            if res.status != 200 or err or not isinstance(j, dict) or j.get("code") != 0:
                failures.append(f"{path}(HTTP {res.status})")
                continue
            data = j.get("data") if isinstance(j.get("data"), dict) else {}
            ds = data.get("dataSource")
            if ds != "ads":
                failures.append(f"{path}(dataSource={ds!r})")
        if failures:
            return False, total_lat, "未通过切库校验：" + "；".join(failures)
        return (
            True,
            total_lat,
            f"{len(ADS_CUTOVER_ENDPOINTS)}/{len(ADS_CUTOVER_ENDPOINTS)} 切库接口均为 HTTP 200 / code=0 / dataSource=ads",
        )

    # 9. schema_migrations
    def chk_schema_migrations() -> Tuple[bool, float, str]:
        if not session_cookie_header:
            return False, 0.0, "前置登录未获取到有效会话 Cookie"
        res = client.get("/api/biz/data/schema/migrations", cookie=session_cookie_header)
        if res.error:
            return False, res.latency_ms, f"请求失败：{res.error}"
        j, err = res.parse_json()
        if res.status != 200 or err or not isinstance(j, dict) or j.get("code") != 0:
            return False, res.latency_ms, f"迁移状态接口校验失败（HTTP {res.status}）"
        data = j.get("data") if isinstance(j.get("data"), dict) else {}
        applied = data.get("appliedCount")
        pending = data.get("pendingCount")
        latest = data.get("latestVersion")
        issues: List[str] = []
        if not is_number(applied) or applied < 3:
            issues.append(f"appliedCount 期望 >= 3，实际 {applied!r}")
        if not is_number(pending) or pending != 0:
            issues.append(f"pendingCount 期望 == 0，实际 {pending!r}")
        if not isinstance(latest, str) or latest.strip() == "":
            issues.append("latestVersion 为空")
        if issues:
            return False, res.latency_ms, "；".join(issues)
        return (
            True,
            res.latency_ms,
            f"迁移就绪（appliedCount={int(applied)}, pendingCount=0, latestVersion={latest}）",
        )

    # 10. runtime_health_no_secrets
    def chk_runtime_health_no_secrets() -> Tuple[bool, float, str]:
        if not session_cookie_header:
            return False, 0.0, "前置登录未获取到有效会话 Cookie"
        res = client.get("/api/biz/data/runtime/health", cookie=session_cookie_header)
        if res.error:
            return False, res.latency_ms, f"请求失败：{res.error}"
        j, err = res.parse_json()
        if res.status != 200 or err or not isinstance(j, dict) or j.get("code") != 0:
            return False, res.latency_ms, f"运行态健康接口校验失败（HTTP {res.status}）"
        forbidden_hits = find_forbidden_keys(j)
        data = j.get("data") if isinstance(j.get("data"), dict) else {}
        data_keys: Set[str] = set()
        collect_keys_recursive(data, data_keys)
        missing_keys = [k for k in REQUIRED_RUNTIME_KEYS if k not in data_keys]
        issues: List[str] = []
        if forbidden_hits:
            issues.append("检测到敏感字段键名：" + ",".join(forbidden_hits))
        if missing_keys:
            issues.append("缺少关键运行态字段：" + ",".join(missing_keys))
        if issues:
            return False, res.latency_ms, "；".join(issues)
        return (
            True,
            res.latency_ms,
            "未包含敏感键名，且具备 goroutines/db/cacheMode/schemaVersion 字段",
        )

    # 11. deprecated_header_and_latency
    def chk_deprecated_header_and_latency() -> Tuple[bool, float, str]:
        if not session_cookie_header:
            return False, 0.0, "前置登录未获取到有效会话 Cookie"
        res = client.get("/api/data/elt/status", cookie=session_cookie_header)
        if res.error:
            return False, res.latency_ms, f"请求失败：{res.error}"
        j, err = res.parse_json()
        issues: List[str] = []
        if res.status != 200 or err or not isinstance(j, dict) or j.get("code") != 0:
            issues.append(f"旧路由 /api/data/elt/status 响应异常（HTTP {res.status}）")
        dep_hdr = res.get_header("X-SW-Deprecated-Route")
        if "/api/biz/data/*" not in dep_hdr:
            issues.append(
                f"X-SW-Deprecated-Route 期望包含 /api/biz/data/*，实际 {dep_hdr!r}"
            )
        lat_notes: List[str] = []
        for path, limit_ms in LATENCY_THRESHOLDS_MS:
            actual = cutover_latencies.get(path)
            if actual is None:
                issues.append(f"缺少前置耗时记录：{path}")
                continue
            lat_notes.append(f"{path}={actual:.1f}ms(<{limit_ms:.0f}ms)")
            if actual >= limit_ms:
                issues.append(
                    f"{path} 耗时超阈值（实际 {actual:.1f}ms >= {limit_ms:.0f}ms）"
                )
        if issues:
            return False, res.latency_ms, "；".join(issues)
        return (
            True,
            res.latency_ms,
            f"弃用路由提示头正确；耗时达标：{'，'.join(lat_notes)}",
        )

    # 12. cookie_logout_revocation
    def chk_cookie_logout_revocation() -> Tuple[bool, float, str]:
        nonlocal logged_out
        if not session_cookie_header:
            return False, 0.0, "前置登录未获取到有效会话 Cookie"
        old_cookie = session_cookie_header
        r_out = client.post_json("/api/auth/logout", {}, cookie=old_cookie)
        lat = r_out.latency_ms
        if r_out.error:
            return False, lat, f"登出请求失败：{r_out.error}"
        jo, err_o = r_out.parse_json()
        if r_out.status != 200 or err_o or not isinstance(jo, dict) or jo.get("code") != 0:
            return False, lat, f"登出失败（HTTP {r_out.status}）"
        logged_out = True

        found = find_session_set_cookie(r_out.get_headers("Set-Cookie"))
        issues: List[str] = []
        if not found:
            issues.append("登出 Set-Cookie 未包含 sw_session=")
        else:
            _, _, attrs = found
            if attrs.get("max-age") != "0":
                issues.append(
                    f"登出 Set-Cookie 期望 Max-Age=0，实际 {attrs.get('max-age') or '缺失'}"
                )

        r_reuse = client.get("/api/auth/me", cookie=old_cookie)
        lat += r_reuse.latency_ms
        if r_reuse.error:
            issues.append(f"复用旧 Cookie 访问 /api/auth/me 请求失败：{r_reuse.error}")
        elif r_reuse.status != 401:
            issues.append(
                f"复用已登出旧 Cookie 访问 /api/auth/me 期望 HTTP 401，实际 {r_reuse.status}"
            )
        if issues:
            return False, lat, "；".join(issues)
        return True, lat, "登出已清除 sw_session（Max-Age=0），复用旧 Cookie 返回 HTTP 401"

    t_start = time.perf_counter()
    try:
        record("health_readyz", "健康与就绪探针", chk_health_readyz)
        record("nginx_security_headers", "Nginx 安全响应头校验", chk_nginx_security_headers)
        record("cookie_login_and_me", "Cookie 登录与 /auth/me", chk_cookie_login_and_me)
        record(
            "tile_cookie_vs_query_token",
            "瓦片 Cookie 放行与 query token 拒绝",
            chk_tile_cookie_vs_query_token,
        )
        record("log_query_redaction", "日志查询令牌脱敏校验", chk_log_query_redaction)
        record("max_body_413", "超大请求体 413 拦截", chk_max_body_413)
        record("elt_warehouse_tables", "9 张数仓物理表行数校验", chk_elt_warehouse_tables)
        record("ads_cutover_all_stages", "7 个切库接口 ADS 数据源校验", chk_ads_cutover_all_stages)
        record("schema_migrations", "版本化 SQL 迁移状态校验", chk_schema_migrations)
        record(
            "runtime_health_no_secrets",
            "运行态健康与零敏感字段校验",
            chk_runtime_health_no_secrets,
        )
        record(
            "deprecated_header_and_latency",
            "弃用路由头与核心耗时校验",
            chk_deprecated_header_and_latency,
        )
        record("cookie_logout_revocation", "Cookie 登出与吊销复核", chk_cookie_logout_revocation)
    finally:
        if logged_in and not logged_out and session_cookie_header:
            try:
                client.post_json("/api/auth/logout", {}, cookie=session_cookie_header)
            except Exception:
                pass

    duration_ms = round((time.perf_counter() - t_start) * 1000.0, 2)
    passed = sum(1 for c in checks if c["ok"])
    failed = len(checks) - passed
    return {
        "baseUrl": args.base_url.rstrip("/"),
        "username": args.username,
        "total": len(checks),
        "passed": passed,
        "failed": failed,
        "ok": failed == 0,
        "durationMs": duration_ms,
        "checks": checks,
    }


def render_text_report(report: Dict[str, Any]) -> str:
    lines: List[str] = []
    lines.append(
        f"生产级全链路守护检查（目标：{report['baseUrl']}，账号：{report['username']}）"
    )
    lines.append("-" * 100)
    lines.append(f"{'序号':<4} {'结果':<6} {'耗时(ms)':>10}  {'检查项ID':<30} 说明")
    lines.append("-" * 100)
    for idx, item in enumerate(report["checks"], start=1):
        status = "通过" if item["ok"] else "失败"
        lines.append(
            f"{idx:<4} {status:<6} {item['latencyMs']:>10.2f}  {item['id']:<30} {item['name']}｜{item['detail']}"
        )
    lines.append("-" * 100)
    conclusion = "全部通过" if report["ok"] else "存在失败项"
    lines.append(
        f"汇总：{conclusion}｜总计 {report['total']} 项，通过 {report['passed']} 项，"
        f"失败 {report['failed']} 项，总耗时 {report['durationMs']:.2f} ms"
    )
    return "\n".join(lines)


def parse_args(argv: Optional[List[str]] = None) -> argparse.Namespace:
    parser = argparse.ArgumentParser(
        description="sw-platform 生产级全链路自动化守护脚本（顺序执行 12 项不变量检查）",
    )
    parser.add_argument(
        "--base-url",
        default="http://127.0.0.1:8088",
        help="目标服务基础地址（默认：http://127.0.0.1:8088）",
    )
    parser.add_argument(
        "--username",
        default="admin",
        help="登录校验账号（默认：admin；口令从环境变量 SW_SMOKE_PASSWORD 读取，未设置时默认 Sw@2026）",
    )
    parser.add_argument(
        "--check-docker-logs",
        action="store_true",
        default=False,
        help="开启后端容器日志脱敏校验（默认关闭）",
    )
    parser.add_argument(
        "--backend-container",
        default="sw-platform-backend-1",
        help="后端容器名称（默认：sw-platform-backend-1）",
    )
    parser.add_argument(
        "--json",
        action="store_true",
        default=False,
        help="输出结构化 JSON 报告而非纯文本表格",
    )
    parser.add_argument(
        "--timeout",
        type=float,
        default=30.0,
        help="单请求超时秒数（默认：30）",
    )
    args = parser.parse_args(argv)
    args.base_url = args.base_url.rstrip("/")
    return args


def main(argv: Optional[List[str]] = None) -> int:
    args = parse_args(argv)
    try:
        report = run_guard(args)
    except ValueError as exc:
        print(f"参数错误：{exc}", file=sys.stderr)
        return 1

    if args.json:
        print(json.dumps(report, ensure_ascii=False, indent=2))
    else:
        print(render_text_report(report))
    return 0 if report["ok"] else 1


if __name__ == "__main__":
    sys.exit(main())
