// 运行填报：化验录入（超限预警）、运行日报（填报/提交/审核）、巡检记录（登记、异常转工单）
import React, { useEffect, useMemo, useState } from 'react'
import { useNavigate } from 'react-router-dom'
import { Chart } from '../../components/ui'
import {
  biz, useLoad, useQS, useAct, useBiz, usePlants, Card, Stat, Tag, Btn, Tabs, Loading, Table, Pager, Drawer, Modal, Field,
  Input, Area, Select, PlantSelect, askText, fmtN, fmtT, today, light,
} from './kit'
import { Rural, Fault } from './ReportRural' // T22-3

export default function Report({ sub }) {
  if (sub === 'daily') return <Daily />
  if (sub === 'inspect') return <Inspect />
  if (sub === 'rural') return <Rural /> // T22-3
  if (sub === 'fault') return <Fault /> // T22-3
  return <Lab />
}

// 厂站 + 日期 工具条（写入 URL：?plantId=&day=）
function usePlantDay(plants) {
  const [qs, setQs] = useQS()
  const plantId = qs('plantId') || (plants[0] ? String(plants[0].id) : '')
  const day = qs('day') || today()
  return [plantId, day, setQs]
}
function PlantDayBar({ plants, plantId, day, setQs, children }) {
  return <div className="biz-bar">
    <PlantSelect plants={plants} all={false} value={plantId} onChange={v => setQs({ plantId: v })} />
    <Input type="date" value={day} max={today()} onChange={v => setQs({ day: v })} />
    <Btn sm onClick={() => { const d = new Date(day); d.setDate(d.getDate() - 1); setQs({ day: d.toISOString().slice(0, 10) }) }}>前一天</Btn>
    <Btn sm disabled={day >= today()} onClick={() => { const d = new Date(day); d.setDate(d.getDate() + 1); setQs({ day: d.toISOString().slice(0, 10) }) }}>后一天</Btn>
    <div className="biz-sp" />{children}
  </div>
}

