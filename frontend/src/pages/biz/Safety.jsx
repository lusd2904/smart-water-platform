// T22-2 安全应急：隐患排查治理（厂站隐患 / 集团督办两条闭环）、有限空间/危险作业票、危化品台账（盘点）、应急预案库（含演练）、堤防险情（上报 / 处置 / 销号）
// 来源：驾驶舱 污水厂 › 安全应急、集团 › 安全监管、水利 › 堤防河湖 的台账与办理部分；驾驶舱侧保留态势、气体监测与指挥类操作
import React, { useEffect, useMemo, useRef, useState } from 'react'
import { useLocation, useNavigate } from 'react-router-dom'
import { http } from '../../api'
import {
  biz, useLoad, useQS, useAct, useBiz, usePlants, Card, Stat, Tag, Btn, Tabs, Loading, Table, Pager, Drawer, Modal, Field,
  Input, Area, Select, PlantSelect, Search, Check, BizChart, askText, fmtN, fmtT, today, toast, BizIcon } from './kit'
import { exportCsv } from './ReportMonthly'
import { T29B5_NOT_FOUND, t29b5FindLeveeHazard } from './t29b5DeepLinks'
import './t29b5-deep-link.css'

export default function Safety({ sub }) {
  const [qs] = useQS()
  const hazardId = qs('hazardId')
  const location = useLocation(), navigate = useNavigate()
  const handledHazardId = useRef('')
  const redirectHazard = hazardId && sub !== 'levee' && handledHazardId.current !== hazardId
  useEffect(() => {
    if (!hazardId) {
      handledHazardId.current = ''
      return
    }
    if (handledHazardId.current === hazardId) return
    handledHazardId.current = hazardId
    if (sub !== 'levee') navigate('/biz/safety/levee' + location.search, { replace: true })
  }, [hazardId, sub, location.search, navigate])
  if (redirectHazard) return <div role="status" className="biz-muted">正在定位堤防险情…</div>
  if (sub === 'levee') return <Levee />
  if (sub === 'permits') return <Permits />
  if (sub === 'chemicals') return <Chemicals />
  if (sub === 'plans') return <Plans />
  return <Hazards />
}

const srcTabs = [{ k: 'plant', n: '厂站隐患' }, { k: 'group', n: '集团督办' }]
const levelColor = { 重大: 'red', 较大: 'orange', 一般: 'blue' }
const levelBarColor = { 重大: '#ef4444', 较大: '#f59e0b', 一般: '#1677ff' }
const hzColor = { 待整改: 'red', 整改中: 'orange', 已整改: 'purple', 待验收: 'purple', 已验收: 'green', 已闭环: 'green' }
const fmtD = t => (t ? fmtT(t).slice(0, 10) : '--')
const csvVal = v => (v == null || v === '' ? '--' : v)
const capsuleStyle = (active, danger) => ({
  display: 'inline-flex', alignItems: 'center', gap: 6, height: 28, padding: '0 12px',
  borderRadius: 999, fontSize: 12.5, cursor: 'pointer', whiteSpace: 'nowrap',
  border: `1px solid ${active ? (danger ? '#dc2626' : '#1677ff') : '#e2e8f0'}`,
  background: active ? (danger ? '#fef2f2' : '#eff6ff') : '#fff',
  color: active ? (danger ? '#b91c1c' : '#1d4ed8') : '#475569',
  fontWeight: active ? 600 : 500,
})
async function fetchAllPages(path, params, current) {
  const list = current?.list || []
  const total = current?.total || list.length
  if (total <= list.length) return list
  const size = 200
  const pages = Math.ceil(total / size)
  const all = []
  for (let p = 1; p <= pages; p++) {
    const res = await biz.get(path, { ...params, page: p, size })
    if (res?.list?.length) all.push(...res.list)
    if (!res?.list?.length || res.list.length < size) break
  }
  return all.length ? all : list
}
const hoursLeft = t => {
  const left = t ? new Date(t).getTime() - Date.now() : NaN
  return Number.isFinite(left) ? left / 3600000 : NaN
}
const deadlineLeft = t => {
  const left = t ? new Date(t).getTime() - Date.now() : NaN
  if (!Number.isFinite(left)) return '期限待确认'
  const hours = Math.ceil(Math.abs(left) / 3600000)
  const duration = hours >= 24 ? `${Math.floor(hours / 24)} 天 ${hours % 24} 小时` : `${hours} 小时`
  return left < 0 ? `已超期 ${duration}` : `剩余 ${duration}`
}

