import React, { useEffect, useMemo, useState } from 'react'
import { http } from '../../../api'
import { useApp } from '../../../ctx'
import { Chart } from '../../../components/ui'
import { Btn, Card, Tag } from '../kit'
import { STANDARDS, SEMANTICS, searchSemantics, LINEAGE_PATHS, QUALITY_CODES, normalizeAudit, fetchQualityAudit } from './governance'
import './governance.css'

const pct = value => value == null ? '—' : value.toLocaleString('zh-CN', { maximumFractionDigits: 2 }) + '%'

export default function GovernanceWorkbench() {
  const [path, setPath] = useState('supply')
  return <section className="dg-workbench" aria-label="数据治理全链路工作台">
    <div className="dg-heading"><div><span className="dg-eyebrow">DATA GOVERNANCE / 数据可信链</span><h2>让每个驾驶舱指标都有来处</h2></div><Tag c="aqua">采集 → 清洗 → 业务 → 指标</Tag></div>
    <Lineage path={path} setPath={setPath} />
    <div className="dg-columns"><SemanticSearch onTrace={setPath} /><QualityAudit /></div>
  </section>
}

function Lineage({ path, setPath }) {
  const [selected, setSelected] = useState(1)
  const [direction, setDirection] = useState('all')
  const route = LINEAGE_PATHS[path]
  const stages = useMemo(() => [
    { title: 'IoT 物联采集', layer: 'ODS · 原始采样', table: 'iot_device / iot_bind', text: '设备 → 物模型属性 → 厂站点位绑定；保留设备时间、接收时间与采集周期。', check: '组织 / plant_id / device_id / 属性 / ts', color: '#1677ff' },
    { title: 'q 质量码清洗', layer: 'DWD · 质量判定', table: 'monitor_readings / device_readings', text: '去重与质量判定后保留 q；只用 q=0 汇总指标。缺测不补 0，迟到单独计数。', check: 'q=0 正常；q=1..6 标记异常并保留诊断', color: '#0891b2' },
    { title: '主题业务表', layer: 'DWS · 业务关联', table: route.topic, text: route.rule, check: '关联厂站 / 业务维度 / 统计周期 / 版本', color: '#7c3aed' },
    { title: '驾驶舱指标', layer: 'ADS · 指标服务', table: 'metric_points / 指标查询服务', text: route.metric + '；展示值同时保留统计窗口、分母、标准口径和数据来源。', check: 'q=0 聚合；无合格样本不插入 0 值', color: '#16a34a' },
  ], [route])
  const option = useMemo(() => ({
    backgroundColor: '#f8fbff', animation: false, tooltip: { show: false }, legend: { show: false },
    series: [{ type: 'graph', layout: 'none', roam: false, left: 110, right: 110, top: 80, bottom: 80,
      edgeSymbol: ['none', 'arrow'], edgeSymbolSize: 10,
      data: stages.map((stage, i) => ({ id: String(i), name: stage.title, stage: i, x: i * 250, y: 0,
        symbol: 'roundRect', symbolSize: [170, 70],
        itemStyle: { color: i === selected ? stage.color : '#fff', borderColor: stage.color, borderWidth: 2,
          opacity: direction === 'upstream' && i > selected || direction === 'downstream' && i < selected ? 0.3 : 1 },
        label: { show: true, color: i === selected ? '#fff' : '#253b53', fontSize: 13, lineHeight: 23, formatter: stage.title + '\n' + stage.layer },
      })),
      links: [0, 1, 2].map(i => ({ source: String(i), target: String(i + 1),
        lineStyle: { color: '#3e8da8', width: 3, opacity: (direction === 'upstream' && i >= selected) || (direction === 'downstream' && i < selected) ? 0.15 : 0.85 } })),
      emphasis: { scale: false },
    }],
  }), [stages, selected, direction])
  return <Card title="端到端数据血缘图" icon="layers" ext={<Tag c="orange">架构示意 · 待资产映射</Tag>}>
    <div className="dg-toolbar"><div className="dg-actions" aria-label="血缘业务主题">{Object.entries(LINEAGE_PATHS).map(([key, item]) =>
      <button type="button" key={key} className="dg-pill" aria-pressed={path === key} onClick={() => setPath(key)}>{item.name}</button>)}</div>
      <label className="dg-select">追溯方向 <select value={direction} onChange={e => setDirection(e.target.value)}><option value="all">完整链路</option><option value="upstream">上游来源</option><option value="downstream">下游影响</option></select></label>
    </div>
    <p className="dg-muted">点击节点查看字段与规则；箭头表示数据依赖。主题表关联化验、计量和许可证，图示关系尚未绑定当前组织的实时资产。</p>
    <div className="dg-graph-scroll"><div className="dg-graph" role="img" aria-label={'血缘：IoT 物联采集，经 q 质量码清洗、' + route.topic + '，生成' + route.metric}><Chart option={option} onClick={event => { if (event.dataType === 'node') setSelected(event.data.stage) }} /></div></div>
    <div className="dg-stages" aria-label="选择血缘节点">{stages.map((stage, i) => <button type="button" key={stage.title} aria-pressed={selected === i} onClick={() => setSelected(i)}><span>0{i + 1}</span>{stage.title}</button>)}</div>
    <div className="dg-node-detail" aria-live="polite"><div><Tag c="blue">{stages[selected].layer}</Tag><strong>{stages[selected].title}</strong><code>{stages[selected].table}</code></div><p>{stages[selected].text}</p><span className="dg-muted">核验要点：{stages[selected].check}</span>
      {selected === 1 && <div className="dg-qcodes">{QUALITY_CODES.map((name, q) => <Tag key={q} c={q === 0 ? 'green' : 'orange'}>q={q} {name}</Tag>)}</div>}
    </div>
  </Card>
}

