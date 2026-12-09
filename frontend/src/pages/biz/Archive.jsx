// T22-3 档案台账（业务系统浅色版）：排水户档案——组合筛选分页、行业/许可/风险统计、许可到期提醒、详情（接入监测点 + AI 研判）与排水许可维护
// 接口走 /api/biz/archive/*（统计与 AI 研判复用驾驶舱 drHouseholdStats / drHouseholdAI，数据按 PlantIDs 过滤）；
// 许可维护按钮码 archive.household.edit。驾驶舱旧地址 /drainage/household 经 LEGACY 重定向到本页。
import React, { useMemo, useState } from 'react'
import { Chart } from '../../components/ui'
import {
  biz, useLoad, useQS, useAct, useBiz, usePlants, Card, Stat, Tag, Btn, Tabs, Loading, Table, Pager, Drawer, Modal, Field,
  Input, Select, PlantSelect, Search, toast, fmtN, today, light,
} from './kit'

export default function Archive() {
  return <Household />
}

const A = '/archive/households'
const SIZE = 20
const PERMITS = ['有效', '临期', '过期', '未办']
const LEVELS = ['重点', '一般']
const RISKS = ['高', '中', '低']
const PERMIT_C = { 有效: 'green', 临期: 'orange', 过期: 'red', 未办: 'purple' }
const RISK_C = { 高: 'red', 中: 'orange', 低: 'green' }
const EXPIRE = [{ k: '', n: '全部' }, { k: 'expired', n: '已过期' }, { k: '30', n: '30 天内到期' }, { k: '90', n: '90 天内到期' }]
const day = t => t ? String(t).slice(0, 10) : '--'
const cnt = (arr, k) => arr?.find(x => x.k === k)?.n || 0
const grid2 = { display: 'grid', gridTemplateColumns: 'minmax(0,1fr) minmax(0,1fr)', gap: 16, alignItems: 'start' }
const grid3 = { display: 'grid', gridTemplateColumns: 'minmax(0,1.2fr) minmax(0,1fr) minmax(0,1fr)', gap: 16, alignItems: 'start' }

const PermitTag = ({ p }) => <Tag c={PERMIT_C[p] || 'gray'}>{p || '--'}</Tag>
const RiskTag = ({ r }) => <Tag c={RISK_C[r] || 'gray'}>{r ? r + '风险' : '--'}</Tag>
const DaysLeft = ({ d }) => d == null ? null
  : <span className={d < 0 ? 'biz-over' : 'biz-muted'} style={{ fontSize: 12, color: d >= 0 && d <= 30 ? '#d97706' : undefined }}>{d < 0 ? `已过期 ${-d} 天` : `剩余 ${d} 天`}</span>

