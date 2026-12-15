// T22-2 人员考核组 · 人员三页：人员档案（统计 + 名册）、班组排班（四班三运转周视图）、证书管理（临期/过期提醒与复审换证登记）
// 来源：驾驶舱 污水厂 › 人员档案；接口 /biz/assess/staff*（数据按可见厂站过滤）
import React, { useEffect, useMemo, useState } from 'react'
import { useNavigate } from 'react-router-dom'
import { Chart } from '../../components/ui'
import {
  biz, useLoad, useQS, useAct, useBiz, usePlants, Card, Stat, Tag, Btn, Loading, Table, Pager, Drawer, Modal, Field,
  Input, Select, PlantSelect, Search, fmtN, fmtT, today, light,
} from './kit'

const fmtD = t => (t ? fmtT(t).slice(0, 10) : '--')
const certsTo = p => '/biz/assess/certs?' + new URLSearchParams(Object.entries(p).filter(([, v]) => v)).toString()
const usePlantName = () => {
  const ps = usePlants()
  return useMemo(() => { const m = {}; ps.forEach(p => { m[p.id] = p.shortName || p.name }); return m }, [ps])
}
// 统计分组兼容 [{k,n}] 与 {k:n} 两种形态
const kv = a => Array.isArray(a) ? a.map(x => ({ k: x.k ?? x.name ?? x.post ?? x.team, n: x.n ?? x.value ?? x.count ?? 0 })) : Object.entries(a || {}).map(([k, n]) => ({ k, n }))
const barOpt = (rows, name) => light({
  tooltip: { trigger: 'axis' }, grid: { left: 40, right: 16, top: 20, bottom: 40 },
  xAxis: { type: 'category', data: rows.map(x => x.k), axisLabel: { interval: 0, rotate: rows.length > 6 ? 30 : 0 } },
  yAxis: { type: 'value', minInterval: 1 },
  series: [{ name, type: 'bar', barMaxWidth: 28, data: rows.map(x => x.n) }],
})
const certState = { expired: ['red', '已过期'], expiring: ['orange', '临期'], valid: ['green', '有效'] }
const SPECIAL_CERTS = ['电工', '有限空间', '化学检验', '化验', '危险化学品', '危化']
const isSpecialCert = value => SPECIAL_CERTS.some(name => String(value || '').includes(name))
const CertTag = ({ st, d }) => !st ? <span className="biz-muted">--</span>
  : <Tag c={certState[st][0]}>{st === 'expired' ? `已过期 ${-d} 天` : st === 'expiring' ? `${d} 天后到期` : '有效'}</Tag>

