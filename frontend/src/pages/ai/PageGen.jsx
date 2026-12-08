import React, { useEffect, useMemo, useState } from 'react'
import { api } from '../../api'
import { useApp } from '../../ctx'
import { Chart, Panel, Tag } from '../../components/ui'
import { aiApi } from './api'
import { ConfBar, EngineBadge, Kpis, PageAbility, ResultTable, chartOption, limitMap, rangeText, tm } from './common'
import './ai.css'

const EXAMPLES = ['做一个金湖厂出水水质监控页', '各厂能耗对比看板', '东湖厂进水水质大屏', '太湖湾厂药耗监控', '平江厂出水总氮监控', '生物池曝气运行看板']
const TYPE = { kpi: '指标卡', line: '趋势图', bar: '柱状图', rank: '排名图', table: '数据表' }

export default function PageGen() {
  const { me } = useApp()
  const [prompt, setPrompt] = useState(EXAMPLES[0])
  const [gen, setGen] = useState(null) // {spec, checks, mode, confidence, ms}
  const [busy, setBusy] = useState(false)
  const [err, setErr] = useState('')
  const [pages, setPages] = useState(null)
  const [curId, setCurId] = useState(null)
  const [name, setName] = useState('')
  const [msg, setMsg] = useState('')
  const [showJson, setShowJson] = useState(false)
  const [defs, setDefs] = useState([])
  const limits = useMemo(() => limitMap(defs), [defs])

  const loadPages = () => aiApi.pages().then(setPages).catch(() => setPages([]))
  useEffect(() => { loadPages(); api.metricDefs().then(setDefs).catch(() => {}) }, [])

  const generate = async p => {
    const q = (p ?? prompt).trim()
    if (!q || busy) return
    setPrompt(q); setBusy(true); setErr(''); setMsg(''); setCurId(null)
    try {
      const r = await aiApi.pageGen(q)
      await new Promise(ok => setTimeout(ok, 600))
      setGen({ ...r, prompt: q }); setName(r.spec.title)
    } catch (e) { setGen(null); setErr(e.message) } finally { setBusy(false) }
  }
  const save = async () => {
    try {
      const pg = await aiApi.pageSave({ name, prompt: gen.prompt, spec: JSON.stringify(gen.spec) })
      setMsg(`✓ 已保存「${pg.name}」`); setCurId(pg.id); loadPages()
    } catch (e) { setMsg('保存失败：' + e.message) }
  }
  const open = pg => {
    try { const sp = JSON.parse(pg.spec); setGen({ spec: sp, prompt: pg.prompt, saved: pg }); setCurId(pg.id); setName(pg.name); setMsg(''); setErr('') } catch { setErr('页面配置损坏') }
  }
  const del = async (pg, e) => {
    e.stopPropagation()
    if (!window.confirm(`删除页面「${pg.name}」？`)) return
    try { await aiApi.pageDelete(pg.id); loadPages(); if (curId === pg.id) { setGen(null); setCurId(null) } } catch (er) { alert(er.message) }
  }

  const sp = gen?.spec
  const okAll = gen?.checks ? gen.checks.every(c => c.ok) : true
  return <div className="grid" style={{ gridTemplateColumns: '400px 1fr' }}>
    <div className="grid" style={{ gridTemplateRows: 'auto 1fr 260px', minHeight: 0 }}>
      <Panel title={<>一句话生成页面<EngineBadge /></>} className="ai-gen">
        <textarea className="ipt" value={prompt} placeholder="描述你要的监控看板，例如：做一个金湖厂出水水质监控页" onChange={e => setPrompt(e.target.value)}
          onKeyDown={e => e.key === 'Enter' && (e.ctrlKey || e.metaKey) && generate()} />
        <div className="flex" style={{ margin: '8px 0', justifyContent: 'space-between' }}>
          <span className="muted" style={{ fontSize: 12 }}>大模型输出页面 JSON，组件绑定指标 DSL</span>
          <button className="btn" disabled={busy || !prompt.trim()} onClick={() => generate()}>{busy ? '生成中…' : '✦ 生成页面'}</button></div>
        <div className="ai-chips">{EXAMPLES.map(x => <span key={x} className="chip" onClick={() => generate(x)}>{x}</span>)}</div>
      </Panel>
      <Panel title="生成结果校验" ext={gen?.checks && <Tag c={okAll ? 'green' : 'red'}>{okAll ? '全部通过' : '存在未通过组件'}</Tag>}>
        {!gen ? <div className="empty">{err ? <span style={{ color: 'var(--red)' }}>{err}</span> : '生成后在这里查看口径校验与权限检查'}</div> : <>
          {gen.checks ? <>
            <div className="ai-dsl" style={{ marginTop: 0 }}>
              <div className="r"><span className="k">生成方式</span><span className="v">{gen.mode === 'llm' ? '大模型生成' : '规则兜底（识别厂名 + 主题关键词，套 2×2 模板）'}</span></div>
              <div className="r"><span className="k">布局</span><span className="v">{sp.cols} 列 × {sp.rows} 行 · {sp.components.length} 个组件 · 耗时 {gen.ms} ms</span></div>
            </div>
            <ConfBar v={gen.confidence} label="生成置信度" />
            <div className="ai-checks">{gen.checks.map(c => <div key={c.id} className="ai-check"><b className={c.ok ? 'ok' : 'no'}>{c.ok ? '✓' : '✗'}</b>
              <span><i>{c.title}</i>　{c.msg}</span></div>)}</div>
            <div className="ai-confirm" style={{ color: '#9cc9f0', borderColor: 'rgba(0,170,255,.35)', background: 'transparent' }}>每个组件的指标须在语义层登记、厂站须在当前数据权限内，校验通过才取数；页面 JSON 不含 SQL。</div>
          </> : <div className="ai-dsl" style={{ marginTop: 0 }}>
            <div className="r"><span className="k">已保存页面</span><span className="v">{gen.saved?.name}</span></div>
            <div className="r"><span className="k">原始描述</span><span className="v">{gen.prompt}</span></div>
            <div className="r"><span className="k">创建</span><span className="v">{gen.saved?.creator} · {tm(gen.saved?.createdAt)}</span></div>
            <div className="r"><span className="k">说明</span><span className="v">按当前组织视角与数据权限实时取数</span></div></div>}
        </>}
      </Panel>
      <Panel title="已保存页面" ext={<span>{pages?.length ?? 0} 个</span>} className="ai-plist">
        {!pages ? <div className="loading">加载中…</div> : !pages.length ? <div className="empty">还没有保存的页面</div> : pages.map(pg =>
          <div key={pg.id} className={'it' + (curId === pg.id ? ' on' : '')} onClick={() => open(pg)}>
            <b title={pg.prompt}>{pg.name}</b><span>{pg.comps} 组件 · {pg.creator}</span>
            {(pg.creator === me?.user?.name || me?.user?.role?.code === 'admin') && <span className="del" onClick={e => del(pg, e)}>删除</span>}</div>)}
      </Panel>
    </div>

    <Panel title="页面预览" ext={<>{sp ? <>
      <input className="ipt" style={{ width: 260 }} value={name} onChange={e => setName(e.target.value)} />
      <button className="btn ghost" onClick={() => setShowJson(!showJson)}>{showJson ? '隐藏' : '查看'}页面 JSON</button>
      {gen.checks && <button className="btn" disabled={!okAll || !name.trim()} onClick={save}>保存页面</button>}
      {msg && <span className={msg.startsWith('✓') ? 'ok' : 'no'}>{msg}</span>}</> : <PageAbility nav2="页面生成" />}</>} bodyStyle={{ padding: 12 }}>
      {busy ? <div className="ai-empty-canvas"><span className="spin" style={{ width: 28, height: 28 }} /><div className="big">正在理解需求并编排组件…</div><div>识别厂站 → 匹配指标语义层 → 选择布局模板 → 生成组件 DSL → 权限校验</div></div>
        : !sp ? <div className="ai-empty-canvas"><div className="big">一句话 · 生成监控看板</div><div>在左侧输入描述或点击示例，生成的页面会在这里实时渲染</div></div>
          : showJson ? <pre className="ai-raw" style={{ height: '100%', maxHeight: 'none', margin: 0 }}>{JSON.stringify(sp, null, 2)}</pre>
            : <PageRender spec={sp} limits={limits} />}
    </Panel>
  </div>
}