// ---------------------------------------------------------------- 化验录入
function Lab() {
  const plants = usePlants()
  const [plantId, day, setQs] = usePlantDay(plants)
  const { can } = useBiz()
  const st = useLoad(() => plantId ? biz.get('/report/lab', { plantId, day }) : Promise.resolve(null), [plantId, day])
  const [vals, setVals] = useState({})
  const [run, busy] = useAct()
  const d = st.data
  useEffect(() => {
    const v = {}; (d?.items || []).forEach(i => { v[i.code] = i.value == null ? '' : String(i.value) }); setVals(v)
  }, [d])
  const editable = can('report.lab.edit')
  const isOver = i => { const x = parseFloat(vals[i.code]); return i.limit > 0 && !isNaN(x) && x > i.limit }
  const overN = (d?.items || []).filter(isOver).length
  const save = () => {
    const values = {}
    for (const i of d.items) {
      const s = (vals[i.code] ?? '').trim()
      if (s === '') { values[i.code] = null; continue }
      const x = Number(s)
      if (isNaN(x) || x < 0) return alertBad(i.name)
      values[i.code] = x
    }
    run(() => biz.put('/report/lab', { plantId: Number(plantId), day, values })).then(r => {
      if (!r) return
      st.reload()
      ;(r.over && (Array.isArray(r.over) ? r.over.length : r.over)) ? alertOver(r.over) : null
    })
  }
  const chart = useMemo(() => {
    if (!d?.history?.length) return null
    const codes = (d.items || []).filter(i => i.limit > 0).slice(0, 5)
    return light({
      legend: { data: codes.map(c => c.name), top: 0, right: 10, textStyle: { color: '#4b5b70' } },
      xAxis: { type: 'category', data: d.history.map(h => h.day.slice(5)) }, yAxis: { type: 'value', name: 'mg/L' },
      series: codes.map(c => ({ name: c.name, type: 'line', smooth: true, connectNulls: true, data: d.history.map(h => h.values?.[c.code] ?? null) })),
    })
  }, [d])
  if (!plants.length) return <div className="biz-alert biz-warn">当前组织下没有可填报的厂站，请在顶栏切换到具体厂站或其上级组织。</div>
  return <>
    <PlantDayBar plants={plants} plantId={plantId} day={day} setQs={setQs}>
      {editable && <Btn kind="pri" disabled={busy || !d} onClick={save}>保存化验数据</Btn>}
    </PlantDayBar>
    {!d ? <Loading st={st} /> : <>
      <div className="biz-stats">
        <Stat k="化验项目" v={d.items?.length} />
        <Stat k="已填报" v={d.filled} />
        <Stat k="超限项目" v={overN} color={overN ? '#dc2626' : '#16a34a'} />
        <Stat k="最后录入" v={<span style={{ fontSize: 15 }}>{d.operator || '--'} {d.updatedAt ? fmtT(d.updatedAt) : ''}</span>} />
      </div>
      {overN > 0 && <div className="biz-alert biz-err">有 {overN} 项超过排放限值，保存后将自动生成预警并通知厂长。</div>}
      <div className="biz-grid2">
        <Card flush title={`化验数据 · ${day}`}>
          <Table rowKey="code" rowClass={i => isOver(i) && 'biz-row-over'} rows={d.items} columns={[
            { k: 'name', t: '项目' }, { k: 'unit', t: '单位', w: 80 },
            { k: 'limit', t: '限值', w: 80, num: true, r: i => i.limit > 0 ? '≤ ' + i.limit : '--' },
            { k: 'value', t: '检测值', w: 160, r: i => editable
              ? <Input type="number" min="0" step="any" bad={isOver(i)} value={vals[i.code]} onChange={v => setVals(x => ({ ...x, [i.code]: v }))} style={{ width: 130 }} />
              : <span className={isOver(i) ? 'biz-over' : ''}>{i.value ?? '--'}</span> },
            { k: 'st', t: '判定', w: 80, r: i => (vals[i.code] ?? '') === '' ? <Tag c="gray">未填</Tag> : isOver(i) ? <Tag c="red">超限</Tag> : <Tag c="green">达标</Tag> },
          ]} />
        </Card>
        <Card title="近 14 天出水关键指标">
          {chart ? <div className="biz-chart" style={{ height: 360 }}><Chart option={chart} /></div> : <div className="biz-empty">暂无历史数据</div>}
        </Card>
      </div>
    </>}
  </>
}
const alertBad = n => { window.alert(`「${n}」请输入不小于 0 的数字`) }
const alertOver = o => { const s = Array.isArray(o) ? o.map(x => x.name || x.code || x).join('、') : o + ' 项'; window.setTimeout(() => window.alert(`已保存。超限：${s}，系统已生成预警。`), 50) }

// ---------------------------------------------------------------- 运行日报
const dailyColor = { draft: 'gray', submitted: 'orange', approved: 'green', rejected: 'red' }
function Daily() {
  const [qs, setQs] = useQS()
  const tab = qs('tab') || 'fill'
  const st = useLoad(() => biz.get('/report/daily/list', { status: 'submitted', size: 1 }), [])
  return <>
    <Tabs value={tab} onChange={t => setQs({ tab: t })} items={[{ k: 'fill', n: '日报填报' }, { k: 'list', n: '日报列表', c: st.data?.pending }]} />
    {tab === 'list' ? <DailyList onChanged={st.reload} /> : <DailyFill onChanged={st.reload} />}
  </>
}

