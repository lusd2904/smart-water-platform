// T42-04 供水管网真实工程画像校准与外部 GIS CSV 质检工作台
// 1. 外部 GIS CSV 质检工作台：支持拖拽/选择 .csv 预览前 2000 行或粘贴样本，跨省坐标 HTTP 400 防污染拦截、DN/材质分布、软删率与埋深分位
// 2. 苏州现网管道工程画像与更新改造：多年代/多材质/埋深与老旧风险分台账，支持高风险管段一键派发改造工单
import React, { useMemo, useRef, useState } from 'react'
import {
  biz, useLoad, useQS, useAct, useBiz, BizIcon, Card, Stat, Tag, Btn, Tabs, Table, Pager, Drawer,
  Field, Input, Area, Select, Check, PlantSelect, Search, FilterBar, BizChart, toast, fmtN, fmtT,
} from './kit'

function sortFocusTop(list, focusId) {
  if (!focusId || !Array.isArray(list) || !list.length) return list || []
  const hit = list.filter(x => Number(x?.id) === focusId)
  if (!hit.length) return list
  return [...hit, ...list.filter(x => Number(x?.id) !== focusId)]
}

function FocusBadge({ id, focusId }) {
  return focusId > 0 && Number(id) === focusId ? <Tag c="blue" dot>当前定位</Tag> : null
}

const PAGE_SIZE = 15
const MAX_PREVIEW_LINES = 2000

const MODE_META = {
  benchmark: ['purple', '标杆基线'],
  audit: ['blue', '质检对标'],
  blocked: ['red', '跨省拦截'],
}

const SAMPLE_CHANGFENG_CSV = [
  '"line_code","deleted","ds","line_texture","lay_way","line_length","start_point","end_point","start_well_deep","end_well_deep","location"',
  '"CFX-GS-GX-0001","1","200","1","2","22.8","CFX-N01","CFX-N02","0.55","0.45","LINESTRING(117.088032 32.085589, 117.088135 32.085710)"',
  '"CFX-GS-GX-0002","1","110","1","2","17.4","CFX-N02","CFX-N03","0.48","0.50","LINESTRING(117.086932 32.071836, 117.087065 32.071981)"',
  '"CFX-GS-GX-0003","0","110","1","2","36.5","CFX-N10","CFX-N11","0.62","0.70","LINESTRING(117.079441 32.212700, 117.079888 32.212950)"',
  '"CFX-GS-GX-0004","0","200","11","2","84.2","CFX-N11","CFX-N12","0.75","0.95","LINESTRING(117.079888 32.212950, 117.081200 32.213400)"',
  '"CFX-GS-GX-0005","0","400","11","2","142.0","CFX-N12","CFX-N13","1.10","1.50","LINESTRING(117.081200 32.213400, 117.083500 32.214800)"',
  '"CFX-GS-GX-0006","0","600","6","3","195.6","CFX-N13","CFX-N14","1.35","1.65","LINESTRING(117.083500 32.214800, 117.086100 32.216200)"',
].join('\n')

const SAMPLE_SUZHOU_CSV = [
  '"line_code","deleted","ds","line_texture","lay_way","line_length","start_point","end_point","start_well_deep","end_well_deep","location"',
  '"SZ-GS-GX-0101","1","150","1","2","18.0","SZ-D01","SZ-D02","0.60","0.65","LINESTRING(120.602000 31.298000, 120.603000 31.298500)"',
  '"SZ-GS-GX-0102","0","200","1","2","125.4","SZ-N01","SZ-N02","0.70","0.78","LINESTRING(120.614500 31.304200, 120.616800 31.305600)"',
  '"SZ-GS-GX-0103","0","400","11","2","260.8","SZ-N02","SZ-N03","0.95","1.22","LINESTRING(120.616800 31.305600, 120.620400 31.307900)"',
  '"SZ-GS-GX-0104","0","800","6","3","310.0","SZ-N03","SZ-N04","1.40","1.56","LINESTRING(120.620400 31.307900, 120.625100 31.310500)"',
].join('\n')

