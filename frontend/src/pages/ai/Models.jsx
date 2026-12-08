import React, { useEffect, useMemo, useState } from 'react'
import { api, useApi } from '../../api'
import { Chart, DataTable, Panel, Stat, Tag, fmt } from '../../components/ui'
import { aiApi } from './api'
import { EngineBadge } from './common'
import './ai.css'

const ST = { online: ['green', '已上线'], training: ['yellow', '训练中'], planned: ['gray', '规划中'] }
const stTag = s => <Tag c={ST[s]?.[0] || 'gray'}>{ST[s]?.[1] || s}</Tag>
const ORDER1 = ['驾驶舱', '污水厂', '排水', 'AI中枢', '供水', '水利']

export default function Models() {
  const { data, loading, error } = useApi(() => api.aiModels(), [])
  const [nav1, setNav1] = useState('')
  const [nav2, setNav2] = useState('')
  const [status, setStatus] = useState('')
  const [phase, setPhase] = useState('')
  const [kw, setKw] = useState('')
  const [view, setView] = useState('card')
  const [cur, setCur] = useState(null)
  const [kb, setKb] = useState(null)
  const [kbCat, setKbCat] = useState('')
  const [kbAll, setKbAll] = useState([])
  const all = data || []
  useEffect(() => { aiApi.knowledge().then(r => setKbAll(r.list)).catch(() => {}) }, [])
  useEffect(() => {
    if (view !== 'kb') return
    const t = setTimeout(() => aiApi.knowledge({ q: kw || undefined, category: kbCat || undefined }).then(r => setKb(r.list)).catch(() => setKb([])), 250)
    return () => clearTimeout(t)
  }, [view, kw, kbCat])

  const nav1s = useMemo(() => [...new Set(all.map(m => m.nav1))].sort((a, b) => ORDER1.indexOf(a) - ORDER1.indexOf(b)), [all])
  const nav2s = useMemo(() => [...new Set(all.filter(m => !nav1 || m.nav1 === nav1).map(m => m.nav2))], [all, nav1])
  const phases = useMemo(() => [...new Set(all.map(m => m.phase))].sort(), [all])
  const list = all.filter(m => (!nav1 || m.nav1 === nav1) && (!nav2 || m.nav2 === nav2) && (!status || m.status === status) && (!phase || m.phase === phase)
    && (!kw || [m.name, m.code, m.algorithm, m.scene, m.type].join(' ').includes(kw)))

  const cnt = s => all.filter(m => m.status === s).length
  const online = all.filter(m => m.accuracy > 0)
  const avgAcc = online.length ? online.reduce((a, m) => a + m.accuracy, 0) / online.length : 0

  const barOpt = useMemo(() => ({
    grid: { left: 60, right: 14, top: 26, bottom: 24 }, legend: { top: 0, right: 0, textStyle: { color: '#9cc9f0' } }, tooltip: { trigger: 'axis', axisPointer: { type: 'shadow' } },
    xAxis: { type: 'value', minInterval: 1 }, yAxis: { type: 'category', inverse: true, data: nav1s },
    series: ['online', 'training', 'planned'].map((s, i) => ({ name: ST[s][1], type: 'bar', stack: 'a', barWidth: 12, color: ['#2ee6a6', '#ffc53d', '#5b7a99'][i], data: nav1s.map(n => all.filter(m => m.nav1 === n && m.status === s).length) })),
  }), [all, nav1s])
  const pieOpt = useMemo(() => ({
    tooltip: { trigger: 'item' }, legend: { orient: 'vertical', right: 6, top: 'middle', textStyle: { color: '#9cc9f0' } },
    series: [{ type: 'pie', radius: ['48%', '72%'], center: ['36%', '52%'], label: { show: false }, itemStyle: { borderColor: '#031533', borderWidth: 2 },
      data: phases.map(p => ({ name: p, value: all.filter(m => m.phase === p).length })) }],
    color: ['#3ff2ff', '#2fb4ff', '#b37feb', '#5b7a99'],
  }), [all, phases])

  const chip = (v, set, val, label) => <span className={'chip' + (v === val ? ' on' : '')} onClick={() => set(val)}>{label}</span>
  return <div className="grid" style={{ gridTemplateColumns: '400px 1fr' }}>
    <div className="grid" style={{ gridTemplateRows: '336px 1fr 220px', minHeight: 0 }}>
      <Panel title={<>模型仓总览<EngineBadge /></>}>
        <div className="stats" style={{ gridTemplateColumns: '1fr 1fr' }}>
          <Stat k="模型总数" v={all.length} unit="个" />
          <Stat k="已上线" v={cnt('online')} unit="个" color="var(--green)" />
          <Stat k="训练中 / 规划中" v={`${cnt('training')} / ${cnt('planned')}`} />
          <Stat k="已评估模型平均准确率" v={fmt(avgAcc * 100, 1)} unit="%" color="var(--cyan)" />
          <Stat k="知识库文档" v={kbAll.length} unit="篇" d={<span className="muted">规程·手册·预案·标准·案例</span>} />
          <Stat k="对外模型名称" v={<span style={{ fontSize: 15 }}>苏水智脑</span>} d={<span className="muted">水务大模型（私有化）</span>} />
        </div>
      </Panel>
      <Panel title="按业务域分布"><Chart option={barOpt} onClick={p => { setNav1(p.name); setNav2('') }} /></Panel>
      <Panel title="按建设阶段"><Chart option={pieOpt} onClick={p => setPhase(p.name)} /></Panel>
    </div>
    <Panel title={view === 'kb' ? '水务行业知识库' : 'AI 模型目录'} ext={<><span>{view === 'kb' ? `检索结果 ${kb?.length ?? 0} 篇` : `筛选结果 ${list.length} 个`}</span>
      <span className={'chip' + (view === 'card' ? ' on' : '')} onClick={() => setView('card')}>模型卡片</span>
      <span className={'chip' + (view === 'table' ? ' on' : '')} onClick={() => setView('table')}>模型表格</span>
      <span className={'chip' + (view === 'kb' ? ' on' : '')} onClick={() => setView('kb')}>知识库</span></>} bodyStyle={{ display: 'flex', flexDirection: 'column' }}>
      {view === 'kb' ? <KB list={kb} cat={kbCat} setCat={setKbCat} kw={kw} setKw={setKw} /> : <>
      <div className="ai-filter">
        <div className="row"><span className="lb">一级导航</span>{chip(nav1, v => { setNav1(v); setNav2('') }, '', '全部')}{nav1s.map(n => <React.Fragment key={n}>{chip(nav1, v => { setNav1(v); setNav2('') }, n, `${n} ${all.filter(m => m.nav1 === n).length}`)}</React.Fragment>)}</div>
        <div className="row"><span className="lb">二级导航</span>{chip(nav2, setNav2, '', '全部')}{nav2s.map(n => <React.Fragment key={n}>{chip(nav2, setNav2, n, n)}</React.Fragment>)}</div>
        <div className="row"><span className="lb">状态</span>{chip(status, setStatus, '', '全部')}{Object.entries(ST).map(([k, v]) => <React.Fragment key={k}>{chip(status, setStatus, k, v[1])}</React.Fragment>)}
          <span className="lb" style={{ marginLeft: 20 }}>阶段</span>{chip(phase, setPhase, '', '全部')}{phases.map(p => <React.Fragment key={p}>{chip(phase, setPhase, p, p)}</React.Fragment>)}
          <input className="ipt" style={{ marginLeft: 'auto', width: 240 }} placeholder="搜索模型名称 / 算法 / 场景" value={kw} onChange={e => setKw(e.target.value)} /></div>
      </div>
      <div style={{ flex: 1, minHeight: 0, overflow: 'auto' }}>
        {loading ? <div className="loading">加载中…</div> : error ? <div className="empty">{error}</div> : !list.length ? <div className="empty">没有符合条件的模型</div> :
          view === 'card' ? <div className="ai-cards">{list.map(m => <ModelCard key={m.id} m={m} onClick={() => setCur(m)} />)}</div> :
            <DataTable rows={list} onRow={setCur} columns={[
              { k: 'code', t: '编号', w: 70 }, { k: 'name', t: '模型名称' }, { k: 'nav', t: '所属导航', r: m => `${m.nav1} / ${m.nav2}` }, { k: 'type', t: '类型' },
              { k: 'algorithm', t: '算法', r: m => <span className="ai-ell" title={m.algorithm}>{m.algorithm}</span> },
              { k: 'outputs', t: '输出', r: m => <span className="ai-ell" title={m.outputs}>{m.outputs}</span> },
              { k: 'phase', t: '阶段' }, { k: 'status', t: '状态', r: m => stTag(m.status) },
              { k: 'accuracy', t: '准确率', r: m => m.accuracy > 0 ? <span className="num">{(m.accuracy * 100).toFixed(0)}%</span> : <span className="muted">--</span> }]} />}
      </div></>}
    </Panel>
    {cur && <ModelDrawer m={cur} onClose={() => setCur(null)} />}
  </div>
}