// 通用页面渲染器：按 spec 栅格摆放组件，每个组件按自己的 DSL 取数（经后端权限校验）
export function PageRender({ spec, limits }) {
  return <div className="ai-canvas">
    <div className="cv-h"><h3>{spec.title}</h3><span>{spec.desc}</span></div>
    <div className="cv-b" style={{ gridTemplateColumns: `repeat(${spec.cols},minmax(0,1fr))`, gridTemplateRows: `repeat(${spec.rows},minmax(0,1fr))` }}>
      {spec.components.map((c, i) => <Comp key={c.id + JSON.stringify(c.dsl)} c={c} i={i} limits={limits} />)}
    </div>
  </div>
}

function Comp({ c, i, limits }) {
  const [r, setR] = useState(null)
  const [err, setErr] = useState('')
  useEffect(() => { api.metricQuery(c.dsl).then(setR).catch(e => setErr(e.message)) }, [c])
  const opt = useMemo(() => r && c.type !== 'kpi' && c.type !== 'table' ? chartOption(r, limits, c.type) : null, [r, c, limits])
  return <Panel title={c.title} ext={<><Tag c="blue">{TYPE[c.type]}</Tag><span>{rangeText(c.dsl.timeRange)}</span></>}
    style={{ gridColumn: `${c.x + 1} / span ${c.w}`, gridRow: `${c.y + 1} / span ${c.h}`, animationDelay: i * 0.08 + 's' }}>
    {err ? <div className="empty" style={{ color: 'var(--red)' }}>{err}</div> : !r ? <div className="loading">取数中…</div> : !r.rows.length ? <div className="empty">该时间范围内没有数据</div>
      : c.type === 'kpi' ? <div style={{ height: '100%', display: 'flex', alignItems: 'center' }}><div style={{ width: '100%' }}><Kpis result={r} /></div></div>
        : c.type === 'table' ? <ResultTable result={c.dsl.groupBy === 'time' ? { ...r, rows: [...r.rows].sort((a, b) => String(b.dim).localeCompare(String(a.dim))) } : r} limits={limits} />
          : opt ? <Chart option={opt} /> : <ResultTable result={r} limits={limits} />}
  </Panel>
}
