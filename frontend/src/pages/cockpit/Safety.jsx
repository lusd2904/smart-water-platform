import React, { useMemo, useState } from 'react'
import { useLocation, useNavigate } from 'react-router-dom'
import { useApi } from '../../api'
import { useApp } from '../../ctx'
import { fmt, DataTable, Drawer } from '../../components/ui'
import { Icon, HudKpis, HudKpi, HudPanel, HudChart, HudSeg, HudBar, HudTag, HudAiCard, HudDeepLink, levelTag, deepLink } from '../../components/hud'
import { ck } from './api'
import { Load, CtxBar, dstr, mdhm } from './widgets'
import { HZ_LEVEL_C, HZ_STATUS_C, GAS_OK, todayStr } from './common'
import PlantMap from './PlantMap'
import SafetyRiskMatrix from './subpro/SafetyRiskMatrix'
import './cockpit.css'

// 安全监管（E 范式，详细设计 2.6）：隐患排查闭环 + 有限空间/危险作业票 + 危化品台账 + 有毒气体监测 + 视频 AI 事件
// 数据：/cockpit/safety（表 safety_hazards / safety_permits / safety_chemicals；alarms 中 category=安全 或 source=video；monitor_points kind=gas）
// 驾驶舱只读：隐患流转/验收、作业票审批、危化品盘点一律深链到业务系统 › 安全应急办理（带 id / plantId / from）
const HZ_FLOW = ['待整改', '整改中', '待验收', '已闭环']
const PERMIT_C = { 待审批: 'yellow', 作业中: 'blue', 已完成: 'green', 已作废: 'gray' }
const ALM_ST = { open: ['red', '未处理'], ack: ['yellow', '已确认'], processing: ['blue', '处理中'], closed: ['gray', '已关闭'] }
const almTag = s => { const x = ALM_ST[s] || ['gray', s]; return <HudTag c={x[0]}>{x[1]}</HudTag> }
const gasOk = p => p.kind !== '有限空间' || ([p.gasO2, p.gasH2S, p.gasCH4].every(v => Number.isFinite(Number(v)) && v !== null && v !== '') && p.gasO2 >= GAS_OK.o2[0] && p.gasO2 <= GAS_OK.o2[1] && p.gasH2S < GAS_OK.h2s && p.gasCH4 < GAS_OK.ch4)
const LV_ORD = { 重大: 3, 较大: 2, 一般: 1 }
const isCriticalHazard = h => Boolean(h?.overdue) || (LV_ORD[h?.level] || 0) >= 2 || ['一级', '二级', '红色', '橙色'].includes(h?.level)
const overdueDays = h => {
  const due = Date.parse(h?.deadline)
  const isOver = Boolean(h?.overdue) || (h?.status !== '已闭环' && Number.isFinite(due) && due < Date.now())
  if (!isOver || !Number.isFinite(due)) return 0
  return Math.max(1, Math.ceil((Date.now() - due) / 86400000))
}