const KB_CAT = { 规程: 'blue', 手册: 'green', 预案: 'red', 标准: 'yellow', 案例: 'orange' }
function KB({ list, cat, setCat, kw, setKw }) {
  const [open, setOpen] = useState(null)
  return <>
    <div className="ai-filter"><div className="row"><span className="lb">分类</span>
      {['', ...Object.keys(KB_CAT)].map(c => <span key={c} className={'chip' + (cat === c ? ' on' : '')} onClick={() => setCat(c)}>{c || '全部'}</span>)}
      <input className="ipt" style={{ marginLeft: 'auto', width: 300 }} placeholder="检索：如 总氮超标 / 鼓风机振动 / 有限空间" value={kw} onChange={e => setKw(e.target.value)} /></div>
      <div className="muted" style={{ fontSize: 12 }}>演示版为关键词检索（二元组打分，命中标题加权）；二期接向量库做 RAG，问答答案标注出处。</div></div>
    <div style={{ flex: 1, minHeight: 0, overflow: 'auto' }}>
      {!list ? <div className="loading">加载中…</div> : !list.length ? <div className="empty">没有匹配的文档</div> :
        <div className="ai-kb">{list.map(k => <div key={k.code} className="ai-kbcard" onClick={() => setOpen(k)} style={{ cursor: 'pointer' }}>
          <div className="h"><Tag c={KB_CAT[k.category]}>{k.category}</Tag><b title={k.title}>{k.title}</b>{k.score != null && <span className="num hl" style={{ fontSize: 12 }}>相关度 {k.score.toFixed(1)}</span>}</div>
          <div className="c">{k.content}</div>
          <div className="m"><span>{k.code}</span><span>{k.version}</span><span>出处：{k.source}</span></div>
        </div>)}</div>}
    </div>
    {open && <><div className="mask" onClick={() => setOpen(null)} />
      <div className="drawer" style={{ width: 560 }}><div className="panel-h">{open.title}<div className="ext"><button className="btn ghost" onClick={() => setOpen(null)}>关闭</button></div></div>
        <div className="panel-b"><div className="ai-dsl" style={{ fontSize: 14 }}>
          {[['编号', open.code], ['分类', <Tag key="c" c={KB_CAT[open.category]}>{open.category}</Tag>], ['版本', open.version], ['出处', open.source], ['标签', open.tags]].map(([k, v]) =>
            <div key={k} className="r" style={{ padding: '8px 0' }}><span className="k">{k}</span><span className="v">{v}</span></div>)}</div>
          <div style={{ marginTop: 14, lineHeight: 1.9, fontSize: 15, color: '#eaf6ff' }}>{open.content}</div></div></div></>}
  </>
}

