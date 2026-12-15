// 系统管理：用户管理（新增/编辑、密码强度校验）、角色权限（菜单/按钮/数据范围勾选）、安全审计（筛选、分页、请求体查看）
import React, { useMemo, useState } from 'react'
import { useApp } from '../../ctx'
import {
  biz, useLoad, useQS, useAct, useBiz, Card, Stat, Tag, Btn, Loading, Table, Pager, Drawer, Modal, Field,
  Input, Select, Search, Check, fmtT,
} from './kit'

export default function System({ sub }) {
  if (sub === 'roles') return <Roles />
  if (sub === 'audit') return <Audit />
  return <Users />
}

const orgPrefix = t => t === 'group' ? '【集团】' : t === 'plant' ? '　· ' : '【区域】'
const labelColor = { 集团: 'red', 区域: 'orange', 金湖: 'blue', 管理员: 'purple' }

// 与后端 bizPwdOK 一致：至少 8 位，同时含字母和数字
export const pwdOK = p => p.length >= 8 && /[A-Za-z]/.test(p) && /[0-9]/.test(p)

// ---------------------------------------------------------------- 用户管理
function Users() {
  const { can } = useBiz()
  const [qs, setQs] = useQS()
  const kw = qs('kw'), orgId = qs('orgId')
  const { flat } = useApp() || {}
  const st = useLoad(() => biz.get('/system/users', { kw, orgId }), [kw, orgId])
  const [edit, setEdit] = useState(null)
  const editable = can('system.user.edit')
  const d = st.data
  const orgOpts = (flat || []).map(o => ({ v: String(o.id), n: orgPrefix(o.type) + o.name }))
  const byRole = useMemo(() => { const m = {}; (d?.list || []).forEach(u => { m[u.roleName || u.roleCode] = (m[u.roleName || u.roleCode] || 0) + 1 }); return Object.entries(m) }, [d])
  return <>
    {d && <div className="biz-stats">
      <Stat k="用户总数" v={d.list?.length} />
      {byRole.slice(0, 5).map(([k, v]) => <Stat key={k} k={k} v={v} />)}
    </div>}
    <Card flush title="用户管理" ext={<>
      <Select value={orgId} onChange={v => setQs({ orgId: v })} all="全部组织" options={orgOpts} style={{ minWidth: 200 }} />
      <Search value={kw} onChange={v => setQs({ kw: v })} placeholder="账号/姓名" />
      {editable && <Btn kind="pri" onClick={() => setEdit({})}>+ 新增用户</Btn>}
    </>}>
      {!d ? <Loading st={st} /> : <Table rows={d.list} empty="暂无用户" columns={[
        { k: 'username', t: '账号', w: 140 }, { k: 'name', t: '姓名' },
        { k: 'roleName', t: '系统角色', r: u => <Tag c="blue">{u.roleName || u.roleCode}</Tag> },
        { k: 'labelName', t: '业务身份', r: u => u.labelName ? <Tag c={labelColor[u.labelName] || 'green'}>{u.labelName}</Tag> : '--' },
        { k: 'orgName', t: '所属组织', r: u => <>{orgPrefix(u.orgType).trim()} {u.orgName}</> },
        { k: 'createdAt', t: '创建时间', r: u => fmtT(u.createdAt) },
        { k: 'op', t: '操作', r: u => editable && <Btn sm kind="link" onClick={() => setEdit(u)}>编辑</Btn> },
      ]} />}
    </Card>
    {edit && d && <UserEdit u={edit} roles={d.roles || []} orgOpts={orgOpts} onClose={() => setEdit(null)} onDone={() => { setEdit(null); st.reload() }} />}
  </>
}

