#!/usr/bin/env python3
"""T17–T21 写操作自查：每个板块挑一条代表性写接口，执行后再读回确认真实落库；另测越权（厂长改别厂数据）。

用法：python3 scripts/write_check.py [--base http://localhost:8088]
会修改本地 Docker 库中的演示数据状态（只推进流转，不删除），意见/备注统一以「【自查】」开头。
"""
import argparse, json, sys

sys.path.insert(0, __file__.rsplit('/', 1)[0])
from smoke import PASSWORD, call, ok_json  # noqa: E402

TAG = '【自查】'
LEAK_FLOW = {'pending': 'confirmed', 'confirmed': 'repairing', 'repairing': 'done', 'done': 'closed'}


def rows(d):
    if isinstance(d, list):
        return d
    if isinstance(d, dict):
        for k in ('list', 'rows', 'items', 'records'):
            if isinstance(d.get(k), list):
                return d[k]
    return []


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument('--base', default='http://localhost:8088')
    a = ap.parse_args()
    B = a.base
    results = []

    def check(name, cond, detail=''):
        results.append((name, bool(cond), detail))

    def login(u):
        st, j, _, _ = call(B, '/api/auth/login', method='POST', body={'username': u, 'password': PASSWORD})
        return j['data']['token'] if ok_json(st, j) else None

    def get(tok, path):
        st, j, _, _ = call(B, path, tok)
        return (j or {}).get('data') if ok_json(st, j) else None

    def find(tok, path, rid):
        return next((r for r in rows(get(tok, path)) if r.get('id') == rid), None)

    tj, tk = login('jituan'), login('jinhu')
    if not tj or not tk:
        print('登录失败'); sys.exit(1)

    # 1) 数据中台：质量问题 → fixing
    iss = rows(get(tj, '/api/data/quality/issues?size=200'))
    it = next((r for r in iss if r.get('status') not in ('fixing', 'closed')), None)
    if it:
        st, j, _, _ = call(B, f"/api/data/quality/issues/{it['id']}", tj, 'PATCH', {'status': 'fixing'})
        back = find(tj, '/api/data/quality/issues?size=200', it['id'])
        check('数据中台：质量问题整改 → fixing 并落库', ok_json(st, j) and back and back.get('status') == 'fixing', f"{st} {(j or {}).get('msg')} back={back and back.get('status')}")
    else:
        check('数据中台：存在可整改的质量问题', False, f'rows={len(iss)}')
    # 越权：厂长改别厂问题 → 404
    mine = {r.get('id') for r in rows(get(tk, '/api/data/quality/issues?size=200'))}
    other = next((r for r in iss if r.get('id') not in mine), None)
    if other:
        st, j, _, _ = call(B, f"/api/data/quality/issues/{other['id']}", tk, 'PATCH', {'status': 'closed'})
        check('越权：厂长整改别厂质量问题 = 404', st == 404, f"{st} {(j or {}).get('msg')}")

    # 2) 供水：漏损工单推进一步（按能力选账号：确认/验收为上级，维修为厂站级）
    LEAK_CAP = {'pending': 'leakConfirm', 'confirmed': 'leakRepair', 'repairing': 'leakRepair', 'done': 'leakVerify'}
    moved = False
    for u in ('jituan', 'quyu', 'jinhu', 'admin'):
        t = {'jituan': tj, 'jinhu': tk}.get(u) or login(u)
        caps = (get(t, '/api/supply/perm') or {}).get('caps') or {}
        o = next((r for r in rows(get(t, '/api/supply/leak/orders?size=200')) if caps.get(LEAK_CAP.get(r.get('status'), ''))), None)
        if not o:
            continue
        to = LEAK_FLOW[o['status']]
        st, j, _, _ = call(B, f"/api/supply/leak/orders/{o['id']}", t, 'PATCH', {'status': to, 'remark': TAG + '写操作自查'})
        back = find(t, '/api/supply/leak/orders?size=200', o['id'])
        check(f"供水：{u} 漏损工单 {o['status']} → {to} 并落库", ok_json(st, j) and back and back.get('status') == to, f"{st} {(j or {}).get('msg')} back={back and back.get('status')}")
        moved = True
        break
    if not moved:
        check('供水：存在具备能力且可流转的漏损工单', False)

    # 3) 水利：险情 reported → handling
    # 险情处置为厂站级能力（hydCaps.hazHandle）：集团账号应被拒，由具备能力的账号执行
    hz = rows(get(tj, '/api/hydro/levee/hazards?size=200'))
    h = next((r for r in hz if r.get('status') == 'reported'), None)
    if h:
        st, j, _, _ = call(B, f"/api/hydro/levee/hazards/{h['id']}", tj, 'PATCH', {'status': 'handling', 'remark': TAG})
        check('按设计拦截：集团账号处置险情 = 403', st == 403, f"{st} {(j or {}).get('msg')}")
    who = None
    for u in ('jinhu', 'quyu', 'admin'):
        t = tk if u == 'jinhu' else login(u)
        caps = (get(t, '/api/hydro/perm') or {}).get('caps') or {}
        hh = next((r for r in rows(get(t, '/api/hydro/levee/hazards?size=200')) if r.get('status') == 'reported'), None)
        if caps.get('hazHandle') and hh:
            who = u
            st, j, _, _ = call(B, f"/api/hydro/levee/hazards/{hh['id']}", t, 'PATCH', {'status': 'handling', 'remark': TAG + '写操作自查'})
            back = find(t, '/api/hydro/levee/hazards?size=200', hh['id'])
            check(f'水利：{u} 处置险情 reported → handling 并落库', ok_json(st, j) and back and back.get('status') == 'handling', f"{st} {(j or {}).get('msg')} back={back and back.get('status')}")
            break
    if not who:
        check('水利：存在具备 hazHandle 能力且可见已上报险情的账号', False)

    # 4) 公众服务：诉求转工单（写 work_orders）
    plants_j = rows(get(tj, '/api/plants')) or get(tj, '/api/plants') or []
    plants_k = {p.get('id') for p in (rows(get(tk, '/api/plants')) or get(tk, '/api/plants') or [])}
    ap_ = rows(get(tj, '/api/public/appeals?size=100&status=accepted')) or rows(get(tj, '/api/public/appeals?size=100'))
    acc = [r for r in ap_ if r.get('status') == 'accepted']
    if acc and plants_j:
        pid = plants_j[0]['id']
        x = acc[0]
        st, j, _, _ = call(B, f"/api/public/appeals/{x['id']}/dispatch", tj, 'POST', {'plantId': pid, 'note': TAG + '写操作自查'})
        dt = get(tj, f"/api/public/appeals/{x['id']}") or {}
        dd = dt.get('appeal', dt) if isinstance(dt, dict) else {}
        woid = dd.get('workOrderId') or (dt.get('workOrder') or {}).get('id') if isinstance(dt, dict) else None
        check('公众服务：诉求转工单成功且状态离开 accepted', ok_json(st, j) and dd.get('status') not in (None, 'accepted'), f"{st} {(j or {}).get('msg')} status={dd.get('status')}")
        check('公众服务：诉求已关联 work_orders 记录', bool(woid), json.dumps({k: dd.get(k) for k in ('status', 'workOrderId')}, ensure_ascii=False))
    else:
        check('公众服务：存在待转办诉求', False, f'accepted={len(acc)}')
    # 越权：厂长把可见诉求转到别厂 → 403
    # 越权：厂长转办自己看不到的诉求（且目标为别厂）→ 403/404，诉求状态不变
    seen_k = {r.get('id') for r in rows(get(tk, '/api/public/appeals?size=100'))}
    other_pid = next((p['id'] for p in plants_j if p.get('id') not in plants_k), None)
    tgt = next((r for r in acc[1:] if r.get('id') not in seen_k), None)
    if tgt and other_pid:
        st, j, _, _ = call(B, f"/api/public/appeals/{tgt['id']}/dispatch", tk, 'POST', {'plantId': other_pid})
        dd = get(tj, f"/api/public/appeals/{tgt['id']}") or {}
        dd = dd.get('appeal', dd) if isinstance(dd, dict) else {}
        check('越权：厂长转办范围外诉求被拒（403/404）且状态未变', st in (403, 404) and dd.get('status') == 'accepted', f"{st} {(j or {}).get('msg')} status={dd.get('status')}")
    else:
        check('越权用例前提：存在厂长范围外的待转办诉求', False, f'other_pid={other_pid}')

    # 5) 业务办理：工单 comment（写 biz_wo_logs）
    wos = rows(get(tj, '/api/biz/order/workorders?size=50'))
    done = False
    for w in wos[:20]:
        d = get(tj, f"/api/biz/order/workorders/{w['id']}") or {}
        acts = d.get('actions') or []
        keys = [x if isinstance(x, str) else (x.get('key') or x.get('action') or x.get('code')) for x in acts]
        if 'comment' not in keys:
            continue
        n0 = len(d.get('logs') or [])
        st, j, _, _ = call(B, f"/api/biz/order/workorders/{w['id']}/action", tj, 'POST', {'action': 'comment', 'opinion': TAG + '写操作自查'})
        d2 = get(tj, f"/api/biz/order/workorders/{w['id']}") or {}
        n1 = len(d2.get('logs') or [])
        check('业务办理：工单 comment 写入流转日志', ok_json(st, j) and n1 == n0 + 1, f"{st} {(j or {}).get('msg')} logs {n0}→{n1} keys={list(d.keys())[:12]}")
        done = True
        break
    if not done:
        check('业务办理：存在可 comment 的工单', False, f'wos={len(wos)}')

    for n, ok, d in results:
        print(('PASS ' if ok else 'FAIL ') + n + (f'  [{d}]' if not ok else ''))
    bad = [r for r in results if not r[1]]
    print(f'== {len(results) - len(bad)}/{len(results)} 通过')
    sys.exit(1 if bad else 0)


if __name__ == '__main__':
    main()