function downloadCsv(filename, headers, bodyRows) {
  const esc = v => {
    const s = v == null ? '' : String(v)
    return /[",\r\n]/.test(s) ? `"${s.replace(/"/g, '""')}"` : s
  }
  const lines = [headers.map(esc).join(','), ...bodyRows.map(r => r.map(esc).join(','))]
  const url = URL.createObjectURL(new Blob(['\uFEFF' + lines.join('\r\n')], { type: 'text/csv;charset=utf-8' }))
  const a = document.createElement('a')
  a.href = url
  a.download = filename
  document.body.appendChild(a)
  a.click()
  a.remove()
  setTimeout(() => URL.revokeObjectURL(url), 1000)
}

export default function Safety() {
  const { ver } = useApp()
  const go = useNavigate(), { pathname } = useLocation()
  const st = useApi(() => ck.safety(), [ver]), d = st.data
  const mapSt = useApi(() => ck.safetyMap(), [ver]), sm = mapSt.data
  const [pane, setPane] = useState('risk')
  const [hs, setHs] = useState('open')
  const [onlyCritical, setOnlyCritical] = useState(false)
  const [chartBy, setChartBy] = useState('cat')
  const [cur, setCur] = useState(null)

  const hz = d?.hazards || [], pm = d?.permits || [], ch = d?.chemicals || [], gas = d?.gas || []
  const video = (d?.alarms || []).filter(a => a.source === 'video')
  const now = Date.now()
  const k = useMemo(() => {
    const open = hz.filter(h => h.status !== '已闭环'), overdue = hz.filter(h => h.overdue), major = open.filter(h => h.level === '重大')
    const active = pm.filter(p => p.status === '作业中'), conf7 = pm.filter(p => p.kind === '有限空间' && now - new Date(p.startAt) < 7 * 864e5)
    const highStock = ch.filter(c => c.stock / c.maxStock > 0.9), stale = ch.filter(c => now - new Date(c.checkedAt) > 30 * 864e5)
    const gasOver = gas.filter(g => g.peak24 >= 1), gasWarn = gas.filter(g => g.peak24 >= 0.8 && g.peak24 < 1)
    return { open, overdue, major, active, conf7, highStock, stale, gasOver, gasWarn, closeRate: hz.length ? (hz.length - open.length) / hz.length * 100 : null }
  }, [d])

  const criticalCount = useMemo(() => hz.filter(isCriticalHazard).length, [hz])
  const baseHz = useMemo(() => onlyCritical ? hz.filter(isCriticalHazard) : hz, [hz, onlyCritical])
  const matrixData = useMemo(() => d ? (onlyCritical ? { ...d, hazards: baseHz } : d) : d, [d, onlyCritical, baseHz])
  const hzRows = useMemo(() => baseHz.filter(h => hs === 'all' ? true : hs === 'open' ? h.status !== '已闭环' : hs === 'overdue' ? h.overdue : h.status === '已闭环')
    .sort((a, b) => (b.overdue - a.overdue) || ((LV_ORD[b.level] || 0) - (LV_ORD[a.level] || 0)) || new Date(a.deadline) - new Date(b.deadline)), [baseHz, hs])

  const catOpt = useMemo(() => {
    const cats = [...new Set(baseHz.map(h => h.category))]
    return {
      grid: { left: 64, right: 14, top: 26, bottom: 8 }, legend: { top: 0, right: 6, textStyle: { color: '#9cc9f0', fontSize: 11 }, itemWidth: 10, itemHeight: 6 },
      tooltip: { trigger: 'axis', axisPointer: { type: 'shadow' } }, xAxis: { type: 'value', show: false, minInterval: 1 },
      yAxis: { type: 'category', inverse: true, data: cats, axisTick: { show: false }, axisLabel: { color: '#cfe8ff', fontSize: 11, interval: 0 } },
      series: [['重大', '#ff4d4f'], ['较大', '#ff8a3d'], ['一般', '#ffc53d']].map(([lv, c]) => ({ name: lv, type: 'bar', stack: 'a', barWidth: 10, itemStyle: { color: c },
        data: cats.map(x => baseHz.filter(h => h.category === x && h.level === lv).length) })),
    }
  }, [baseHz])
  const plantOpt = useMemo(() => {
    const m = {}; baseHz.forEach(h => { const x = m[h.plantName] = m[h.plantName] || { n: 0, c: 0, o: 0 }; x.n++; if (h.status === '已闭环') x.c++; if (h.overdue) x.o++ })
    const ps = Object.keys(m)
    return {
      grid: { left: 36, right: 36, top: 28, bottom: 22 }, legend: { top: 0, right: 6, textStyle: { color: '#9cc9f0', fontSize: 11 }, itemWidth: 10, itemHeight: 6 },
      tooltip: { trigger: 'axis' }, xAxis: { type: 'category', data: ps, axisLabel: { fontSize: 11, interval: 0 } },
      yAxis: [{ type: 'value', minInterval: 1 }, { type: 'value', max: 100, splitLine: { show: false }, axisLabel: { formatter: '{value}%' } }],
      series: [
        { name: '未闭环', type: 'bar', stack: 's', barWidth: 14, itemStyle: { color: '#ff8a3d' }, data: ps.map(p => m[p].n - m[p].c) },
        { name: '已闭环', type: 'bar', stack: 's', itemStyle: { color: '#2fb4ff' }, data: ps.map(p => m[p].c) },
        { name: '闭环率', type: 'line', yAxisIndex: 1, symbolSize: 6, lineStyle: { color: '#2ee6a6' }, itemStyle: { color: '#2ee6a6' }, data: ps.map(p => +(m[p].c / m[p].n * 100).toFixed(1)) },
      ],
    }
  }, [d])

  const hzCols = [
    { k: 'level', t: '等级', w: 54, r: h => <HudTag c={HZ_LEVEL_C[h.level]}>{h.level}</HudTag> },
    { k: 'category', t: '类别', w: 72 },
    { k: 'title', t: '隐患描述', r: h => <span title={h.title}>{h.title}</span> },
    { k: 'plantName', t: '厂站', w: 70 },
    { k: 'location', t: '位置', w: 110 },
    { k: 'finder', t: '发现人', w: 70 },
    { k: 'deadline', t: '整改期限', w: 92, r: h => <span className="ck-num" style={{ color: h.overdue ? 'var(--hud-danger)' : undefined }}>{dstr(h.deadline)}{h.overdue ? ' 逾期' : ''}</span> },
    { k: 'status', t: '状态', w: 70, r: h => <HudTag c={HZ_STATUS_C[h.status]}>{h.status}</HudTag> },
  ]
  const pmCols = [
    { k: 'code', t: '作业票号', w: 100, r: p => <span className="ck-num">{p.code}</span> },
    { k: 'kind', t: '类型', w: 76, r: p => <HudTag c={p.kind === '有限空间' ? 'orange' : 'blue'}>{p.kind}</HudTag> },
    { k: 'plantName', t: '厂站', w: 64 },
    { k: 'location', t: '作业位置' },
    { k: 'leader', t: '负责/监护', w: 96, r: p => `${p.leader}/${p.guardian}` },
    { k: 'gas', t: 'O₂ / H₂S / CH₄', w: 130, r: p => p.kind !== '有限空间' ? <span style={{ color: 'var(--hud-t3)' }}>—</span> :
      <span className="ck-num" style={{ color: gasOk(p) ? 'var(--hud-ok)' : 'var(--hud-danger)' }}>{p.gasO2}% / {p.gasH2S} / {p.gasCH4}</span> },
    { k: 'startAt', t: '作业时段', w: 118, r: p => <span className="ck-num">{mdhm(p.startAt).slice(0, 8)}–{mdhm(p.endAt).slice(6, 8)}时</span> },
    { k: 'status', t: '状态', w: 64, r: p => <HudTag c={PERMIT_C[p.status]}>{p.status}</HudTag> },
  ]
  const chCols = [
    { k: 'name', t: '品名' }, { k: 'plantName', t: '厂站', w: 64 },
    { k: 'hazard', t: '危险类别', w: 96 },
    { k: 'stock', t: '库存/上限', w: 160, r: c => { const r = c.stock / c.maxStock * 100
      return <div style={{ display: 'flex', alignItems: 'center', gap: 8 }}><div className="ck-pbar"><i style={{ width: Math.min(100, r) + '%', background: r > 90 ? 'var(--hud-danger)' : r > 75 ? 'var(--hud-warn)' : 'var(--hud-ok)' }} /></div>
        <span className="ck-num" style={{ whiteSpace: 'nowrap' }}>{fmt(c.stock, 1)}/{c.maxStock}{c.unit}</span></div> } },
    { k: 'keeper', t: '保管人', w: 70 },
    { k: 'checkedAt', t: '最近盘点', w: 92, r: c => <span className="ck-num" style={{ color: now - new Date(c.checkedAt) > 30 * 864e5 ? 'var(--hud-warn)' : undefined }}>{dstr(c.checkedAt)}</span> },
  ]
  const chRows = useMemo(() => [...ch].sort((a, b) => b.stock / b.maxStock - a.stock / a.maxStock), [d])
  const ok = st.error ? null : d
  const colBody = { display: 'flex', flexDirection: 'column', overflow: 'hidden' }
  const chartBody = { ...colBody, padding: '6px 10px' }
  const cnt = x => ok ? x : null

  const hzColor = s => s === '报警' ? '#ff4d4f' : s === '预警' ? '#ffb547' : '#3ff2ff'
  const mapItems = (sm?.hazards || []).filter(h => h.lng && h.lat).map(h => ({
    id: h.id, name: h.name, lat: h.lat, lng: h.lng,
    size: h.status === '报警' ? 1 : h.status === '预警' ? 0.65 : 0.35,
    color: hzColor(h.status),
    label: `${h.plantName} · ${h.name}`,
    popup: `<b>${h.name}</b><br/>${h.plantName} · ${h.kind} · ${h.level}<br/>${h.location || ''} · ${h.status}<br/><span>演示口径，非考核。整改在业务系统。</span>`,
  }))
  const kindN = { biogas: '沼气', chemical: '危化品', confined: '有限空间' }
  const exportSafetyCsv = () => {
    const list = pane === 'ledger'
      ? hzRows
      : [...baseHz].sort((a, b) => (b.overdue - a.overdue) || ((LV_ORD[b.level] || 0) - (LV_ORD[a.level] || 0)) || new Date(a.deadline) - new Date(b.deadline))
    if (!list.length) return
    downloadCsv(
      `安全监管台账_${todayStr()}.csv`,
      ['隐患编号', '隐患名称', '所属厂站', '隐患类别', '点位', '等级', '整改期限', '逾期天数', '处置状态', '发现人', '整改责任人', '整改措施'],
      list.map(h => [
        h.code || h.id || '',
        h.title || h.description || '',
        h.plantName || '',
        h.category || '',
        h.location || '',
        h.level || '',
        dstr(h.deadline),
        overdueDays(h),
        h.status || '',
        h.finder || '',
        h.owner || '',
        h.measure || '',
      ])
    )
  }

  return <div className="ck-e">
    <CtxBar icon={<Icon n="shield" s={15} />} title="安全监管" note="隐患近 60 天排查 · 气体为近 24h 峰值/限值 · 整改流转、作业票审批、危化品盘点在业务系统办理">
      <HudSeg items={[{ k: 'risk', t: '四色风险矩阵' }, { k: 'ledger', t: '台账' }, { k: 'map', t: '重大危险源' }]} value={pane} onChange={setPane} />
      <button
        type="button"
        className={'hud-pill' + (onlyCritical ? ' active' : '')}
        aria-pressed={onlyCritical}
        onClick={() => setOnlyCritical(v => !v)}
        style={{
          height: 28,
          padding: '0 12px',
          borderRadius: 999,
          fontSize: 12,
          ...(onlyCritical ? { borderColor: 'rgba(248, 113, 113, 0.72)', background: 'rgba(248, 113, 113, 0.2)', color: '#fecaca' } : null),
        }}
      >
        <Icon n="alert" s={13} />仅看逾期/高等级隐患 ({criticalCount})
      </button>
      <button type="button" className="hud-btn sm ghost" onClick={exportSafetyCsv} disabled={!hz.length}>
        <Icon n="file" s={13} />导出安全台账 CSV
      </button>
    </CtxBar>
    <HudKpis>
      <HudKpi k="未闭环隐患" icon="clipboard" v={cnt(k.open.length)} n={0} unit="项" glow={k.major.length ? 'warn' : null}
        sub={ok ? `共 ${hz.length} 项 · 其中重大 ${k.major.length} 项` : ''} />
      <HudKpi k="逾期未整改" icon="clock" v={cnt(k.overdue.length)} n={0} unit="项" glow={k.overdue.length ? 'danger' : null}
        color={k.overdue.length ? 'var(--hud-danger)' : undefined} sub="超过整改期限" />
      <HudKpi kind="gauge" k="隐患闭环率" icon="checkSq" v={ok ? k.closeRate : null} n={1} unit="%" pct={k.closeRate || 0}
        sub={ok ? `已闭环 ${hz.length - k.open.length} / ${hz.length} 项` : ''} />
      <HudKpi kind="dual" k="作业票 / 危化品" icon="file"
        sv={[{ k: '作业中作业票', v: cnt(k.active.length), unit: '张', n: 0 },
          { k: '危化品近上限', v: cnt(k.highStock.length), unit: '项', n: 0, color: k.highStock.length ? 'var(--hud-warn)' : undefined }]} />
      <HudKpi kind="dual" k="气体超限 / 视频 AI" icon="wind" glow={k.gasOver.length ? 'danger' : null}
        sv={[{ k: '有毒气体超限', v: cnt(k.gasOver.length), unit: '点', n: 0, color: k.gasOver.length ? 'var(--hud-danger)' : 'var(--hud-ok)' },
          { k: '视频AI事件', v: cnt(video.length), unit: '起', n: 0, color: 'var(--hud-ai)' }]} />
    </HudKpis>

    {pane === 'risk' && <SafetyRiskMatrix st={st} data={matrixData} />}
    {pane === 'map' && <div className="ck-row" style={{ flex: 1, gridTemplateColumns: 'minmax(0,1.4fr) minmax(0,1fr)' }}>
      <HudPanel title="重大危险源一张图" icon="pin" bodyStyle={{ padding: 0, minHeight: 0, display: 'flex', flexDirection: 'column' }}>
        <div className="ck-note" style={{ flex: 'none', margin: '8px 12px 0' }}>演示口径，非考核。点位来自重大危险源台账，已按当前组织厂站过滤。气体峰值 = 近 24h 峰值 / 限值。本页只看态势。</div>
        <div style={{ flex: 1, minHeight: 280 }}><PlantMap items={mapItems} showStorm={false} /></div>
      </HudPanel>
      <HudPanel title="危险源与气体" icon="wind" bodyStyle={colBody}>
        <HudKpis>
          <HudKpi k="重大危险源" v={sm?.summary?.hazardTotal} n={0} unit="处" />
          <HudKpi k="气体报警" v={sm?.summary?.gasAlarmCount} n={0} unit="点" glow={sm?.summary?.gasAlarmCount ? 'danger' : null} />
          <HudKpi k="气体预警" v={sm?.summary?.gasWarnCount} n={0} unit="点" />
          <HudKpi k="作业中票" v={sm?.summary?.activePermitCount} n={0} unit="张" />
          <HudKpi k="逾期隐患" v={sm?.summary?.overdueHazardCount} n={0} unit="项" />
        </HudKpis>
        <div className="ck-note">{Object.entries(sm?.summary?.byKind || {}).map(([k, n]) => `${kindN[k] || k} ${n}`).join(' · ')}</div>
        <div className="ck-scroll"><DataTable rows={sm?.hazards || []} rowKey="id" columns={[
          { k: 'plantName', t: '厂站', w: 70 },
          { k: 'name', t: '危险源' },
          { k: 'kind', t: '类别', w: 64 },
          { k: 'status', t: '状态', w: 56, r: h => <HudTag c={h.status === '报警' ? 'red' : h.status === '预警' ? 'orange' : 'green'}>{h.status}</HudTag> },
          { k: 'substance', t: '物质' },
        ]} /></div>
        <div className="ck-sub">气体监测点</div>
        <div className="ck-scroll"><DataTable rows={sm?.gasPoints || []} rowKey="id" columns={[
          { k: 'plantName', t: '厂站', w: 70 },
          { k: 'name', t: '点位' },
          { k: 'peak24', t: '峰值/限值', w: 80, r: g => <span className="ck-num">{fmt(g.peak24, 2)}</span> },
          { k: 'status', t: '状态', w: 56 },
        ]} /></div>
      </HudPanel>
    </div>}
    {pane === 'ledger' && <><div className="ck-row" style={{ flex: 1.1, gridTemplateColumns: 'minmax(0,1fr) 400px 470px' }}>
      <HudPanel title="隐患排查闭环" icon="clipboard" bodyStyle={colBody}
        ext={<><HudSeg items={[{ k: 'open', t: '未闭环' }, { k: 'overdue', t: '逾期' }, { k: 'closed', t: '已闭环' }, { k: 'all', t: '全部' }]} value={hs} onChange={setHs} />
          <HudDeepLink inline to="/biz/safety/hazards" params={{ src: 'group' }}>去业务系统办理</HudDeepLink></>}>
        <Load st={st} data={d && hzRows} empty="当前筛选下无隐患"><div className="ck-scroll"><DataTable columns={hzCols} rows={hzRows} onRow={setCur} /></div></Load>
      </HudPanel>
      <HudPanel title={chartBy === 'cat' ? '隐患类别 × 等级' : '各厂隐患闭环情况'} icon="chart" bodyStyle={chartBody}
        ext={<HudSeg items={[{ k: 'cat', t: '类别' }, { k: 'plant', t: '各厂' }]} value={chartBy} onChange={setChartBy} />}>
        <Load st={st} data={d && hz} empty="暂无隐患"><HudChart key={chartBy} option={chartBy === 'cat' ? catOpt : plantOpt} /></Load>
      </HudPanel>
      <HudPanel title="视频 AI 识别事件" icon="video" ai bodyStyle={colBody} ext={<span>点击去「我的工作」处置</span>}>
        <Load st={st} data={d && video} empty="暂无视频 AI 识别事件">
          <div className="ck-scroll"><div className="ck-vgrid">{video.map(a => <div key={a.id} className="ck-vcard" title={a.content}
            onClick={() => go(deepLink('/biz/work/alarms', { status: 'all', id: a.id, plantId: a.plantId }, pathname))}>
            <div className="shot"><Icon n="camera" s={30} /><span>视频截图占位</span><em className="rec">REC</em><em className="ts">{mdhm(a.createdAt)}</em></div>
            <div className="t">{a.title}</div>
            <div className="m"><span>{a.plantName}</span>{levelTag(a.level)}{almTag(a.status)}</div>
          </div>)}</div></div>
        </Load>
      </HudPanel>
    </div>
    <div className="ck-row" style={{ flex: 1, gridTemplateColumns: 'minmax(0,1fr) 600px 400px' }}>
      <HudPanel title="有限空间 / 危险作业票" icon="file" bodyStyle={colBody}
        ext={<><span>作业中 {cnt(k.active.length) ?? '--'} · 近7天有限空间 {cnt(k.conf7.length) ?? '--'}</span>
          <HudDeepLink inline to="/biz/safety/permits" params={{ src: 'group' }}>审批办理</HudDeepLink></>}>
        <div className="ck-note" style={{ flex: 'none', marginBottom: 4 }}>有限空间需 O₂ {GAS_OK.o2[0]}–{GAS_OK.o2[1]}%、H₂S &lt; {GAS_OK.h2s}ppm、CH₄ &lt; {GAS_OK.ch4}%LEL</div>
        <Load st={st} data={d && pm} empty="暂无作业票"><div className="ck-scroll"><DataTable columns={pmCols} rows={pm} /></div></Load>
      </HudPanel>
      <HudPanel title="危化品台账" icon="flask" bodyStyle={colBody}
        ext={<><span>近上限 {cnt(k.highStock.length) ?? '--'} · 超期未盘点 {cnt(k.stale.length) ?? '--'}</span>
          <HudDeepLink inline to="/biz/safety/chemicals" params={{ src: 'group' }}>盘点办理</HudDeepLink></>}>
        <Load st={st} data={d && ch} empty="暂无危化品"><div className="ck-scroll"><DataTable columns={chCols} rows={chRows} /></div></Load>
      </HudPanel>
      <HudPanel title="有毒气体监测（近24h 峰值/限值）" icon="wind" bodyStyle={colBody}
        ext={<span>预警 {cnt(k.gasWarn.length) ?? '--'} · 共 {cnt(gas.length) ?? '--'} 点</span>}>
        <Load st={st} data={d && gas} empty="暂无气体监测点">
          <div className="ck-scroll ck-gas"><div className="hud-bars">
            {[...gas].sort((a, b) => b.peak24 - a.peak24).slice(0, 30).map(g => <HudBar key={g.id} name={g.name} v={+(g.peak24 * 100).toFixed(0)} limit={100} unit="%" n={0} />)}
          </div></div>
        </Load>
      </HudPanel>
    </div></>}

    {cur && <Drawer title={cur.title} onClose={() => setCur(null)} width={500}>
      <div className="ck-f"><span>隐患编号</span><b>{cur.code}</b></div>
      <div className="ck-f"><span>厂站 / 位置</span><b>{cur.plantName} · {cur.location}</b></div>
      <div className="ck-f"><span>类别 / 等级</span><b>{cur.category} <HudTag c={HZ_LEVEL_C[cur.level]}>{cur.level}</HudTag></b></div>
      <div className="ck-f"><span>发现人 / 整改责任人</span><b>{cur.finder} / {cur.owner}</b></div>
      <div className="ck-f"><span>发现时间</span><b>{mdhm(cur.foundAt)}</b></div>
      <div className="ck-f"><span>整改期限</span><b style={{ color: cur.overdue ? 'var(--hud-danger)' : undefined }}>{dstr(cur.deadline)}{cur.overdue ? '（已逾期）' : ''}</b></div>
      <div className="ck-f"><span>整改措施</span><b>{cur.measure}</b></div>
      {cur.closedAt && <div className="ck-f"><span>闭环时间</span><b>{mdhm(cur.closedAt)}</b></div>}
      <div className="ck-sub" style={{ marginTop: 14 }}>闭环流程</div>
      <div className="ck-flow">{HZ_FLOW.map((s, i) => <React.Fragment key={s}>{i > 0 && <i />}<span className={HZ_FLOW.indexOf(cur.status) >= i ? 'on' : ''}>{s}</span></React.Fragment>)}</div>
      <div className="ck-acts">
        {cur.status !== '已闭环' && <HudDeepLink inline to="/biz/safety/hazards" params={{ src: 'group', id: cur.id, plantId: cur.plantId }}>去业务系统办理</HudDeepLink>}
        <span className="ck-note">整改流转与验收在业务系统 › 安全应急 › 隐患排查治理办理</span>
      </div>
      {cur.status !== '已闭环' && <HudAiCard title="隐患处置建议" conf={0.76} style={{ marginTop: 12 }}
        conclusion={`${cur.level}隐患「${cur.title}」${cur.overdue ? '已逾期，需升级督办' : '应在期限内完成整改'}。`}
        basis={`类别：${cur.category}，位置：${cur.location}；整改期限 ${dstr(cur.deadline)}，当前状态「${cur.status}」`}
        tips={[cur.measure, cur.category === '有限空间' ? '整改期间该区域作业须先审批作业票、先通风再检测后作业' : '整改完成后拍照上传，由安全员现场验收'].filter(Boolean)} />}
    </Drawer>}
  </div>
}