function UserEdit({ u, roles, orgOpts, onClose, onDone }) {
  const { orgId } = useApp() || {}
  const isNew = !u.id
  const [f, setF] = useState({ username: u.username || '', name: u.name || '', roleId: String(u.roleId || roles.find(r => r.code === 'operator')?.id || roles[0]?.id || ''),
    orgId: String(u.orgId || orgId || ''), password: '', password2: '' })
  const [run, busy] = useAct()
  const b = k => ({ value: f[k], onChange: v => setF(x => ({ ...x, [k]: v })) })
  const pwdBad = f.password !== '' && !pwdOK(f.password)
  const submit = () => {
    if (!f.username.trim() || !f.name.trim()) return window.alert('账号与姓名必填')
    if (!f.roleId || !f.orgId) return window.alert('请选择角色和所属组织')
    if (isNew && !f.password) return window.alert('请设置初始密码')
    if (f.password && !pwdOK(f.password)) return window.alert('密码至少 8 位，需同时包含字母和数字')
    if (f.password !== f.password2) return window.alert('两次输入的密码不一致')
    const body = { username: f.username.trim(), name: f.name.trim(), roleId: Number(f.roleId), orgId: Number(f.orgId), password: f.password }
    run(() => isNew ? biz.post('/system/users', body) : biz.put(`/system/users/${u.id}`, body), isNew ? '用户已创建' : '用户已更新').then(r => r && onDone())
  }
  return <Modal title={isNew ? '新增用户' : `编辑用户 · ${u.username}`} width={600} onClose={onClose} footer={<><Btn onClick={onClose}>取消</Btn><Btn kind="pri" disabled={busy} onClick={submit}>保存</Btn></>}>
    <div className="biz-form">
      <Field label="账号" req hint={isNew ? undefined : '账号不可修改'}><Input {...b('username')} disabled={!isNew} autoComplete="off" /></Field>
      <Field label="姓名" req><Input {...b('name')} /></Field>
      <Field label="系统角色" req><Select {...b('roleId')} options={roles.map(r => ({ v: String(r.id), n: r.name }))} /></Field>
      <Field label="所属组织" req hint="数据范围按所属组织及下级计算"><Select {...b('orgId')} options={orgOpts} /></Field>
      <Field label={isNew ? '初始密码' : '新密码'} req={isNew} hint={pwdBad ? '至少 8 位，需同时包含字母和数字' : isNew ? '至少 8 位，含字母和数字' : '留空则不修改'}>
        <Input type="password" autoComplete="new-password" bad={pwdBad} {...b('password')} /></Field>
      <Field label="确认密码" req={isNew || !!f.password} hint={f.password2 && f.password2 !== f.password ? '两次输入不一致' : undefined}>
        <Input type="password" autoComplete="new-password" bad={!!f.password2 && f.password2 !== f.password} {...b('password2')} /></Field>
    </div>
  </Modal>
}

// ---------------------------------------------------------------- 角色权限
const levelHint = { group: '仅集团级', region: '区域及以上' }

function Roles() {
  const { can, reloadMe } = useBiz()
  const st = useLoad(() => biz.get('/system/roles'), [])
  const [cur, setCur] = useState('')
  const editable = can('system.role.edit')
  const d = st.data
  if (!d) return <Loading st={st} />
  const role = d.list.find(r => r.code === cur) || d.list[0]
  return <div className="biz-grid2" style={{ gridTemplateColumns: '320px 1fr', alignItems: 'start' }}>
    <Card flush title="角色">
      <Table rowKey="code" rows={d.list} selected={role?.code} onRow={r => setCur(r.code)} columns={[
        { k: 'name', t: '角色', r: r => <>{r.name} {r.locked && <Tag c="purple">内置</Tag>}</> },
        { k: 'users', t: '用户', num: true },
        { k: 'dataScope', t: '数据', r: r => (d.catalog.scopes.find(s => s.code === r.dataScope) || {}).name || r.dataScope },
      ]} />
    </Card>
    {role && <RoleEdit key={role.code + (role.updatedAt || '')} role={role} catalog={d.catalog} editable={editable && !role.locked}
      onSaved={() => { st.reload(); reloadMe?.() }} />}
  </div>
}