function Household() {
  const { can } = useBiz()
  const plants = usePlants()
  const [qs, setQs] = useQS()
  const f = { plantId: qs('plantId'), industry: qs('industry'), level: qs('level'), permit: qs('permit'), risk: qs('risk'), kw: qs('kw'), expire: qs('expire') }
  const id = qs('id')
  const [page, setPage] = useState(1)
  const stats = useLoad(() => biz.get(A + '/stats'), [])
  const exp = useLoad(() => biz.get(A + '/expiring'), [])
  const list = useLoad(() => biz.get(A, { ...f, sort: f.expire ? 'permitTo' : '', page, size: SIZE }),
    [f.plantId, f.industry, f.level, f.permit, f.risk, f.kw, f.expire, page])
  const pick = p => { setPage(1); setQs(p) }
  const reload = () => { list.reload(); stats.reload(); exp.reload() }
  const s = stats.data, e = exp.data, d = list.data
  const total = (s?.industry || []).reduce((a, b) => a + b.n, 0)

  const indO = useMemo(() => s?.industry && light({
    grid: { left: 64, right: 36, top: 8, bottom: 8 },
    xAxis: { type: 'value', show: false }, yAxis: { type: 'category', inverse: true, data: s.industry.map(x => x.k) },
    series: [{ name: '户数', type: 'bar', barMaxWidth: 12, data: s.industry.map(x => x.n), label: { show: true, position: 'right', color: '#5b6b80' } }],
  }), [s])
  const PC = { 有效: '#16a34a', 临期: '#d97706', 过期: '#dc2626', 未办: '#7c3aed' }
  const permitO = useMemo(() => s?.permit && light({
    tooltip: { trigger: 'item' }, legend: { orient: 'vertical', right: 8, top: 'middle' },
    series: [{ type: 'pie', radius: ['45%', '70%'], center: ['36%', '50%'], label: { show: false },
      data: PERMITS.map(k => ({ name: k, value: cnt(s.permit, k), itemStyle: { color: PC[k] } })) }],
  }), [s])
  const expO = useMemo(() => s?.expiry && light({
    grid: { left: 40, right: 10, top: 16, bottom: 36 },
    xAxis: { type: 'category', data: s.expiry.map(x => x.month.slice(2)), axisLabel: { rotate: 40 } }, yAxis: { type: 'value', minInterval: 1 },
    series: [{ name: '许可证到期', type: 'bar', barMaxWidth: 16, data: s.expiry.map(x => ({ value: x.n, itemStyle: { color: x.past ? '#dc2626' : x.n > 300 ? '#d97706' : '#3b82f6' } })) }],
  }), [s])

  return <>
    <div className="biz-stats">
      <Stat k="排水户" v={s ? fmtN(total, 0) : null} unit="户" onClick={() => pick({ level: '', permit: '', risk: '', expire: '' })} />
      <Stat k="重点排水户" v={s ? cnt(s.level, '重点') : null} unit="户" color="#d97706" onClick={() => pick({ level: '重点' })} />
      <Stat k="高风险" v={s ? cnt(s.risk, '高') : null} unit="户" color="#dc2626" onClick={() => pick({ risk: '高' })} />
      <Stat k="许可已过期" v={e?.expired} unit="户" color={e?.expired ? '#dc2626' : undefined} onClick={() => pick({ expire: 'expired', permit: '' })} />
      <Stat k="30 天内到期" v={e?.in30} unit="户" color={e?.in30 ? '#d97706' : undefined} onClick={() => pick({ expire: '30', permit: '' })} />
      <Stat k="90 天内到期" v={e?.in90} unit="户" onClick={() => pick({ expire: '90', permit: '' })} />
      <Stat k="未办许可" v={e?.none} unit="户" color={e?.none ? '#7c3aed' : undefined} onClick={() => pick({ permit: '未办', expire: '' })} />
    </div>
    <Tabs value={f.expire} onChange={v => pick({ expire: v })} items={EXPIRE} />
    <Card flush title="排水户档案" ext={<>
      <PlantSelect plants={plants} value={f.plantId} onChange={v => pick({ plantId: v })} />
      <Select value={f.industry} onChange={v => pick({ industry: v })} all="全部行业" options={(s?.industry || []).map(x => x.k)} />
      <Select value={f.level} onChange={v => pick({ level: v })} all="全部类别" options={LEVELS} />
      <Select value={f.permit} onChange={v => pick({ permit: v })} all="全部许可状态" options={PERMITS} />
      <Select value={f.risk} onChange={v => pick({ risk: v })} all="全部风险" options={RISKS} />
      <Search value={f.kw} onChange={v => pick({ kw: v })} placeholder="编号/名称" />
      <Btn sm onClick={reload}>刷新</Btn>
    </>}>
      {!d ? <Loading st={list} /> : <>
        <Table rows={d.list} selected={Number(id)} onRow={h => setQs({ id: h.id })} rowClass={h => h.daysLeft != null && h.daysLeft < 0 && 'biz-row-over'} columns={[
          { k: 'code', t: '编号', w: 110 },
          { k: 'name', t: '排水户名称', r: h => <span title={h.name}>{h.name}</span> },
          { k: 'plantName', t: '所属厂站', w: 140 },
          { k: 'industry', t: '行业', w: 70 },
          { k: 'level', t: '类别', w: 70, r: h => h.level === '重点' ? <Tag c="orange">重点</Tag> : <Tag c="gray">一般</Tag> },
          { k: 'dailyFlow', t: '日排水量 m³/d', w: 110, num: true, r: h => fmtN(h.dailyFlow, 1) },
          { k: 'permit', t: '排水许可', w: 80, r: h => <PermitTag p={h.permit} /> },
          { k: 'permitTo', t: '许可到期', w: 150, r: h => <>{day(h.permitTo)} <DaysLeft d={h.daysLeft} /></> },
          { k: 'risk', t: '风险', w: 80, r: h => <RiskTag r={h.risk} /> },
        ]} />
        <Pager page={page} size={SIZE} total={d.total} onChange={setPage} />
      </>}
    </Card>
    <div style={grid2}>
      <Card flush title="许可到期提醒" ext={<span className="biz-muted">已过期与 90 天内到期，重点户优先，最多 50 条</span>}>
        {!e ? <Loading st={exp} /> : <Table rows={e.list} onRow={h => setQs({ id: h.id })} empty="90 天内无到期许可" columns={[
          { k: 'name', t: '排水户', r: h => <>{h.level === '重点' && <Tag c="orange">重点</Tag>} {h.name}</> },
          { k: 'plantName', t: '厂站', w: 130 },
          { k: 'permitTo', t: '到期日', w: 100, r: h => day(h.permitTo) },
          { k: 'daysLeft', t: '状态', w: 110, r: h => <DaysLeft d={h.daysLeft} /> },
        ]} />}
      </Card>
      <Card title="许可证到期分布" ext={<span className="biz-muted"><i style={{ display: 'inline-block', width: 10, height: 10, borderRadius: 2, background: '#dc2626', verticalAlign: '-1px' }} /> 已过期月份 <i style={{ display: 'inline-block', width: 10, height: 10, borderRadius: 2, background: '#d97706', verticalAlign: '-1px', marginLeft: 8 }} /> 集中到期</span>}>
        {expO ? <div style={{ height: 280 }}><Chart option={expO} /></div> : <Loading st={stats} />}
      </Card>
    </div>
    <div style={grid3}>
      <Card title="行业分布">{indO ? <div style={{ height: 260 }}><Chart option={indO} /></div> : <Loading st={stats} />}</Card>
      <Card title="排水许可状态">{permitO ? <div style={{ height: 260 }}><Chart option={permitO} /></div> : <Loading st={stats} />}</Card>
      <Card flush title="风险等级">
        {!s ? <Loading st={stats} /> : <Table rowKey="k" rows={RISKS.map(k => ({ k, n: cnt(s.risk, k) }))} onRow={x => pick({ risk: x.k })} columns={[
          { k: 'k', t: '等级', r: x => <RiskTag r={x.k} /> }, { k: 'n', t: '户数', num: true, r: x => fmtN(x.n, 0) },
          { k: 'p', t: '占比', num: true, r: x => total ? (x.n * 100 / total).toFixed(1) + '%' : '--' },
        ]} />}
      </Card>
    </div>
    {id && <HouseholdDetail id={id} editable={can('archive.household.edit')} onClose={() => setQs({ id: '' })} onChanged={reload} />}
  </>
}