// ---------------------------------------------------------------- 人员档案
export function Staff() {
  const go = useNavigate()
  const pn = usePlantName()
  const [qs, setQs] = useQS()
  const plantId = qs('plantId'), post = qs('post'), team = qs('team'), kw = qs('kw'), cert = qs('cert'), id = qs('id')
  const [page, setPage] = useState(1)
  const sts = useLoad(() => biz.get('/assess/staff/stats', { plantId }), [plantId])
  const st = useLoad(() => biz.get('/assess/staff', { plantId, post, team, keyword: kw, cert, page, size: 20 }), [plantId, post, team, kw, cert, page])
  const s = sts.data, d = st.data
  const pick = p => { setPage(1); setQs(p) }
  const posts = kv(s?.byPost), teams = kv(s?.byTeam), ages = kv(s?.byAge)
  const sel = d?.list?.find(x => String(x.id) === id)
  return <>
    {s && <div className="biz-stats">
      <Stat k="在册人员" v={s.total} unit="人" onClick={() => pick({ post: '', team: '', cert: '' })} />
      <Stat k="平均年龄" v={fmtN(s.avgAge, 1)} unit="岁" />
      <Stat k="特种证 30 天内到期" v={s.expiringList?.filter(x => isSpecialCert(x.cert) && x.certExpire && new Date(x.certExpire) >= new Date() && new Date(x.certExpire) < new Date(Date.now() + 30 * 86400000)).length || 0} color="#dc2626" onClick={() => go(certsTo({ state: 'soon30', kind: 'special', plantId }))} />
      <Stat k="特种证已过期" v={s.expiringList?.filter(x => isSpecialCert(x.cert) && x.certExpire && new Date(x.certExpire) < new Date()).length || 0} color="#dc2626" onClick={() => go(certsTo({ state: 'expired', kind: 'special', plantId }))} />
      <Stat k="证书临期（60 天内）" v={s.certExpiring} color={s.certExpiring ? '#d97706' : '#16a34a'} onClick={() => pick({ cert: cert === 'expiring' ? '' : 'expiring' })} />
      <Stat k="证书已过期" v={s.certExpired} color={s.certExpired ? '#dc2626' : '#16a34a'} onClick={() => go(certsTo({ state: 'expired', plantId }))} />
      <Stat k="班组" v={teams.length} unit="个" onClick={() => go(`/biz/assess/shifts${plantId ? `?plantId=${plantId}` : ''}`)} />
    </div>}
    {s && <div className="biz-grid3">
      <Card title="岗位分布">{posts.length ? <div className="biz-chart" style={{ height: 220 }}><Chart option={barOpt(posts, '人数')} /></div> : <div className="biz-empty">暂无数据</div>}</Card>
      <Card title="年龄结构">{ages.length ? <div className="biz-chart" style={{ height: 220 }}><Chart option={barOpt(ages, '人数')} /></div> : <div className="biz-empty">暂无数据</div>}</Card>
      <Card title="证书临期提醒" ext={<Btn sm kind="link" onClick={() => go(certsTo({ state: 'expiring', plantId }))}>全部临期 ›</Btn>}>
        {s.expiringList?.length ? s.expiringList.slice(0, 6).map((x, i) => <div key={x.id ?? i} className="biz-list-item" style={{ display: 'flex', justifyContent: 'space-between', padding: '6px 0' }}>
          <span>{x.name} <span className="biz-muted">{x.post} · {x.cert}</span></span><span className="biz-over">{fmtD(x.certExpire)}</span></div>)
          : <div className="biz-empty">60 天内无到期证书</div>}
      </Card>
    </div>}
    <Card flush title="人员名册" ext={<>
      <PlantSelect value={plantId} onChange={v => pick({ plantId: v })} />
      <Select value={post} onChange={v => pick({ post: v })} all="全部岗位" options={posts.map(x => x.k)} />
      <Select value={team} onChange={v => pick({ team: v })} all="全部班组" options={teams.map(x => x.k)} />
      <Select value={cert} onChange={v => pick({ cert: v })} all="全部证书状态" options={[{ v: 'expiring', n: '证书临期' }]} />
      <Search value={kw} onChange={v => pick({ kw: v })} placeholder="姓名/工号/电话" />
    </>}>
      {!d ? <Loading st={st} /> : <>
        <Table rows={d.list} selected={Number(id)} onRow={x => setQs({ id: x.id })} columns={[
          { k: 'code', t: '工号' }, { k: 'name', t: '姓名' }, { k: 'gender', t: '性别' }, { k: 'age', t: '年龄', num: true },
          { k: 'plantId', t: '厂站', r: x => pn[x.plantId] || '--' }, { k: 'post', t: '岗位' }, { k: 'title', t: '职称/职务' },
          { k: 'team', t: '班组', r: x => x.team || '--' }, { k: 'cert', t: '证书', r: x => <>{x.cert || '--'}{isSpecialCert(x.cert) && <Tag c="blue">特种作业</Tag>}</> },
          { k: 'certExpire', t: '证书有效期', r: x => { const days = x.certExpire ? Math.ceil((new Date(x.certExpire) - new Date()) / 86400000) : null; return <span className={days != null && days < 0 ? 'biz-over' : undefined}>{fmtD(x.certExpire)}{isSpecialCert(x.cert) && days != null && days < 30 && <Tag c="red">{days < 0 ? '已过期' : '30 天内到期'}</Tag>}</span> } },
          { k: 'entryYear', t: '入职年份' }, { k: 'status', t: '状态', r: x => <Tag c={x.status === '在岗' ? 'green' : 'gray'}>{x.status || '--'}</Tag> },
        ]} />
        <Pager page={page} size={20} total={d.total} onChange={setPage} />
      </>}
    </Card>
    {sel && <Drawer title={`${sel.name}（${sel.code}）`} width={560} onClose={() => setQs({ id: '' })}
      footer={sel.cert && <Btn onClick={() => go(`/biz/assess/certs?plantId=${sel.plantId}&kw=${encodeURIComponent(sel.code || sel.name)}`)}>证书复审换证 ›</Btn>}>
      <dl className="biz-desc">
        <div><dt>姓名</dt><dd><b>{sel.name}</b></dd></div><div><dt>工号</dt><dd>{sel.code}</dd></div>
        <div><dt>性别</dt><dd>{sel.gender || '--'}</dd></div><div><dt>年龄</dt><dd>{sel.age ?? '--'}</dd></div>
        <div><dt>厂站</dt><dd>{pn[sel.plantId] || '--'}</dd></div><div><dt>岗位</dt><dd>{sel.post || '--'}</dd></div>
        <div><dt>职称/职务</dt><dd>{sel.title || '--'}</dd></div><div><dt>班组</dt><dd>{sel.team || '--'}</dd></div>
        <div><dt>证书</dt><dd>{sel.cert || '--'}</dd></div><div><dt>证书有效期</dt><dd>{fmtD(sel.certExpire)}</dd></div>
        <div><dt>电话</dt><dd>{sel.phone || '--'}</dd></div><div><dt>入职年份</dt><dd>{sel.entryYear || '--'}</dd></div>
        <div><dt>状态</dt><dd>{sel.status || '--'}</dd></div>
      </dl>
    </Drawer>}
  </>
}