// ---------------------------------------------------------------- 隐患排查治理（双重预防机制）
function Hazards() {
  const [qs, setQs] = useQS()
  const src = qs('src') === 'group' ? 'group' : 'plant'
  const plantId = qs('plantId'), status = qs('status'), level = qs('level'), category = qs('category'), kw = qs('kw'), id = qs('id')
  const [page, setPage] = useState(1)
  const [csvBusy, setCsvBusy] = useState(false)
  const sts = useLoad(() => biz.get('/safety/hazards/stats', { src, plantId }), [src, plantId])
  const st = useLoad(() => biz.get('/safety/hazards', { src, plantId, status, level, category, keyword: kw, page, size: 20 }), [src, plantId, status, level, category, kw, page])
  const s = sts.data, d = st.data
  const pick = p => { setPage(1); setQs(p) }
  const toggle = v => pick({ status: status === v ? '' : v })
  const reload = () => { st.reload(); sts.reload() }
  const exportHazardsCsv = async () => {
    if (!d?.list?.length || csvBusy) return
    setCsvBusy(true)
    try {
      const rows = await fetchAllPages('/safety/hazards', { src, plantId, status, level, category, keyword: kw }, d)
      exportCsv(
        `隐患整改台账_${src === 'group' ? '集团督办' : '厂站隐患'}_${today()}.csv`,
        ['编号', '厂站', '风险等级', '风险类别', '隐患描述', '位置', '责任人', '发现时间', '整改时限', '是否逾期', '当前闭环状态', '整改措施'],
        rows.map(x => [
          csvVal(x.code),
          csvVal(x.plantName),
          csvVal(x.level),
          csvVal(x.category),
          csvVal(x.title),
          csvVal(x.location),
          csvVal(x.owner),
          fmtD(x.foundAt),
          fmtD(x.deadline),
          x.overdue ? '是' : '否',
          csvVal(x.status),
          csvVal(x.measure),
        ])
      )
    } catch (e) {
      toast.err(e?.message || '导出隐患台账失败')
    } finally {
      setCsvBusy(false)
    }
  }

  const levelChartOpt = useMemo(() => {
    if (!s) return null
    const levels = ['重大', '较大', '一般']
    const steps = s.steps || ['待整改', '整改中', '已整改', '已验收']
    const labels = [...levels, ...steps]
    const values = [
      ...levels.map(lv => ({ value: s.openByLevel?.[lv] || 0, itemStyle: { color: levelBarColor[lv] } })),
      ...steps.map(step => ({
        value: s.byStatus?.[step] || 0,
        itemStyle: {
          color: step === '待整改' ? '#ef4444'
            : step === '整改中' ? '#f59e0b'
              : (step === '已整改' || step === '待验收') ? '#8b5cf6'
                : '#10b981',
        },
      })),
    ]
    return {
      animation: false,
      grid: { left: 40, right: 16, top: 24, bottom: 44 },
      tooltip: { trigger: 'axis', axisPointer: { type: 'shadow' } },
      xAxis: {
        type: 'category',
        data: labels,
        axisLabel: { interval: 0, fontSize: 11, formatter: v => levels.includes(v) ? `${v}风险` : v },
      },
      yAxis: { type: 'value', minInterval: 1 },
      series: [{
        name: '隐患数',
        type: 'bar',
        barMaxWidth: 28,
        data: values,
        label: { show: true, position: 'top', fontSize: 11, color: '#475569' },
      }],
    }
  }, [s])

  const categoryChartOpt = useMemo(() => {
    if (!s) return null
    const entries = Object.entries(s.openByCategory || {}).sort((a, b) => b[1] - a[1])
    if (!entries.length) return null
    return {
      animation: false,
      grid: { left: 86, right: 28, top: 18, bottom: 26 },
      tooltip: { trigger: 'axis', axisPointer: { type: 'shadow' } },
      xAxis: { type: 'value', minInterval: 1 },
      yAxis: { type: 'category', data: entries.map(([k]) => k).reverse(), axisLabel: { fontSize: 11 } },
      series: [{
        name: '未闭环数',
        type: 'bar',
        barMaxWidth: 20,
        data: entries.map(([, v]) => v).reverse(),
        itemStyle: { color: '#0ea5e9', borderRadius: [0, 4, 4, 0] },
        label: { show: true, position: 'right', fontSize: 11, color: '#475569' },
      }],
    }
  }, [s])

  return <>
    <Tabs value={src} onChange={k => pick({ src: k, status: '', category: '', id: '' })} items={srcTabs} />
    {s && <div className="biz-stats">
      <Stat k="隐患总数" v={s.total} onClick={() => pick({ status: '', level: '' })} />
      <Stat k="未整改完成" v={s.open} color={s.open ? '#d97706' : '#16a34a'} onClick={() => toggle('open')} />
      <Stat k="待验收" v={s.check} color={s.check ? '#7c3aed' : undefined} onClick={() => toggle('check')} />
      <Stat k="已超期督办" v={s.overdue} color={s.overdue ? '#dc2626' : '#16a34a'} tone={s.overdue ? 'red' : 'green'} onClick={() => toggle('overdue')} />
      <Stat k="重大隐患（未闭环）" v={s.major} color={s.major ? '#dc2626' : undefined} onClick={() => pick({ level: level === '重大' ? '' : '重大', status: 'open' })} />
      <Stat k="整改闭环率" v={fmtN(s.rate, 1)} unit="%" />
    </div>}

    {s && s.overdue > 0 && (
      <div role="alert" className="biz-alert biz-err" style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 10, flexWrap: 'wrap', borderColor: '#fca5a5', background: '#fef2f2' }}>
        <div style={{ display: 'flex', alignItems: 'center', gap: 8, flexWrap: 'wrap' }}>
          <Tag c="red" dot>超期督办红标预警</Tag>
          <span>当前共有 <b>{s.overdue}</b> 项隐患已超过整改期限且未完成闭环，请立即督办责任人落实整改与验收销号。</span>
        </div>
        <Btn sm kind={status === 'overdue' ? 'pri' : 'danger'} onClick={() => toggle('overdue')}>
          {status === 'overdue' ? '显示全部隐患' : `仅看超期督办 (${s.overdue})`}
        </Btn>
      </div>
    )}

    {s && (
      <div className="biz-alert" style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 10, flexWrap: 'wrap' }}>
        <div>
          <b>双重预防机制（风险分级管控 + 隐患排查治理）：</b>
          <span>第一道防线按风险等级管控（</span>
          {['重大', '较大', '一般'].map(lv => (
            <span key={lv} style={{ marginRight: 6, cursor: 'pointer' }} onClick={() => pick({ level: level === lv ? '' : lv, status: level === lv ? '' : 'open' })}>
              <Tag c={levelColor[lv]} dot>{lv}：{s.openByLevel?.[lv] || 0}</Tag>
            </span>
          ))}
          <span>）；第二道防线闭环流程：{s.steps?.join(' → ')}{src === 'plant' ? '（已整改可退回整改中）' : '（待验收可退回整改中）'}。</span>
        </div>
        {(status || level || category) && <Btn sm onClick={() => pick({ status: '', level: '', category: '' })}>清除筛选</Btn>}
      </div>
    )}

    {s && (
      <div className="biz-grid2" style={{ marginBottom: 16 }}>
        <Card title="双重预防 · 风险分级与闭环状态统计" sub="点击柱条可联动筛选隐患等级" ext={level && <Tag c={levelColor[level] || 'blue'}>已筛：{level}</Tag>}>
          <BizChart height={210} option={levelChartOpt} onClick={params => {
            if (['重大', '较大', '一般'].includes(params?.name)) {
              pick({ level: level === params.name ? '' : params.name, status: level === params.name ? '' : 'open' })
            } else if ((s.steps || []).includes(params?.name)) {
              toggle(params.name)
            }
          }} />
        </Card>
        <Card title="风险辨识类别 · 未闭环隐患分布" sub="按未闭环隐患类别排序，点击柱条筛选" ext={category && <Tag c="blue">已筛：{category}</Tag>}>
          <BizChart height={210} option={categoryChartOpt} onClick={params => {
            if (params?.name) pick({ category: category === params.name ? '' : params.name })
          }} />
        </Card>
      </div>
    )}

    <Card flush title={src === 'group' ? '集团督办隐患' : '厂站隐患'} ext={<>
      <PlantSelect value={plantId} onChange={v => pick({ plantId: v })} />
      <Select value={status} onChange={v => pick({ status: v })} all="全部状态" options={[{ v: 'open', n: '未整改完成' }, { v: 'check', n: '待验收' }, { v: 'overdue', n: '已超期' }, { v: 'closed', n: '已闭环/已验收' },
        ...(s?.steps || []).map(x => ({ v: x, n: x }))]} />
      <Select value={level} onChange={v => pick({ level: v })} all="全部等级" options={['重大', '较大', '一般']} />
      <Select value={category} onChange={v => pick({ category: v })} all="全部类别" options={Object.keys(s?.openByCategory || {})} />
      <Search value={kw} onChange={v => pick({ kw: v })} placeholder="编号/标题/位置" />
      <Btn sm icon="file" loading={csvBusy} disabled={!d?.list?.length} onClick={exportHazardsCsv}>导出 CSV</Btn>
    </>}>
      <div style={{ display: 'flex', alignItems: 'center', gap: 8, flexWrap: 'wrap', padding: '10px 16px', borderBottom: '1px solid #eef2f6', background: '#fafcff' }} aria-label="隐患督办快筛">
        <span style={{ fontSize: 12, color: '#64748b', fontWeight: 500 }}>督办快筛：</span>
        <button type="button" style={capsuleStyle(!status && !level && !category, false)} onClick={() => pick({ status: '', level: '', category: '' })}>
          全部{s && <b style={{ fontVariantNumeric: 'tabular-nums' }}>{s.total}</b>}
        </button>
        <button type="button" style={capsuleStyle(level === '重大' && status !== 'overdue', true)} onClick={() => pick({ level: level === '重大' && status !== 'overdue' ? '' : '重大', status: '' })}>
          重大隐患
        </button>
        <button type="button" style={capsuleStyle(status === 'overdue', true)} onClick={() => pick({ status: status === 'overdue' ? '' : 'overdue', level: '' })}>
          逾期未闭环{s && <b style={{ fontVariantNumeric: 'tabular-nums' }}>{s.overdue}</b>}
        </button>
      </div>
      {!d ? <Loading st={st} /> : <>
        <Table rows={d.list} selected={Number(id)} onRow={x => setQs({ id: x.id })} rowClass={x => x.overdue && 'biz-row-over'} columns={[
          { k: 'code', t: '编号', r: x => x.overdue ? <span style={{ display: 'inline-flex', alignItems: 'center', gap: 6 }}><span style={{ width: 4, height: 16, borderRadius: 2, background: '#dc2626', display: 'inline-block' }} /><b>{x.code}</b></span> : x.code },
          { k: 'title', t: '隐患', r: x => <>{x.overdue && <Tag c="red" dot>超期督办</Tag>} <span className={x.overdue ? 'biz-over' : undefined}>{x.title}</span></> },
          { k: 'level', t: '等级', r: x => <Tag c={levelColor[x.level] || 'gray'} dot>{x.level}</Tag> },
          { k: 'category', t: '类别' }, { k: 'plantName', t: '厂站' }, { k: 'location', t: '位置' },
          { k: 'owner', t: '整改责任人' },
          { k: 'foundAt', t: '发现', r: x => fmtD(x.foundAt) },
          { k: 'deadline', t: '整改期限 / 销号倒计时', r: x => {
            if (x.overdue) {
              return <span className="biz-over" style={{ display: 'inline-flex', alignItems: 'center', gap: 4, padding: '2px 8px', borderRadius: 6, background: '#fef2f2', border: '1px solid #fecaca', fontSize: 12 }}>
                {fmtD(x.deadline)} · {deadlineLeft(x.deadline)}
              </span>
            }
            const leftH = hoursLeft(x.deadline)
            const nearDue = !x.closed && Number.isFinite(leftH) && leftH >= 0 && leftH < 48
            return <span style={nearDue ? { color: '#b45309', fontWeight: 600 } : undefined}>
              {fmtD(x.deadline)} · {x.closed ? '已销号' : deadlineLeft(x.deadline)}
            </span>
          } },
          { k: 'status', t: '状态', r: x => <Tag c={hzColor[x.status] || 'gray'} dot>{x.status}</Tag> },
        ]} />
        <Pager page={page} size={20} total={d.total} onChange={setPage} />
      </>}
    </Card>
    {id && <HazardDrawer id={id} src={src} onClose={() => setQs({ id: '' })} onChanged={reload} />}
  </>
}