function parseDistJson(raw) {
  if (!raw) return []
  try {
    const obj = typeof raw === 'string' ? JSON.parse(raw) : raw
    if (!obj || typeof obj !== 'object') return []
    return Object.entries(obj)
      .map(([name, count]) => ({ name, count: Number(count) }))
      .filter(x => Number.isFinite(x.count) && x.count > 0)
      .sort((a, b) => b.count - a.count)
  } catch {
    return []
  }
}

function softDeleteRate(batch) {
  if (!batch) return 0
  const total = Number(batch.totalRows ?? 0)
  const del = Number(batch.deletedRows ?? 0)
  if (!Number.isFinite(total) || total <= 0) return 0
  return (del * 100) / total
}

function riskTag(score) {
  const s = Number(score ?? 0)
  if (s >= 75) return <Tag c="red" dot>高风险 {fmtN(s, 1)}</Tag>
  if (s >= 55) return <Tag c="orange" dot>中风险 {fmtN(s, 1)}</Tag>
  return <Tag c="green">低风险 {fmtN(s, 1)}</Tag>
}

function buildBarOption(title, items, color, unit = '段') {
  if (!items || !items.length) return null
  const top = items.slice(0, 12)
  return {
    tooltip: { trigger: 'axis' },
    grid: { left: 48, right: 20, top: 34, bottom: 38, containLabel: true },
    xAxis: {
      type: 'category',
      data: top.map(x => x.name),
      axisLabel: { rotate: top.length > 6 ? 20 : 0 },
    },
    yAxis: { type: 'value', name: unit },
    series: [{
      name: title,
      type: 'bar',
      barMaxWidth: 28,
      itemStyle: { color, borderRadius: [4, 4, 0, 0] },
      data: top.map(x => x.count),
    }],
  }
}

export default function PipeGisQuality() {
  const { can } = useBiz() || { can: () => true }
  const canEdit = can('archive.household.edit') || can('data.quality.fix')
  const [qs, setQs] = useQS()
  const tab = qs('tab') === 'profiles' ? 'profiles' : 'inspect'
  const focusId = Number(qs('id')) || null

  return <>
    <div className="biz-page-hd">
      <div>
        <h2 className="biz-page-t">供水管网 GIS 质检与工程画像校准</h2>
        <div className="biz-page-s">外部 GIS CSV 质检对标 · 跨省坐标防污染硬门禁（119.8~121.5°E / 30.7~32.1°N）· 苏州现网管龄材质埋深画像与改造派单</div>
      </div>
    </div>

    {focusId > 0 && (
      <div className="biz-alert" style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 10, marginBottom: 12, background: '#eff6ff', borderColor: '#bfdbfe', color: '#1e3a8a' }}>
        <span style={{ display: 'inline-flex', alignItems: 'center', gap: 6 }}>
          <BizIcon n="pin" s={15} c="#1677ff" />
          当前定位单据 <b>#{focusId}</b>
        </span>
        <Btn sm icon="x" onClick={() => setQs({ id: '' })}>清除定位</Btn>
      </div>
    )}

    <Tabs
      value={tab}
      onChange={k => setQs({ tab: k })}
      items={[
        { k: 'inspect', n: '外部 GIS CSV 质检工作台', icon: 'shield' },
        { k: 'profiles', n: '苏州现网管道工程画像与更新改造', icon: 'map' },
      ]}
    />

    {tab === 'inspect' ? <InspectWorkbenchTab canEdit={canEdit} focusId={focusId} /> : <ProfilesTab canEdit={canEdit} focusId={focusId} />}
  </>
}

// ---------------------------------------------------------------- Tab 1：外部 GIS CSV 质检工作台