const dailyNums = [['inflow', '处理水量', 'm³'], ['power', '电耗', 'kWh'], ['pac', 'PAC 投加量', 'kg'], ['carbon', '碳源投加量', 'kg'], ['sludge', '脱水污泥', 't']]
function DailyFill({ onChanged }) {
  const plants = usePlants()
  const [plantId, day, setQs] = usePlantDay(plants)
  const st = useLoad(() => plantId ? biz.get('/report/daily', { plantId, day }) : Promise.resolve(null), [plantId, day])
  const [f, setF] = useState({})
  const [run, busy] = useAct()
  const d = st.data, r = d?.report
  useEffect(() => {
    if (!r) return
    const x = {}; dailyNums.forEach(([k]) => { x[k] = r.id ? String(r[k] ?? '') : '' })
    ;['runNote', 'equipNote', 'remark'].forEach(k => { x[k] = r[k] || '' }); setF(x)
  }, [r])
  if (!plants.length) return <div className="biz-alert biz-warn">当前组织下没有厂站。</div>
  const save = action => {
    const body = { plantId: Number(plantId), day, action, runNote: f.runNote, equipNote: f.equipNote, remark: f.remark }
    for (const [k, n] of dailyNums) {
      const x = f[k] === '' ? 0 : Number(f[k])
      if (isNaN(x) || x < 0) return window.alert(`「${n}」请输入不小于 0 的数字`)
      body[k] = x
    }
    if (action === 'submit' && (!body.inflow || !f.runNote?.trim())) return window.alert('提交前请填写处理水量和运行情况')
    run(() => biz.post('/report/daily', body), action === 'submit' ? '已提交，等待厂长审核' : '草稿已保存').then(x => { if (x) { st.reload(); onChanged() } })
  }
  const approve = async pass => {
    const op = await askText(pass ? '审核通过' : '退回日报', { required: !pass, placeholder: pass ? '审核意见（选填）' : '请填写退回原因' })
    if (op == null) return
    run(() => biz.post(`/report/daily/${r.id}/approve`, { pass, opinion: op }), pass ? '审核通过' : '已退回').then(x => { if (x) { st.reload(); onChanged() } })
  }
  const inflow = Number(f.inflow) || 0
  const per = inflow > 0 ? (Number(f.power) || 0) / inflow : null
  const load = inflow > 0 && d?.capacity ? inflow / (d.capacity * 10000) * 100 : null
  return <>
    <PlantDayBar plants={plants} plantId={plantId} day={day} setQs={setQs}>
      {d?.editable && <><Btn disabled={busy} onClick={() => save('save')}>保存草稿</Btn><Btn kind="pri" disabled={busy} onClick={() => save('submit')}>提交审核</Btn></>}
      {d?.approvable && <><Btn kind="danger" disabled={busy} onClick={() => approve(false)}>退回</Btn><Btn kind="ok" disabled={busy} onClick={() => approve(true)}>审核通过</Btn></>}
    </PlantDayBar>
    {!d ? <Loading st={st} /> : <div className="biz-grid3">
      <Card title={<>运行日报 · {r.plantName} · {day} <Tag c={dailyColor[r.status] || 'gray'}>{r.statusName}</Tag></>}>
        {r.status === 'rejected' && r.opinion && <div className="biz-alert biz-err">退回意见：{r.opinion}（{r.approver}）</div>}
        {r.status === 'approved' && <div className="biz-alert">已由 {r.approver} 于 {fmtT(r.approvedAt)} 审核通过{r.opinion ? '：' + r.opinion : ''}</div>}
        {!d.editable && r.status !== 'approved' && r.status !== 'rejected' && r.status !== 'submitted' && <div className="biz-alert biz-warn">当前角色无日报填报权限，只能查看。</div>}
        <div className="biz-form biz-three">
          {dailyNums.map(([k, n, u]) => <Field key={k} label={`${n}（${u}）`} req={k === 'inflow'}>
            <Input type="number" min="0" step="any" disabled={!d.editable} value={f[k]} onChange={v => setF(x => ({ ...x, [k]: v }))} /></Field>)}
          <Field label="吨水电耗（自动）"><Input disabled value={per == null ? '' : per.toFixed(3) + ' kWh/m³'} onChange={() => {}} /></Field>
          <Field label="运行情况" req full><Area disabled={!d.editable} value={f.runNote} onChange={v => setF(x => ({ ...x, runNote: v }))} placeholder="工艺运行、水质波动、调整措施等" /></Field>
          <Field label="设备情况" full><Area disabled={!d.editable} value={f.equipNote} onChange={v => setF(x => ({ ...x, equipNote: v }))} placeholder="设备运行、故障与检修情况" /></Field>
          <Field label="备注" full><Input disabled={!d.editable} value={f.remark} onChange={v => setF(x => ({ ...x, remark: v }))} /></Field>
        </div>
        {r.submitter && <div className="biz-muted" style={{ marginTop: 12 }}>填报人：{r.submitter}　提交时间：{fmtT(r.submittedAt)}</div>}
      </Card>
      <div>
        <Card title="当日化验">
          {Object.keys(d.lab || {}).length ? <div className="biz-desc" style={{ gridTemplateColumns: '1fr', marginBottom: 0 }}>
            {Object.entries(d.lab).map(([k, v]) => <div key={k}><dt>{k}</dt><dd>{fmtN(v, 3)}</dd></div>)}</div>
            : <div className="biz-muted">当日未录入化验数据</div>}
          {load != null && <div style={{ marginTop: 10 }}>负荷率：<b>{load.toFixed(1)}%</b> <span className="biz-muted">（设计 {d.capacity} 万m³/d）</span></div>}
        </Card>
        <Card flush title="近 14 天日报">
          <Table rows={d.recent} onRow={x => setQs({ day: x.day })} columns={[
            { k: 'day', t: '日期' }, { k: 'inflow', t: '水量 m³', num: true, r: x => fmtN(x.inflow, 0) },
            { k: 'statusName', t: '状态', r: x => <Tag c={dailyColor[x.status] || 'gray'}>{x.statusName}</Tag> }]} />
        </Card>
      </div>
    </div>}
  </>
}

