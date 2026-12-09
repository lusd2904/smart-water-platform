#!/usr/bin/env python3
"""T17–T21 写操作自查：每个板块挑一条代表性写接口，执行后再读回确认真实落库；另测越权（厂长改别厂数据）。

用法：python3 scripts/write_check.py [--base http://localhost:8088]
会修改本地 Docker 库中的演示数据状态（只推进流转，不删除），意见/备注/内容统一以「【自查】」开头。
公众诉求、水利险情每次运行自建测试记录再流转，可反复运行；数据质量问题、漏损工单推进现有演示数据。
注意：列表接口 size 上限（数据中台/供水/水利 100、公众诉求 50），超过会退回默认页大小，这里按上限取。
"""
import argparse, itertools, json, sys, time
from urllib.parse import quote

sys.path.insert(0, __file__.rsplit('/', 1)[0])
from smoke import PASSWORD, call, ok_json  # noqa: E402

TAG = '【自查】'
LEAK_FLOW = {'pending': 'confirmed', 'confirmed': 'repairing', 'repairing': 'done', 'done': 'closed'}
DQ_FLOW = {'open': 'fixing', 'fixing': 'closed'}
TEST_PHONE = '13800006688'
_seq = itertools.count(1)


def rows(d):
    if isinstance(d, list):
        return d
    if isinstance(d, dict):
        for k in ('list', 'rows', 'items', 'records'):
            if isinstance(d.get(k), list):
                return d[k]
    return []