function SemanticSearch({ onTrace }) {
  const [query, setQuery] = useState('')
  const [standard, setStandard] = useState('')
  const [picked, setPicked] = useState(SEMANTICS[0].code)
  const rows = useMemo(() => searchSemantics(query, standard), [query, standard])
  const selected = rows.find(row => row.code === picked) || rows[0]
  return <Card title="国标指标语义检索" icon="search" ext={<Tag c="purple">口径对照</Tag>}>
    <label className="dg-search"><span>指标 / 同义词 / 标准号</span><input type="search" value={query} onChange={e => setQuery(e.target.value)} placeholder="如：余氯、COD、漏损、GB 5749" /></label>
    <div className="dg-actions dg-standard" aria-label="标准筛选">{['', ...STANDARDS].map(key => <button type="button" key={key} className="dg-pill" aria-pressed={standard === key} onClick={() => setStandard(key)}>{key || '全部标准'}</button>)}</div>
    <p className="dg-muted" role="status">本地语义目录 · 命中 {rows.length} 项；按名称、同义词、单位与标准口径检索。</p>
    <div className="dg-results" aria-label="语义检索结果">{rows.map(row => <button type="button" key={row.code} className="dg-result" aria-pressed={selected?.code === row.code} onClick={() => setPicked(row.code)}><span><strong>{row.name}</strong><small>{row.code} · {row.unit}</small></span><Tag c="blue">{row.standard}</Tag></button>)}</div>
    {!selected ? <div className="dg-empty">未找到匹配口径，可尝试 COD、余氯或漏损。<Btn sm onClick={() => { setQuery(''); setStandard('') }}>重置检索</Btn></div> : <div className="dg-semantic-detail">
      <h4>{selected.name}<Tag c="gray">{selected.unit}</Tag></h4>
      <dl><dt>标准依据</dt><dd>{selected.version}</dd><dt>适用范围</dt><dd>{selected.scope}</dd><dt>统计粒度</dt><dd>{selected.grain}</dd><dt>计算口径</dt><dd>{selected.formula}</dd><dt>口径对照</dt><dd>{selected.compare}</dd><dt>业务表</dt><dd><code>{selected.table}</code></dd></dl>
      <p className="dg-notice">{selected.caution}</p><Btn sm onClick={() => { onTrace(selected.path); document.querySelector('.dg-workbench')?.scrollIntoView({ behavior: 'smooth', block: 'start' }) }}>在血缘图中追溯</Btn>
    </div>}
    <p className="dg-muted">CJJ 92 为行业标准。目录用于语义对照；正式判定以适用标准原文、地方要求及有效许可证为依据。</p>
  </Card>
}

