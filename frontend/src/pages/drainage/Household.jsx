// 排水户：行业/重点/许可证/风险筛选分页，行业分布与许可证临期过期统计，详情抽屉含水质曲线
import React, { useMemo, useState } from 'react'
import { Panel, Chart, DataTable, Pager, Drawer, Tag, fmt } from '../../components/ui'
import { useApi } from '../../api'
import { api, dapi } from './api'
import { hhRiskTag, permitTag, pieOpt, barOpt, hgrad, grad, Kpi, Field, PointSeries, dateLabel, AiCard } from './common'
import './drainage.css'

const SIZE = 19

export default function Household() {
  const [f, setF] = useState({ industry: '', level: '', permit: '', risk: '', keyword: '' })
  const [page, setPage] = useState(1)
  const [sel, setSel] = useState(null)
  const stats = useApi(() => dapi.householdStats(), [])
  const list = useApi(() => api.households({ ...f, page, size: SIZE }), [f.industry, f.level, f.permit, f.risk, f.keyword, page])
  const set = (k, v) => { setF(x => ({ ...x, [k]: v })); setPage(1) }
  const s = stats.data
  const cnt = (arr, k) => arr?.find(x => x.k === k)?.n || 0
  const total = (s?.industry || []).reduce((a, b) => a + b.n, 0)

  const indO = useMemo(() => s && barOpt(s.industry.map(x => x.k), [
    { name: '户数', data: s.industry.map(x => x.n), itemStyle: { color: hgrad('rgba(47,180,255,.25)', '#3ff2ff') }, barMaxWidth: 10, label: { show: true, position: 'right', color: '#cfe8ff', fontSize: 11 } }],
    { horizontal: true, grid: { left: 64, right: 40, top: 6, bottom: 6 } }), [s])
  if (indO) indO.xAxis = { ...indO.xAxis, show: false }
  const PC = { 有效: '#2ee6a6', 临期: '#ffc53d', 过期: '#ff4d4f', 未办: '#ff8a3d' }
  const permitO = useMemo(() => s && pieOpt(s.permit.map(x => ({ name: x.k, value: x.n, itemStyle: { color: PC[x.k] } })), { center: ['32%', '52%'] }), [s])
  const RC = { 高: '#ff4d4f', 中: '#ffc53d', 低: '#2ee6a6' }
  const riskO = useMemo(() => s && pieOpt(['高', '中', '低'].map(k => ({ name: k + '风险', value: cnt(s.risk, k), itemStyle: { color: RC[k] } })), { center: ['32%', '52%'] }), [s])
  const expO = useMemo(() => s && barOpt(s.expiry.map(x => x.month.slice(2)), [
    { name: '许可证到期', data: s.expiry.map(x => ({ value: x.n, itemStyle: { color: x.past ? '#ff4d4f' : x.n > 300 ? '#ffc53d' : grad('#3ff2ff', 'rgba(47,180,255,.2)') } })), barMaxWidth: 16 }],
    { grid: { left: 40, right: 10, top: 14, bottom: 30 }, rotate: 40 }), [s])

  const cols = [
    { k: 'code', t: '编号', w: 110 },
    { k: 'name', t: '排水户名称', r: r => <span style={{ display: 'inline-block', maxWidth: 220, overflow: 'hidden', textOverflow: 'ellipsis', verticalAlign: 'middle' }}>{r.name}</span> },
    { k: 'industry', t: '行业' },
    { k: 'level', t: '类别', r: r => r.level === '重点' ? <Tag c="orange">重点</Tag> : <Tag c="gray">一般</Tag> },
    { k: 'dailyFlow', t: '日排水量', r: r => <span className="num">{fmt(r.dailyFlow, 1)} <span className="muted">m³/d</span></span> },
    { k: 'permit', t: '排水许可', r: r => permitTag(r.permit) },
    { k: 'permitTo', t: '许可到期', r: r => dateLabel(r.permitTo) },
    { k: 'risk', t: '风险', r: r => hhRiskTag(r.risk) },
  ]
  const sels = [
    ['industry', '全部行业', (s?.industry || []).map(x => x.k)], ['level', '全部类别', ['重点', '一般']],
    ['permit', '全部许可状态', ['有效', '临期', '过期', '未办']], ['risk', '全部风险', ['高', '中', '低']],
  ]

  return <div className="dr-grid" style={{ gridTemplateColumns: '1.2fr 1fr' }}>
    <Panel title="排水户档案" ext={<span>行业 · 重点 · 许可证 · 风险 组合筛选</span>}>
      <div className="toolbar">
        {sels.map(([k, ph, opts]) => <select key={k} className="dr-sel" value={f[k]} onChange={e => set(k, e.target.value)}>
          <option value="">{ph}</option>{opts.map(o => <option key={o} value={o}>{o}</option>)}</select>)}
        <input className="ipt" style={{ width: 170, padding: '4px 8px' }} placeholder="编号搜索，回车" onKeyDown={e => e.key === 'Enter' && set('keyword', e.target.value.trim())} />
      </div>
      <DataTable columns={cols} rows={list.data?.list} onRow={setSel} selected={sel?.id} />
      {list.data && <Pager page={page} size={SIZE} total={list.data.total} onChange={setPage} />}
    </Panel>
    <div className="dr-col">
      <div className="dr-kpis" style={{ gridTemplateColumns: 'repeat(6,1fr)', flex: 'none' }}>
        <Kpi k="排水户" v={fmt(total, 0)} unit="户" />
        <Kpi k="重点排水户" v={fmt(cnt(s?.level, '重点'), 0)} unit="户" c="#ff8a3d" />
        <Kpi k="高风险" v={fmt(cnt(s?.risk, '高'), 0)} unit="户" c="#ff4d4f" />
        <Kpi k="许可临期" v={fmt(cnt(s?.permit, '临期'), 0)} unit="户" c="#ffc53d" />
        <Kpi k="许可过期" v={fmt(cnt(s?.permit, '过期'), 0)} unit="户" c="#ff4d4f" />
        <Kpi k="未办许可" v={fmt(cnt(s?.permit, '未办'), 0)} unit="户" c="#ff8a3d" />
      </div>
      <Panel title="行业分布" style={{ flex: 1.25 }}><Chart option={indO} /></Panel>
      <div className="dr-grid" style={{ gridTemplateColumns: '1fr 1fr', flex: 0.8, height: 'auto' }}>
        <Panel title="排水许可状态"><Chart option={permitO} /></Panel>
        <Panel title="风险等级"><Chart option={riskO} /></Panel>
      </div>
      <Panel title="许可证到期分布" ext={<span><span style={{ color: '#ff4d4f' }}>■</span> 已过期月份 <span style={{ color: '#ffc53d' }}>■</span> 集中到期</span>} style={{ flex: 1 }}><Chart option={expO} /></Panel>
    </div>
    {sel && <HouseholdDrawer h={sel} onClose={() => setSel(null)} />}
  </div>
}