function HazardDrawer({ id, src, onClose, onChanged }) {
  const { can } = useBiz()
  const st = useLoad(() => biz.get(`/safety/hazards/${id}`, { src }), [id, src])
  const [run, busy] = useAct()
  const x = st.data
  const done = () => { st.reload(); onChanged() }
  const handle = async () => {
    let measure = ''
    if (x.src === 'group' && x.next === '整改中') {
      const v = await askText(`开始整改：${x.title}`, { placeholder: '整改措施（选填，可后续补充）', okText: '开始整改' })
      if (v == null) return
      measure = v
    } else if (x.src === 'group') {
      const v = await askText(`提交验收：${x.title}`, { required: !x.measure, placeholder: x.measure ? `已登记措施：${x.measure}（可补充）` : '请填写已落实的整改措施', okText: '提交验收' })
      if (v == null) return
      measure = v
    } else if (!window.confirm(`将隐患流转到「${x.next}」？`)) return
    run(() => biz.post(`/safety/hazards/${x.id}/handle`, { src: x.src, measure }), `已流转到「${x.next}」`).then(r => r && done())
  }
  const accept = async pass => {
    const remark = await askText(pass ? '验收通过' : '验收不通过，退回整改', { required: !pass, placeholder: pass ? '验收意见（选填）' : '请填写不通过原因', danger: !pass, okText: pass ? '验收通过' : '退回整改' })
    if (remark == null) return
    run(() => biz.post(`/safety/hazards/${x.id}/accept`, { src: x.src, pass, remark }), pass ? '验收通过' : '已退回整改中').then(r => r && done())
  }
  const cur = x ? x.steps.indexOf(x.status) : -1
  return <Drawer title={x ? `隐患 ${x.code}` : '隐患详情'} width={720} onClose={onClose} footer={x && !x.closed && <>
    {x.check && can('safety.hazard.accept') && <><Btn kind="danger" disabled={busy} onClick={() => accept(false)}>不通过，退回整改</Btn>
      <Btn kind="ok" disabled={busy} onClick={() => accept(true)}>验收通过</Btn></>}
    {x.next && can('safety.hazard.handle') && <Btn kind="pri" disabled={busy} onClick={handle}>{x.next === '整改中' ? '开始整改' : `整改完成（→ ${x.next}）`}</Btn>}
    {!(x.check && can('safety.hazard.accept')) && !(x.next && can('safety.hazard.handle')) && <span className="biz-muted">当前角色在此环节无办理权限</span>}
  </>}>
    {!x ? <Loading st={st} /> : <>
      <div className="biz-steps">{x.steps.map((n, i) => <div key={n} className={'biz-step' + (i < cur || x.closed ? ' biz-done' : i === cur ? ' biz-cur' : '')}>
        <div className="biz-step-dot">{i < cur || x.closed ? <BizIcon n="check" s={14} w={2.4} /> : i + 1}</div>{n}</div>)}</div>
      {!x.closed && <div className={`biz-alert ${x.overdue ? 'biz-err' : ''}`} style={x.overdue ? { borderColor: '#fca5a5', background: '#fef2f2' } : undefined}>
        {x.overdue && <><Tag c="red" dot>超期督办</Tag>{' '}</>}
        闭环销号倒计时：<b>{deadlineLeft(x.deadline)}</b>；整改期限 {fmtD(x.deadline)}，请落实整改并提交验收。
      </div>}
      <dl className="biz-desc">
        <div className="biz-full"><dt>隐患</dt><dd><b>{x.title}</b></dd></div>
        <div><dt>来源</dt><dd>{x.src === 'group' ? '集团督办' : '厂站排查'}</dd></div>
        <div><dt>状态</dt><dd><Tag c={hzColor[x.status] || 'gray'} dot>{x.status}</Tag></dd></div>
        <div><dt>等级</dt><dd><Tag c={levelColor[x.level] || 'gray'} dot>{x.level}</Tag></dd></div>
        <div><dt>类别</dt><dd>{x.category}</dd></div>
        <div><dt>厂站</dt><dd>{x.plantName}</dd></div>
        <div><dt>位置</dt><dd>{x.location || '--'}</dd></div>
        <div><dt>发现人</dt><dd>{x.finder || '--'}</dd></div>
        <div><dt>整改责任人</dt><dd>{x.owner || '--'}</dd></div>
        <div><dt>发现时间</dt><dd>{fmtT(x.foundAt)}</dd></div>
        <div><dt>整改期限</dt><dd className={x.overdue ? 'biz-over' : ''}>{fmtD(x.deadline)}{x.overdue && <> <Tag c="red">超期</Tag></>}</dd></div>
        <div><dt>{x.src === 'group' ? '闭环时间' : '整改完成'}</dt><dd>{fmtT(x.doneAt)}</dd></div>
        <div className="biz-full"><dt>整改措施</dt><dd>{x.measure || '--'}</dd></div>
      </dl>
    </>}
  </Drawer>
}

// ---------------------------------------------------------------- 作业票
const pmColor = { 待审批: 'orange', 作业中: 'blue', 已关闭: 'gray', 已完成: 'green', 已作废: 'gray' }
const pmStatus = { plant: ['待审批', '作业中', '已关闭'], group: ['待审批', '作业中', '已完成', '已作废'] }
const gasValid = v => typeof v === 'number' && Number.isFinite(v)
const permitGasOK = p => p.gasOk && (!p.confined || (
  [p.o2, p.ch4, p.h2s, p.co].every(gasValid) &&
  p.o2 >= 19.5 && p.o2 <= 23.5 && p.ch4 >= 0 && p.ch4 < 10 &&
  p.h2s >= 0 && p.h2s < 10 && p.co >= 0 && p.co < 24
))
const gasCell = (v, bad, unit) => <span className={!gasValid(v) || bad ? 'biz-over' : ''}>{gasValid(v) ? `${fmtN(v, 1)}${unit}` : '待检测'}</span>

function Permits() {
  const { can } = useBiz()
  const [qs, setQs] = useQS()
  const src = qs('src') === 'group' ? 'group' : 'plant'
  const plantId = qs('plantId'), status = qs('status'), kind = qs('kind'), kw = qs('kw')
  const [page, setPage] = useState(1)
  const [csvBusy, setCsvBusy] = useState(false)
  const st = useLoad(() => biz.get('/safety/permits', { src, plantId, status, kind: src === 'group' ? kind : '', keyword: kw, page, size: 20 }), [src, plantId, status, kind, kw, page])
  const [run, busy] = useAct()
  const d = st.data
  const pick = p => { setPage(1); setQs(p) }
  const exportPermitsCsv = async () => {
    if (!d?.list?.length || csvBusy) return
    setCsvBusy(true)
    try {
      const rows = await fetchAllPages('/safety/permits', { src, plantId, status, kind: src === 'group' ? kind : '', keyword: kw }, d)
      exportCsv(
        `安全作业票台账_${src === 'group' ? '集团危险作业' : '厂站有限空间'}_${today()}.csv`,
        ['编号', '厂站', '作业类型', '作业地点', '负责人', '监护人', '作业人数', '气体检测状态', '开始时间', '结束时间', '审批人', '当前状态'],
        rows.map(p => [
          csvVal(p.code),
          csvVal(p.plantName),
          csvVal([p.kind || '有限空间', p.workType].filter(Boolean).join(' · ')),
          csvVal(p.location),
          csvVal(p.leader),
          csvVal(p.guardian),
          p.workers ?? '--',
          !p.confined ? '--' : (permitGasOK(p) ? '合格' : '不合格/待核验'),
          fmtT(p.startAt),
          fmtT(p.endAt),
          csvVal(p.approver),
          csvVal(p.status),
        ])
      )
    } catch (e) {
      toast.err(e?.message || '导出作业票台账失败')
    } finally {
      setCsvBusy(false)
    }
  }
  const approve = p => permitGasOK(p) && window.confirm(`审批作业票 ${p.code}（${p.location}）？确认已落实先通风、再检测、后作业及现场监护。`) &&
    run(() => biz.post(`/safety/permits/${p.id}/approve`, { src: p.src }), '已审批，作业中').then(r => r && st.reload())
  const close = (p, a) => {
    const n = a === 'void' ? '作废' : p.src === 'group' ? '确认作业完成' : '关闭作业票'
    if (!window.confirm(`${n}：${p.code}？`)) return
    run(() => biz.post(`/safety/permits/${p.id}/close`, { src: p.src }), `已${a === 'void' ? '作废' : p.src === 'group' ? '完成' : '关闭'}`).then(r => r && st.reload())
  }
  const actName = (p, a) => a === 'approve' ? '审批' : a === 'void' ? '作废' : p.src === 'group' ? '完成' : '关闭'
  return <>
    <Tabs value={src} onChange={k => pick({ src: k, status: '', kind: '' })} items={[{ k: 'plant', n: '厂站有限空间作业票' }, { k: 'group', n: '集团危险作业票' }]} />
    {d && <div className="biz-stats">
      {(pmStatus[src]).map(n => <Stat key={n} k={n} v={d.byStatus?.[n] || 0} color={n === '待审批' && d.byStatus?.[n] ? '#d97706' : undefined}
        onClick={() => pick({ status: status === n ? '' : n })} />)}
    </div>}
    {d?.rule && <div className="biz-alert">{d.rule}</div>}
    <div className="biz-alert"><b>有限空间准入核验：</b>先通风、再检测、后作业；O₂ 19.5–23.5%、LEL &lt; 10%、H₂S &lt; 10 ppm、CO &lt; 24 ppm。四项均合格后方可审批，任一不合格须通风并复测。</div>
    <Card flush title="作业票" ext={<>
      <PlantSelect value={plantId} onChange={v => pick({ plantId: v })} />
      <Select value={status} onChange={v => pick({ status: v })} all="全部状态" options={pmStatus[src]} />
      {src === 'group' && <Select value={kind} onChange={v => pick({ kind: v })} all="全部作业类型" options={['有限空间', '动火', '高处', '临时用电', '吊装']} />}
      <Search value={kw} onChange={v => pick({ kw: v })} placeholder="编号/位置/负责人" />
      <Btn sm icon="file" loading={csvBusy} disabled={!d?.list?.length} onClick={exportPermitsCsv}>导出 CSV</Btn>
    </>}>
      {!d ? <Loading st={st} /> : <>
        <Table rows={d.list} rowClass={p => p.status === '待审批' && p.confined && !permitGasOK(p) && 'biz-row-over'} columns={[
          { k: 'code', t: '编号' }, { k: 'plantName', t: '厂站' },
          { k: 'kind', t: '作业类型', r: p => <>{p.kind || '有限空间'}{p.workType ? ` · ${p.workType}` : ''}</> },
          { k: 'location', t: '作业地点' }, { k: 'leader', t: '负责人' }, { k: 'guardian', t: '监护人' },
          { k: 'workers', t: '人数', num: true },
          { k: 'gas', t: '气体检测（O₂/LEL/H₂S/CO）', r: p => !p.confined ? '--' : <span>
            {gasCell(p.o2, p.o2 < 19.5 || p.o2 > 23.5, '%')} / {gasCell(p.ch4, p.ch4 < 0 || p.ch4 >= 10, '%LEL')} / {gasCell(p.h2s, p.h2s < 0 || p.h2s >= 10, 'ppm')} / {gasCell(p.co, p.co < 0 || p.co >= 24, 'ppm')}
            {' '}{permitGasOK(p) ? <Tag c="green">合格</Tag> : <Tag c="red">不合格 / 待核验</Tag>}</span> },
          { k: 'startAt', t: '开始', r: p => fmtT(p.startAt) }, { k: 'endAt', t: '结束', r: p => fmtT(p.endAt) },
          { k: 'approver', t: '审批人', r: p => p.approver || '--' },
          { k: 'status', t: '状态', r: p => <Tag c={pmColor[p.status] || 'gray'}>{p.status}</Tag> },
          { k: 'op', t: '操作', r: p => can('safety.permit.approve') && <span style={{ display: 'flex', gap: 4 }}>{(p.actions || []).map(a =>
            <Btn key={a} sm kind="link" disabled={busy || (a === 'approve' && !permitGasOK(p))} title={a === 'approve' && !permitGasOK(p) ? '四气体检测缺失或不合格，须通风复测' : undefined}
              onClick={() => a === 'approve' ? approve(p) : close(p, a)}>{actName(p, a)}</Btn>)}</span> },
        ]} />
        <Pager page={page} size={20} total={d.total} onChange={setPage} />
      </>}
    </Card>
  </>
}

