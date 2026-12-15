// T22-3 运行填报组新增两页（业务系统浅色版），由 Report.jsx 按 sub 分发：
//   rural 农污抽检：抽检记录查询 + 抽检登记（report.rural.edit），合格判定由后端按 COD≤60、氨氮≤8、总磷≤1.5 mg/L 计算
//   fault 故障登记：农污站故障登记 → 响应 → 修复（report.fault.edit），运维单位按站点镇街自动带出
// 接口走 /api/biz/report/rural/*、/api/biz/report/faults*，数据按 PlantIDs 过滤。驾驶舱「排水 › 农村污水」保留态势展示。
import React, { useState } from 'react'
import { useNavigate } from 'react-router-dom'
import { INDUSTRY_AVG, consumptionWarning, finiteValue } from './ReportStdRule'
import {
  biz, useLoad, useQS, useAct, useBiz, usePlants, Card, Stat, Tag, Btn, Tabs, Loading, Table, Pager, Modal, Field,
  Input, Select, PlantSelect, Search, toast, fmtN, fmtT, today, BizIcon } from './kit'

const SIZE = 20
const ts = t => { if (!t) return '--'; const d = new Date(t); return isNaN(d) || d.getFullYear() < 1971 ? '--' : fmtT(t) }
const p2 = n => String(n).padStart(2, '0')
const localInput = d => `${d.getFullYear()}-${p2(d.getMonth() + 1)}-${p2(d.getDate())}T${p2(d.getHours())}:${p2(d.getMinutes())}`
const hrs = h => h == null ? '--' : `${fmtN(h, 1)} h`
const useMeta = () => useLoad(() => biz.get('/report/rural/meta'), [])

export function QualityLinks({ plantId, day, supply = false, both = false }) {
  const go = useNavigate()
  const query = new URLSearchParams({ ...(plantId ? { plantId } : {}), ...(day ? { day } : {}) }).toString()
  const open = path => go(`${path}${query ? '?' + query : ''}`)
  return <><Btn sm onClick={() => open(supply ? '/supply/quality' : '/wwtp/quality')}>{both ? '污水趋势核查' : '核查水质趋势'}</Btn>{both && <Btn sm onClick={() => open('/supply/quality')}>供水趋势核查</Btn>}</>
}

export function ConsumptionBar({ values = {} }) {
  const flow = finiteValue(values.inflow), power = finiteValue(values.power), pac = finiteValue(values.pac), carbon = finiteValue(values.carbon)
  const kwh = flow > 0 && power != null ? power / flow : null
  const drug = flow > 0 && pac != null && carbon != null ? (pac + carbon) * 1000 / flow : null
  return <div style={{ margin: '12px 0' }} aria-live="polite">
    <div style={{ display: 'flex', gap: 12, flexWrap: 'wrap' }}>
      {[[kwh, INDUSTRY_AVG.kwh, '吨水电耗', 'kWh/m³', 3], [drug, INDUSTRY_AVG.drug, '吨水药耗', 'g/m³', 1]].map(([v, avg, name, unit, digits]) => <div key={name} className={`biz-alert ${consumptionWarning(v, avg)}`} style={{ flex: '1 1 240px', marginBottom: 4 }}>
        <b>{name}　{v == null ? '待核算' : `${v.toFixed(digits)} ${unit}`}</b>
        <div>{v == null ? '需填写正水量及完整消耗量；零水量/缺项不折算' : v > avg * 1.1 ? '红色预警：超过参考均值 10%' : v > avg ? '黄色预警：超过参考均值' : '参考范围内'} · 参考均值 {avg} {unit}</div>
      </div>)}
    </div>
    <div className="biz-muted">实时核算：用电量 ÷ 水量；药耗 =（PAC + 碳源）× 1000 ÷ 水量。参考值沿用系统运行对标口径（行业均值参考，非强制标准）。</div>
  </div>
}

function OperationReview({ plantId, day }) {
  const st = useLoad(() => plantId && day ? biz.get('/report/daily', { plantId, day }) : Promise.resolve(null), [plantId, day])
  const r = st.data?.report
  const current = !st.loading && !st.error && String(r?.plantId) === String(plantId) && r?.day === day
  return <Card title="运行日报单耗核验" ext={<QualityLinks plantId={plantId} day={day} />}>
    {!plantId ? <div className="biz-muted">选择运维厂站后按当日报表实时核算。</div> : st.loading ? <div className="biz-muted">读取厂站日报…</div> : st.error ? <div className="biz-alert biz-warn">日报读取失败，请重试。<Btn sm onClick={st.reload}>重试</Btn></div> : <>
      <ConsumptionBar values={current && r?.id ? r : {}} />
      <div className="biz-bar"><a href={`/biz/report/daily?plantId=${encodeURIComponent(plantId)}&day=${encodeURIComponent(day)}`}>填报 / 核对 {day} 运行日报</a><Btn sm onClick={st.reload}>刷新单耗</Btn></div>
    </>}
  </Card>
}