function InspectWorkbenchTab({ canEdit, focusId }) {
  const fileRef = useRef(null)
  const [page, setPage] = useState(1)
  const [modeFilter, setModeFilter] = useState('')
  const [sourceName, setSourceName] = useState('zhsw_changfeng_sample.csv')
  const [csvContent, setCsvContent] = useState(SAMPLE_CHANGFENG_CSV)
  const [importToMap, setImportToMap] = useState(false)
  const [fileHint, setFileHint] = useState('')
  const [dragOver, setDragOver] = useState(false)
  const [submitting, setSubmitting] = useState(false)
  const [gateError, setGateError] = useState('')
  const [lastReport, setLastReport] = useState(null)
  const [selectedBatchId, setSelectedBatchId] = useState(null)

  const st = useLoad(
    () => biz.get('/t42-pipe-gis/batches', { mode: modeFilter, page, size: PAGE_SIZE }),
    [modeFilter, page],
  )
  const rows = st.data?.list || []
  const total = st.data?.total ?? 0
  const sum = st.data?.summary || {}
  const benchmark = sum.benchmark

  const activeBatch = useMemo(() => {
    if (lastReport?.batch && (selectedBatchId == null || selectedBatchId === lastReport.batch.id)) {
      return lastReport.batch
    }
    const found = rows.find(r => r.id === selectedBatchId)
    return found || rows[0] || benchmark || null
  }, [lastReport, rows, selectedBatchId, benchmark])

  const dnItems = useMemo(() => parseDistJson(activeBatch?.dnDistJson), [activeBatch])
  const matItems = useMemo(() => parseDistJson(activeBatch?.materialDistJson), [activeBatch])
  const dnChartOpt = useMemo(() => buildBarOption('管径分布', dnItems, '#1677ff', '段'), [dnItems])
  const matChartOpt = useMemo(() => buildBarOption('材质分布', matItems, '#0ea5e9', '段'), [matItems])

  const handleFile = file => {
    if (!file) return
    setSourceName(file.name)
    setGateError('')
    const sliceSize = Math.min(file.size, 2 * 1024 * 1024)
    const reader = new FileReader()
    reader.onload = () => {
      const text = String(reader.result ?? '')
      const lines = text.split(/\r?\n/)
      const clipped = lines.length > MAX_PREVIEW_LINES + 1
      const preview = clipped ? lines.slice(0, MAX_PREVIEW_LINES + 1).join('\n') : text
      setCsvContent(preview)
      setFileHint(
        clipped
          ? `已从 ${file.name}（${fmtN(file.size / 1048576, 2)} MB）截取表头 + 前 ${MAX_PREVIEW_LINES} 行进行质检预览`
          : `已加载 ${file.name}（共 ${lines.filter(Boolean).length} 行）`,
      )
    }
    reader.readAsText(file.slice(0, sliceSize), 'utf-8')
  }

  const runInspect = async () => {
    if (submitting) return
    if (!csvContent.trim()) {
      toast.err('请先上传或粘贴 GIS CSV 内容')
      return
    }
    setSubmitting(true)
    setGateError('')
    try {
      const res = await biz.post('/t42-pipe-gis/inspect-csv', {
        sourceName: sourceName.trim() || '外部GIS管网.csv',
        csvContent,
        importToMap,
      })
      setLastReport(res)
      if (res?.batch?.id) setSelectedBatchId(res.batch.id)
      toast.ok('GIS CSV 质检完成，已归档质检对标批次')
      st.reload()
    } catch (e) {
      const msg = e?.message || '质检校验未通过'
      setGateError(msg)
      toast.err(msg)
      st.reload()
    } finally {
      setSubmitting(false)
    }
  }

  return <>
    <div style={{ display: 'grid', gridTemplateColumns: 'repeat(4, minmax(0, 1fr))', gap: 12, marginBottom: 12 }}>
      <Stat
        k="质检归档批次"
        v={fmtN(sum.total ?? total, 0)}
        unit="批"
        sub={`对标 ${sum.auditCount ?? 0} · 拦截 ${sum.blockedCount ?? 0} · 标杆 ${sum.benchmarkCount ?? 0}`}
        icon="list"
        tone="blue"
      />
      <Stat
        k="长丰标杆有效段 / 总长"
        v={benchmark ? fmtN(benchmark.activeRows, 0) : '36,282'}
        unit="段"
        sub={benchmark ? `${fmtN(benchmark.totalLengthKm, 1)} km · 埋深 P50=${fmtN(benchmark.depthP50M, 2)}m / P90=${fmtN(benchmark.depthP90M, 2)}m` : '1,842.1 km · P50=0.70m / P90=1.50m'}
        icon="chart"
        tone="purple"
      />
      <Stat
        k="苏州坐标安全包络"
        v="119.8~121.5°E"
        sub="纬度 30.7~32.1°N · 越界导入硬拦截 HTTP 400"
        icon="shield"
        tone="green"
      />
      <Stat
        k="当前批次软删剔除率"
        v={activeBatch ? fmtN(softDeleteRate(activeBatch), 1) : '--'}
        unit="%"
        sub={activeBatch ? `有效 ${fmtN(activeBatch.activeRows, 0)} / 软删 ${fmtN(activeBatch.deletedRows, 0)} 行` : '点击下方批次查看'}
        icon="alert"
        tone={activeBatch?.mode === 'blocked' ? 'red' : 'aqua'}
      />
    </div>

    <Card
      title="外部 GIS CSV 上传与跨省防污染质检"
      sub="兼容 49 列全量导出与精简表头（自动按列名索引），自动剔除 deleted=1 软删记录并解析 WKT LINESTRING 包络"
      icon="shield"
      ext={<div style={{ display: 'flex', gap: 8 }}>
        <Btn sm onClick={() => { setSourceName('zhsw_changfeng_sample.csv'); setCsvContent(SAMPLE_CHANGFENG_CSV); setGateError(''); setFileHint('已填入长丰县样例（117.08°E, 32.08°N，含 2 条 deleted=1）') }}>
          载入长丰县样例
        </Btn>
        <Btn sm onClick={() => { setSourceName('suzhou_local_sample.csv'); setCsvContent(SAMPLE_SUZHOU_CSV); setGateError(''); setFileHint('已填入苏州本地样例（120.61°E, 31.30°N，含 1 条 deleted=1）') }}>
          载入苏州本地样例
        </Btn>
      </div>}
    >
      <div
        onDragOver={e => { e.preventDefault(); setDragOver(true) }}
        onDragLeave={() => setDragOver(false)}
        onDrop={e => {
          e.preventDefault()
          setDragOver(false)
          if (e.dataTransfer?.files?.[0]) handleFile(e.dataTransfer.files[0])
        }}
        onClick={() => fileRef.current?.click()}
        style={{
          border: '1.5px dashed ' + (dragOver ? '#1677ff' : '#cbd5e1'),
          background: dragOver ? '#eff6ff' : '#f8fafc',
          borderRadius: 10,
          padding: '12px 16px',
          marginBottom: 12,
          cursor: 'pointer',
          display: 'flex',
          alignItems: 'center',
          justifyContent: 'space-between',
          gap: 12,
        }}
      >
        <div>
          <div style={{ fontWeight: 600, fontSize: 13, color: '#0f172a' }}>点击选择或拖拽外部供水管网 .csv 文件至此（大文件自动截取前 {MAX_PREVIEW_LINES} 行预览）</div>
          <div className="biz-muted" style={{ fontSize: 12, marginTop: 2 }}>{fileHint || '支持 RFC 4180 引号嵌套与 WKT LINESTRING 坐标提取，不会修改苏州现网坐标'}</div>
        </div>
        <Btn sm kind="soft" icon="plus" onClick={e => { e.stopPropagation(); fileRef.current?.click() }}>选择 CSV</Btn>
        <input
          ref={fileRef}
          type="file"
          accept=".csv,.txt"
          style={{ display: 'none' }}
          onChange={e => {
            if (e.target.files?.[0]) handleFile(e.target.files[0])
            e.target.value = ''
          }}
        />
      </div>

      <div className="biz-form">
        <Field label="数据来源文件名">
          <Input value={sourceName} onChange={setSourceName} placeholder="例如 zhsw_water_supply_line.csv" />
        </Field>
        <Field label="地图导入开关（跨省防污染门禁测试）">
          <div style={{ paddingTop: 6 }}>
            <Check checked={importToMap} onChange={setImportToMap}>
              尝试导入苏州现网地图（外地坐标将触发 HTTP 400 硬拦截）
            </Check>
          </div>
        </Field>
        <Field label="CSV 文本内容预览" full>
          <Area rows={6} value={csvContent} onChange={setCsvContent} placeholder="粘贴或上传含 deleted, ds, line_texture, line_length, start_well_deep, end_well_deep, location 的 CSV 文本" style={{ fontFamily: 'monospace', fontSize: 12 }} />
        </Field>
      </div>

      {gateError && (
        <div className="biz-alert biz-err" style={{ marginTop: 10 }}>
          <b>跨省坐标防污染硬门禁已触发（HTTP 400）：</b>{gateError}
        </div>
      )}

      <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', marginTop: 12, gap: 12 }}>
        <span className="biz-muted" style={{ fontSize: 12 }}>
          说明：关闭导入开关时按「质检对标模式」归档统计报告；开启导入开关且坐标超出 119.8~121.5°E / 30.7~32.1°N 时服务端直接拒绝并留痕 blocked 审计记录。
        </span>
        {canEdit ? (
          <Btn kind="pri" icon="shield" loading={submitting} onClick={runInspect}>
            {importToMap ? '校验并尝试导入现网' : '执行 GIS CSV 质检'}
          </Btn>
        ) : <span className="biz-muted">只读</span>}
      </div>
    </Card>

    {activeBatch && (
      <Card
        title={`批次工程剖面：${activeBatch.sourceName}`}
        sub={`批次号 ${activeBatch.batchCode} · 总长 ${fmtN(activeBatch.totalLengthKm, 3)} km · 唯一节点 ${fmtN(activeBatch.uniqueNodeCount, 0)} 个 · 埋深 P50=${fmtN(activeBatch.depthP50M, 2)}m / P90=${fmtN(activeBatch.depthP90M, 2)}m`}
        icon="chart"
        style={{ marginTop: 12 }}
        ext={
          activeBatch.inSuzhouBbox
            ? <Tag c="green" dot>苏州包络内 ({fmtN(activeBatch.lonMin, 4)}~{fmtN(activeBatch.lonMax, 4)}°E)</Tag>
            : <Tag c="orange" dot>非苏州包络 ({fmtN(activeBatch.lonMin, 4)}~{fmtN(activeBatch.lonMax, 4)}°E, {fmtN(activeBatch.latMin, 4)}~{fmtN(activeBatch.latMax, 4)}°N)</Tag>
        }
      >
        {activeBatch.auditNote && <div className="biz-alert" style={{ marginBottom: 12 }}>{activeBatch.auditNote}</div>}
        <div className="biz-grid2">
          <div>
            <div style={{ fontWeight: 600, fontSize: 13, marginBottom: 6 }}>管径谱系分布（DN）</div>
            <BizChart option={dnChartOpt} height={250} />
          </div>
          <div>
            <div style={{ fontWeight: 600, fontSize: 13, marginBottom: 6 }}>管材材质构成</div>
            <BizChart option={matChartOpt} height={250} />
          </div>
        </div>
      </Card>
    )}

    <Card title="历次质检与标杆对照批次台账" sub="点击任意行可切换上方管径/材质分布与空间包络剖面" icon="list" style={{ marginTop: 12 }}>
      <FilterBar right={<Btn sm icon="refresh" onClick={st.reload}>刷新</Btn>}>
        <Select
          value={modeFilter}
          onChange={v => { setModeFilter(v); setPage(1) }}
          all="全部模式"
          options={[
            { v: 'benchmark', n: '标杆基线' },
            { v: 'audit', n: '质检对标' },
            { v: 'blocked', n: '跨省拦截' },
          ]}
        />
      </FilterBar>
      <Table
        loading={st.loading}
        rows={sortFocusTop(rows, focusId)}
        selected={focusId || activeBatch?.id}
        rowClass={r => focusId > 0 && Number(r.id) === focusId ? 'biz-row-on' : undefined}
        onRow={r => setSelectedBatchId(r.id)}
        empty="暂无 GIS 质检批次记录"
        columns={[
          { k: 'batchCode', t: '批次编号', w: 195, r: r => <div style={{ display: 'flex', alignItems: 'center', gap: 6, flexWrap: 'wrap' }}><span>{r.batchCode}</span><FocusBadge id={r.id} focusId={focusId} /></div> },
          { k: 'sourceName', t: '数据来源', w: 230 },
          { k: 'mode', t: '模式', w: 96, r: r => { const x = MODE_META[r.mode] || ['gray', r.mode]; return <Tag c={x[0]}>{x[1]}</Tag> } },
          { k: 'activeRows', t: '有效段/总行', num: true, w: 120, r: r => `${fmtN(r.activeRows, 0)} / ${fmtN(r.totalRows, 0)}` },
          { k: 'deletedRows', t: '软删剔除', num: true, w: 110, r: r => `${fmtN(r.deletedRows, 0)} (${fmtN(softDeleteRate(r), 1)}%)` },
          { k: 'totalLengthKm', t: '总长(km)', num: true, w: 96, r: r => fmtN(r.totalLengthKm, 2) },
          { k: 'depthP50M', t: '埋深P50/P90', w: 118, r: r => `${fmtN(r.depthP50M, 2)} / ${fmtN(r.depthP90M, 2)}m` },
          { k: 'inSuzhouBbox', t: '空间包络', w: 175, r: r => r.inSuzhouBbox ? <Tag c="green">苏州合规</Tag> : <Tag c="orange">{fmtN(r.lonMin, 2)}~{fmtN(r.lonMax, 2)}°E</Tag> },
          { k: 'createdAt', t: '归档时间', w: 145, r: r => fmtT(r.createdAt) },
        ]}
      />
      <Pager page={page} size={PAGE_SIZE} total={total} onChange={setPage} />
    </Card>
  </>
}

