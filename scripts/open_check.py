#!/usr/bin/env python3
"""T19 免登录公众接口自查：投诉提交 → 编号+手机后4位查询 → 限流（含伪造 X-Forwarded-For）→ 内部列表手机号打码。

用法：python3 scripts/open_check.py [--base http://localhost:8088]
会写入 4 条投诉（内容以「【自查】」开头）到当前环境库，只用于本地 Docker。
提交类接口按 IP 每分钟 5 次限流，本脚本恰好用满 5 次再验证第 6 次被拒，1 分钟内重复运行会提前触发 429。
"""
import argparse, json, sys, time, urllib.error, urllib.parse, urllib.request

sys.path.insert(0, __file__.rsplit('/', 1)[0])
from smoke import PASSWORD, call as authed_call, ok_json  # noqa: E402

PHONE = '13800006688'  # 测试号码
TAG = '【自查】'


def req(base, path, method='GET', body=None, headers=None):
    data = json.dumps(body).encode() if body is not None else None
    r = urllib.request.Request(base + path, data=data, method=method)  # 不带 token / Cookie
    r.add_header('Content-Type', 'application/json')
    for k, v in (headers or {}).items():
        r.add_header(k, v)
    try:
        with urllib.request.urlopen(r, timeout=30) as resp:
            raw, st, hd = resp.read(), resp.status, dict(resp.headers)
    except urllib.error.HTTPError as e:
        raw, st, hd = e.read(), e.code, dict(e.headers)
    try:
        j = json.loads(raw)
    except Exception:
        j = None
    return st, j, hd, raw.decode('utf-8', 'replace')


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument('--base', default='http://localhost:8088')
    a = ap.parse_args()
    results = []

    def check(name, cond, detail=''):
        results.append((name, bool(cond), detail))

    st, j, _, raw = req(a.base, '/api/open/meta')
    check('免登录 GET /api/open/meta = 200', st == 200 and j and j.get('code') == 0, st)
    cats = [c['name'] for c in (j or {}).get('data', {}).get('categories', [])] or ['其他']

    body = {'category': cats[0], 'location': TAG + '苏州工业园区星湖街 100 号', 'content': TAG + '路边检查井冒水，已持续半天，影响通行。', 'phone': PHONE}

    # 第 1 次提交：手机号非法 → 400
    st, j, _, _ = req(a.base, '/api/open/complaints', 'POST', dict(body, phone='12345'))
    check('非法手机号提交 = 400', st == 400, f'{st} {(j or {}).get("msg")}')

    # 第 2 次提交：合法 → 200 + 编号
    st, j, _, raw = req(a.base, '/api/open/complaints', 'POST', body)
    code = ((j or {}).get('data') or {}).get('code')
    check('合法投诉提交 = 200 且返回 GS 编号', st == 200 and code and code.startswith('GS'), f'{st} {code}')
    check('提交返回不含完整手机号', PHONE not in raw)

    if code:
        st, j, _, raw = req(a.base, '/api/open/complaints/query?' + urllib.parse.urlencode({'code': code, 'phone4': PHONE[-4:]}))
        check('编号+正确后4位查询 = 200', st == 200 and j and j.get('code') == 0, st)
        check('查询返回不含完整手机号', PHONE not in raw)
        st, _, _, _ = req(a.base, '/api/open/complaints/query?' + urllib.parse.urlencode({'code': code, 'phone4': '0000'}))
        check('后4位错误查询 = 404', st == 404, st)
    st, _, _, _ = req(a.base, '/api/open/complaints/query?code=bad&phone4=12')
    check('编号/后4位格式错误 = 400', st == 400, st)

    # 第 3–5 次：每次伪造不同的 X-Forwarded-For，仍应计入同一真实 IP
    sts = []
    for i in range(3):
        st, _, _, _ = req(a.base, '/api/open/complaints', 'POST', body, {'X-Forwarded-For': f'203.0.113.{10 + i}', 'X-Real-IP': f'203.0.113.{10 + i}'})
        sts.append(st)
    check('伪造 XFF 的第 3–5 次提交 = 200', sts == [200, 200, 200], sts)
    # 第 6 次：应被限流
    st, j, hd, _ = req(a.base, '/api/open/complaints', 'POST', body, {'X-Forwarded-For': '198.51.100.7'})
    check('第 6 次提交 = 429（伪造 XFF 无法绕过限流）', st == 429, f'{st} {(j or {}).get("msg")}')
    check('429 带 Retry-After', any(k.lower() == 'retry-after' for k in hd), hd.get('Retry-After'))

    # 内部接口：手机号打码
    st, j, _, _ = authed_call(a.base, '/api/auth/login', method='POST', body={'username': 'jituan', 'password': PASSWORD})
    if ok_json(st, j):
        tok = j['data']['token']
        st, j, _, _ = authed_call(a.base, '/api/public/appeals', tok)
        raw = json.dumps(j, ensure_ascii=False)
        check('内部 /api/public/appeals = 200', ok_json(st, j), st)
        check('内部列表不含完整手机号', PHONE not in raw)
        check('内部列表手机号已打码（138****6688）', '138****6688' in raw)
    else:
        check('jituan 登录', False, st)

    bad = [r for r in results if not r[1]]
    for n, ok, d in results:
        print(('PASS ' if ok else 'FAIL ') + n + (f'  [{d}]' if d not in ('', None) and not ok else ''))
    print(f'== {len(results) - len(bad)}/{len(results)} 通过')
    sys.exit(1 if bad else 0)


if __name__ == '__main__':
    main()