// 站点选择：厂站 + 关键字过滤后下拉（后端最多返回 1000 个）
function StationPick({ value, onChange }) {
  const plants = usePlants()
  const [pid, setPid] = useState(''), [kw, setKw] = useState('')
  const st = useLoad(() => biz.get('/report/rural/stations', { plantId: pid, kw }), [pid, kw])
  const list = st.data || []
  const cur = list.find(s => String(s.id) === String(value))
  return <>
    <Field label="运维厂站"><PlantSelect plants={plants} value={pid} onChange={v => { setPid(v); onChange('') }} /></Field>
    <Field label="站点检索" hint="编号 / 名称 / 镇街，回车检索"><Search value={kw} onChange={v => { setKw(v); onChange('') }} placeholder="编号/名称/镇街" /></Field>
    <Field label="农污站点" req full hint={cur ? `${cur.town} · ${cur.plantName || '--'} · 运维单位 ${cur.vendor}` : st.data ? `共 ${list.length} 个站点${list.length >= 1000 ? '（仅显示前 1000 个，请缩小范围）' : ''}` : '加载中…'}>
      <Select value={value} onChange={id => onChange(id, list.find(s => String(s.id) === String(id)))} all="请选择站点" options={list.map(s => ({ v: String(s.id), n: `${s.code} ${s.name}（${s.town}）` }))} />
    </Field>
  </>
}

// ================================================================ 农污抽检
export function Rural() {
  const { can } = useBiz()
  const plants = usePlants()
  const [qs, setQs] = useQS()
  const f = { plantId: qs('plantId'), pass: qs('pass'), agency: qs('agency'), from: qs('from'), to: qs('to') }
  const [page, setPage] = useState(1)
  const [adding, setAdding] = useState(false)
  const meta = useMeta()
  const list = useLoad(() => biz.get('/report/rural/samples', { ...f, page, size: SIZE }), [f.plantId, f.pass, f.agency, f.from, f.to, page])
  const d = list.data, lim = meta.data?.limits
  const pick = p => { setPage(1); setQs(p) }
  const rate = d?.all ? (d.passN * 100 / d.all).toFixed(1) : null
  const over = (v, k) => lim && v > lim[k]
  return <>
    <OperationReview plantId={f.plantId} day={f.to || today()} />
    <div className="biz-stats">
      <Stat k="抽检次数" v={d?.all} unit="次" onClick={() => pick({ pass: '' })} />
      <Stat k="合格" v={d?.passN} unit="次" color="#16a34a" onClick={() => pick({ pass: '1' })} />
      <Stat k="不合格" v={d ? d.all - d.passN : null} unit="次" color={d && d.all - d.passN ? '#dc2626' : undefined} onClick={() => pick({ pass: '0' })} />
      <Stat k="合格率" v={rate} unit="%" />
    </div>
    <Tabs value={f.pass} onChange={v => pick({ pass: v })} items={[{ k: '', n: '全部' }, { k: '1', n: '合格' }, { k: '0', n: '不合格' }]} />
    <Card flush title="农污抽检记录" ext={<>
      <PlantSelect plants={plants} value={f.plantId} onChange={v => pick({ plantId: v })} />
      <Select value={f.agency} onChange={v => pick({ agency: v })} all="全部检测机构" options={meta.data?.agencies || []} />
      <Input type="date" value={f.from} max={today()} onChange={v => pick({ from: v })} />
      <span className="biz-muted">至</span>
      <Input type="date" value={f.to} max={today()} onChange={v => pick({ to: v })} />
      <Btn sm onClick={list.reload}>刷新</Btn>
      {can('report.rural.edit') && <Btn kind="pri" onClick={() => setAdding(true)}>+ 抽检登记</Btn>}
    </>}>
      {!d ? <Loading st={list} /> : <>
        <Table rows={d.list} rowClass={x => !x.pass && 'biz-row-over'} columns={[
          { k: 'sampledAt', t: '抽检时间', w: 150, r: x => ts(x.sampledAt) },
          { k: 'stationName', t: '站点', r: x => <>{x.stationName}<div className="biz-muted" style={{ fontSize: 12 }}>{x.stationCode}</div></> },
          { k: 'town', t: '镇街', w: 90 }, { k: 'plantName', t: '运维厂站', w: 130 },
          { k: 'cod', t: `COD（≤${lim?.cod ?? 60}）`, num: true, w: 100, r: x => <span className={over(x.cod, 'cod') ? 'biz-over' : ''}>{fmtN(x.cod, 1)}</span> },
          { k: 'nh3', t: `氨氮（≤${lim?.nh3 ?? 8}）`, num: true, w: 100, r: x => <span className={over(x.nh3, 'nh3') ? 'biz-over' : ''}>{fmtN(x.nh3, 2)}</span> },
          { k: 'tp', t: `总磷（≤${lim?.tp ?? 1.5}）`, num: true, w: 100, r: x => <span className={over(x.tp, 'tp') ? 'biz-over' : ''}>{fmtN(x.tp, 2)}</span> },
          { k: 'pass', t: '判定', w: 80, r: x => x.pass ? <Tag c="green">合格</Tag> : <Tag c="red">不合格</Tag> },
          { k: 'agency', t: '检测机构', w: 140 },
        ]} />
        <Pager page={page} size={SIZE} total={d.total} onChange={setPage} />
      </>}
    </Card>
    <div className="biz-muted">单位 mg/L。农污站运行态势与出水趋势在驾驶舱「排水 › 农村污水」查看 <a href="/drainage/rural">进入驾驶舱<BizIcon n="chevRight" s={12} style={{ verticalAlign: '-2px' }} /></a></div>
    {adding && <SampleCreate meta={meta.data} onClose={() => setAdding(false)} onDone={x => { setAdding(false); list.reload(); toast.ok(`已登记，判定${x.pass ? '合格' : '不合格'}`) }} />}
  </>
}

