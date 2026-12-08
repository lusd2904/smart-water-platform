#!/usr/bin/env python3
"""接口冒烟：用多个账号调用后端全部 GET 接口，报告非 200 / 业务 code!=0 / 慢请求。

用法：
  python3 scripts/smoke.py --base http://localhost:8088 --routes routes.txt [--users jituan,quyu,jinhu,admin]
routes.txt 每行一个路径（如 /api/plants/:id/units）。release 模式不打印路由，可临时用 debug 模式起一个容器取：
  docker compose run -d --no-deps --name sw-routes -e GIN_MODE=debug backend
  docker logs sw-routes 2>&1 | grep 'GIN-debug] GET' | awk '{print $3}' > routes.txt; docker rm -f sw-routes
只发 GET，不做写操作。路径参数先从对应列表接口取真实 id（`接口#字段` 指定取哪个字段）；{plant} 替换为当前账号可见的第一个厂站 id。
"""
import argparse, json, os, re, sys, time, urllib.request, urllib.error, urllib.parse

PASSWORD = os.environ.get('SW_SMOKE_PASSWORD') or ('Sw@' + '2026')  # 演示账号统一密码（见交接文档）
SKIP = ('/api/tiles/',)  # 外网瓦片代理

# 参数路径前缀 → 取 id 的列表接口（按顺序尝试）
RESOLVE = [
    ('/api/plants/', ['/api/plants']),
    ('/api/ai/predict/', ['/api/plants']),
    ('/api/cockpit/twin/plant/', ['/api/plants']),
    ('/api/wwtp/plants/', ['/api/plants']),
    ('/api/wwtp/control/', ['/api/plants']),
    ('/api/wwtp/safety/gas/', ['/api/wwtp/safety?plantId={plant}#deviceId']),
    ('/api/network/segments/', ['/api/network/segments']),
    ('/api/monitor/points/', ['/api/monitor/points']),
    ('/api/devices/', ['/api/devices']),
    ('/api/ai/agent/alarms/', ['/api/ai/agent/alarms', '/api/alarms']),
    ('/api/drainage/rural/', ['/api/drainage/rural', '/api/rural']),
    ('/api/drainage/outfalls/', ['/api/drainage/outfalls', '/api/outfalls']),
    ('/api/drainage/households/', ['/api/drainage/households', '/api/households']),
    ('/api/drainage/pumps/', ['/api/drainage/pumps', '/api/pumpstations']),
    ('/api/drainage/rivers/sections/', ['/api/drainage/rivers/sections', '/api/drainage/rivers']),
    ('/api/drainage/flood/points/', ['/api/drainage/flood/overview']),
    ('/api/equipment/spares/', ['/api/equipment/spares']),
]
# 需要查询参数的接口；值为列表时逐组调用
SZ_BBOX = {'w': '120.40', 's': '31.10', 'e': '120.90', 'n': '31.50'}
QUERY = {
    '/api/plants/:id/series': {'codes': 'inflow,cod_out', 'hours': '24'},
    '/api/cockpit/twin/layer': [dict(SZ_BBOX, layer=k, limit='500') for k in
                                ('pipe', 'pump', 'storage', 'outfall', 'household', 'rural', 'river', 'monitor')],
    '/api/wwtp/safety': {'plantId': '{plant}'},
    '/api/wwtp/staff/roster': {'plantId': '{plant}'},
    '/api/wwtp/safety/gas/:id/series': {'hours': '24'},
}


def call(base, path, token=None, method='GET', body=None, timeout=60):
    data = json.dumps(body).encode() if body is not None else None
    req = urllib.request.Request(base + path, data=data, method=method)
    req.add_header('Content-Type', 'application/json')
    if token:
        req.add_header('Authorization', 'Bearer ' + token)
    t0 = time.time()
    try:
        with urllib.request.urlopen(req, timeout=timeout) as r:
            raw, status = r.read(), r.status
    except urllib.error.HTTPError as e:
        raw, status = e.read(), e.code
    except Exception as e:  # 超时/连接失败
        return 0, None, str(e), time.time() - t0
    dt = time.time() - t0
    try:
        j = json.loads(raw)
    except Exception:
        return status, None, raw[:120].decode('utf-8', 'replace'), dt
    return status, j, None, dt