function HouseholdDrawer({ h, onClose }) {
  const pts = useApi(() => dapi.pointsByTarget('household', h.id), [h.id])
  const ai = useApi(() => dapi.householdAI(h.id), [h.id])
  const days = h.permitTo ? Math.round((new Date(h.permitTo) - Date.now()) / 864e5) : null
  return <Drawer title={h.name} onClose={onClose} width={640}>
    <div className="flex" style={{ marginBottom: 8 }}><Tag c="blue">{h.industry}</Tag>{h.level === '重点' && <Tag c="orange">重点排水户</Tag>}{permitTag(h.permit)}{hhRiskTag(h.risk)}<span className="muted">{h.code}</span></div>
    <div className="dr-fields">
      <Field label="行业">{h.industry}</Field><Field label="类别">{h.level}</Field>
      <Field label="日排水量">{fmt(h.dailyFlow, 1)} m³/d</Field><Field label="风险等级">{h.risk}</Field>
      <Field label="排水许可">{h.permit}</Field><Field label="许可到期">{dateLabel(h.permitTo)}{days != null && <span style={{ color: days < 0 ? '#ff4d4f' : days < 90 ? '#ffc53d' : '#7fa9d0' }}>（{days < 0 ? `已过期 ${-days} 天` : `剩余 ${days} 天`}）</span>}</Field>
      <Field label="接入检查井">#{h.manholeId}</Field><Field label="所属片区">#{h.zoneId}</Field>
      <Field label="经度">{h.lng?.toFixed(5)}</Field><Field label="纬度">{h.lat?.toFixed(5)}</Field>
    </div>
    <div className="panel-h" style={{ margin: '14px -14px 8px', background: 'linear-gradient(90deg,rgba(0,120,255,.25),transparent)' }}>偷排漏排识别</div>
    {ai.loading && <div className="loading">研判中…</div>}
    {ai.error && <div className="empty">{ai.error}</div>}
    {ai.data && <AiCard ai={ai.data} level={ai.data.level === '高' ? 'orange' : ai.data.level === '中' ? 'yellow' : 'blue'} />}
    <div className="panel-h" style={{ margin: '14px -14px 8px', background: 'linear-gradient(90deg,rgba(0,120,255,.25),transparent)' }}>关联监测点水质曲线（近72小时）</div>
    {(pts.data || []).map(p => <div key={p.id} className="dr-tip" style={{ marginBottom: 4 }}>{p.name}：当前 <b style={{ color: p.limit > 0 && p.last > p.limit ? '#ff4d4f' : '#3ff2ff' }}>{p.last} {p.unit}</b>{p.limit > 0 && `，排放限值 ${p.limit} ${p.unit}`} {p.online ? <Tag c="green">在线</Tag> : <Tag c="gray">离线</Tag>}</div>)}
    <div style={{ height: 300 }}>{pts.loading ? <div className="loading">加载中…</div> : <PointSeries points={pts.data} empty="该排水户未安装在线监测" />}</div>
  </Drawer>
}