function HouseholdDetail({ id, editable, onClose, onChanged }) {
  const st = useLoad(() => biz.get(`${A}/${id}`), [id])
  const ai = useLoad(() => biz.get(`${A}/${id}/ai`), [id])
  const [edit, setEdit] = useState(false)
  const h = st.data?.household, pts = st.data?.points || []
  return <Drawer title={h ? h.name : '排水户详情'} onClose={onClose} width={680}
    footer={h && editable && <Btn kind="pri" onClick={() => setEdit(true)}>维护排水许可</Btn>}>
    {!h ? <Loading st={st} /> : <>
      <div style={{ display: 'flex', gap: 6, flexWrap: 'wrap', alignItems: 'center', marginBottom: 12 }}>
        <Tag c="blue">{h.industry}</Tag>{h.level === '重点' && <Tag c="orange">重点排水户</Tag>}<PermitTag p={h.permit} /><RiskTag r={h.risk} />
        <span className="biz-muted">{h.code}</span>
      </div>
      <dl className="biz-desc">
        <div><dt>所属厂站</dt><dd>{h.plantName || '--'}</dd></div><div><dt>行业</dt><dd>{h.industry}</dd></div>
        <div><dt>类别</dt><dd>{h.level}</dd></div><div><dt>日排水量</dt><dd>{fmtN(h.dailyFlow, 1)} m³/d</dd></div>
        <div><dt>排水许可</dt><dd><PermitTag p={h.permit} /></dd></div><div><dt>许可到期</dt><dd>{day(h.permitTo)} <DaysLeft d={h.daysLeft} /></dd></div>
        <div><dt>风险等级</dt><dd>{h.risk}</dd></div><div><dt>接入检查井</dt><dd>#{h.manholeId}</dd></div>
        <div><dt>所属片区</dt><dd>#{h.zoneId}</dd></div><div><dt>坐标</dt><dd>{h.lng?.toFixed(5)}, {h.lat?.toFixed(5)}</dd></div>
      </dl>
      <h4 style={{ margin: '16px 0 8px' }}>偷排漏排 AI 研判</h4>
      {ai.loading ? <div className="biz-muted">研判中…</div> : ai.error ? <div className="biz-alert biz-err">{String(ai.error?.message || ai.error)}</div>
        : ai.data && <div className={'biz-alert' + (ai.data.level === '高' ? ' biz-err' : ai.data.level === '中' ? ' biz-warn' : '')}>
          <div style={{ display: 'flex', gap: 8, alignItems: 'center', marginBottom: 6 }}>
            <b>苏水智脑·水务大模型</b>{ai.data.model && <span className="biz-muted">{ai.data.model}</span>}
            <div className="biz-sp" />{ai.data.confidence != null && <span className="biz-muted">置信度 <b>{fmtN(ai.data.confidence, 0)}%</b></span>}
          </div>
          <div>{ai.data.conclusion}</div>
          {ai.data.evidence && <div style={{ marginTop: 6 }}><span className="biz-muted">依据：</span>{ai.data.evidence}</div>}
          {ai.data.action && <div style={{ marginTop: 6 }}><span className="biz-muted">建议：</span>{ai.data.action}</div>}
        </div>}
      <h4 style={{ margin: '16px 0 8px' }}>接入监测点</h4>
      <Table rows={pts} empty="该排水户未安装在线监测" columns={[
        { k: 'name', t: '监测点' }, { k: 'code', t: '编号', w: 110 },
        { k: 'last', t: '当前值', num: true, r: p => <span className={p.limit > 0 && p.last > p.limit ? 'biz-over' : ''}>{fmtN(p.last, 2)} {p.unit}</span> },
        { k: 'limit', t: '排放限值', num: true, r: p => p.limit > 0 ? `${p.limit} ${p.unit}` : '--' },
        { k: 'online', t: '状态', w: 70, r: p => p.online ? <Tag c="green">在线</Tag> : <Tag c="gray">离线</Tag> },
      ]} />
    </>}
    {edit && h && <PermitEdit h={h} levels={st.data.levels || LEVELS} risks={st.data.risks || RISKS} permits={st.data.permits || PERMITS}
      onClose={() => setEdit(false)} onDone={() => { setEdit(false); st.reload(); ai.reload(); onChanged() }} />}
  </Drawer>
}

