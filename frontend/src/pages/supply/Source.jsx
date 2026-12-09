// 水源水厂（T23 C4：E 范式）：/supply/source/overview 不返回水源地/水厂坐标，故不用 GIS 全屏，改为 筛选条 + 5 KPI + 2×3 面板网格
// 水源地水位/水质/藻类监测、取水量；水厂负荷与出厂水质、工艺流程、近 24h 运行曲线
import React, { useMemo, useState } from 'react'
import { Chart, DataTable, fmt } from '../../components/ui'
import { HudPanel, HudKpis, HudKpi, HudTag, HudBar, HudDropdown, HudDeepLink, Icon } from '../../components/hud'
import { useApi } from '../../api'
import { supApi } from './api'
import {
  SupKpi, SupSeg, SupField, SupRole, usePerm, supLoadColor, supRateColor, SUP_LEGEND, supGrad, SUP_C,
  supTimeAxis, supCatAxis, supValAxis, supLine, supBar, supLimit,
} from './common'

const CLS = ['', 'Ⅰ', 'Ⅱ', 'Ⅲ', 'Ⅳ', 'Ⅴ']
const loadCls = v => v > 100 ? 'danger' : v > 75 ? 'warn' : 'ok'
const rateGlow = v => v == null ? undefined : v >= 99 ? undefined : v >= 95 ? 'warn' : 'danger'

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
  const loading = <div className={sv.error ? 'hud-empty' : 'loading'}>{sv.error || '加载中…'}</div>

  const srcCols = [
    { k: 'name', t: '水源地', r: r => <span className="sup-ell" style={{ maxWidth: 150 }} title={r.code}>{r.name}</span> },
    { k: 'kind', t: '类型', w: 72, r: r => <HudTag c={r.kind === '应急备用' ? 'orange' : 'cyan'}>{r.kind}</HudTag> },
    { k: 'level', t: '水位/下限 m', w: 96, r: r => <span className="num" style={{ color: r.level < r.lowLevel + 0.3 ? SUP_C.danger : undefined }}>{fmt(r.level, 2)} / {fmt(r.lowLevel, 1)}</span> },
    { k: 'waterClass', t: '类别', w: 44, r: r => <span style={{ color: r.waterClass > 3 ? SUP_C.danger : SUP_C.ok }}>{CLS[r.waterClass] || r.waterClass}</span> },
    { k: 'nh3', t: '氨氮', w: 50, r: r => <span className="num">{fmt(r.nh3, 2)}</span> },
    { k: 'codMn', t: 'CODMn', w: 56, r: r => <span className="num">{fmt(r.codMn, 1)}</span> },
    { k: 'algae', t: '藻密度', w: 62, r: r => <span className="num" style={{ color: r.algae > 1500 ? SUP_C.warn : undefined }}>{fmt(r.algae, 0)}</span> },
    { k: 'issues', t: '状态', r: r => r.issues?.length ? <span className="sup-tags">{r.issues.map(x => <HudTag key={x} c="orange">{x}</HudTag>)}</span> : <HudTag c="green">正常</HudTag> },
  ]

  const srcO = useMemo(() => d && {
    grid: { left: 46, right: 16, top: 30, bottom: 44 }, legend: SUP_LEGEND, tooltip: { trigger: 'axis', axisPointer: { type: 'shadow' } },
    xAxis: supCatAxis(d.sources.map(s => s.name.replace(/水源地$/, '')), { rotate: 18, interval: 0 }),
    yAxis: supValAxis('万m³/d', { scale: false }),
    series: [
      supBar('取水规模', d.sources.map(s => s.capacity), 'rgba(56,189,248,.30)', { barGap: '-100%', barMaxWidth: 22 }),
      supBar('当前取水（折日）', d.sources.map(s => fmt(s.intake * 24 / 1e4, 2).replace(/,/g, '')), SUP_C.aqua, { barMaxWidth: 12 }),
    ],
  }, [d])

  const serO = useMemo(() => {
    const s = ser.data
    if (!s) return null
    const x = s.series
    const base = { grid: { left: 52, right: 50, top: 30, bottom: 24 }, legend: SUP_LEGEND, tooltip: { trigger: 'axis' }, xAxis: supTimeAxis() }
    if (metric === 'output') return { ...base,
      yAxis: supValAxis('m³/h', { scale: false }),
      series: [supLine('出水量', x.map(r => [r.ts, r.output]), SUP_C.aqua, { areaStyle: { color: supGrad('45,212,191') }, markLine: supLimit(s.capH, '设计能力 ' + fmt(s.capH, 0), SUP_C.orange) })] }
    if (metric === 'quality') return { ...base,
      yAxis: [supValAxis('余氯 mg/L'), supValAxis('浊度 NTU', { position: 'right', splitLine: { show: false } })],
      series: [supLine('余氯', x.map(r => [r.ts, r.cl]), SUP_C.ok, { markLine: supLimit(0.3, '余氯下限 0.3') }), supLine('浊度', x.map(r => [r.ts, r.turb]), SUP_C.warn, { yAxisIndex: 1 })] }
    return { ...base,
      yAxis: [supValAxis('压力 MPa'), supValAxis('液位 %', { position: 'right', splitLine: { show: false }, min: 0, max: 100, scale: false })],
      series: [supLine('出厂压力', x.map(r => [r.ts, r.press]), SUP_C.primary), supLine('清水池液位', x.map(r => [r.ts, r.tank]), SUP_C.ai, { yAxisIndex: 1 })] }
  }, [ser.data, metric])

  const lc = k.load != null ? supLoadColor(k.load) : undefined
  const qc = k.qualityRate != null ? supRateColor(k.qualityRate) : undefined

  return <div className="sup-ce">
    <div className="sup-fbar">
      <span className="sup-mute">水厂</span>
      <HudDropdown value={cur?.id} icon="factory" menuWidth={260} onChange={setSel} label={plants.length ? undefined : '暂无水厂'}
        items={plants.map(p => ({ k: p.id, t: p.name, r: fmt(p.load, 0) + '%' }))} />
      <span className="sup-ext" style={{ marginLeft: 'auto' }}><SupRole perm={perm} /></span>
    </div>

    <HudKpis>
      <SupKpi k="水源地" icon="drop" v={k.sources} unit="处" sub={`取水规模 ${k.sourceCap != null ? fmt(k.sourceCap, 0) : '--'} 万m³/d`} />
      <SupKpi k="水源预警" icon="alert" v={k.sourceWarn} unit="处" c={k.sourceWarn ? SUP_C.warn : SUP_C.ok} sub="藻类 / 水位 / 类别" glow={k.sourceWarn ? 'warn' : undefined} />
      <HudKpi kind="dual" k="水厂出水 / 设计规模" icon="factory" sv={[
        { k: '当前出水（折日）', v: k.output, unit: '万m³/d', n: 2, color: SUP_C.aqua },
        { k: `设计规模 · ${k.plants ?? '--'} 座`, v: k.capacity, unit: '万m³/d', n: 0 },
      ]} />
      <HudKpi kind="gauge" k="综合负荷率" icon="gauge" v={k.load} unit="%" n={1} pct={k.load} ringColor={lc} color={lc} sub="出水 / 设计规模" />
      <HudKpi kind="gauge" k="出厂水质达标" icon="shield" v={k.qualityRate} unit="%" n={1} pct={k.qualityRate} ringColor={qc} color={qc} sub="GB 5749-2022" glow={rateGlow(k.qualityRate)} />
    </HudKpis>

    <div className="sup-grid" style={{ gridTemplateColumns: '1.3fr 1fr 1fr', gridTemplateRows: 'minmax(0,1fr) minmax(0,1fr)' }}>
      <HudPanel title="水源地监测" icon="drop" ext={<span className="sup-ext">氨氮/CODMn mg/L · 藻密度 万个/L</span>}>
        {d ? <div className="sup-tb"><DataTable columns={srcCols} rows={d.sources} /></div> : loading}
        {d && !d.sources?.length && <div className="hud-empty">暂无水源地</div>}
      </HudPanel>
      <HudPanel title="水源取水量 / 取水规模" icon="chart" bodyStyle={{ padding: '6px 8px' }}>
        {srcO ? <Chart option={srcO} /> : loading}
      </HudPanel>
      <HudPanel title="水厂运行" icon="factory" ext={<span className="sup-ext">点击切换水厂</span>}>
        {!d ? loading : !plants.length ? <div className="hud-empty">暂无水厂</div>
          : <div className="sup-cards" style={{ gridTemplateColumns: 'repeat(2,minmax(0,1fr))' }}>
            {plants.map(p => <div key={p.id} className={'sup-card' + (cur?.id === p.id ? ' on' : '')} onClick={() => setSel(p.id)}>
              <div className="t"><b title={p.name}>{p.name}</b>{p.ok ? <HudTag c="green">达标</HudTag> : <HudTag c="red">超标</HudTag>}</div>
              <HudBar v={p.load} max={100} unit="%" n={0} c={loadCls(p.load)} />
              <div className="d">浊度 {fmt(p.turb, 2)} NTU · 余氯 {fmt(p.cl, 2)} mg/L</div>
            </div>)}
          </div>}
      </HudPanel>

      <HudPanel title={cur ? `${cur.name} · 工艺与运行参数` : '水厂档案'} icon="list">
        {!cur ? (d ? <div className="hud-empty">暂无水厂</div> : loading) : <>
          <div className="sup-stages" style={{ marginBottom: 8 }}>{(cur.stages || []).map((s, i) => <React.Fragment key={i}>
            {i > 0 && <em><Icon n="chevRight" s={11} /></em>}<i>{s}</i></React.Fragment>)}</div>
          <div className="sup-fields">
            <SupField label="水源">{cur.source}</SupField>
            <SupField label="设计规模">{fmt(cur.capacity, 0)} 万m³/d</SupField>
            <SupField label="当前出水">{fmt(cur.output, 0)} m³/h</SupField>
            <SupField label="负荷率"><span style={{ color: supLoadColor(cur.load) }}>{fmt(cur.load, 1)}%</span></SupField>
            <SupField label="出厂压力">{fmt(cur.press, 3)} MPa</SupField>
            <SupField label="清水池">{fmt(cur.tank, 0)}% / {fmt(cur.tankM3, 0)} m³</SupField>
            <SupField label="送水泵">运行 {cur.pumpsOn} / {cur.pumps} 台</SupField>
            <SupField label="出厂 pH">{fmt(cur.ph, 2)}</SupField>
          </div>
          <HudDeepLink to="/biz/equip/ledger" params={{ plantId: cur.id }}>去业务系统查看设备台账</HudDeepLink>
        </>}
      </HudPanel>
      <HudPanel title={cur ? `${cur.name} · 近 24h 运行` : '水厂运行曲线'} icon="activity" style={{ gridColumn: 'span 2' }} bodyStyle={{ padding: '6px 8px' }}
        ext={<SupSeg value={metric} onChange={setMetric} options={[['output', '出水量'], ['quality', '出厂水质'], ['press', '压力/清水池']]} />}>
        {!cur ? (d ? <div className="hud-empty">暂无水厂</div> : loading)
          : serO ? <Chart option={serO} /> : <div className={ser.error ? 'hud-empty' : 'loading'}>{ser.error || '加载中…'}</div>}
      </HudPanel>
    </div>
  </div>
}