function DailyList({ onChanged }) {
  const go = useNavigate()
  const [status, setStatus] = useState('')
  const [plantId, setPlantId] = useState('')
  const [page, setPage] = useState(1)
  const st = useLoad(() => biz.get('/report/daily/list', { status, plantId, page, size: 20 }), [status, plantId, page])
  const d = st.data
  return <Card flush title="日报列表" ext={<>
    <PlantSelect value={plantId} onChange={v => { setPage(1); setPlantId(v) }} />
    <Select value={status} onChange={v => { setPage(1); setStatus(v) }} all="全部状态" options={[{ v: 'draft', n: '草稿' }, { v: 'submitted', n: '待审核' }, { v: 'approved', n: '已审核' }, { v: 'rejected', n: '已退回' }]} />
  </>}>
    {!d ? <Loading st={st} /> : <>
      <Table rows={d.list} onRow={x => go(`/biz/report/daily?plantId=${x.plantId}&day=${x.day}`)} columns={[
        { k: 'day', t: '日期' }, { k: 'plantName', t: '厂站' },
        { k: 'inflow', t: '处理水量 m³', num: true, r: x => fmtN(x.inflow, 0) }, { k: 'power', t: '电耗 kWh', num: true, r: x => fmtN(x.power, 0) },
        { k: 'per', t: '吨水电耗', num: true, r: x => x.inflow > 0 ? (x.power / x.inflow).toFixed(3) : '--' },
        { k: 'submitter', t: '填报人' }, { k: 'submittedAt', t: '提交时间', r: x => fmtT(x.submittedAt) },
        { k: 'statusName', t: '状态', r: x => <Tag c={dailyColor[x.status] || 'gray'}>{x.statusName}</Tag> },
        { k: 'approver', t: '审核人' },
      ]} />
      <Pager page={page} size={20} total={d.total} onChange={setPage} />
    </>}
  </Card>
}