function SampleCreate({ meta, onClose, onDone }) {
  const go = useNavigate()
  const [station, setStation] = useState(null)
  const [v, setV] = useState({ stationId: '', sampledAt: localInput(new Date()), cod: '', nh3: '', tp: '', agency: meta?.agencies?.[0] || '' })
  const [run, busy] = useAct()
  const b = k => ({ value: v[k], onChange: x => setV(o => ({ ...o, [k]: x })) })
  const lim = meta?.limits || { cod: 60, nh3: 8, tp: 1.5 }
  const num = (s, max) => s !== '' && !isNaN(Number(s)) && Number(s) >= 0 && Number(s) <= max
  const pass = num(v.cod, 2000) && num(v.nh3, 300) && num(v.tp, 50) ? Number(v.cod) <= lim.cod && Number(v.nh3) <= lim.nh3 && Number(v.tp) <= lim.tp : null
  const ok = (trend = false) => {
    const t = new Date(v.sampledAt), yearAgo = new Date(); yearAgo.setFullYear(yearAgo.getFullYear() - 1)
    const msg = !v.stationId ? '请选择站点' : isNaN(t) || t > new Date(Date.now() + 5 * 60e3) ? '抽检时间不能晚于现在' : t < yearAgo ? '只能补登一年内的记录'
      : !num(v.cod, 2000) ? 'COD 需为 0–2000' : !num(v.nh3, 300) ? '氨氮需为 0–300' : !num(v.tp, 50) ? '总磷需为 0–50' : !v.agency ? '请选择检测机构' : ''
    if (msg) return toast.err(msg)
    run(() => biz.post('/report/rural/samples', { stationId: Number(v.stationId), sampledAt: v.sampledAt, cod: Number(v.cod), nh3: Number(v.nh3), tp: Number(v.tp), agency: v.agency }))
      .then(x => { if (x) { onDone(x); if (trend) go(`/wwtp/quality?plantId=${encodeURIComponent(station?.plantId || '')}&day=${v.sampledAt.slice(0, 10)}`) } })
  }
  return <Modal title="农污抽检登记" width={680} onClose={onClose} footer={<><Btn onClick={onClose}>取消</Btn><Btn disabled={busy} onClick={() => ok(true)}>登记并核查趋势</Btn><Btn kind="pri" disabled={busy} onClick={() => ok()}>登记</Btn></>}>
    <div className="biz-form">
      <StationPick value={v.stationId} onChange={(x, s) => { setStation(s || null); setV(o => ({ ...o, stationId: x })) }} />
      <Field label="抽检时间" req><Input type="datetime-local" {...b('sampledAt')} max={localInput(new Date())} /></Field>
      <Field label="检测机构" req><Select {...b('agency')} options={meta?.agencies || []} /></Field>
      <Field label="COD（mg/L）" req hint={`限值 ≤ ${lim.cod}`}><Input type="number" min={0} step={0.1} {...b('cod')} bad={v.cod !== '' && Number(v.cod) > lim.cod} /></Field>
      <Field label="氨氮（mg/L）" req hint={`限值 ≤ ${lim.nh3}`}><Input type="number" min={0} step={0.01} {...b('nh3')} bad={v.nh3 !== '' && Number(v.nh3) > lim.nh3} /></Field>
      <Field label="总磷（mg/L）" req hint={`限值 ≤ ${lim.tp}`}><Input type="number" min={0} step={0.01} {...b('tp')} bad={v.tp !== '' && Number(v.tp) > lim.tp} /></Field>
      <Field label="预判">{pass == null ? <span className="biz-muted">填完三项指标后显示</span> : pass ? <Tag c="green">合格</Tag> : <Tag c="red">不合格</Tag>}</Field>
    </div>
    <OperationReview plantId={station?.plantId} day={v.sampledAt.slice(0, 10)} />
    <div className="biz-muted" style={{ marginTop: 8 }}>合格判定以后端计算为准（数值保留两位小数）。</div>
  </Modal>
}