// ---------------------------------------------------------------- 班组排班
const shiftColor = v => !v ? 'gray' : /休/.test(v) ? 'gray' : /夜/.test(v) ? 'purple' : /中/.test(v) ? 'orange' : 'blue'
const addDays = (d, n) => { const t = new Date(d + 'T00:00:00'); t.setDate(t.getDate() + n); const p = x => String(x).padStart(2, '0'); return `${t.getFullYear()}-${p(t.getMonth() + 1)}-${p(t.getDate())}` }

export function Shifts() {
  const ps = usePlants()
  const [qs, setQs] = useQS()
  const plantId = qs('plantId'), start = qs('start')
  useEffect(() => { if (!plantId && ps.length) setQs({ plantId: String(ps[0].id) }) }, [plantId, ps])
  const st = useLoad(() => plantId ? biz.get('/assess/staff/roster', { plantId, start }) : Promise.resolve(null), [plantId, start])
  const d = st.data
  const cur = d?.start || start || today()
  const shiftTime = d?.shiftTime && typeof d.shiftTime === 'object' ? Object.entries(d.shiftTime) : []
  return <>
    {d?.rule && <div className="biz-alert">{d.rule}</div>}
    <Card flush title="班组排班（周视图）" ext={<>
      <PlantSelect value={plantId} all={false} onChange={v => setQs({ plantId: v })} />
      <Btn sm onClick={() => setQs({ start: addDays(cur, -7) })}>‹ 上一周</Btn>
      <Btn sm onClick={() => setQs({ start: '' })}>本周</Btn>
      <Btn sm onClick={() => setQs({ start: addDays(cur, 7) })}>下一周 ›</Btn>
    </>}>
      {!plantId ? <div className="biz-empty">请选择厂站</div> : !d ? <Loading st={st} /> : !d.teams?.length ? <div className="biz-empty">该厂站暂无班组人员</div> :
        <div className="biz-table-wrap"><table className="biz-table">
          <thead><tr><th>班组</th><th>班长</th><th>人数</th>
            {d.days.map(x => <th key={x.date} style={x.today ? { color: '#1677ff' } : undefined}>{x.label || x.date.slice(5)}<div className="biz-muted">{x.week}{x.today ? ' · 今天' : ''}</div></th>)}</tr></thead>
          <tbody>{d.teams.map(t => <tr key={t.team}>
            <td><b>{t.team}</b></td><td>{t.leader || '--'}</td>
            <td title={(t.members || []).map(m => `${m.name}（${m.post || m.title || ''}）`).join('、')}>{(t.members || []).length}</td>
            {(t.shifts || []).map((v, i) => <td key={i} style={d.days[i]?.today ? { background: '#f0f7ff' } : undefined}><Tag c={shiftColor(v)}>{v || '--'}</Tag></td>)}
          </tr>)}</tbody>
        </table></div>}
    </Card>
    {d && <div className="biz-grid2">
      <Card title="班次时间">
        {shiftTime.length ? <dl className="biz-desc">{shiftTime.map(([k, v]) => <div key={k}><dt>{k}</dt><dd>{String(v)}</dd></div>)}</dl>
          : <div className="biz-muted">{typeof d.shiftTime === 'string' ? d.shiftTime : '--'}</div>}
        {d.dayShift && <div className="biz-muted" style={{ marginTop: 8 }}>今日当班：{typeof d.dayShift === 'object' ? Object.entries(d.dayShift).map(([k, v]) => `${k} ${v}`).join('，') : String(d.dayShift)}</div>}
      </Card>
      <Card title="班组成员">
        {(d.teams || []).map(t => <div key={t.team} style={{ marginBottom: 8 }}><b>{t.team}</b>{t.leader ? `（班长 ${t.leader}）` : ''}：
          <span className="biz-muted">{(t.members || []).map(m => `${m.name}${m.status && m.status !== '在岗' ? `[${m.status}]` : ''}`).join('、') || '--'}</span></div>)}
      </Card>
    </div>}
  </>
}