// ---------------------------------------------------------------- 巡检记录
function Inspect() {
  const [qs, setQs] = useQS()
  const { can } = useBiz()
  const plantId = qs('plantId'), day = qs('day'), abnormal = qs('abnormal') === '1', id = qs('id')
  const [page, setPage] = useState(1)
  const [adding, setAdding] = useState(false)
  const st = useLoad(() => biz.get('/report/inspections', { plantId, day, abnormal, page, size: 20 }), [plantId, day, abnormal, page])
  const d = st.data
  return <>
    {d && <div className="biz-stats">
      <Stat k="今日巡检" v={d.stats?.today} unit="次" />
      <Stat k="待处理异常" v={d.stats?.pendingAbnormal} color={d.stats?.pendingAbnormal ? '#dc2626' : undefined} onClick={() => setQs({ abnormal: '1' })} />
      <Stat k="记录总数" v={d.total} />
    </div>}
    <Card flush title="巡检记录" ext={<>
      <PlantSelect value={plantId} onChange={v => { setPage(1); setQs({ plantId: v }) }} />
      <Input type="date" value={day} onChange={v => { setPage(1); setQs({ day: v }) }} />
      <Btn kind={abnormal ? 'pri' : undefined} onClick={() => { setPage(1); setQs({ abnormal: abnormal ? '' : '1' }) }}>只看异常</Btn>
      {can('report.inspect.edit') && <Btn kind="pri" onClick={() => setAdding(true)}>+ 巡检登记</Btn>}
    </>}>
      {!d ? <Loading st={st} /> : <>
        <Table rows={d.list} selected={Number(id)} onRow={x => setQs({ id: x.id })} columns={[
          { k: 'day', t: '日期' }, { k: 'shift', t: '班次' }, { k: 'plantName', t: '厂站' }, { k: 'route', t: '巡检路线' },
          { k: 'inspector', t: '巡检人' }, { k: 'total', t: '巡检点', num: true },
          { k: 'abnormal', t: '异常', num: true, r: x => x.abnormal ? <span className="biz-over">{x.abnormal}</span> : 0 },
          { k: 'createdAt', t: '登记时间', r: x => fmtT(x.createdAt) },
        ]} />
        <Pager page={page} size={20} total={d.total} onChange={setPage} />
      </>}
    </Card>
    {id && <InspDetail id={id} onClose={() => setQs({ id: '' })} onChanged={st.reload} />}
    {adding && <InspAdd onClose={() => setAdding(false)} onDone={nid => { setAdding(false); st.reload(); setQs({ id: nid }) }} />}
  </>
}

function InspDetail({ id, onClose, onChanged }) {
  const go = useNavigate()
  const st = useLoad(() => biz.get(`/report/inspections/${id}`), [id])
  const [run, busy] = useAct()
  const d = st.data
  const toWo = it => run(() => biz.post(`/report/inspections/items/${it.id}/towo`), '已转工单').then(w => { if (w) { st.reload(); onChanged() } })
  return <Drawer title="巡检详情" onClose={onClose} width={720}>
    {!d ? <Loading st={st} /> : <>
      <dl className="biz-desc">
        <div><dt>厂站</dt><dd>{d.inspection.plantName}</dd></div><div><dt>日期班次</dt><dd>{d.inspection.day} {d.inspection.shift}</dd></div>
        <div><dt>巡检路线</dt><dd>{d.inspection.route}</dd></div><div><dt>巡检人</dt><dd>{d.inspection.inspector}</dd></div>
        <div className="biz-full"><dt>备注</dt><dd>{d.inspection.remark || '--'}</dd></div>
      </dl>
      <Table rows={d.items} rowClass={x => x.result === 'abnormal' && 'biz-row-over'} columns={[
        { k: 'area', t: '区域' }, { k: 'point', t: '巡检点' },
        { k: 'result', t: '结果', r: x => x.result === 'abnormal' ? <Tag c="red">异常</Tag> : <Tag c="green">正常</Tag> },
        { k: 'detail', t: '描述' },
        { k: 'wo', t: '工单', r: x => x.workOrderId ? <a onClick={() => go(`/biz/order/workorders?id=${x.workOrderId}`)}>{x.woCode} {x.woStatusName}</a>
          : x.result === 'abnormal' && d.canToWo ? <Btn sm kind="pri" disabled={busy} onClick={() => toWo(x)}>转工单</Btn> : '' },
      ]} />
    </>}
  </Drawer>
}