// ================================================================ 故障登记
const F_ST = { open: ['red', '待响应'], responded: ['orange', '处理中'], fixed: ['green', '已修复'] }
const F_TABS = [['active', '未修复'], ['open', '待响应'], ['responded', '处理中'], ['fixed', '已修复'], ['all', '全部']]

export function Fault() {
  const { can } = useBiz()
  const editable = can('report.fault.edit')
  const plants = usePlants()
  const [qs, setQs] = useQS()
  const state = qs('state') || 'active'
  const f = { plantId: qs('plantId'), vendor: qs('vendor'), kind: qs('kind'), from: qs('from'), to: qs('to') }
  const [page, setPage] = useState(1)
  const [adding, setAdding] = useState(false)
  const meta = useMeta()
  const list = useLoad(() => biz.get('/report/faults', { ...f, state: state === 'all' ? '' : state, page, size: SIZE }), [state, f.plantId, f.vendor, f.kind, f.from, f.to, page])
  const [run, busy] = useAct()
  const d = list.data, cn = d?.counts || {}
  const pick = p => { setPage(1); setQs(p) }
  const step = (x, fix) => run(() => biz.post(`/report/faults/${x.id}/${fix ? 'fix' : 'respond'}`, {}),
    `${x.stationName} · ${x.kind} ${fix ? '已登记修复' : '已登记响应'}`).then(r => r && list.reload())
  return <>
    <OperationReview plantId={f.plantId} day={f.to || today()} />
    <div className="biz-stats">
      <Stat k="未修复" v={d ? (cn.open || 0) + (cn.responded || 0) : null} unit="起" color={cn.open || cn.responded ? '#d97706' : undefined} onClick={() => pick({ state: '' })} />
      <Stat k="待响应" v={d ? cn.open || 0 : null} unit="起" color={cn.open ? '#dc2626' : undefined} onClick={() => pick({ state: 'open' })} />
      <Stat k="处理中" v={d ? cn.responded || 0 : null} unit="起" onClick={() => pick({ state: 'responded' })} />
      <Stat k="已修复" v={d ? cn.fixed || 0 : null} unit="起" color="#16a34a" onClick={() => pick({ state: 'fixed' })} />
    </div>
    <Tabs value={state} onChange={v => pick({ state: v === 'active' ? '' : v })} items={F_TABS.map(([k, n]) => ({ k, n, c: k === 'open' ? cn.open : undefined }))} />
    <Card flush title="农污站故障登记" ext={<>
      <PlantSelect plants={plants} value={f.plantId} onChange={v => pick({ plantId: v })} />
      <Select value={f.vendor} onChange={v => pick({ vendor: v })} all="全部运维单位" options={meta.data?.vendors || []} />
      <Select value={f.kind} onChange={v => pick({ kind: v })} all="全部故障类型" options={meta.data?.kinds || []} />
      <Input type="date" value={f.from} max={today()} onChange={v => pick({ from: v })} />
      <span className="biz-muted">至</span>
      <Input type="date" value={f.to} max={today()} onChange={v => pick({ to: v })} />
      <Btn sm onClick={list.reload}>刷新</Btn>
      {editable && <Btn kind="pri" onClick={() => setAdding(true)}>+ 故障登记</Btn>}
    </>}>
      {!d ? <Loading st={list} /> : <>
        <Table rows={d.list} rowClass={x => x.state === 'open' && 'biz-row-over'} columns={[
          { k: 'reportedAt', t: '报修时间', w: 150, r: x => ts(x.reportedAt) },
          { k: 'stationName', t: '站点', r: x => <>{x.stationName}<div className="biz-muted" style={{ fontSize: 12 }}>{x.stationCode} · {x.town}</div></> },
          { k: 'plantName', t: '运维厂站', w: 130 }, { k: 'vendor', t: '运维单位', w: 140 },
          { k: 'kind', t: '故障类型', w: 100, r: x => <Tag c={x.kind === '出水超标' ? 'red' : 'blue'}>{x.kind}</Tag> },
          { k: 'state', t: '状态', w: 80, r: x => <Tag c={F_ST[x.state]?.[0]}>{F_ST[x.state]?.[1] || x.state}</Tag> },
          { k: 'respH', t: '响应用时', w: 90, num: true, r: x => <span title={ts(x.respondedAt)}>{hrs(x.respH)}</span> },
          { k: 'fixH', t: '修复用时', w: 90, num: true, r: x => <span title={ts(x.fixedAt)}>{hrs(x.fixH)}</span> },
          ...(editable ? [{ k: 'op', t: '操作', w: 140, r: x => x.state === 'fixed' ? '' : <span style={{ display: 'flex', gap: 6 }}>
            {x.state === 'open' && <Btn sm kind="pri" disabled={busy} onClick={() => step(x, false)}>响应</Btn>}
            <Btn sm kind="ok" disabled={busy} onClick={() => step(x, true)}>修复</Btn></span> }] : []),
        ]} />
        <Pager page={page} size={SIZE} total={d.total} onChange={setPage} />
      </>}
    </Card>
    <div className="biz-muted">响应、修复时间按点击时刻记录；未响应直接修复时同时记为响应。运维单位响应时效考核在驾驶舱「排水 › 农村污水」查看。</div>
    {adding && <FaultCreate meta={meta.data} onClose={() => setAdding(false)} onDone={() => { setAdding(false); pick({ state: '' }); list.reload(); toast.ok('故障已登记，待运维单位响应') }} />}
  </>
}