function PermitEdit({ h, levels, risks, permits, onClose, onDone }) {
  const [v, setV] = useState({ permit: h.permit || '未办', permitTo: h.permitTo ? day(h.permitTo) : '', level: h.level || '', risk: h.risk || '' })
  const [run, busy] = useAct()
  const b = k => ({ value: v[k], onChange: x => setV(o => ({ ...o, [k]: x })) })
  const none = v.permit === '未办'
  const ok = () => {
    const t = today()
    const msg = !permits.includes(v.permit) ? '请选择许可状态'
      : none ? '' : !v.permitTo ? '请填写许可有效期'
      : v.permitTo < t && v.permit !== '过期' ? '有效期早于今天，许可状态应为“过期”'
      : v.permitTo >= t && v.permit === '过期' ? '有效期未到，许可状态不能为“过期”' : ''
    if (msg) return toast.err(msg)
    run(() => biz.put(`${A}/${h.id}/permit`, { permit: v.permit, permitTo: none ? '' : v.permitTo, level: v.level, risk: v.risk }), '排水许可已更新').then(x => x && onDone(x))
  }
  return <Modal title={`维护排水许可 · ${h.name}`} width={560} onClose={onClose} footer={<><Btn onClick={onClose}>取消</Btn><Btn kind="pri" disabled={busy} onClick={ok}>保存</Btn></>}>
    <div className="biz-form">
      <Field label="许可状态" req><Select value={v.permit} onChange={x => setV(o => ({ ...o, permit: x, permitTo: x === '未办' ? '' : o.permitTo }))} options={permits} /></Field>
      <Field label="有效期至" req={!none} hint={none ? '未办证时不填' : '早于今天时状态须为“过期”'}><Input type="date" {...b('permitTo')} disabled={none} /></Field>
      <Field label="类别"><Select {...b('level')} options={levels} /></Field>
      <Field label="风险等级"><Select {...b('risk')} options={risks} /></Field>
    </div>
    <div className="biz-muted" style={{ marginTop: 8 }}>“临期”一般指 90 天内到期；保存后列表、到期提醒与驾驶舱统计同步更新。</div>
  </Modal>
}