function InspAdd({ onClose, onDone }) {
  const plants = usePlants()
  const pts = useLoad(() => biz.get('/report/inspect-points'), [])
  const [f, setF] = useState({ plantId: '', day: today(), shift: new Date().getHours() >= 8 && new Date().getHours() < 20 ? '白班' : '夜班', route: '全厂工艺巡检', remark: '' })
  const [items, setItems] = useState([])
  const [run, busy] = useAct()
  useEffect(() => { if (pts.data) setItems(pts.data.map(p => ({ ...p, result: 'normal', detail: '' }))) }, [pts.data])
  useEffect(() => { if (!f.plantId && plants[0]) setF(x => ({ ...x, plantId: String(plants[0].id) })) }, [plants])
  const setIt = (i, patch) => setItems(l => l.map((x, j) => j === i ? { ...x, ...patch } : x))
  const abn = items.filter(x => x.result === 'abnormal').length
  const submit = () => {
    if (!f.plantId || !f.route.trim()) return window.alert('请选择厂站并填写巡检路线')
    const bad = items.find(x => x.result === 'abnormal' && !x.detail.trim())
    if (bad) return window.alert(`「${bad.point}」为异常，请填写异常描述`)
    run(() => biz.post('/report/inspections', { ...f, plantId: Number(f.plantId), items: items.map(({ area, point, result, detail }) => ({ area, point, result, detail })) }),
      abn ? `已登记，${abn} 个异常点` : '巡检已登记').then(r => r && onDone(r.id))
  }
  return <Modal title="巡检登记" width={820} onClose={onClose} footer={<><Btn onClick={onClose}>取消</Btn><Btn kind="pri" disabled={busy} onClick={submit}>提交</Btn></>}>
    <div className="biz-form biz-three" style={{ marginBottom: 12 }}>
      <Field label="厂站" req><PlantSelect plants={plants} all={false} value={f.plantId} onChange={v => setF(x => ({ ...x, plantId: v }))} /></Field>
      <Field label="日期" req><Input type="date" max={today()} value={f.day} onChange={v => setF(x => ({ ...x, day: v }))} /></Field>
      <Field label="班次" req><Select value={f.shift} onChange={v => setF(x => ({ ...x, shift: v }))} options={['白班', '夜班']} /></Field>
      <Field label="巡检路线" req full><Input value={f.route} onChange={v => setF(x => ({ ...x, route: v }))} /></Field>
    </div>
    {!pts.data ? <Loading st={pts} /> : <Table rowKey="point" rows={items.map((x, i) => ({ ...x, i }))} rowClass={x => x.result === 'abnormal' && 'biz-row-over'} columns={[
      { k: 'area', t: '区域', w: 110 }, { k: 'point', t: '巡检点' },
      { k: 'result', t: '结果', w: 120, r: x => <Select value={x.result} onChange={v => setIt(x.i, { result: v })} options={[{ v: 'normal', n: '正常' }, { v: 'abnormal', n: '异常' }]} /> },
      { k: 'detail', t: '异常描述', r: x => <Input value={x.detail} disabled={x.result !== 'abnormal'} bad={x.result === 'abnormal' && !x.detail.trim()}
        placeholder={x.result === 'abnormal' ? '必填' : ''} onChange={v => setIt(x.i, { detail: v })} style={{ width: '100%' }} /> },
    ]} />}
    <div className="biz-form biz-one" style={{ marginTop: 12 }}><Field label="备注"><Input value={f.remark} onChange={v => setF(x => ({ ...x, remark: v }))} /></Field></div>
  </Modal>
}