// ---------------------------------------------------------------- 证书管理
export function Certs() {
  const { can } = useBiz()
  const [qs, setQs] = useQS()
  const plantId = qs('plantId'), state = qs('state') || 'all', post = qs('post'), kw = qs('kw'), kind = qs('kind')
  const st = useLoad(() => biz.get('/assess/staff/certs', { plantId, post, keyword: kw }), [plantId, post, kw])
  const [renew, setRenew] = useState(null)
  const d = st.data, ss = d?.stats || {}
  const records = (d?.list || []).filter(x => !kind || kind !== 'special' || isSpecialCert(x.cert))
  const soon30 = records.filter(x => x.state === 'expiring' && x.daysLeft < 30)
  const expired = records.filter(x => x.state === 'expired')
  const shown = state === 'soon30' ? soon30 : state === 'expired' ? expired : state === 'expiring' ? records.filter(x => x.state === 'expiring') : state === 'valid' ? records.filter(x => x.state === 'valid') : records
  const toggle = k => setQs({ state: state === k ? '' : k })
  return <>
    {d && <div className="biz-stats">
      <Stat k="持证人员" v={records.length} unit="人" onClick={() => setQs({ state: '' })} />
      <Stat k={kind === 'special' ? '特种证已过期' : '已过期'} v={kind === 'special' ? expired.length : ss.expired} color={(kind === 'special' ? expired.length : ss.expired) ? '#dc2626' : '#16a34a'} onClick={() => setQs({ state: 'expired' })} />
      <Stat k={kind === 'special' ? '特种证 30 天内到期' : '30 天内到期'} v={soon30.length} color={soon30.length ? '#dc2626' : '#16a34a'} onClick={() => setQs({ state: 'soon30' })} />
      <Stat k={`临期（${d.warnDays} 天内）`} v={kind === 'special' ? records.filter(x => x.state === 'expiring').length : ss.expiring} color="#d97706" onClick={() => toggle('expiring')} />
      <Stat k="有效" v={kind === 'special' ? records.filter(x => x.state === 'valid').length : ss.valid} color="#16a34a" onClick={() => toggle('valid')} />
    </div>}
    {d?.rule && <div className="biz-alert">{d.rule}</div>}
    {d?.byCert && Object.keys(d.byCert).length > 0 && <div className="biz-chips" style={{ marginBottom: 8 }}>
      {Object.entries(d.byCert).map(([k, n]) => <span key={k} className="biz-tag gray">{k} {n}</span>)}</div>}
    <Card flush title="证书台账" ext={<>
      <PlantSelect value={plantId} onChange={v => setQs({ plantId: v })} />
      <Select value={kind} onChange={v => setQs({ kind: v })} all="全部证书类型" options={[{ v: 'special', n: '特种作业证' }]} />
      <Select value={state === 'all' ? '' : state} onChange={v => setQs({ state: v })} all="全部状态" options={[{ v: 'expired', n: '已过期' }, { v: 'soon30', n: '30 天内到期' }, { v: 'expiring', n: '60 天内到期' }, { v: 'valid', n: '有效' }]} />
      <Search value={kw} onChange={v => setQs({ kw: v })} placeholder="姓名/工号/证书" />
    </>}>
      {!d ? <Loading st={st} /> : <Table rows={shown} empty="暂无持证人员" rowClass={x => (x.state === 'expired' || (x.state === 'expiring' && x.daysLeft < 30)) && 'biz-row-over'} columns={[
        { k: 'code', t: '工号' }, { k: 'name', t: '姓名' }, { k: 'plantName', t: '厂站' }, { k: 'post', t: '岗位' }, { k: 'team', t: '班组', r: x => x.team || '--' },
        { k: 'cert', t: '证书', r: x => <>{x.cert}{isSpecialCert(x.cert) && <Tag c="blue">特种作业</Tag>}</> }, { k: 'certExpire', t: '有效期至', r: x => <span className={x.state === 'expired' || (x.state === 'expiring' && x.daysLeft < 30) ? 'biz-over' : ''}>{fmtD(x.certExpire)}</span> },
        { k: 'state', t: '状态', r: x => x.state === 'expired' || (x.state === 'expiring' && x.daysLeft < 30) ? <Tag c="red">{x.state === 'expired' ? `已过期 ${-x.daysLeft} 天` : `${x.daysLeft} 天内到期`}</Tag> : <CertTag st={x.state} d={x.daysLeft} /> },
        { k: 'op', t: '操作', r: x => can('assess.staff.edit') && <Btn sm kind="link" onClick={() => setRenew(x)}>复审换证</Btn> },
      ]} />}
    </Card>
    {renew && <CertRenew s={renew} onClose={() => setRenew(null)} onDone={() => { setRenew(null); st.reload() }} />}
  </>
}