// ---------------------------------------------------------------- 危化品台账
function Chemicals() {
  const { can } = useBiz()
  const [qs, setQs] = useQS()
  const plantId = qs('plantId'), kw = qs('kw'), flag = qs('flag')
  const st = useLoad(() => biz.get('/safety/chemicals', { plantId, keyword: kw, flag }), [plantId, kw, flag])
  const [chk, setChk] = useState(null)
  const d = st.data
  const exportChemicalsCsv = () => {
    if (!d?.list?.length) return
    exportCsv(
      `危化品重大危险源台账_${today()}.csv`,
      ['名称', '危险类别', '厂站', '库存', '储存上限', '单位', '储量占比(%)', '安全红线状态', '库位', '保管人', '最近盘点', '是否超期'],
      d.list.map(c => [
        csvVal(c.name),
        csvVal(c.hazard),
        csvVal(c.plantName),
        c.stock ?? '--',
        c.maxStock ?? '--',
        csvVal(c.unit),
        c.maxStock > 0 && Number.isFinite(Number(c.ratio)) ? Number(c.ratio).toFixed(1) : '--',
        c.maxStock > 0 ? (c.ratio >= 100 ? '达到红线' : c.ratio > 90 ? '接近红线' : '储量正常') : '上限待确认',
        csvVal(c.location),
        csvVal(c.keeper),
        fmtD(c.checkedAt),
        c.stale ? '是' : '否',
      ])
    )
  }
  return <>
    {d && <div className="biz-stats">
      <Stat k="危化品品种" v={d.stats?.kinds} onClick={() => setQs({ flag: '' })} />
      <Stat k="库存超 90% 预警线" v={d.stats?.high} color={d.stats?.high ? '#dc2626' : '#16a34a'} onClick={() => setQs({ flag: flag === 'high' ? '' : 'high' })} />
      <Stat k="超 30 天未盘点" v={d.stats?.stale} color={d.stats?.stale ? '#d97706' : '#16a34a'} onClick={() => setQs({ flag: flag === 'stale' ? '' : 'stale' })} />
    </div>}
    <div className="biz-alert"><b>安全储量红线对比：</b>逐项核对实存量与储存上限；超过 90% 预警，达到 100% 红线请立即核查并落实处置。{d?.rule}</div>
    <Card flush title="危化品台账" ext={<>
      <PlantSelect value={plantId} onChange={v => setQs({ plantId: v })} />
      <a className="biz-btn biz-soft" href={plantId ? `/wwtp/safety?plantId=${encodeURIComponent(plantId)}` : '/wwtp/safety'}>查看污水厂安全实时态势</a>
      <Select value={flag} onChange={v => setQs({ flag: v })} all="全部" options={[{ v: 'high', n: '库存偏高' }, { v: 'stale', n: '盘点超期' }]} />
      <Search value={kw} onChange={v => setQs({ kw: v })} placeholder="名称/危险类别/库位" />
      <Btn sm icon="file" disabled={!d?.list?.length} onClick={exportChemicalsCsv}>导出 CSV</Btn>
    </>}>
      {!d ? <Loading st={st} /> : <Table rows={d.list} rowClass={c => (c.ratio > 90 || c.stale) && 'biz-row-over'} columns={[
        { k: 'name', t: '名称' }, { k: 'hazard', t: '危险类别', r: c => <Tag c="orange">{c.hazard}</Tag> }, { k: 'plantName', t: '厂站' },
        { k: 'stock', t: '库存', num: true, r: c => `${fmtN(c.stock)} ${c.unit}` },
        { k: 'maxStock', t: '储存上限', num: true, r: c => `${fmtN(c.maxStock)} ${c.unit}` },
        { k: 'ratio', t: '储量 / 安全红线', num: true, r: c => c.maxStock > 0 ? <><Tag c={c.ratio >= 100 ? 'red' : c.ratio > 90 ? 'orange' : 'green'}>{fmtN(c.ratio, 1)}% / 100%</Tag>{c.ratio >= 100 ? '达到红线' : c.ratio > 90 ? '接近红线' : '储量正常'}</> : <Tag c="orange">上限待确认</Tag> },
        { k: 'location', t: '库位' }, { k: 'keeper', t: '保管人' },
        { k: 'checkedAt', t: '最近盘点', r: c => <>{c.stale && <Tag c="orange">超期</Tag>} {fmtD(c.checkedAt)}</> },
        { k: 'op', t: '操作', r: c => can('safety.chemical.edit') && <Btn sm kind="link" onClick={() => setChk(c)}>盘点</Btn> },
      ]} />}
    </Card>
    {chk && <ChemCheck c={chk} onClose={() => setChk(null)} onDone={() => { setChk(null); st.reload() }} />}
  </>
}

function ChemCheck({ c, onClose, onDone }) {
  const [f, setF] = useState({ stock: String(c.stock ?? ''), remark: '' })
  const [run, busy] = useAct()
  const v = Number(f.stock)
  const submit = () => {
    if (f.stock === '' || isNaN(v) || v < 0) return window.alert('实盘库存须为不小于 0 的数字')
    if (c.maxStock && v > c.maxStock && !window.confirm(`实盘 ${v}${c.unit} 超过储存上限 ${c.maxStock}${c.unit}，确定登记？`)) return
    run(() => biz.post(`/safety/chemicals/${c.id}/check`, { stock: v, remark: f.remark.trim() }), '盘点已登记').then(r => r && onDone())
  }
  return <Modal title={`危化品盘点：${c.name}`} width={460} onClose={onClose} footer={<><Btn onClick={onClose}>取消</Btn><Btn kind="pri" disabled={busy} onClick={submit}>登记盘点</Btn></>}>
    <div className="biz-alert">账面库存 {fmtN(c.stock)} {c.unit}，储存上限 {fmtN(c.maxStock)} {c.unit}；上次盘点 {fmtD(c.checkedAt)}</div>
    <div className="biz-form biz-one">
      <Field label={`实盘库存（${c.unit}）`} req><Input type="number" min="0" value={f.stock} onChange={x => setF(y => ({ ...y, stock: x }))} /></Field>
      <Field label="备注"><Input value={f.remark} maxLength={200} onChange={x => setF(y => ({ ...y, remark: x }))} placeholder="差异原因等（选填）" /></Field>
    </div>
  </Modal>
}

// ---------------------------------------------------------------- 应急预案库与演练闭环
const planKinds = ['综合预案', '专项预案', '现场处置方案']
const planLevels = ['Ⅰ级', 'Ⅱ级', 'Ⅲ级', 'Ⅳ级']
const drillKinds = ['桌面推演', '实战演练']
const planStatusTag = (meta) => {
  if (!meta) return <Tag c="green">已生效下发</Tag>
  if (meta.status === 'draft') return <Tag c="orange">草稿</Tag>
  if (meta.status === 'archived') return <Tag c="gray">已归档</Tag>
  return <Tag c="green">已生效下发</Tag>
}

