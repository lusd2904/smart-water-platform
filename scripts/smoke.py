#!/usr/bin/env python3
"""接口冒烟：用多个账号调用后端全部 GET 接口，报告非 200 / 业务 code!=0 / 慢请求。

用法：
  SW_SMOKE_PASSWORD=... python3 scripts/smoke.py --base http://localhost:8088 --routes routes.txt [--users jituan,quyu,jinhu,banzu,admin]
登录口令只读环境变量 SW_SMOKE_PASSWORD，未设置时退出，不发请求。
routes.txt 每行一个路径（如 /api/plants/:id/units）。release 模式不打印路由，可临时用 debug 模式起一个容器取：
  docker compose run -d --no-deps --name sw-routes -e GIN_MODE=debug backend
  docker logs sw-routes 2>&1 | grep 'GIN-debug] GET' | awk '{print $3}' > routes.txt; docker rm -f sw-routes
只发 GET，不做写操作。路径参数先从对应列表接口取真实 id（`接口#字段` 指定取哪个字段）；{plant} 替换为当前账号可见的第一个厂站 id。
"""
import argparse, json, os, re, sys, time, urllib.request, urllib.error, urllib.parse

def _require_password():
    pw = os.environ.get('SW_SMOKE_PASSWORD')
    if not pw:
        print('请先设置环境变量 SW_SMOKE_PASSWORD')
        sys.exit(1)
    return pw