def first_id(d, depth=0, key='id'):
    if depth > 4 or d is None:
        return None
    if isinstance(d, list):
        for x in d:
            v = first_id(x, depth + 1, key)
            if v is not None:
                return v
    elif isinstance(d, dict):
        if isinstance(d.get(key), int):
            return d[key]
        for k in ('list', 'items', 'rows', 'data', 'records', 'points', 'sections', 'gas', 'sensors'):
            if k in d:
                v = first_id(d[k], depth + 1, key)
                if v is not None:
                    return v
        for v in d.values():
            if isinstance(v, (list, dict)):
                r = first_id(v, depth + 1, key)
                if r is not None:
                    return r
    return None


def ok_json(st, j):
    return st == 200 and j is not None and j.get('code') == 0


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument('--base', default='http://localhost:8088')
    ap.add_argument('--routes', required=True)
    ap.add_argument('--users', default='jituan,quyu,jinhu,admin')
    ap.add_argument('--slow', type=float, default=3.0)
    a = ap.parse_args()
    routes = sorted({l.strip() for l in open(a.routes, encoding='utf-8') if l.strip().startswith('/api/')})
    if not routes:
        print(f'路由清单为空：{a.routes}（release 模式不打印路由，见文件头说明）')
        sys.exit(2)
    total_bad = 0
    for user in a.users.split(','):
        st, j, err, _ = call(a.base, '/api/auth/login', method='POST', body={'username': user, 'password': PASSWORD})
        if not ok_json(st, j):
            print(f'[{user}] 登录失败 status={st} {err or (j or {}).get("msg")}')
            total_bad += 1
            continue
        tok = j['data']['token']
        s2, j2, _, _ = call(a.base, '/api/plants', tok)
        plant = first_id(j2.get('data')) if ok_json(s2, j2) else None
        sub = lambda s: s.replace('{plant}', str(plant))
        cache, ok, bad, slow, skipped = {}, 0, [], [], []
        for r in routes:
            if any(r.startswith(s) for s in SKIP):
                continue
            path = r
            if ':' in r:
                lists = next((ls for p, ls in RESOLVE if r.startswith(p)), None)
                rid = None
                for lp in lists or []:
                    lp = sub(lp)
                    url, _, key = lp.partition('#')
                    if lp not in cache:
                        s3, j3, _, _ = call(a.base, url, tok)
                        cache[lp] = first_id(j3.get('data'), key=key or 'id') if ok_json(s3, j3) else None
                    if cache[lp] is not None:
                        rid = cache[lp]
                        break
                if rid is None:
                    skipped.append(r)
                    continue
                path = re.sub(r':[A-Za-z]+', str(rid), r)
            qs = QUERY.get(r)
            variants = qs if isinstance(qs, list) else [qs]
            for q in variants:
                p = path + ('?' + urllib.parse.urlencode({k: sub(v) for k, v in q.items()}) if q else '')
                st, j, err, dt = call(a.base, p, tok)
                if ok_json(st, j):
                    ok += 1
                else:
                    bad.append((p, st, err or (j or {}).get('msg')))
                if dt > a.slow:
                    slow.append((p, round(dt, 2)))
        total_bad += len(bad)
        print(f'=== [{user}] plant={plant} ok={ok} bad={len(bad)} slow={len(slow)} 无法取id跳过={len(skipped)}')
        for p, s, m in bad:
            print(f'  BAD  {s} {p}  {m}')
        for p, t in slow:
            print(f'  SLOW {t}s {p}')
        for p in skipped:
            print(f'  SKIP {p}')
    sys.exit(1 if total_bad else 0)


if __name__ == '__main__':
    main()