function Plans() {
  const { can } = useBiz()
  const [qs, setQs] = useQS()
  const plantId = qs('plantId'), kind = qs('kind'), id = qs('id')
  const st = useLoad(() => biz.get('/safety/plans', { plantId, kind }), [plantId, kind])
  const extSt = useLoad(() => biz.get('/safety/plans-ext', { plantId }), [plantId])
  const [run, busy] = useAct()
  const [planDlg, setPlanDlg] = useState(null) // { mode: 'create'|'edit'|'revise', plan?, meta? }
  const [drillDlg, setDrillDlg] = useState(null) // { mode: 'create'|'edit', drill?, record?, planId? }
  const [checkinDrill, setCheckinDrill] = useState(null)
  const [evalDrill, setEvalDrill] = useState(null)
  const [drillDetailId, setDrillDetailId] = useState(null)

  const canPlan = can('safety.plan.edit')
  const canDrill = can('safety.drill.edit')
  const d = st.data
  const ext = extSt.data || { planMeta: {}, drillMeta: {} }
  const reload = () => { st.reload(); extSt.reload() }
  const sel = d?.plans?.find(x => String(x.plan.id) === id)

  const publishPlan = (p) => {
    if (!window.confirm(`确认将应急预案「${p.name}」正式生效并下发至厂站执行？`)) return
    run(() => biz.post(`/safety/plans/${p.id}/publish`, {}), '预案已生效下发').then(r => r && reload())
  }
  const deletePlan = (p) => {
    if (!window.confirm(`确认删除应急预案「${p.name}（${p.code}）」？`)) return
    run(() => http.delete(`/biz/safety/plans/${p.id}`), '预案已删除').then(r => { if (r) { setQs({ id: '' }); reload() } })
  }
  const deleteDrill = (dr) => {
    if (!window.confirm(`确认删除演练记录「${dr.name}」？`)) return
    run(() => http.delete(`/biz/safety/drills/${dr.id}`), '演练记录已删除').then(r => { if (r) { setDrillDetailId(null); reload() } })
  }
  const exportPlansCsv = () => {
    if (!d?.plans?.length) return
    exportCsv(
      `应急预案台账_${today()}.csv`,
      ['编号', '预案名称', '类型', '响应级别', '厂站', '责任人', '当前版本', '发布状态', '修订日期', '演练次数', '最近演练'],
      d.plans.map(x => {
        const p = x.plan || {}
        const meta = ext.planMeta?.[p.id]
        const stTxt = !meta ? '已生效下发' : meta.status === 'draft' ? '草稿' : meta.status === 'archived' ? '已归档' : '已生效下发'
        return [
          csvVal(p.code),
          csvVal(p.name),
          csvVal(p.kind),
          csvVal(p.level),
          csvVal(x.plantName),
          csvVal(p.owner),
          csvVal(meta?.version || 'V1.0'),
          stTxt,
          fmtD(p.revisedAt),
          x.drills ?? 0,
          x.lastDrill ? fmtD(x.lastDrill) : '未演练',
        ]
      })
    )
  }
  const exportDrillsCsv = () => {
    if (!d?.drills?.length) return
    exportCsv(
      `培训演练台账_${today()}.csv`,
      ['演练日期', '演练名称', '演练形式', '对应预案', '厂站', '计划参演人数', '已签到人数', '总指挥', '演练地点', '评分', '发现问题', '当前闭环状态'],
      d.drills.map(x => {
        const dr = x.drill || {}
        const dm = ext.drillMeta?.[dr.id]
        return [
          fmtD(dr.date),
          csvVal(dr.name),
          csvVal(dr.kind),
          csvVal(x.planName || '通用演练'),
          csvVal(x.plantName),
          dr.participants ?? '--',
          dm?.signIns?.length ?? 0,
          csvVal(dm?.leader),
          csvVal(dm?.location),
          dr.status === '已完成' && Number.isFinite(Number(dr.score)) ? Number(dr.score).toFixed(1) : '--',
          csvVal(dr.issues),
          csvVal(dr.status),
        ]
      })
    )
  }

  return <>
    {d && <div className="biz-stats">
      <Stat k="预案数" v={d.stats?.plans} />
      <Stat k="近一年完成演练" v={d.stats?.drillDone} unit="次" />
      <Stat k="计划中演练" v={d.stats?.drillPlan} unit="次" />
      <Stat k="演练平均得分" v={fmtN(d.stats?.avgScore, 1)} />
      <Stat k="待修订（超 3 年）" v={d.stats?.reviseDue} color={d.stats?.reviseDue ? '#d97706' : '#16a34a'} />
    </div>}
    <Card flush title="应急预案库" ext={<>
      <PlantSelect value={plantId} onChange={v => setQs({ plantId: v, id: '' })} />
      <Select value={kind} onChange={v => setQs({ kind: v, id: '' })} all="全部类型" options={planKinds} />
      <Btn sm icon="file" disabled={!d?.plans?.length} onClick={exportPlansCsv}>导出 CSV</Btn>
      {canPlan && <Btn kind="pri" onClick={() => setPlanDlg({ mode: 'create', plantId })}>+ 新增预案</Btn>}
    </>}>
      {!d ? <Loading st={st} /> : <Table rows={d.plans.map(x => ({ ...x.plan, plantName: x.plantName, nDrills: x.drills, lastDrill: x.lastDrill, reviseDue: x.reviseDue, meta: ext.planMeta?.[x.plan.id] }))}
        selected={Number(id)} onRow={p => setQs({ id: p.id })} columns={[
          { k: 'code', t: '编号' }, { k: 'name', t: '预案名称' }, { k: 'kind', t: '类型' }, { k: 'level', t: '响应级别' },
          { k: 'plantName', t: '厂站' }, { k: 'owner', t: '责任人' },
          { k: 'version', t: '版本 / 状态', r: p => <span style={{ display: 'inline-flex', gap: 4, alignItems: 'center' }}><Tag c="blue">{p.meta?.version || 'V1.0'}</Tag>{planStatusTag(p.meta)}</span> },
          { k: 'revisedAt', t: '修订日期', r: p => <>{p.reviseDue && <Tag c="orange">待修订</Tag>} {fmtD(p.revisedAt)}</> },
          { k: 'nDrills', t: '演练次数', num: true }, { k: 'lastDrill', t: '最近演练', r: p => p.lastDrill ? fmtD(p.lastDrill) : <span className="biz-muted">未演练</span> },
          { k: 'op', t: '操作', r: p => <span style={{ display: 'flex', gap: 4 }} onClick={e => e.stopPropagation()}>
            <Btn sm kind="link" onClick={() => setQs({ id: p.id })}>详情</Btn>
            {canPlan && <>
              <Btn sm kind="link" onClick={() => setPlanDlg({ mode: 'edit', plan: p, meta: p.meta })}>编辑</Btn>
              <Btn sm kind="link" onClick={() => setPlanDlg({ mode: 'revise', plan: p, meta: p.meta })}>修订</Btn>
              {p.meta?.status === 'draft' && <Btn sm kind="link" disabled={busy} onClick={() => publishPlan(p)}>下发</Btn>}
            </>}
          </span> },
        ]} />}
    </Card>
    {d && <Card flush title="演练计划与记录" ext={<>
      <Btn sm icon="file" disabled={!d?.drills?.length} onClick={exportDrillsCsv}>导出 CSV</Btn>
      {canDrill && <Btn kind="pri" onClick={() => setDrillDlg({ mode: 'create', plantId })}>+ 制定演练计划</Btn>}
    </>}>
      <Table rowKey="k" rows={d.drills.map((x, i) => {
        const dr = x.drill || {}
        const dm = ext.drillMeta?.[dr.id]
        return { ...dr, k: dr.id ?? i, plantName: x.plantName, planName: x.planName, signInCnt: dm?.signIns?.length || 0, dm }
      })} empty="暂无演练记录" onRow={dr => dr.id && setDrillDetailId(dr.id)} columns={[
        { k: 'date', t: '日期', r: x => fmtD(x.date) }, { k: 'name', t: '演练名称' }, { k: 'kind', t: '形式' },
        { k: 'planName', t: '对应预案', r: x => x.planName || <span className="biz-muted">通用演练</span> }, { k: 'plantName', t: '厂站' },
        { k: 'participants', t: '参演 / 签到', num: true, r: x => <>{x.participants || 0} 人{x.signInCnt > 0 && <Tag c="blue" style={{ marginLeft: 4 }}>已签 {x.signInCnt}</Tag>}</> },
        { k: 'score', t: '评分', num: true, r: x => x.status === '已完成' ? <b>{fmtN(x.score, 1)}</b> : '--' },
        { k: 'issues', t: '发现问题', r: x => x.issues || '--' },
        { k: 'status', t: '状态', r: x => <Tag c={x.status === '已完成' ? 'green' : 'blue'}>{x.status}</Tag> },
        { k: 'op', t: '操作', r: x => <span style={{ display: 'flex', gap: 4 }} onClick={e => e.stopPropagation()}>
          <Btn sm kind="link" onClick={() => setDrillDetailId(x.id)}>详情</Btn>
          {canDrill && <>
            <Btn sm kind="link" onClick={() => setCheckinDrill({ drill: x, record: x.dm })}>签到/记录</Btn>
            <Btn sm kind="link" onClick={() => setEvalDrill({ drill: x, record: x.dm })}>{x.status === '已完成' ? '重评' : '评估评分'}</Btn>
          </>}
        </span> },
      ]} />
    </Card>}
    {sel && <PlanDrawer sel={sel} meta={ext.planMeta?.[sel.plan.id]} canPlan={canPlan} canDrill={canDrill} busy={busy}
      onClose={() => setQs({ id: '' })}
      onEdit={() => setPlanDlg({ mode: 'edit', plan: sel.plan, meta: ext.planMeta?.[sel.plan.id] })}
      onRevise={() => setPlanDlg({ mode: 'revise', plan: sel.plan, meta: ext.planMeta?.[sel.plan.id] })}
      onPublish={() => publishPlan(sel.plan)}
      onDelete={() => deletePlan(sel.plan)}
      onPlanDrill={() => setDrillDlg({ mode: 'create', plantId: String(sel.plan.plantId), planId: String(sel.plan.id) })} />}
    {planDlg && <PlanEditModal {...planDlg} onClose={() => setPlanDlg(null)} onDone={() => { setPlanDlg(null); reload() }} />}
    {drillDlg && <DrillEditModal {...drillDlg} plans={d?.plans || []} onClose={() => setDrillDlg(null)} onDone={() => { setDrillDlg(null); reload() }} />}
    {drillDetailId && <DrillDrawer id={drillDetailId} canDrill={canDrill} busy={busy}
      onClose={() => setDrillDetailId(null)}
      onEdit={(dr, rec) => { setDrillDetailId(null); setDrillDlg({ mode: 'edit', drill: dr, record: rec }) }}
      onCheckin={(dr, rec) => { setDrillDetailId(null); setCheckinDrill({ drill: dr, record: rec }) }}
      onEvaluate={(dr, rec) => { setDrillDetailId(null); setEvalDrill({ drill: dr, record: rec }) }}
      onDelete={deleteDrill} />}
    {checkinDrill && <DrillCheckinModal {...checkinDrill} onClose={() => setCheckinDrill(null)} onDone={() => { setCheckinDrill(null); reload() }} />}
    {evalDrill && <DrillEvaluateModal {...evalDrill} onClose={() => setEvalDrill(null)} onDone={() => { setEvalDrill(null); reload() }} />}
  </>
}