function RoleEdit({ role, catalog, editable, onSaved }) {
  const all = role.buttons?.includes('*')
  const [menus, setMenus] = useState(() => new Set(role.locked ? catalog.menus.map(m => m.code) : role.menus || []))
  const [btns, setBtns] = useState(() => new Set(all ? catalog.buttons.map(b => b.code) : role.buttons || []))
  const [scope, setScope] = useState(role.dataScope || 'subtree')
  const [run, busy] = useAct()
  const tog = (set, c, on) => set(s => { const n = new Set(s); on ? n.add(c) : n.delete(c); return n })
  const byMenu = useMemo(() => { const m = {}; catalog.buttons.forEach(b => { (m[b.menu] ||= []).push(b) }); return m }, [catalog])
  const toggleMenu = (code, on) => {
    tog(setMenus, code, on)
    if (!on) setBtns(s => { const n = new Set(s); (byMenu[code] || []).forEach(b => n.delete(b.code)); return n }) // 关菜单同时收回该菜单下按钮
  }
  const save = () => run(() => biz.put(`/system/roles/${role.code}`, {
    menus: catalog.menus.map(m => m.code).filter(c => menus.has(c)),
    buttons: catalog.buttons.map(b => b.code).filter(c => btns.has(c) && menus.has(byMenuOf(c))),
    dataScope: scope,
  }), '角色权限已保存').then(r => r && onSaved())
  const byMenuOf = c => (catalog.buttons.find(b => b.code === c) || {}).menu
  return <Card title={<>{role.name} <span className="biz-muted" style={{ fontWeight: 400, fontSize: 13 }}>{role.code} · {role.users} 个用户</span></>} ext={<>
    {role.updater && <span className="biz-muted">{role.updater} {fmtT(role.updatedAt)}</span>}
    {editable && <Btn kind="pri" disabled={busy} onClick={save}>保存</Btn>}
  </>}>
    {role.locked && <div className="biz-alert">管理员角色固定拥有全部菜单和按钮权限，不可修改。</div>}
    {!role.locked && !editable && <div className="biz-alert">当前角色无「角色权限」编辑权限（system.role.edit），只读。</div>}
    <div className="biz-alert biz-warn">按钮权限之外还有组织层级约束：标「仅集团级」的按钮只有集团视角用户可用，「区域及以上」的按钮厂站用户勾选也不生效。</div>
    <h4 style={{ margin: '4px 0 8px' }}>数据范围</h4>
    <div className="biz-chips" style={{ marginBottom: 14 }}>
      {catalog.scopes.map(s => <label key={s.code} className="biz-check" style={!editable ? { opacity: .6 } : null}>
        <input type="radio" name={'scope-' + role.code} disabled={!editable} checked={scope === s.code} onChange={() => setScope(s.code)} />{s.name}</label>)}
    </div>
    <h4 style={{ margin: '4px 0 8px' }}>菜单与按钮</h4>
    <div className="biz-perm-menu">
      {catalog.menus.map(m => {
        const on = menus.has(m.code), bs = byMenu[m.code] || []
        return <div key={m.code} style={{ borderBottom: '1px solid #eef2f6', padding: '10px 0' }}>
          <div style={{ display: 'flex', alignItems: 'center', gap: 12 }}>
            <Check disabled={!editable} checked={on} onChange={v => toggleMenu(m.code, v)}><b>{m.name}</b></Check>
            {editable && on && bs.length > 0 && <span className="biz-muted" style={{ fontSize: 12 }}>
              <a onClick={() => setBtns(s => { const n = new Set(s); bs.forEach(b => n.add(b.code)); return n })}>按钮全选</a>
              <a style={{ marginLeft: 8 }} onClick={() => setBtns(s => { const n = new Set(s); bs.forEach(b => n.delete(b.code)); return n })}>清空</a></span>}
          </div>
          {bs.length > 0 && <div className="biz-chips" style={{ marginTop: 6, paddingLeft: 24 }}>
            {bs.map(b => <Check key={b.code} disabled={!editable || !on} checked={on && btns.has(b.code)} onChange={v => tog(setBtns, b.code, v)}>
              {b.name}{levelHint[b.level] && <Tag c={b.level === 'group' ? 'red' : 'orange'}>{levelHint[b.level]}</Tag>}</Check>)}
          </div>}
        </div>
      })}
    </div>
  </Card>
}

// ---------------------------------------------------------------- 安全审计
const methodColor = { POST: 'blue', PUT: 'orange', DELETE: 'red', PATCH: 'purple' }