function QualityAudit() {
  const { ver = 0 } = useApp() || {}
  const [tick, setTick] = useState(0)
  const [state, setState] = useState({ loading: true, data: null, error: null, scopeVersion: ver })
  useEffect(() => {
    const controller = new AbortController()
    setState({ loading: true, data: null, error: null, scopeVersion: ver })
    fetchQualityAudit(http, controller.signal).then(data => {
      if (!controller.signal.aborted) setState({ loading: false, data, error: null, scopeVersion: ver })
    }).catch(error => {
      if (!controller.signal.aborted) setState({ loading: false, data: null, error: error.message || '体检请求失败', scopeVersion: ver })
    })
    return () => controller.abort()
  }, [ver, tick])
  // 切换组织的同一帧立即清掉旧组织结果，避免展示超出当前范围的旧数据。
  const current = state.scopeVersion === ver ? state : { loading: true, data: null }
  const audit = useMemo(() => normalizeAudit(current.data), [current.data])
  const missing = current.data?.auditUnavailable
  const hasValues = audit.metrics.some(item => item.value != null)
  const hasShares = audit.shares.some(item => item.value != null)
  return <Card title="全网数据质量健康体检" icon="checkCircle" ext={<Btn sm loading={current.loading} onClick={() => setTick(n => n + 1)}>重新体检</Btn>}>
    <div className="dg-audit-status" role="status"><Tag c={current.error ? 'red' : missing || !hasValues ? 'orange' : 'blue'}>{current.loading ? '体检中' : current.error ? '请求失败' : missing ? '待接入 / 推算' : hasValues ? '接口已返回 · 核验来源' : '待接入'}</Tag><span className="dg-muted">{audit.scope}</span></div>
    <p className={current.error ? 'dg-notice' : 'dg-muted'} role={current.error ? 'alert' : undefined}>{current.loading ? '正在读取当前组织的质量体检…' : current.error ? current.error + '；可重新体检，暂不展示旧值。' : missing ? '体检服务尚未接入（404），以下为结构化待接入项；推算仅在提供计数后启用。' : '统计范围仅含当前授权组织；实测、演示与推算来源分别列示。'}</p>
    <div className="dg-health-grid">{audit.metrics.map(item => <div className="dg-health" key={item.key}><div><strong>{item.name}</strong><Tag c={item.source === '实测' ? 'green' : 'gray'}>{item.source}</Tag></div><b>{pct(item.value)}</b><small>{item.formula}</small>
      {item.denominator != null ? <small>分子 {item.numerator ?? '待提供'} / 分母 {item.denominator}</small> : <small>统计分母待接口提供</small>}{item.note && <small>{item.note}</small>}</div>)}</div>
    <div className="dg-composition"><h4>实测 / 演示数据占比<Tag c="gray">{hasShares ? '含来源核验' : '待接入'}</Tag></h4><p className="dg-muted">{hasShares ? audit.shareBasis : audit.shareBasis.includes('冲突') ? audit.shareBasis : '来源条数与分母未提供，不以演示数据替代实测。'}</p>
      {hasShares && <div className="dg-share-bar" aria-hidden="true">{audit.shares.map(item => <span key={item.key} className={'dg-share-' + item.key} style={{ width: (item.value || 0) + '%' }} />)}</div>}
      <div className="dg-share-labels">{audit.shares.map(item => <span key={item.key}><i className={'dg-share-' + item.key} />{item.name}<strong>{pct(item.value)}</strong></span>)}</div>
    </div>
    <p className="dg-muted">{audit.window}{audit.auditedAt ? ' · 体检时间 ' + audit.auditedAt : ' · 体检时间待提供'}。三率按监测点 / 采样点计数；有效率采用 valid/received，不能混用 valid/expected。</p>
    <p className="dg-notice">连通率是管网拓扑质量指标，三率是采集质量指标；缺少统计值或分母为 0 时显示「—」，不判为健康或故障。</p>
  </Card>
}