PASSWORD = _require_password()
SKIP = ('/api/tiles/',  # 外网瓦片代理
        '/api/open/bookings/query', '/api/open/complaints/query')  # 需编号+手机后4位，由 open_check.py 覆盖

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
    # T17–T21（`接口>字段` 表示从 data 的该字段取 id）
    ('/api/biz/assess/scores/', ['/api/biz/assess/scores']),
    ('/api/biz/config/forms/', ['/api/biz/config/forms']),
    ('/api/biz/config/report-tpls/', ['/api/biz/config/report-tpls']),
    ('/api/biz/material/purchases/', ['/api/biz/material/purchases']),
    ('/api/biz/order/workorders/', ['/api/biz/order/workorders']),
    ('/api/biz/report/inspections/', ['/api/biz/report/inspections']),
    ('/api/data/asset/', ['/api/data/asset/list']),
    ('/api/public/appeals/', ['/api/public/appeals']),
    ('/api/open/quality/', ['/api/open/quality']),
    ('/api/open/science/', ['/api/open/science']),
    ('/api/hydro/project/safety/points/', ['/api/hydro/project/safety>points']),
    ('/api/hydro/rain/stations/', ['/api/hydro/rain/overview>stations']),
    ('/api/hydro/reservoir/reservoirs/', ['/api/hydro/reservoir/overview>reservoirs']),
    ('/api/hydro/levee/levees/', ['/api/hydro/levee/overview>levees']),
    ('/api/supply/leak/dmas/', ['/api/supply/leak/overview>dmas']),
    ('/api/supply/quality/points/', ['/api/supply/quality/overview>list']),
    ('/api/supply/secondary/pumphouses/', ['/api/supply/secondary/overview>list']),
    ('/api/supply/source/plants/', ['/api/supply/source/overview>plants']),
    # T22 业务系统新组
    # 列表接口不带 status 即全部（前端把 status=all 转成空串再请求，接口本身不认 all）
    ('/api/biz/work/alarms/', ['/api/biz/work/alarms']),
    ('/api/biz/equip/devices/', ['/api/biz/equip/ledger']),
    ('/api/biz/equip/spares/', ['/api/biz/equip/spares']),
    ('/api/biz/safety/hazards/', ['/api/biz/safety/hazards']),
    ('/api/biz/safety/levee/hazards/', ['/api/biz/safety/levee/hazards']),
    ('/api/biz/archive/households/', ['/api/biz/archive/households']),
    ('/api/biz/public/appeals/', ['/api/biz/public/appeals']),
    ('/api/biz/data/asset/', ['/api/biz/data/asset/list', '/api/biz/data/asset']),
    # T25 驾驶舱补齐与物联网（`#iotCode` 取字符串编码）
    ('/api/drainage/dispatch/orders/', ['/api/drainage/dispatch/orders']),
    ('/api/drainage/flood/waterlog/', ['/api/drainage/flood/waterlog']),
    ('/api/drainage/network/trace-ext/', ['/api/network/segments']),
    ('/api/iot/alarms/', ['/api/alarms', '/api/biz/work/alarms']),
    ('/api/iot/devices/', ['/api/iot/devices#iotCode', '/api/iot/devices#code']),
    # 无摄像头站点的 video 按设计返回 404（该站点暂未接入视频监控通道），`@hasCam` 只取有摄像头的站点
    ('/api/rural/stations/:id/video', ['/api/rural/geo@hasCam']),
    ('/api/rural/stations/', ['/api/rural/geo', '/api/rural/overview', '/api/drainage/rural']),
    ('/api/supply/t25/plants/', ['/api/supply/t25/raw-water>plants', '/api/supply/source/overview>plants']),
    ('/api/supply/t25/rural-supply/', ['/api/supply/t25/rural-supply>stations']),
    ('/api/supply/t25/sources/', ['/api/supply/t25/raw-water>sources', '/api/supply/source/overview>sources']),
    ('/api/wwtp/production/', ['/api/plants']),
]
# 需要查询参数的接口；值为列表时逐组调用
SZ_BBOX = {'w': '120.40', 's': '31.10', 'e': '120.90', 'n': '31.50'}
QUERY = {
    '/api/plants/:id/series': {'codes': 'inflow,cod_out', 'hours': '24'},
    '/api/cockpit/twin/layer': [dict(SZ_BBOX, layer=k, limit='500') for k in
                                ('pipe', 'pump', 'storage', 'outfall', 'household', 'rural', 'river', 'monitor')],
    '/api/wwtp/safety': {'plantId': '{plant}'},
    '/api/wwtp/staff/roster': {'plantId': '{plant}'},
    '/api/biz/assess/staff/roster': {'plantId': '{plant}'},  # T22-2：排班按单厂查看，前端选厂后才调用
    '/api/wwtp/safety/gas/:id/series': {'hours': '24'},
    # {month}=本月 YYYY-MM；{id:接口>字段} 取当前账号可见的第一条记录 id
    '/api/biz/assess/scores/form': {'contractId': '{id:/api/biz/assess/contracts>list}', 'month': '{month}'},
    '/api/open/quality/:id/trend': {'code': 'cod_out'},
    # T24：检查井视窗接口按设计必须带 bbox（前端总会带）；netgeo 缺省有默认 bbox，这里也显式带上
    '/api/drainage/manholes/view': dict(SZ_BBOX, limit='500'),
    '/api/netgeo/lines': dict(SZ_BBOX),
    '/api/netgeo/pick': {'lng': '120.62', 'lat': '31.30', 'tol': '0.01'},
}
# 按设计应被拦截（403）的接口：返回 403 计为通过，返回其他状态计为 BAD
EXPECT_DENY = {
    # operator 仅有 work/report/order/equip/safety/material 菜单；其余已注册 GET 由菜单守卫拒绝。
    'banzu': (
        '/api/biz/archive/households',
        '/api/biz/archive/households/:id',
        '/api/biz/archive/households/:id/ai',
        '/api/biz/archive/households/expiring',
        '/api/biz/archive/households/stats',
        '/api/biz/assess/contracts',
        '/api/biz/assess/indicators',
        '/api/biz/assess/scores',
        '/api/biz/assess/scores/:id',
        '/api/biz/assess/scores/form',
        '/api/biz/assess/scores/trend',
        '/api/biz/assess/staff',
        '/api/biz/assess/staff/certs',
        '/api/biz/assess/staff/roster',
        '/api/biz/assess/staff/stats',
        '/api/biz/config/flows',
        '/api/biz/config/forms',
        '/api/biz/config/forms/:id',
        '/api/biz/config/metrics',
        '/api/biz/config/report-tpls',
        '/api/biz/config/report-tpls/:id/preview',
        '/api/biz/data/asset/:id/lineage',
        '/api/biz/data/asset/list',
        '/api/biz/data/asset/overview',
        '/api/biz/data/integration/overview',
        '/api/biz/data/integration/sources',
        '/api/biz/data/metric/overview',
        '/api/biz/data/ops/jobs',
        '/api/biz/data/ops/overview',
        '/api/biz/data/quality/issues',
        '/api/biz/data/quality/overview',
        '/api/biz/data/share/applies',
        '/api/biz/data/share/overview',
        '/api/biz/public/appeal/stats',
        '/api/biz/public/appeals',
        '/api/biz/public/appeals/:id',
        '/api/biz/public/disclose/items',
        '/api/biz/public/disclose/records',
        '/api/biz/public/meta',
        '/api/biz/public/openday/bookings',
        '/api/biz/public/openday/science',
        '/api/biz/public/openday/sessions',
        '/api/biz/public/openday/stats',
        '/api/biz/system/audit',
        '/api/biz/system/roles',
        '/api/biz/system/users',
    ),
    'quyu': ('/api/biz/system/audit',),  # 安全审计仅集团级
    'jinhu': ('/api/biz/system/audit', '/api/biz/system/roles', '/api/biz/system/users'),  # 厂长无 system 菜单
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


def first_id(d, depth=0, key='id', need=''):
    if depth > 4 or d is None:
        return None
    if isinstance(d, list):
        for x in d:
            v = first_id(x, depth + 1, key, need)
            if v is not None:
                return v
    elif isinstance(d, dict):
        v = d.get(key)
        if (isinstance(v, int) or (isinstance(v, str) and v)) and (not need or d.get(need)):  # T25：/iot/devices/:code 需字符串编码
            return v
        for k in ('list', 'items', 'rows', 'data', 'records', 'points', 'sections', 'gas', 'sensors'):
            if k in d:
                v = first_id(d[k], depth + 1, key, need)
                if v is not None:
                    return v
        for v in d.values():
            if isinstance(v, (list, dict)):
                r = first_id(v, depth + 1, key, need)
                if r is not None:
                    return r
    return None


def ok_json(st, j):
    return st == 200 and j is not None and j.get('code') == 0


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument('--base', default='http://localhost:8088')
    ap.add_argument('--routes', required=True)
    ap.add_argument('--users', default='jituan,quyu,jinhu,banzu,admin')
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
        cache, ok, bad, slow, skipped, denied = {}, 0, [], [], [], 0

        def rid_of(lp):
            url, _, need = lp.partition('@')  # `@字段`：只取该字段为真的记录
            url, _, key = url.partition('#')
            url, _, fld = url.partition('>')
            if lp not in cache:
                s3, j3, _, _ = call(a.base, url, tok)
                d3 = j3.get('data') if ok_json(s3, j3) else None
                if fld and isinstance(d3, dict):
                    d3 = d3.get(fld)
                cache[lp] = first_id(d3, key=key or 'id', need=need)
            return cache[lp]

        def sub(s):
            s = s.replace('{plant}', str(plant)).replace('{month}', time.strftime('%Y-%m'))
            return re.sub(r'\{id:([^}]+)\}', lambda m: str(rid_of(m.group(1))), s)
        for r in routes:
            if any(r.startswith(s) for s in SKIP):
                continue
            path = r
            expect_deny = r in EXPECT_DENY.get(user, ())
            if expect_deny:
                # 这些路由在读取对象与查询参数前就被权限中间件拒绝；列表也不可读，直接验证守卫。
                path = re.sub(r':[A-Za-z]+', '1', r)
            elif ':' in r:
                lists = next((ls for p, ls in RESOLVE if r.startswith(p)), None)
                rid = None
                for lp in lists or []:
                    rid = rid_of(sub(lp))
                    if rid is not None:
                        break
                if rid is None:
                    skipped.append(r)
                    continue
                path = re.sub(r':[A-Za-z]+', lambda _m: urllib.parse.quote(str(rid), safe=''), r)
            qs = None if expect_deny else QUERY.get(r)
            variants = qs if isinstance(qs, list) else [qs]
            for q in variants:
                p = path + ('?' + urllib.parse.urlencode({k: sub(v) for k, v in q.items()}) if q else '')
                st, j, err, dt = call(a.base, p, tok)
                if expect_deny:
                    if st == 403:
                        ok += 1
                        denied += 1
                    else:
                        bad.append((p, st, '应返回 403（越权拦截）'))
                elif ok_json(st, j):
                    ok += 1
                else:
                    bad.append((p, st, err or (j or {}).get('msg')))
                if dt > a.slow:
                    slow.append((p, round(dt, 2)))
        # 未覆盖的参数路由同样导致失败，防止冒烟在有跳过时误报通过。
        total_bad += len(bad) + len(skipped)
        print(f'=== [{user}] plant={plant} ok={ok}（含按设计拦截 {denied}） bad={len(bad)} slow={len(slow)} 无法取id跳过={len(skipped)}')
        for p, s, m in bad:
            print(f'  BAD  {s} {p}  {m}')
        for p, t in slow:
            print(f'  SLOW {t}s {p}')
        for p in skipped:
            print(f'  SKIP {p}')
    sys.exit(1 if total_bad else 0)


if __name__ == '__main__':
    main()