function Audit() {
  const [qs, setQs] = useQS()
  const kw = qs('kw'), area = qs('area'), method = qs('method'), result = qs('result'), from = qs('from'), to = qs('to')
  const areaPath = { assess: '/assess/', public: '/public/', config: '/config/', system: '/system/', order: '/order/' }
  const auditKw = areaPath[area] || kw
  const [page, setPage] = useState(1)
  const [row, setRow] = useState(null)
  const st = useLoad(() => biz.get('/system/audit', { kw: auditKw, method, result, from, to, page, size: 20 }), [auditKw, method, result, from, to, page])
  const d = st.data
  const pick = p => { setPage(1); setQs(p) }
  return <>
    {d && <div className="biz-stats">
      <Stat k="符合条件记录" v={d.total} />
      <Stat k="近 7 天失败操作" v={d.fail7d} color={d.fail7d ? '#dc2626' : '#16a34a'} onClick={() => pick({ result: 'fail' })} />
    </div>}
    <Card flush title="安全审计" ext={<>
      <Select value={area} onChange={v => pick({ area: v })} all="全部业务板块" options={[{ v: 'assess', n: '人员考核' }, { v: 'public', n: '公众服务' }, { v: 'config', n: '基础配置 / AI' }, { v: 'system', n: '系统管理' }, { v: 'order', n: '工单中心' }]} />
      {area ? <span className="biz-muted">按所选板块路径筛选</span> : <Search value={kw} onChange={v => pick({ kw: v })} placeholder="用户/操作/路径" />}
      <Select value={method} onChange={v => pick({ method: v })} all="全部方法" options={['POST', 'PUT', 'DELETE']} />
      <Select value={result} onChange={v => pick({ result: v })} all="全部结果" options={[{ v: 'ok', n: '成功' }, { v: 'fail', n: '失败' }]} />
      <Input type="date" value={from} max={to || undefined} onChange={v => pick({ from: v })} />
      <span className="biz-muted">至</span>
      <Input type="date" value={to} min={from || undefined} onChange={v => pick({ to: v })} />
      <Btn sm onClick={st.reload}>刷新</Btn>
    </>}>
      {!d ? <Loading st={st} /> : <>
        <Table rows={d.list} empty="暂无审计记录" onRow={setRow} rowClass={x => x.status >= 400 && 'biz-row-over'} columns={[
          { k: 'ts', t: '时间', w: 160, r: x => fmtT(x.ts, true) },
          { k: 'name', t: '用户', r: x => <>{x.name || x.username} <span className="biz-muted">{x.username}</span></> },
          { k: 'role', t: '角色' }, { k: 'orgName', t: '组织' },
          { k: 'method', t: '方法', w: 70, r: x => <Tag c={methodColor[x.method] || 'gray'}>{x.method}</Tag> },
          { k: 'action', t: '操作' }, { k: 'path', t: '路径', r: x => <code style={{ fontSize: 12 }}>{x.path}</code> },
          { k: 'status', t: '结果', w: 80, r: x => x.status >= 400 ? <Tag c="red">失败 {x.status}</Tag> : <Tag c="green">成功</Tag> },
          { k: 'ms', t: '耗时', num: true, w: 70, r: x => x.ms + ' ms' }, { k: 'ip', t: 'IP', w: 120 },
        ]} />
        <Pager page={page} size={20} total={d.total} onChange={setPage} />
      </>}
    </Card>
    {row && <Drawer title="审计详情" width={640} onClose={() => setRow(null)}>
      <dl className="biz-desc">
        <div><dt>时间</dt><dd>{fmtT(row.ts, true)}</dd></div><div><dt>结果</dt><dd>{row.status >= 400 ? <Tag c="red">失败 {row.status}</Tag> : <Tag c="green">成功 {row.status}</Tag>}</dd></div>
        <div><dt>用户</dt><dd>{row.name}（{row.username}）</dd></div><div><dt>角色</dt><dd>{row.role}</dd></div>
        <div><dt>组织</dt><dd>{row.orgName}</dd></div><div><dt>IP</dt><dd>{row.ip}</dd></div>
        <div><dt>操作</dt><dd>{row.action}</dd></div><div><dt>耗时</dt><dd>{row.ms} ms</dd></div>
        <div className="biz-full"><dt>请求</dt><dd><Tag c={methodColor[row.method] || 'gray'}>{row.method}</Tag> <code>{row.path}</code></dd></div>
      </dl>
      <h4 style={{ margin: '8px 0' }}>请求体 <span className="biz-muted" style={{ fontWeight: 400, fontSize: 12 }}>（密码类字段已脱敏）</span></h4>
      <pre className="biz-pre">{prettyBody(row.body)}</pre>
    </Drawer>}
  </>
}
const prettyBody = s => { if (!s) return '（无）'; try { return JSON.stringify(JSON.parse(s), null, 2) } catch { return s } }