// ---------------------------------------------------------------- Tab 2：苏州现网管道工程画像与更新改造

function ProfilesTab({ canEdit, focusId }) {
  const [plantId, setPlantId] = useState('')
  const [material, setMaterial] = useState('')
  const [riskFilter, setRiskFilter] = useState('')
  const [kw, setKw] = useState('')
  const [page, setPage] = useState(1)
  const [editing, setEditing] = useState(null)
  const [run, busy] = useAct()

  const queryParams = useMemo(() => {
    const p = { plantId, material, kw, page, size: PAGE_SIZE }
    if (riskFilter === 'old') p.isOldPipe = 'true'
    else if (riskFilter === 'high' || riskFilter === 'medium' || riskFilter === 'low') p.riskLevel = riskFilter
    return p
  }, [plantId, material, riskFilter, kw, page])

  const st = useLoad(() => biz.get('/t42-pipe-gis/profiles', queryParams), [queryParams])
  const rows = st.data?.list || []
  const total = st.data?.total ?? 0
  const sum = st.data?.summary || {}

  const eraOpt = useMemo(() => buildBarOption('建成年份分布', sum.eraDist || [], '#1677ff', '段'), [sum.eraDist])
  const matOpt = useMemo(() => buildBarOption('现网材质构成', sum.materialDist || [], '#10b981', '段'), [sum.materialDist])

  const calibrate = () => {
    run(async () => {
      const r = await biz.post('/t42-pipe-gis/calibrate', {})
      st.reload()
      return r
    }, '已完成现网工程画像安全校准（原坐标拓扑保持不变）')
  }

  const dispatchWO = row => {
    if (row.workOrderId > 0) return
    if (!window.confirm(`确认为老旧/风险管段「${row.pipeName} (${row.pipeCode})」派发更新改造工单？（风险分 ${fmtN(row.healthRiskScore, 1)}）`)) return
    run(async () => {
      const r = await biz.post(`/t42-pipe-gis/profiles/${row.id}/to-wo`, {})
      toast.ok(`已派发改造工单 ${r?.workOrder?.code ?? ''}`)
      st.reload()
      return r
    })
  }

  const saveEdit = () => {
    if (!editing) return
    const depth = Number(editing.burialDepthM)
    if (!Number.isFinite(depth) || depth <= 0 || depth > 15) {
      toast.err('有效埋深须在 (0, 15] 米范围内')
      return
    }
    run(async () => {
      await biz.put(`/t42-pipe-gis/profiles/${editing.id}`, {
        layWay: editing.layWay,
        burialDepthM: depth,
        renovateAdvice: editing.renovateAdvice,
      })
      setEditing(null)
      st.reload()
    }, '已更新管道工程画像')
  }

  return <>
    <div style={{ display: 'grid', gridTemplateColumns: 'repeat(4, minmax(0, 1fr))', gap: 12, marginBottom: 12 }}>
      <Stat k="苏州现网管道画像" v={fmtN(sum.totalProfiles ?? 0, 0)} unit="段" sub="保持原 PathJSON 拓扑零改写" icon="map" tone="blue" />
      <Stat k="老旧管段 (≥15年)" v={fmtN(sum.oldPipeCount ?? 0, 0)} unit="段" sub="多年代谱系 2004–2023" icon="clock" tone="orange" />
      <Stat k="高风险管段 (≥70分)" v={fmtN(sum.highRiskCount ?? 0, 0)} unit="段" sub={`已派发改造工单 ${sum.dispatchedCount ?? 0} 单`} icon="alert" tone="red" />
      <Stat k="现网平均埋深" v={fmtN(sum.avgBurialDepthM ?? 0, 2)} unit="m" sub="对标长丰基线 P50=0.70m / P90=1.50m" icon="chart" tone="aqua" />
    </div>

    <div className="biz-grid2" style={{ marginBottom: 12 }}>
      <Card title="现网管龄年代分布" sub="已拆解单一 2018 年份局限" icon="chart">
        <BizChart option={eraOpt} height={220} />
      </Card>
      <Card title="现网材质结构分布" sub="球墨铸铁 / PE100 / 钢管" icon="chart">
        <BizChart option={matOpt} height={220} />
      </Card>
    </div>

    <Card title="苏州现网管道工程画像台账" sub="按工程风险分降序排列，支持高风险管段一键派发改造维修工单" icon="list">
      <FilterBar right={<>
        <Btn sm icon="refresh" onClick={st.reload}>刷新</Btn>
        {canEdit && <Btn sm kind="pri" icon="shield" loading={busy} onClick={calibrate}>校准现网工程画像</Btn>}
      </>}>
        <PlantSelect value={plantId} onChange={v => { setPlantId(v); setPage(1) }} />
        <Select
          value={material}
          onChange={v => { setMaterial(v); setPage(1) }}
          all="全部材质"
          options={['球墨铸铁', 'PE100', '钢管']}
        />
        <Select
          value={riskFilter}
          onChange={v => { setRiskFilter(v); setPage(1) }}
          all="全部风险"
          options={[
            { v: 'old', n: '老旧管段 (≥15年)' },
            { v: 'high', n: '高风险 (≥70)' },
            { v: 'medium', n: '中风险 (45~69)' },
            { v: 'low', n: '低风险 (<45)' },
          ]}
        />
        <Search value={kw} onChange={v => { setKw(v); setPage(1) }} placeholder="管段编码/名称/建议" />
      </FilterBar>

      {st.error && !st.data && <div className="biz-alert biz-err">加载失败：{st.error}</div>}
      <Table
        loading={st.loading}
        rows={sortFocusTop(rows, focusId)}
        rowClass={r => focusId > 0 && Number(r.id) === focusId ? 'biz-row-on' : undefined}
        empty="暂无管道工程画像，可点击右上角「校准现网工程画像」生成"
        columns={[
          { k: 'pipeCode', t: '管段编号', w: 135, r: r => <div style={{ display: 'flex', alignItems: 'center', gap: 6, flexWrap: 'wrap' }}><span>{r.pipeCode}</span><FocusBadge id={r.id} focusId={focusId} /></div> },
          { k: 'pipeName', t: '管段名称', w: 175 },
          { k: 'plantName', t: '所属厂站', w: 110 },
          { k: 'diameter', t: '管径', num: true, w: 80, r: r => `DN${r.diameter}` },
          { k: 'material', t: '材质', w: 96 },
          { k: 'builtYear', t: '建成年份', num: true, w: 84 },
          { k: 'layWay', t: '敷设', w: 72 },
          { k: 'burialDepthM', t: '埋深(m)', num: true, w: 82, r: r => fmtN(r.burialDepthM, 2) },
          { k: 'isOldPipe', t: '管龄判定', w: 86, r: r => r.isOldPipe ? <Tag c="orange">老旧</Tag> : <Tag c="gray">正常</Tag> },
          { k: 'healthRiskScore', t: '健康风险', w: 112, r: r => riskTag(r.healthRiskScore) },
          { k: 'renovateAdvice', t: '改造建议', w: 220 },
          { k: 'workOrderCode', t: '改造工单', w: 150, r: r => r.workOrderCode ? <Tag c="blue">{r.workOrderCode}</Tag> : <span className="biz-muted">未派单</span> },
          {
            k: 'op', t: '操作', w: 185, r: r => !canEdit ? (
              r.workOrderId > 0 ? <Tag c="green">已派单</Tag> : <span className="biz-muted">只读</span>
            ) : <div style={{ display: 'flex', gap: 6 }}>
              <Btn sm kind="soft" onClick={() => setEditing({ ...r, burialDepthM: String(r.burialDepthM ?? '') })}>编辑</Btn>
              {r.workOrderId > 0
                ? <Tag c="green">已派单</Tag>
                : <Btn sm kind="pri" loading={busy} onClick={() => dispatchWO(r)}>一键派单改造</Btn>}
            </div>,
          },
        ]}
      />
      <Pager page={page} size={PAGE_SIZE} total={total} onChange={setPage} />
    </Card>

    {editing && (
      <Drawer
        title={`编辑管道工程画像 · ${editing.pipeCode}`}
        sub={`${editing.pipeName} · DN${editing.diameter} · ${editing.material} (${editing.builtYear}年)`}
        onClose={() => setEditing(null)}
        footer={<>
          <Btn onClick={() => setEditing(null)}>取消</Btn>
          <Btn kind="pri" loading={busy} onClick={saveEdit}>保存画像</Btn>
        </>}
      >
        <div className="biz-form biz-one">
          <Field label="敷设方式" req>
            <Select
              value={editing.layWay}
              onChange={v => setEditing(x => ({ ...x, layWay: v }))}
              options={['直埋', '管沟', '顶管']}
            />
          </Field>
          <Field label="实测埋深（m）" req hint="合法区间 (0, 15]，保存后将自动重算风险分">
            <Input
              type="number"
              step="0.01"
              value={editing.burialDepthM}
              onChange={v => setEditing(x => ({ ...x, burialDepthM: v }))}
            />
          </Field>
          <Field label="改造工程建议" full>
            <Area
              rows={4}
              value={editing.renovateAdvice}
              onChange={v => setEditing(x => ({ ...x, renovateAdvice: v }))}
            />
          </Field>
        </div>
      </Drawer>
    )}
  </>
}