function CertRenew({ s, onClose, onDone }) {
  const [f, setF] = useState({ cert: s.cert || '', expire: '' })
  const [run, busy] = useAct()
  const submit = () => {
    if (!f.cert.trim()) return window.alert('请填写证书名称')
    if (!/^\d{4}-\d{2}-\d{2}$/.test(f.expire) || f.expire <= today()) return window.alert('新有效期须为今天之后的日期')
    run(() => biz.post(`/assess/staff/${s.id}/cert`, { cert: f.cert.trim(), expire: f.expire }), '换证已登记').then(r => r && onDone())
  }
  return <Modal title={`复审换证：${s.name}（${s.code}）`} width={460} onClose={onClose} footer={<><Btn onClick={onClose}>取消</Btn><Btn kind="pri" disabled={busy} onClick={submit}>登记</Btn></>}>
    <div className="biz-alert">原证书 {s.cert || '--'}，有效期至 {fmtD(s.certExpire)}</div>
    <div className="biz-form biz-one">
      <Field label="证书名称" req><Input value={f.cert} maxLength={64} onChange={v => setF(x => ({ ...x, cert: v }))} /></Field>
      <Field label="新有效期至" req hint="今天之后、10 年以内"><Input type="date" min={addDays(today(), 1)} value={f.expire} onChange={v => setF(x => ({ ...x, expire: v }))} /></Field>
    </div>
  </Modal>
}
