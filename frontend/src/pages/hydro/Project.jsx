// 水利工程运行管理：工程安全类别与鉴定到期、工程一张图（按安全类别着色）、风险排名、单工程档案、
// 巡检完成率与维养资金执行、各单位对比、工程类型与建成年代构成
import React, { useMemo, useState } from 'react'
import L from 'leaflet'
import { Panel, Chart, Tag, fmt } from '../../components/ui'
import { useApi } from '../../api'
import { hydApi } from './api'
import {
  useSupMap, SupMap, supIcon, supTip, useSupLayer, useSupFit, SupKpi, SupSeg, SupRole, SupField, SupRate, usePerm, SUP_LEGEND,
  supCatAxis, supValAxis, supLine, supBar, supPie,
} from '../supply/common'
import { HYD_SAFE, hydLoading } from './common'

const KINDS = [['', '全部'], ['水库', '水库'], ['水闸', '水闸'], ['泵站', '泵站'], ['堤防', '堤防']]
const safeTag = s => <Tag c={HYD_SAFE[s]?.[2] || 'gray'}>{HYD_SAFE[s]?.[0] || '--'}</Tag>
const rateC = v => v >= 90 ? '#2ee6a6' : v >= 70 ? '#ffc53d' : '#ff4d4f'
const YEAR = new Date().getFullYear()