function PlanDrawer({ sel, meta, canPlan, canDrill, busy, onClose, onEdit, onRevise, onPublish, onDelete, onPlanDrill }) {
  const revSt = useLoad(() => biz.get(`/safety/plans/${sel.plan.id}/revisions`), [sel.plan.id])
  const revs = revSt.data?.revisions || []
  return <Drawer title={`${sel.plan.name}（${sel.plan.code}）`} width={720} onClose={onClose} footer={<>
    {canPlan && <>
      <Btn kind="danger" disabled={busy} onClick={onDelete}>删除</Btn>
      <Btn onClick={onEdit}>编辑</Btn>
      <Btn kind="pri" onClick={onRevise}>修订版本</Btn>
      {meta?.status === 'draft' && <Btn kind="ok" disabled={busy} onClick={onPublish}>生效下发</Btn>}
    </>}
    {canDrill && <Btn onClick={onPlanDrill}>制定演练计划</Btn>}
  </>}>
    <dl className="biz-desc">
      <div><dt>当前版本</dt><dd><Tag c="blue">{meta?.version || 'V1.0'}</Tag> {planStatusTag(meta)}</dd></div>
      <div><dt>类型 / 级别</dt><dd>{sel.plan.kind} · {sel.plan.level || '--'}</dd></div>
      <div><dt>厂站</dt><dd>{sel.plantName}</dd></div><div><dt>责任人</dt><dd>{sel.plan.owner || '--'}</dd></div>
      <div><dt>修订日期</dt><dd>{fmtD(sel.plan.revisedAt)} {sel.reviseDue && <Tag c="orange">待修订</Tag>}</dd></div>
      <div><dt>演练情况</dt><dd>{sel.drills} 次，最近 {sel.lastDrill ? fmtD(sel.lastDrill) : '未演练'}</dd></div>
      {meta?.publishedBy && <div className="biz-full"><dt>下发记录</dt><dd>{meta.publishedBy} 于 {fmtT(meta.publishedAt)} 生效下发</dd></div>}
      <div className="biz-full"><dt>概述</dt><dd>{sel.plan.summary || '--'}</dd></div>
      <div className="biz-full"><dt>应急资源</dt><dd>{sel.plan.resources || '--'}</dd></div>
    </dl>
    <h4 style={{ margin: '16px 0 8px' }}>处置步骤</h4>
    {sel.steps?.length ? <ol style={{ paddingLeft: 20, lineHeight: 1.9 }}>{sel.steps.map((x, i) => <li key={i}>{x}</li>)}</ol> : <div className="biz-muted">未登记处置步骤</div>}
    <h4 style={{ margin: '18px 0 10px' }}>版本修订历史</h4>
    {revSt.loading ? <Loading st={revSt} /> : !revs.length ? <div className="biz-muted">暂无修订记录</div> :
      <div className="biz-timeline">{revs.map((r, i) => <div className="biz-tl-item" key={r.id || i}>
        <div className="biz-tl-hd">
          <Tag c="blue">{r.version}</Tag> {planStatusTag(r)} · {r.operator || '--'}
          <span>{fmtT(r.createdAt || r.publishedAt)}</span>
        </div>
        <div className="biz-tl-bd">{r.changeLog || '无变更说明'}{r.publishedBy ? `（由 ${r.publishedBy} 下发）` : ''}</div>
      </div>)}</div>}
  </Drawer>
}

function nextVer(cur = 'V1.0') {
  const m = /^v?(\d+)\.(\d+)$/i.exec(String(cur).trim())
  return m ? `V${m[1]}.${Number(m[2]) + 1}` : 'V1.1'
}

function PlanEditModal({ mode, plan, meta, plantId, onClose, onDone }) {
  const plants = usePlants()
  const isCreate = mode === 'create'
  const isRevise = mode === 'revise'
  const [f, setF] = useState({
    plantId: plan?.plantId ? String(plan.plantId) : (plantId || ''),
    code: plan?.code || '',
    name: plan?.name || '',
    kind: plan?.kind || planKinds[1],
    level: plan?.level || 'Ⅲ级',
    owner: plan?.owner || '',
    summary: plan?.summary || '',
    resources: plan?.resources || '',
    steps: (plan?.steps || '').split('；').filter(Boolean).join('\n'),
    version: isRevise ? nextVer(meta?.version || 'V1.0') : (meta?.version || 'V1.0'),
    changeLog: '',
    publish: isCreate ? true : isRevise,
  })
  const [run, busy] = useAct()
  useEffect(() => { if (!f.plantId && plants[0]) setF(x => ({ ...x, plantId: String(plants[0].id) })) }, [plants])
  const b = k => ({ value: f[k], onChange: v => setF(x => ({ ...x, [k]: v })) })
  const submit = () => {
    if (!f.plantId) return window.alert('请选择厂站')
    if (!f.name.trim()) return window.alert('请填写预案名称')
    if (isRevise && !f.changeLog.trim()) return window.alert('请填写本次修订说明')
    const stepList = f.steps.split(/\n|；|;/).map(s => s.trim()).filter(Boolean)
    const body = { ...f, plantId: Number(f.plantId), stepList }
    if (isCreate) {
      run(() => biz.post('/safety/plans', body), f.publish ? '预案已新建并生效下发' : '预案草稿已保存').then(r => r && onDone())
    } else if (isRevise) {
      run(() => biz.post(`/safety/plans/${plan.id}/revise`, body), f.publish ? '预案已修订并生效下发' : '修订草稿已保存').then(r => r && onDone())
    } else {
      run(() => biz.put(`/safety/plans/${plan.id}`, body), '预案已保存').then(r => r && onDone())
    }
  }
  const title = isCreate ? '新增应急预案' : isRevise ? `修订应急预案：${plan.name}` : `编辑应急预案：${plan.name}`
  return <Modal title={title} width={680} onClose={onClose} footer={<><Btn onClick={onClose}>取消</Btn><Btn kind="pri" disabled={busy} onClick={submit}>{isRevise ? '提交修订' : '保存'}</Btn></>}>
    <div className="biz-form">
      <Field label="厂站" req><PlantSelect plants={plants} all={false} value={f.plantId} disabled={!isCreate} onChange={v => setF(x => ({ ...x, plantId: v }))} /></Field>
      <Field label="预案编号" hint="留空自动生成"><Input {...b('code')} disabled={isRevise} /></Field>
      <Field label="预案名称" req full><Input {...b('name')} /></Field>
      <Field label="预案类型"><Select {...b('kind')} options={planKinds} /></Field>
      <Field label="响应级别"><Select {...b('level')} options={planLevels} /></Field>
      <Field label="责任人"><Input {...b('owner')} placeholder="不填默认为当前操作人" /></Field>
      {(isCreate || isRevise) && <Field label="版本号"><Input {...b('version')} placeholder="V1.0" /></Field>}
      <Field label="预案概述" full><Input {...b('summary')} /></Field>
      <Field label="应急资源" full><Input {...b('resources')} placeholder="如：龙吸水泵车、沙袋 200 袋、应急发电车" /></Field>
      <Field label="处置步骤" full hint="每行一步（或用 ； 分隔）"><Area rows={4} {...b('steps')} placeholder="第一步：立即切断危险源&#10;第二步：组织人员疏散与警戒&#10;第三步：启动应急抢险处置" /></Field>
      {isRevise && <Field label="修订说明" req full><Area rows={2} {...b('changeLog')} placeholder="说明本次修订原因与主要变更内容" /></Field>}
      {(isCreate || isRevise) && <Field full><Check checked={f.publish} onChange={v => setF(x => ({ ...x, publish: v }))}>保存后立即生效并下发至厂站</Check></Field>}
    </div>
  </Modal>
}

function DrillEditModal({ mode, drill, record, plantId, planId, plans, onClose, onDone }) {
  const plants = usePlants()
  const isCreate = mode === 'create'
  const [f, setF] = useState({
    plantId: drill?.plantId ? String(drill.plantId) : (plantId || ''),
    planId: drill?.planId ? String(drill.planId) : (planId || ''),
    name: drill?.name || '',
    kind: drill?.kind || drillKinds[1],
    date: drill?.date ? fmtD(drill.date) : today(),
    participants: String(drill?.participants ?? 10),
    leader: record?.leader || '',
    location: record?.location || '',
    processLog: record?.processLog || '',
  })
  const [run, busy] = useAct()
  useEffect(() => { if (!f.plantId && plants[0]) setF(x => ({ ...x, plantId: String(plants[0].id) })) }, [plants])
  const b = k => ({ value: f[k], onChange: v => setF(x => ({ ...x, [k]: v })) })
  const plantPlans = (plans || []).map(x => x.plan).filter(p => !f.plantId || String(p.plantId) === f.plantId)
  const submit = () => {
    if (!f.plantId) return window.alert('请选择厂站')
    if (!f.name.trim()) return window.alert('请填写演练名称')
    if (!/^\d{4}-\d{2}-\d{2}$/.test(f.date)) return window.alert('请选择演练日期')
    const participants = Number(f.participants || 0)
    if (isNaN(participants) || participants < 0) return window.alert('参演人数须为非负整数')
    const body = { ...f, plantId: Number(f.plantId), planId: Number(f.planId || 0), participants }
    run(() => isCreate ? biz.post('/safety/drills', body) : biz.put(`/safety/drills/${drill.id}`, body), isCreate ? '演练计划已制定' : '演练信息已更新').then(r => r && onDone())
  }
  return <Modal title={isCreate ? '制定应急演练计划' : `编辑演练：${drill.name}`} width={640} onClose={onClose} footer={<><Btn onClick={onClose}>取消</Btn><Btn kind="pri" disabled={busy} onClick={submit}>保存</Btn></>}>
    <div className="biz-form">
      <Field label="厂站" req><PlantSelect plants={plants} all={false} value={f.plantId} disabled={!isCreate} onChange={v => setF(x => ({ ...x, plantId: v, planId: '' }))} /></Field>
      <Field label="关联预案"><Select value={f.planId} onChange={v => setF(x => ({ ...x, planId: v }))} all="通用演练（不绑定）" options={plantPlans.map(p => ({ v: String(p.id), n: `${p.code} · ${p.name}` }))} /></Field>
      <Field label="演练名称" req full><Input {...b('name')} placeholder="如：有限空间中毒窒息实战演练" /></Field>
      <Field label="演练形式"><Select {...b('kind')} options={drillKinds} /></Field>
      <Field label="演练日期" req><Input type="date" {...b('date')} /></Field>
      <Field label="计划参演人数"><Input type="number" min="0" {...b('participants')} /></Field>
      <Field label="演练总指挥"><Input {...b('leader')} /></Field>
      <Field label="演练地点" full><Input {...b('location')} placeholder="如：进水泵房 / 污泥脱水车间" /></Field>
      <Field label="演练方案 / 过程备注" full><Area rows={3} {...b('processLog')} /></Field>
    </div>
  </Modal>
}