function FaultCreate({ meta, onClose, onDone }) {
  const go = useNavigate()
  const [station, setStation] = useState(null)
  const [v, setV] = useState({ stationId: '', kind: meta?.kinds?.[0] || '', reportedAt: localInput(new Date()) })
  const [run, busy] = useAct()
  const ok = (trend = false) => {
    const t = new Date(v.reportedAt), yearAgo = new Date(); yearAgo.setFullYear(yearAgo.getFullYear() - 1)
    const msg = !v.stationId ? '请选择站点' : !v.kind ? '请选择故障类型' : isNaN(t) || t > new Date(Date.now() + 5 * 60e3) ? '报修时间不能晚于现在' : t < yearAgo ? '只能补登一年内的记录' : ''
    if (msg) return toast.err(msg)
    run(() => biz.post('/report/faults', { stationId: Number(v.stationId), kind: v.kind, reportedAt: v.reportedAt })).then(x => { if (x) { onDone(x); if (trend) go(`/wwtp/quality?plantId=${encodeURIComponent(station?.plantId || '')}&day=${v.reportedAt.slice(0, 10)}`) } })
  }
  return <Modal title="农污站故障登记" width={640} onClose={onClose} footer={<><Btn onClick={onClose}>取消</Btn><Btn disabled={busy} onClick={() => ok(true)}>登记并核查趋势</Btn><Btn kind="pri" disabled={busy} onClick={() => ok()}>登记</Btn></>}>
    <div className="biz-form">
      <StationPick value={v.stationId} onChange={(x, s) => { setStation(s || null); setV(o => ({ ...o, stationId: x })) }} />
      <Field label="故障类型" req><Select value={v.kind} onChange={x => setV(o => ({ ...o, kind: x }))} options={meta?.kinds || []} /></Field>
      <Field label="报修时间" req><Input type="datetime-local" value={v.reportedAt} max={localInput(new Date())} onChange={x => setV(o => ({ ...o, reportedAt: x }))} /></Field>
    </div>
    <OperationReview plantId={station?.plantId} day={v.reportedAt.slice(0, 10)} />
    <div className="biz-muted" style={{ marginTop: 8 }}>同一站点同类故障未修复时不能重复登记；运维单位按站点所在镇街自动分配。</div>
  </Modal>
}