def mark():
    return f'WC{int(time.time() * 1000)}{next(_seq):02d}'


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

    def msg(st, j):
        return f"{st} {(j or {}).get('msg')}"

    tj, tk = login('jituan'), login('jinhu')
    if not tj or not tk:
        print('登录失败'); sys.exit(1)
    toks = {'jituan': tj, 'jinhu': tk}

    def tok(u):
        if u not in toks:
            toks[u] = login(u)
        return toks[u]

    # 1) 数据中台：质量问题整改推进一步（open → fixing，没有 open 时 fixing → closed）
    DQ = '/api/data/quality/issues?size=100'
    it = None
    for s in ('open', 'fixing'):
        it = next(iter(rows(get(tj, f'{DQ}&status={s}'))), None)
        if it:
            break
    if it:
        to = DQ_FLOW[it['status']]
        st, j, _, _ = call(B, f"/api/data/quality/issues/{it['id']}", tj, 'PATCH', {'status': to})
        back = find(tj, f'{DQ}&status={to}', it['id'])
        check(f"数据中台：质量问题 {it['status']} → {to} 并落库", ok_json(st, j) and back,
              f"{msg(st, j)} back={back and back.get('status')}")
    else:
        check('数据中台：存在可整改的质量问题（open/fixing）', False)
    # 越权：厂长改别厂问题 → 404
    mine = {r.get('id') for r in rows(get(tk, DQ))}
    other = next((r for r in rows(get(tj, DQ)) if r.get('id') not in mine), None)
    if other:
        st, j, _, _ = call(B, f"/api/data/quality/issues/{other['id']}", tk, 'PATCH', {'status': 'closed'})
        check('越权：厂长整改别厂质量问题 = 404', st == 404, msg(st, j))
    else:
        check('越权用例前提：存在厂长范围外的质量问题', False)

    # 2) 供水：漏损工单推进一步（按能力选账号：确认/验收为上级，维修为厂站级）
    LEAK = '/api/supply/leak/orders?size=100'
    LEAK_CAP = {'pending': 'leakConfirm', 'confirmed': 'leakRepair', 'repairing': 'leakRepair', 'done': 'leakVerify'}
    moved = False
    for u in ('jituan', 'quyu', 'jinhu', 'admin'):
        t = tok(u)
        caps = (get(t, '/api/supply/perm') or {}).get('caps') or {}
        o = next((r for r in rows(get(t, LEAK)) if caps.get(LEAK_CAP.get(r.get('status'), ''))), None)
        if not o:
            continue
        to = LEAK_FLOW[o['status']]
        st, j, _, _ = call(B, f"/api/supply/leak/orders/{o['id']}", t, 'PATCH', {'status': to, 'remark': TAG + '写操作自查'})
        back = find(t, f'{LEAK}&status={to}', o['id']) or find(t, LEAK, o['id'])
        check(f"供水：{u} 漏损工单 {o['status']} → {to} 并落库", ok_json(st, j) and back and back.get('status') == to,
              f"{msg(st, j)} back={back and back.get('status')}")
        moved = True
        break
    if not moved:
        check('供水：存在具备能力且可流转的漏损工单', False)

    # 3) 水利：厂长上报险情 → 集团处置被拒（403）→ 厂长处置 handling → 区域销号 closed
    HZ = '/api/hydro/levee/hazards?size=100'
    levee = next((r.get('leveeId') for r in rows(get(tk, HZ)) if r.get('leveeId')), None)
    if not levee:
        lo = get(tk, '/api/hydro/levee/overview') or {}
        levee = next((r.get('id') for k in ('levees', 'list') for r in (lo.get(k) or []) if isinstance(lo, dict)), None)
    hid = None
    if levee:
        st, j, _, _ = call(B, '/api/hydro/levee/hazards', tk, 'POST',
                           {'leveeId': levee, 'kind': '渗水', 'location': 'K0+000' + TAG, 'grade': '一般', 'remark': TAG + '写操作自查上报'})
        hid = ((j or {}).get('data') or {}).get('id') if ok_json(st, j) else None
        back = hid and find(tk, f'{HZ}&status=reported', hid)
        check('水利：jinhu 上报险情 → reported 并落库', back, msg(st, j))
    else:
        check('水利：厂长视角存在可上报的堤段', False)
    if hid:
        st, j, _, _ = call(B, f'/api/hydro/levee/hazards/{hid}', tj, 'PATCH', {'status': 'handling', 'remark': TAG})
        check('按设计拦截：集团账号处置险情 = 403', st == 403, msg(st, j))
        st, j, _, _ = call(B, f'/api/hydro/levee/hazards/{hid}', tk, 'PATCH', {'status': 'handling', 'remark': TAG + '写操作自查处置'})
        back = find(tk, f'{HZ}&status=handling', hid)
        check('水利：jinhu 处置险情 reported → handling 并落库', ok_json(st, j) and back, msg(st, j))
        st, j, _, _ = call(B, f'/api/hydro/levee/hazards/{hid}', tok('quyu'), 'PATCH', {'status': 'closed', 'remark': TAG + '写操作自查销号'})
        back = find(tj, f'{HZ}&status=closed', hid)
        check('水利：quyu 销号险情 handling → closed 并落库', ok_json(st, j) and back, msg(st, j))

    # 4) 公众服务：自建诉求（受理登记）→ 转工单（写 work_orders）；越权：厂长转办范围外诉求
    plants_j = rows(get(tj, '/api/plants')) or get(tj, '/api/plants') or []
    plants_k = {p.get('id') for p in (rows(get(tk, '/api/plants')) or get(tk, '/api/plants') or [])}
    other_pid = next((p['id'] for p in plants_j if p.get('id') not in plants_k), None)

    def new_appeal(pid, note):
        m = mark()
        st, j, _, _ = call(B, '/api/public/appeals', tj, 'POST', {
            'source': '12345', 'category': '其他', 'plantId': pid, 'location': '自查点位' + m,
            'content': f'{TAG}{note} {m}', 'phone': TEST_PHONE})
        if not ok_json(st, j):
            return None, msg(st, j)
        d = (j or {}).get('data')
        aid = (d.get('id') or (d.get('appeal') or {}).get('id')) if isinstance(d, dict) else None
        if not aid:
            aid = next((r.get('id') for r in rows(get(tj, f'/api/public/appeals?size=10&q={quote(m)}'))), None)
        return aid, msg(st, j)

    def appeal(aid):
        dt = get(tj, f'/api/public/appeals/{aid}') or {}
        return (dt.get('appeal', dt) if isinstance(dt, dict) else {}), dt

    if plants_j:
        pid = plants_j[0]['id']
        aid, info = new_appeal(pid, '写操作自查')
        check('公众服务：受理登记诉求 → accepted', aid and appeal(aid)[0].get('status') == 'accepted', info)
        if aid:
            st, j, _, _ = call(B, f'/api/public/appeals/{aid}/dispatch', tj, 'POST', {'plantId': pid, 'note': TAG + '写操作自查'})
            dd, dt = appeal(aid)
            woid = dd.get('workOrderId') or ((dt.get('workOrder') or {}).get('id') if isinstance(dt, dict) else None)
            check('公众服务：诉求转工单成功且状态离开 accepted', ok_json(st, j) and dd.get('status') not in (None, 'accepted'),
                  f"{msg(st, j)} status={dd.get('status')}")
            check('公众服务：诉求已关联 work_orders 记录', bool(woid),
                  json.dumps({k: dd.get(k) for k in ('status', 'workOrderId')}, ensure_ascii=False))
    else:
        check('公众服务：集团视角存在厂站', False)
    if other_pid:
        aid, info = new_appeal(other_pid, '越权自查（应保持已受理）')
        if aid:
            st, j, _, _ = call(B, f'/api/public/appeals/{aid}/dispatch', tk, 'POST', {'plantId': other_pid})
            dd, _ = appeal(aid)
            check('越权：厂长转办范围外诉求被拒（403/404）且状态未变', st in (403, 404) and dd.get('status') == 'accepted',
                  f"{msg(st, j)} status={dd.get('status')}")
        else:
            check('越权用例前提：受理登记别厂诉求', False, info)
    else:
        check('越权用例前提：存在厂长范围外的厂站', False)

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
        check('业务办理：工单 comment 写入流转日志', ok_json(st, j) and n1 == n0 + 1, f"{msg(st, j)} logs {n0}→{n1}")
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