function DrillDrawer({ id, canDrill, busy, onClose, onEdit, onCheckin, onEvaluate, onDelete }) {
  const st = useLoad(() => biz.get(`/safety/drills/${id}`), [id])
  const d = st.data, dr = d?.drill, rec = d?.record
  const sd = rec?.scoreDetail
  return <Drawer title={dr ? `演练详情：${dr.name}` : '演练详情'} width={720} onClose={onClose} footer={dr && canDrill && <>
    <Btn kind="danger" disabled={busy} onClick={() => onDelete(dr)}>删除</Btn>
    <Btn onClick={() => onEdit(dr, rec)}>编辑计划</Btn>
    <Btn onClick={() => onCheckin(dr, rec)}>参演签到与过程记录</Btn>
    <Btn kind="pri" onClick={() => onEvaluate(dr, rec)}>{dr.status === '已完成' ? '重新评估评分' : '演练评估与评分'}</Btn>
  </>}>
    {!d ? <Loading st={st} /> : <>
      <dl className="biz-desc">
        <div><dt>状态</dt><dd><Tag c={dr.status === '已完成' ? 'green' : 'blue'}>{dr.status}</Tag></dd></div>
        <div><dt>总评分</dt><dd>{dr.status === '已完成' ? <b>{fmtN(dr.score, 1)} 分</b> : '--'}</dd></div>
        <div><dt>厂站</dt><dd>{d.plantName}</dd></div><div><dt>关联预案</dt><dd>{d.planName || '通用演练'}</dd></div>
        <div><dt>形式</dt><dd>{dr.kind}</dd></div><div><dt>演练日期</dt><dd>{fmtD(dr.date)}</dd></div>
        <div><dt>总指挥</dt><dd>{rec?.leader || '--'}</dd></div><div><dt>演练地点</dt><dd>{rec?.location || '--'}</dd></div>
        <div><dt>参演人数</dt><dd>{dr.participants} 人（已签到 {rec?.signIns?.length || 0} 人）</dd></div>
        <div><dt>评估人</dt><dd>{rec?.evaluator ? `${rec.evaluator}（${fmtT(rec.evaluatedAt)}）` : '--'}</dd></div>
        <div className="biz-full"><dt>过程记录</dt><dd style={{ whiteSpace: 'pre-wrap' }}>{rec?.processLog || '--'}</dd></div>
        <div className="biz-full"><dt>发现问题</dt><dd>{dr.issues || '--'}</dd></div>
        <div className="biz-full"><dt>评估总结</dt><dd>{rec?.evalSummary || '--'}</dd></div>
      </dl>
      {sd && <>
        <h4 style={{ margin: '16px 0 8px' }}>分项评分（每项满分 25 分）</h4>
        <div className="biz-stats">
          <Stat k="响应速度" v={sd.responseTime} unit="分" />
          <Stat k="协同联动" v={sd.coordination} unit="分" />
          <Stat k="装备到位" v={sd.equipment} unit="分" />
          <Stat k="现场处置" v={sd.disposal} unit="分" />
        </div>
      </>}
      <h4 style={{ margin: '16px 0 8px' }}>参演人员签到表</h4>
      {!rec?.signIns?.length ? <div className="biz-muted">尚未登记签到人员</div> :
        <Table rowKey="name" rows={rec.signIns} columns={[
          { k: 'name', t: '姓名' }, { k: 'role', t: '演练职责' }, { k: 'team', t: '所属班组/部门' }, { k: 'signedAt', t: '签到时间' },
        ]} />}
    </>}
  </Drawer>
}

function DrillCheckinModal({ drill, record, onClose, onDone }) {
  const [signIns, setSignIns] = useState(() => record?.signIns?.length ? record.signIns : [{ name: '', role: '现场指挥', team: '', signedAt: '' }])
  const [processLog, setProcessLog] = useState(record?.processLog || '')
  const [leader, setLeader] = useState(record?.leader || '')
  const [location, setLocation] = useState(record?.location || '')
  const [run, busy] = useAct()
  const setRow = (i, patch) => setSignIns(l => l.map((x, j) => j === i ? { ...x, ...patch } : x))
  const submit = () => {
    const clean = signIns.filter(s => s.name.trim())
    run(() => biz.post(`/safety/drills/${drill.id}/checkin`, { signIns: clean, processLog, leader, location }), '签到与过程记录已保存').then(r => r && onDone())
  }
  return <Modal title={`签到与过程记录：${drill.name}`} width={760} onClose={onClose} footer={<><Btn onClick={onClose}>取消</Btn><Btn kind="pri" disabled={busy} onClick={submit}>保存签到与记录</Btn></>}>
    <div className="biz-form" style={{ marginBottom: 12 }}>
      <Field label="演练总指挥"><Input value={leader} onChange={setLeader} /></Field>
      <Field label="演练地点"><Input value={location} onChange={setLocation} /></Field>
      <Field label="演练过程记录" full><Area rows={3} value={processLog} onChange={setProcessLog} placeholder="记录演练启动时间、响应节点、处置过程与结束时间" /></Field>
    </div>
    <h4 style={{ margin: '8px 0' }}>参演人员签到名单</h4>
    <Table rowKey="i" rows={signIns.map((x, i) => ({ ...x, i }))} columns={[
      { k: 'name', t: '姓名', r: x => <Input value={x.name} onChange={v => setRow(x.i, { name: v })} placeholder="姓名" /> },
      { k: 'role', t: '演练职责', r: x => <Input value={x.role} onChange={v => setRow(x.i, { role: v })} placeholder="如：抢修员/安全员" /> },
      { k: 'team', t: '班组/部门', r: x => <Input value={x.team} onChange={v => setRow(x.i, { team: v })} placeholder="如：甲班" /> },
      { k: 'op', t: '', r: x => <Btn sm kind="link" onClick={() => setSignIns(l => l.filter((_, j) => j !== x.i))}>移除</Btn> },
    ]} />
    <div style={{ marginTop: 8 }}><Btn sm onClick={() => setSignIns(l => [...l, { name: '', role: '队员', team: '', signedAt: '' }])}>+ 添加签到人员</Btn></div>
  </Modal>
}

function DrillEvaluateModal({ drill, record, onClose, onDone }) {
  const initSd = record?.scoreDetail || { responseTime: 22, coordination: 22, equipment: 22, disposal: 22 }
  const [sd, setSd] = useState(initSd)
  const [issues, setIssues] = useState(drill.issues || '')
  const [evalSummary, setEvalSummary] = useState(record?.evalSummary || '')
  const [processLog, setProcessLog] = useState(record?.processLog || '')
  const [run, busy] = useAct()
  const total = ['responseTime', 'coordination', 'equipment', 'disposal'].reduce((s, k) => s + (Number(sd[k]) || 0), 0)
  const setK = (k, v) => setSd(x => ({ ...x, [k]: Number(v) }))
  const submit = () => {
    for (const k of ['responseTime', 'coordination', 'equipment', 'disposal']) {
      if (isNaN(sd[k]) || sd[k] < 0 || sd[k] > 25) return window.alert('每项分项评分须在 0~25 分之间')
    }
    run(() => biz.post(`/safety/drills/${drill.id}/evaluate`, { score: total, scoreDetail: sd, issues, evalSummary, processLog }), `演练评估完成，总分 ${total} 分`).then(r => r && onDone())
  }
  return <Modal title={`演练评估与评分：${drill.name}`} width={640} onClose={onClose} footer={<>
    <span className="biz-muted" style={{ marginRight: 'auto' }}>综合得分：<b>{fmtN(total, 1)}</b> / 100 分（提交后状态置为已完成）</span>
    <Btn onClick={onClose}>取消</Btn><Btn kind="pri" disabled={busy} onClick={submit}>完成评估</Btn>
  </>}>
    <div className="biz-form">
      <Field label="响应速度（0-25分）"><Input type="number" min="0" max="25" value={sd.responseTime} onChange={v => setK('responseTime', v)} /></Field>
      <Field label="协同联动（0-25分）"><Input type="number" min="0" max="25" value={sd.coordination} onChange={v => setK('coordination', v)} /></Field>
      <Field label="装备到位（0-25分）"><Input type="number" min="0" max="25" value={sd.equipment} onChange={v => setK('equipment', v)} /></Field>
      <Field label="现场处置（0-25分）"><Input type="number" min="0" max="25" value={sd.disposal} onChange={v => setK('disposal', v)} /></Field>
      <Field label="过程记录补充" full><Area rows={2} value={processLog} onChange={setProcessLog} /></Field>
      <Field label="发现问题与薄弱环节" full><Input value={issues} onChange={setIssues} placeholder="如无问题可填“无”" /></Field>
      <Field label="评估结论与改进建议" full><Area rows={3} value={evalSummary} onChange={setEvalSummary} placeholder="总结本次演练成效及后续整改计划" /></Field>
    </div>
  </Modal>
}

