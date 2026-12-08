// 水源水厂：水源地水位/水质/藻类监测、取水量；水厂负荷与出厂水质、工艺流程、近 24h 运行曲线
import React, { useMemo, useState } from 'react'
import { Panel, Chart, DataTable, Tag, fmt } from '../../components/ui'
import { useApi } from '../../api'
import { supApi } from './api'
import {
  SupKpi, SupSeg, SupField, SupRole, usePerm, supLoadColor, supRateColor, SUP_LEGEND, supGrad,
  supTimeAxis, supCatAxis, supValAxis, supLine, supBar, supLimit,
} from './common'

const CLS = ['', 'Ⅰ', 'Ⅱ', 'Ⅲ', 'Ⅳ', 'Ⅴ']

export default function Source() {
  const sv = useApi(() => supApi.source(), [])
  const perm = usePerm(supApi.perm)
  const d = sv.data
  const k = d?.kpi || {}
  const plants = d?.plants || []
  const [sel, setSel] = useState(null)
  const [metric, setMetric] = useState('output')
  const cur = plants.find(p => p.id === sel) || plants[0]
  const ser = useApi(() => cur ? supApi.plantSeries(cur.id) : Promise.resolve(null), [cur?.id])

  const srcCols = [
    { k: 'name', t: '水源地', r: r => <span className="sup-ell" style={{ maxWidth: 150 }} title={r.code}>{r.name}</span> },
    { k: 'kind', t: '类型', w: 64, r: r => <Tag c={r.kind === '应急备用' ? 'orange' : 'blue'}>{r.kind}</Tag> },
    { k: 'level', t: '水位/下限 m', w: 92, r: r => <span className="num" style={{ color: r.level < r.lowLevel + 0.3 ? '#ff4d4f' : undefined }}>{fmt(r.level, 2)} / {fmt(r.lowLevel, 1)}</span> },
    { k: 'waterClass', t: '类别', w: 44, r: r => <span style={{ color: r.waterClass > 3 ? '#ff4d4f' : '#2ee6a6' }}>{CLS[r.waterClass] || r.waterClass}</span> },
    { k: 'nh3', t: '氨氮', w: 50, r: r => <span className="num">{fmt(r.nh3, 2)}</span> },
    { k: 'codMn', t: 'CODMn', w: 56, r: r => <span className="num">{fmt(r.codMn, 1)}</span> },
    { k: 'algae', t: '藻密度', w: 62, r: r => <span className="num" style={{ color: r.algae > 1500 ? '#ffc53d' : undefined }}>{fmt(r.algae, 0)}</span> },
    { k: 'issues', t: '状态', r: r => r.issues?.length ? <span className="sup-tags">{r.issues.map(x => <Tag key={x} c="orange">{x}</Tag>)}</span> : <Tag c="green">正常</Tag> },
  ]

  const srcO = useMemo(() => d && {
    grid: { left: 46, right: 16, top: 30, bottom: 44 }, legend: SUP_LEGEND, tooltip: { trigger: 'axis', axisPointer: { type: 'shadow' } },
    xAxis: supCatAxis(d.sources.map(s => s.name.replace(/水源地$/, '')), { rotate: 18, interval: 0 }),
    yAxis: supValAxis('万m³/d', { scale: false }),
    series: [
      supBar('取水规模', d.sources.map(s => s.capacity), 'rgba(47,180,255,.35)', { barGap: '-100%', barMaxWidth: 22 }),
      supBar('当前取水（折日）', d.sources.map(s => fmt(s.intake * 24 / 1e4, 2).replace(/,/g, '')), '#3ff2ff', { barMaxWidth: 12 }),
    ],
  }, [d])

  const serO = useMemo(() => {
    const s = ser.data
    if (!s) return null
    const x = s.series
    const base = { grid: { left: 52, right: 50, top: 30, bottom: 24 }, legend: SUP_LEGEND, tooltip: { trigger: 'axis' }, xAxis: supTimeAxis() }
    if (metric === 'output') return { ...base,
      yAxis: supValAxis('m³/h', { scale: false }),
      series: [supLine('出水量', x.map(r => [r.ts, r.output]), '#3ff2ff', { areaStyle: { color: supGrad('63,242,255') }, markLine: supLimit(s.capH, '设计能力 ' + fmt(s.capH, 0), '#ff8a3d') })] }
    if (metric === 'quality') return { ...base,
      yAxis: [supValAxis('余氯 mg/L'), supValAxis('浊度 NTU', { position: 'right', splitLine: { show: false } })],
      series: [supLine('余氯', x.map(r => [r.ts, r.cl]), '#2ee6a6', { markLine: supLimit(0.3, '余氯下限 0.3') }), supLine('浊度', x.map(r => [r.ts, r.turb]), '#ffc53d', { yAxisIndex: 1 })] }
    return { ...base,
      yAxis: [supValAxis('压力 MPa'), supValAxis('液位 %', { position: 'right', splitLine: { show: false }, min: 0, max: 100, scale: false })],
      series: [supLine('出厂压力', x.map(r => [r.ts, r.press]), '#2fb4ff'), supLine('清水池液位', x.map(r => [r.ts, r.tank]), '#b37feb', { yAxisIndex: 1 })] }
  }, [ser.data, metric])

  return <div className="sup-col">
    <div className="sup-kpis" style={{ gridTemplateColumns: 'repeat(8,1fr)' }}>
      <SupKpi k="水源地" v={k.sources} unit="处" sub={`取水规模 ${fmt(k.sourceCap, 0)} 万m³/d`} />
      <SupKpi k="水源预警" v={k.sourceWarn} unit="处" c={k.sourceWarn ? '#ffc53d' : '#2ee6a6'} sub="藻类 / 水位 / 类别" />
      <SupKpi k="水厂" v={k.plants} unit="座" />
      <SupKpi k="设计规模" v={fmt(k.capacity, 0)} unit="万m³/d" />
      <SupKpi k="当前出水（折日）" v={fmt(k.output, 2)} unit="万m³/d" c="#3ff2ff" />
      <SupKpi k="综合负荷率" v={fmt(k.load, 1)} unit="%" c={supLoadColor(k.load)} />
      <SupKpi k="出厂水质达标" v={fmt(k.qualityRate, 1)} unit="%" c={supRateColor(k.qualityRate)} sub="GB 5749-2022" />
      <SupKpi k="当前角色" v={perm.levelName || '--'} sub={perm.org} />
    </div>
    <div className="sup-row" style={{ gridTemplateColumns: '1fr 1fr', flex: 1 }}>
      <div className="sup-col">
        <Panel title="水源地监测" ext={<span className="sup-ext">氨氮/CODMn mg/L · 藻密度 万个/L</span>} style={{ flex: 1.2 }}>
          {sv.error && <div className="empty">{sv.error}</div>}
          <div className="sup-tb"><DataTable columns={srcCols} rows={d?.sources} /></div>
        </Panel>
        <Panel title="水源取水量 / 取水规模" style={{ flex: 1 }} bodyStyle={{ padding: '6px 8px' }}>
          {srcO ? <Chart option={srcO} /> : <div className="loading">加载中…</div>}
        </Panel>
      </div>
      <div className="sup-col">
        <Panel title="水厂运行" ext={<SupRole perm={perm} />} style={{ flex: 1 }}>
          {!d && <div className="loading">加载中…</div>}
          <div className="sup-cards" style={{ gridTemplateColumns: 'repeat(3,1fr)' }}>
            {plants.map(p => <div key={p.id} className={'sup-card' + (cur?.id === p.id ? ' on' : '')} onClick={() => setSel(p.id)}>
              <div className="t"><b title={p.name}>{p.name}</b>{p.ok ? <Tag c="green">达标</Tag> : <Tag c="red">超标</Tag>}</div>
              <div className="sup-gauge"><i style={{ width: Math.min(100, p.load) + '%', background: `linear-gradient(90deg,#2fb4ff,${supLoadColor(p.load)})` }} /></div>
              <div className="d">负荷 <b className="num" style={{ color: supLoadColor(p.load) }}>{fmt(p.load, 0)}%</b> · 浊度 {fmt(p.turb, 2)} · 余氯 {fmt(p.cl, 2)}</div>
            </div>)}
          </div>
        </Panel>
        <Panel title={cur ? `${cur.name} · 近 24h 运行` : '水厂运行曲线'} style={{ flex: 1.15 }}
          ext={<SupSeg value={metric} onChange={setMetric} options={[['output', '出水量'], ['quality', '出厂水质'], ['press', '压力/清水池']]} />}>
          {!cur ? <div className="empty">暂无水厂</div> : <div className="sup-split" style={{ gridTemplateColumns: '300px 1fr' }}>
            <div style={{ overflow: 'auto' }}>
              <div className="sup-stages" style={{ marginBottom: 6 }}>{cur.stages.map((s, i) => <React.Fragment key={i}>{i > 0 && <em>→</em>}<i>{s}</i></React.Fragment>)}</div>
              <SupField label="水源">{cur.source}</SupField>
              <SupField label="设计规模">{fmt(cur.capacity, 0)} 万m³/d</SupField>
              <SupField label="当前出水">{fmt(cur.output, 0)} m³/h</SupField>
              <SupField label="出厂压力">{fmt(cur.press, 3)} MPa</SupField>
              <SupField label="清水池">{fmt(cur.tank, 0)}% / {fmt(cur.tankM3, 0)} m³</SupField>
              <SupField label="送水泵">运行 {cur.pumpsOn} / {cur.pumps} 台</SupField>
              <SupField label="出厂 pH">{fmt(cur.ph, 2)}</SupField>
            </div>
            <div>{serO ? <Chart option={serO} /> : <div className={ser.error ? 'empty' : 'loading'}>{ser.error || '加载中…'}</div>}</div>
          </div>}
        </Panel>
      </div>
    </div>
  </div>
}