export default function Project() {
  const ov = useApi(() => hydApi.project(), [])
  const perm = usePerm(hydApi.perm)
  const d = ov.data
  const k = d?.kpi || {}
  const [kind, setKind] = useState('')
  const [sel, setSel] = useState(null)
  const ps = useMemo(() => (d?.projects || []).filter(p => !kind || p.kind === kind), [d, kind])
  const cur = ps.find(p => p.id === sel) || ps[0]
  const dues = ps.filter(p => p.due)
  const capped = (d?.projects?.length || 0) < (k.projects || 0) // 后端风险列表只返回前 40 项
  const curIr = cur ? (cur.inspectPlan ? cur.inspectDone / cur.inspectPlan * 100 : 100) : 0

  const [ref, map] = useSupMap({ zoom: 10 })
  useSupLayer(map, g => {
    ps.forEach(p => {
      const on = p.id === cur?.id
      const m = L.marker([p.lat, p.lng], { icon: supIcon('hyd-c' + (p.safetyClass || 1) + (on ? ' sel' : ''), on ? 16 : 11), zIndexOffset: on ? 500 : p.safetyClass * 100 })
      supTip(m, `<b>${p.name}</b>（${p.kind} · ${p.grade}）· ${HYD_SAFE[p.safetyClass]?.[0] || '--'}<br/>${p.unit} · 建成 ${p.builtYear} 年（${p.age} 年）<br/>` +
        `安全鉴定 ${p.appraisalYear} 年${p.due ? '（已到期）' : ''} · 缺陷 ${p.defects} 处<br/>巡检 ${p.inspectDone}/${p.inspectPlan} · 资金执行 ${fmt(p.useRate, 1)}% · 风险分 ${fmt(p.score, 1)}`)
      m.on('click', () => setSel(p.id)).addTo(g)
    })
  }, [ps, cur?.id])
  useSupFit(map, ps.map(p => [p.lat, p.lng]), d && ps.length && 'ok' + kind)

  const unitO = useMemo(() => d && {
    grid: { left: 36, right: 40, top: 30, bottom: 36 }, legend: SUP_LEGEND, tooltip: { trigger: 'axis', axisPointer: { type: 'shadow' } },
    xAxis: supCatAxis(d.byUnit.map(x => x.name), { interval: 0, rotate: d.byUnit.length > 5 ? 30 : 0 }),
    yAxis: [supValAxis('次', { scale: false }), supValAxis('%', { position: 'right', splitLine: { show: false }, scale: false, max: 100 })],
    series: [
      supBar('计划巡检', d.byUnit.map(x => x.plan || 0), 'rgba(47,180,255,.45)', { barMaxWidth: 12 }),
      supBar('完成巡检', d.byUnit.map(x => x.done || 0), '#2fb4ff', { barMaxWidth: 12 }),
      supLine('巡检完成率', d.byUnit.map(x => x.inspectRate || 0), '#2ee6a6', { yAxisIndex: 1, showSymbol: true, symbolSize: 5 }),
      supLine('资金执行率', d.byUnit.map(x => x.useRate || 0), '#ffc53d', { yAxisIndex: 1, showSymbol: true, symbolSize: 5, lineStyle: { color: '#ffc53d', width: 1.5, type: 'dashed' } }),
    ],
  }, [d])
  const ageO = useMemo(() => d && {
    grid: { left: 30, right: 8, top: 16, bottom: 24 }, tooltip: { trigger: 'axis' }, legend: { show: false },
    xAxis: supCatAxis(d.ages.map(x => x.k), { interval: 0 }), yAxis: supValAxis('', { scale: false, minInterval: 1 }),
    series: [supBar('工程数', d.ages.map(x => x.n), '#5b8ff9', { barMaxWidth: 18 })],
  }, [d])
  const safeO = useMemo(() => d && supPie(d.safety.map((x, i) => ({ name: x.k, value: x.n, itemStyle: { color: HYD_SAFE[i + 1]?.[1] } })),
    { center: ['30%', '52%'], radius: ['42%', '68%'] }), [d])
  const kindO = useMemo(() => d && supPie(d.kinds.filter(x => x.n).map(x => ({ name: x.k, value: x.n })),
    { center: ['30%', '52%'], radius: ['42%', '68%'], colors: ['#3ff2ff', '#2fb4ff', '#b37feb', '#ffc53d'] }), [d])

  return <div className="sup-grid" style={{ gridTemplateColumns: '410px 1fr 520px' }}>
    <div className="sup-col">
      <div className="sup-kpis" style={{ gridTemplateColumns: 'repeat(3,1fr)' }}>
        <SupKpi k="水利工程" v={k.projects} unit="处" sub={perm.org} />
        <SupKpi k="三类工程" v={k.class3} unit="处" c={k.class3 ? '#ff4d4f' : '#2ee6a6'} sub={`二类 ${k.class2 ?? '--'} 处`} />
        <SupKpi k="鉴定到期" v={k.due} unit="处" c={k.due ? '#ffc53d' : '#2ee6a6'} sub="水库/水闸 6 年 · 泵站/堤防 10 年" />
        <SupKpi k="巡检完成率" v={fmt(k.inspectRate, 1)} unit="%" c={rateC(k.inspectRate)} sub={`${k.inspectDone ?? '--'}/${k.inspectPlan ?? '--'} 次`} />
        <SupKpi k="维养资金执行" v={fmt(k.useRate, 1)} unit="%" c={rateC(k.useRate)} sub={`${fmt(k.used, 1)}/${fmt(k.budget, 1)} 万元`} />
        <SupKpi k="未消缺陷" v={k.defects} unit="处" c={k.defects ? '#ff8a3d' : '#2ee6a6'} />
      </div>
      <Panel title="工程风险排名" ext={<SupSeg value={kind} onChange={v => { setKind(v); setSel(null) }} options={KINDS} />} style={{ flex: 1 }}>
        {!d && hydLoading(ov)}
        {d && !ps.length && <div className="empty">无工程</div>}
        {ps.map((p, i) => <div key={p.id} className={'sup-li' + (cur?.id === p.id ? ' on' : '')} style={{ gridTemplateColumns: '22px 1fr 44px 46px' }} onClick={() => setSel(p.id)}>
          <span className={'sup-no' + (i < 3 ? ' top' : '')}>{i + 1}</span>
          <div className="m"><b title={p.code}>{p.name}</b><span>{p.kind} · {p.unit} · {p.age} 年{p.due ? ' · 鉴定到期' : ''}{p.defects ? ` · 缺陷 ${p.defects}` : ''}</span></div>
          <span>{safeTag(p.safetyClass)}</span>
          <span className="v" style={{ color: HYD_SAFE[p.safetyClass]?.[1], fontSize: 14, textAlign: 'right' }}>{fmt(p.score, 1)}</span>
        </div>)}
      </Panel>
    </div>

    <div className="sup-col">
      <Panel title="水利工程一张图" style={{ flex: 1.35 }} bodyStyle={{ padding: 0 }} ext={<SupRole perm={perm} />}>
        <SupMap mref={ref}>
          <div className="sup-ovl bl"><div className="row">
            {[1, 2, 3].map(s => <span key={s} className="sup-lg"><i style={{ background: HYD_SAFE[s][1] }} />{HYD_SAFE[s][0]}工程</span>)}
            <span className="sup-mute">风险分 = 安全类别 + 鉴定到期 + 缺陷 + 巡检/资金执行</span></div></div>
          <div className="sup-ovl tr"><div className="row">{kind || '全部'}{capped && <span className="sup-mute">（风险前 {d.projects.length} 项内）</span>} <b className="num" style={{ color: '#3ff2ff' }}>{ps.length}</b> 处 · 鉴定到期 <b className="num" style={{ color: '#ffc53d' }}>{dues.length}</b> 处</div></div>
        </SupMap>
      </Panel>
      <div className="sup-row" style={{ gridTemplateColumns: '1.6fr 1fr', flex: 0.8 }}>
        <Panel title={`各${d?.groupBy || '单位'}巡检与资金执行`} bodyStyle={{ padding: 4 }}>{unitO ? <Chart option={unitO} /> : hydLoading(ov)}</Panel>
        <Panel title="工程建成年代" bodyStyle={{ padding: 4 }}>{ageO ? <Chart option={ageO} /> : hydLoading(ov)}</Panel>
      </div>
    </div>

    <div className="sup-col">
      <Panel title={cur ? `${cur.name} · 工程档案` : '工程档案'} style={{ flex: 'none' }} ext={cur && safeTag(cur.safetyClass)}>
        {!cur ? hydLoading(ov, '无工程') : <>
          <div className="sup-fields">
            <SupField label="编号">{cur.code}</SupField>
            <SupField label="类型 / 等级">{cur.kind} · {cur.grade}</SupField>
            <SupField label="管理单位">{cur.unit}</SupField>
            <SupField label="建成年份">{cur.builtYear} 年（{cur.age} 年）</SupField>
            <SupField label="最近鉴定">{cur.appraisalYear} 年{cur.due ? ' · 已到期' : ''}</SupField>
            <SupField label="未消缺陷">{cur.defects} 处</SupField>
            <SupField label="维养经费">{fmt(cur.used, 1)} / {fmt(cur.budget, 1)} 万元</SupField>
            <SupField label="风险分">{fmt(cur.score, 1)}</SupField>
          </div>
          <SupRate n="巡检完成率" v={curIr} c={rateC(curIr)} text={`${cur.inspectDone}/${cur.inspectPlan} 次`} />
          <SupRate n="资金执行率" v={cur.useRate} c={rateC(cur.useRate)} />
        </>}
      </Panel>
      <div className="sup-row" style={{ gridTemplateColumns: '1fr 1fr', flex: 'none', height: 170 }}>
        <Panel title="安全类别构成" bodyStyle={{ padding: 4 }}>{safeO ? <Chart option={safeO} /> : hydLoading(ov)}</Panel>
        <Panel title="工程类型构成" bodyStyle={{ padding: 4 }}>{kindO ? <Chart option={kindO} /> : hydLoading(ov)}</Panel>
      </div>
      <Panel title="安全鉴定到期" ext={<span className="sup-ext">{dues.length} 处</span>} style={{ flex: 1 }}>
        {!d && hydLoading(ov)}
        {d && !dues.length && <div className="empty">无到期工程</div>}
        {dues.map(p => <div key={p.id} className={'sup-li' + (cur?.id === p.id ? ' on' : '')} style={{ gridTemplateColumns: '1fr 56px 44px' }} onClick={() => setSel(p.id)}>
          <div className="m"><b title={p.code}>{p.name}</b><span>{p.kind} · {p.unit} · 上次鉴定 {p.appraisalYear} 年</span></div>
          <span className="v" style={{ color: '#ffc53d', textAlign: 'right' }}>{YEAR - p.appraisalYear} 年</span>
          <span>{safeTag(p.safetyClass)}</span>
        </div>)}
      </Panel>
    </div>
  </div>
}