function ModelCard({ m, onClick }) {
  const acc = m.accuracy > 0 ? m.accuracy : null
  return <div className={'ai-mcard ' + m.status} onClick={onClick}>
    <div className="h"><span className="code num">{m.code}</span><b title={m.name}>{m.name}</b>{stTag(m.status)}</div>
    <div className="nav">{m.nav1} / {m.nav2} · {m.type} · {m.phase}</div>
    <div className="kv"><span>算法</span><p title={m.algorithm}>{m.algorithm}</p></div>
    <div className="kv"><span>输入</span><p title={m.inputs}>{m.inputs}</p></div>
    <div className="kv"><span>输出</span><p title={m.outputs}>{m.outputs}</p></div>
    <div className="kv"><span>场景</span><p title={m.scene}>{m.scene}</p></div>
    <div className="acc"><span>准确率</span><div className="bar"><i style={{ width: (acc || 0) * 100 + '%' }} /></div><b className="num">{acc ? (acc * 100).toFixed(0) + '%' : '待评估'}</b></div>
  </div>
}

function ModelDrawer({ m, onClose }) {
  return <><div className="mask" onClick={onClose} />
    <div className="drawer" style={{ width: 520 }}><div className="panel-h">{m.code} · {m.name}<div className="ext"><button className="btn ghost" onClick={onClose}>关闭</button></div></div>
      <div className="panel-b ai-dsl" style={{ fontSize: 14 }}>
        {[['所属导航', `${m.nav1} / ${m.nav2}`], ['模型类型', m.type], ['建设阶段', m.phase], ['状态', stTag(m.status)], ['核心算法', m.algorithm], ['输入数据', m.inputs], ['输出结果', m.outputs], ['应用场景', m.scene],
          ['准确率', m.accuracy > 0 ? `${(m.accuracy * 100).toFixed(1)}%` : '待评估']].map(([k, v]) =>
          <div key={k} className="r" style={{ padding: '10px 0' }}><span className="k">{k}</span><span className="v">{v}</span></div>)}
      </div></div></>
}