// ---------------------------------------------------------------- 堤防险情
const lvColor = { reported: 'red', handling: 'orange', closed: 'green' }
function Levee() {
  const { can } = useBiz()
  const [qs, setQs] = useQS()
  const setQsRef = useRef(setQs)
  setQsRef.current = setQs
  const hazardId = qs('hazardId')
  const status = qs('status') || 'open', leveeId = qs('leveeId')
  const [page, setPage] = useState(1)
  const [targetHazardId, setTargetHazardId] = useState('')
  const [deepLinkNotice, setDeepLinkNotice] = useState(false)
  const userChanged = useRef(false)
  const [adding, setAdding] = useState(false)
  const [csvBusy, setCsvBusy] = useState(false)
  const meta = useLoad(() => biz.get('/safety/levee/meta'), [])
  const st = useLoad(() => biz.get('/safety/levee/hazards', { status: status === 'all' ? '' : status, leveeId, page, size: 10 }), [status, leveeId, page])
  const [run, busy] = useAct()
  const m = meta.data, d = st.data
  const caps = m?.caps || {}
  const canReport = caps.report && can('safety.levee.report'), canHandle = caps.handle && can('safety.levee.handle'), canClose = caps.close && can('safety.levee.close')
  const sn = m?.statusNames || { reported: '已上报', handling: '处置中', closed: '已销号' }
  const pick = p => {
    userChanged.current = true
    setTargetHazardId('')
    setDeepLinkNotice(false)
    setPage(1)
    setQs({ ...p, hazardId: '' })
  }
  const reload = () => { st.reload(); meta.reload() }
  useEffect(() => {
    if (!hazardId) return
    userChanged.current = false
    setDeepLinkNotice(false)
    setTargetHazardId('')
    let alive = true
    t29b5FindLeveeHazard(hazardId, biz.get, () => alive && !userChanged.current)
      .then(found => {
        if (!alive || userChanged.current) return
        if (!found) {
          setQsRef.current({ hazardId: '' })
          setDeepLinkNotice(true)
          return
        }
        setDeepLinkNotice(false)
        setTargetHazardId(String(found.hazard.id))
        setQsRef.current({ status: 'all', leveeId: String(found.hazard.leveeId), hazardId: '' })
        setPage(Math.floor(found.index / 10) + 1)
      })
      .catch(() => {
        if (alive && !userChanged.current) {
          setQsRef.current({ hazardId: '' })
          setDeepLinkNotice(true)
        }
      })
    return () => { alive = false }
  }, [hazardId])
  useEffect(() => {
    if (!targetHazardId || !(d?.list || []).some(x => String(x.id) === targetHazardId)) return
    const timer = setTimeout(() => {
      document.querySelector('.t29b5-hazard-target')?.scrollIntoView?.({ behavior: 'smooth', block: 'center' })
    }, 0)
    return () => clearTimeout(timer)
  }, [targetHazardId, d?.list])
  const flow = async (x, to) => {
    const n = to === 'handle' ? '开始处置' : '险情销号'
    const remark = await askText(`${n}：${x.leveeName} ${x.location}`, { placeholder: to === 'handle' ? '处置措施（选填）' : '销号说明（选填）', okText: n })
    if (remark == null) return
    run(() => biz.post(`/safety/levee/hazards/${x.id}/${to}`, { remark }), to === 'handle' ? '已转入处置' : '已销号').then(r => r && reload())
  }
  const exportLeveeCsv = async () => {
    if (!d?.list?.length || csvBusy) return
    setCsvBusy(true)
    try {
      const rows = await fetchAllPages('/safety/levee/hazards', { status: status === 'all' ? '' : status, leveeId }, d)
      exportCsv(
        `堤防险情台账_${today()}.csv`,
        ['编号', '堤段', '桩号', '险情类型', '等级', '上报人', '上报时间', '当前闭环状态', '情况说明'],
        rows.map(x => [
          csvVal(x.code),
          csvVal(x.leveeName),
          csvVal(x.location),
          csvVal(x.kind),
          csvVal(x.grade),
          csvVal(x.reporter),
          fmtT(x.createdAt),
          csvVal(sn[x.status] || x.status),
          csvVal(x.remark),
        ])
      )
    } catch (e) {
      toast.err(e?.message || '导出堤防险情台账失败')
    } finally {
      setCsvBusy(false)
    }
  }
  return <>
    {deepLinkNotice && <div role="status" className="biz-alert biz-warn">{T29B5_NOT_FOUND}</div>}
    {m && <div className="biz-stats">
      {['reported', 'handling', 'closed'].map(k => <Stat key={k} k={sn[k]} v={m.byStatus?.[k] || 0} color={k === 'reported' && m.byStatus?.[k] ? '#dc2626' : undefined}
        onClick={() => pick({ status: status === k ? 'open' : k })} />)}
      <Stat k="堤段" v={m.levees?.length} unit="段" />
      <Stat k="当前视角" v={m.level} />
    </div>}
    {m?.rule && <div className="biz-alert">{m.rule}</div>}
    <div className="biz-grid2" style={{ gridTemplateColumns: '3fr 2fr' }}>
      <Card flush title="险情台账" ext={<>
        <Select value={status} onChange={v => pick({ status: v })} options={[{ v: 'open', n: '未销号' }, { v: 'reported', n: sn.reported }, { v: 'handling', n: sn.handling }, { v: 'closed', n: sn.closed }, { v: 'all', n: '全部' }]} />
        <Select value={leveeId} onChange={v => pick({ leveeId: v })} all="全部堤段" options={(m?.levees || []).map(l => ({ v: String(l.id), n: l.name }))} />
        <a className="biz-btn biz-soft" href="/hydro/levee">查看水利堤防实时态势</a>
        <Btn sm icon="file" loading={csvBusy} disabled={!d?.list?.length} onClick={exportLeveeCsv}>导出 CSV</Btn>
        {canReport && <Btn kind="pri" onClick={() => setAdding(true)}>+ 上报险情</Btn>}
      </>}>
        {!d ? <Loading st={st} /> : <>
          <Table maxH="48vh" rows={d.list} selected={targetHazardId ? Number(targetHazardId) : undefined} onRow={x => {
            userChanged.current = true
            setQs({ hazardId: '' })
            setTargetHazardId(String(x.id))
          }} rowClass={x => [
            x.grade === '重大' && x.status !== 'closed' && 'biz-row-over',
            String(x.id) === targetHazardId && 't29b5-hazard-target',
          ].filter(Boolean).join(' ')} columns={[
            { k: 'code', t: '编号' }, { k: 'leveeName', t: '堤段' }, { k: 'location', t: '桩号' },
            { k: 'kind', t: '险情类型' }, { k: 'grade', t: '等级', r: x => <Tag c={levelColor[x.grade] || 'gray'}>{x.grade}</Tag> },
            { k: 'reporter', t: '上报人' }, { k: 'createdAt', t: '上报时间', r: x => fmtT(x.createdAt) },
            { k: 'status', t: '状态', r: x => <Tag c={lvColor[x.status] || 'gray'}>{sn[x.status] || x.status}</Tag> },
            { k: 'remark', t: '情况说明', r: x => <span style={{ whiteSpace: 'pre-wrap' }}>{x.remark}</span> },
            { k: 'op', t: '操作', r: x => x.status === 'reported' && canHandle ? <Btn sm kind="link" disabled={busy} onClick={() => flow(x, 'handle')}>处置</Btn>
              : x.status === 'handling' && canClose ? <Btn sm kind="link" disabled={busy} onClick={() => flow(x, 'close')}>销号</Btn> : null },
          ]} />
          <Pager page={page} size={10} total={d.total} onChange={next => {
            userChanged.current = true
            setQs({ hazardId: '' })
            setTargetHazardId('')
            setPage(next)
          }} />
        </>}
      </Card>
      <Card flush title="堤段">
        {!m ? <Loading st={meta} /> : <Table rows={m.levees} selected={Number(leveeId)} onRow={l => pick({ leveeId: String(l.id) === leveeId ? '' : l.id })} columns={[
          { k: 'code', t: '编号' }, { k: 'name', t: '堤段' }, { k: 'river', t: '河流' },
          { k: 'riskPoints', t: '险工险段', num: true }, { k: 'lastPatrol', t: '最近巡查', r: l => l.lastPatrol || '--' },
        ]} />}
      </Card>
    </div>
    {adding && m && <LeveeReport meta={m} leveeId={leveeId} onClose={() => setAdding(false)} onDone={() => { setAdding(false); reload() }} />}
  </>
}

function LeveeReport({ meta, leveeId, onClose, onDone }) {
  const [f, setF] = useState({ leveeId: leveeId || (meta.levees?.[0] ? String(meta.levees[0].id) : ''), kind: meta.kinds?.[0] || '', grade: meta.grades?.[0] || '一般', location: '', remark: '' })
  const [run, busy] = useAct()
  const b = k => ({ value: f[k], onChange: v => setF(x => ({ ...x, [k]: v })) })
  const submit = () => {
    if (!f.leveeId) return window.alert('请选择堤段')
    run(() => biz.post('/safety/levee/hazards', { ...f, leveeId: Number(f.leveeId), location: f.location.trim(), remark: f.remark.trim() }), '险情已上报').then(r => r && onDone())
  }
  return <Modal title="上报堤防险情" width={560} onClose={onClose} footer={<><Btn onClick={onClose}>取消</Btn><Btn kind="pri" disabled={busy} onClick={submit}>上报</Btn></>}>
    <div className="biz-form">
      <Field label="堤段" req><Select {...b('leveeId')} options={(meta.levees || []).map(l => ({ v: String(l.id), n: `${l.name}（${l.river}）` }))} /></Field>
      <Field label="险情类型" req><Select {...b('kind')} options={meta.kinds || []} /></Field>
      <Field label="等级"><Select {...b('grade')} options={meta.grades || []} /></Field>
      <Field label="桩号" hint="如 K3+250，留空记为待定位"><Input {...b('location')} maxLength={32} /></Field>
      <Field label="情况说明" full><Area {...b('remark')} maxLength={200} placeholder="险情范围、发展趋势、已采取措施（留空记为巡堤查险发现）" /></Field>
    </div>
  </Modal>
}
