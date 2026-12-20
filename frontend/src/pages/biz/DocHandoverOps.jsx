// T45-04：工程竣工图纸与工艺规程 SOP 版本库 + 工程数字化移交四项齐套验收归档
import React, { useMemo, useState } from 'react'
import {
  biz, useLoad, useQS, useAct, useBiz, usePlants, BizIcon, Card, Stat, Tag, Btn, Tabs, Table, Pager,
  Modal, Drawer, Field, Input, Area, Select, PlantSelect, Search, FilterBar, Check,
  BizChart, fmtT,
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
import { exportCsv } from './ReportMonthly'

const NUM_STYLE = { fontVariantNumeric: 'tabular-nums' }

const DOC_CATS = ['工艺规程', '设备手册', '竣工图纸', '应急预案', '安全制度']
const DOC_STATUS = {
  draft: ['blue', '草稿'],
  published: ['green', '已发布生效'],
  superseded: ['gray', '已替代'],
}
const HO_STATUS = {
  preparing: ['blue', '筹备中'],
  submitted: ['orange', '待验收归档'],
  archived: ['green', '已终验归档'],
}

const statusBadge = (dict, code) => {
  const item = dict[code] || ['gray', code || '--']
  return <Tag c={item[0]} dot>{item[1]}</Tag>
}

const numText = v => (v == null || v === '' || Number.isNaN(Number(v)) ? '--' : v)

const HANDOVER_ITEMS = [
  ['hasAsBuiltDrawings', '竣工图纸'],
  ['hasEquipLedger', '设备台账'],
  ['hasIoPointTable', '点位表'],
  ['hasTwin3dModel', '3D/BIM模型'],
]

function completenessOf(row) {
  let ok = 0
  HANDOVER_ITEMS.forEach(([k]) => { if (row?.[k]) ok++ })
  return { ok, total: 4, pct: Math.round((ok / 4) * 100) }
}

export default function DocHandoverOps() {
  const { can } = useBiz() || { can: () => true }
  const canEdit = can('archive.household.edit') || can('config.edit')
  const [qs, setQs] = useQS()
  const tab = qs('tab') === 'handover' ? 'handover' : 'docs'
  const focusId = Number(qs('id')) || null
  const plants = usePlants()
  const [plantId, setPlantId] = useState('')
  const ov = useLoad(() => biz.get('/t45-safety-doc/overview', { plantId }), [plantId])
  const d = ov.data

  return <>
    {focusId > 0 && (
      <div className="biz-alert" style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 10, marginBottom: 12, background: '#eff6ff', borderColor: '#bfdbfe', color: '#1e3a8a' }}>
        <span style={{ display: 'inline-flex', alignItems: 'center', gap: 6 }}>
          <BizIcon n="pin" s={15} c="#1677ff" />
          当前定位单据 <b>#{focusId}</b>
        </span>
        <Btn sm icon="x" onClick={() => setQs({ id: '' })}>清除定位</Btn>
      </div>
    )}
    <div className="biz-stats" style={{ marginBottom: 14 }}>
      <Stat
        k="已发布生效规程/图纸"
        v={d?.docs?.published ?? '--'}
        unit="份"
        icon="book"
        tone="green"
        sub={d?.docs ? `草稿 ${numText(d.docs.draft)} · 已替代 ${numText(d.docs.superseded)}` : '加载中'}
        onClick={() => setQs({ tab: 'docs' })}
      />
      <Stat
        k="技术文档版本总数"
        v={d?.docs?.total ?? '--'}
        unit="份"
        icon="file"
        tone="blue"
        sub="支持版本派生与旧版替代留痕"
        onClick={() => setQs({ tab: 'docs' })}
      />
      <Stat
        k="数字化移交待验收"
        v={d?.handover?.submitted ?? '--'}
        unit="项"
        icon="clipboard"
        tone="orange"
        color={(d?.handover?.submitted ?? 0) > 0 ? '#d97706' : undefined}
        sub={d?.handover ? `筹备中 ${numText(d.handover.preparing)}` : '加载中'}
        onClick={() => setQs({ tab: 'handover' })}
      />
      <Stat
        k="已完成终验归档"
        v={d?.handover?.archived ?? '--'}
        unit="项"
        icon="folder"
        tone="aqua"
        sub={d?.handover ? `移交清单总数 ${numText(d.handover.total)}` : '加载中'}
        onClick={() => setQs({ tab: 'handover' })}
      />
    </div>

    <Tabs
      value={tab}
      onChange={t => setQs({ tab: t })}
      items={[
        { k: 'docs', n: '工艺规程与竣工图纸版本库', icon: 'book', c: d?.docs?.draft },
        { k: 'handover', n: '工程数字化移交四项齐套验收', icon: 'layers', c: d?.handover?.submitted },
      ]}
    />

    {tab === 'docs' && (
      <DocsTab
        plants={plants}
        plantId={plantId}
        setPlantId={setPlantId}
        chartRows={d?.charts?.docsByCategory || []}
        onChanged={ov.reload}
        canEdit={canEdit}
        focusId={focusId}
      />
    )}
    {tab === 'handover' && (
      <HandoverTab
        plants={plants}
        plantId={plantId}
        setPlantId={setPlantId}
        onChanged={ov.reload}
        canEdit={canEdit}
        focusId={focusId}
      />
    )}
  </>
}

// ---------------------------------------------------------------- Tab 1: 工艺规程与竣工图纸版本库

function DocsTab({ plants, plantId, setPlantId, chartRows, onChanged, canEdit, focusId }) {
  const [category, setCategory] = useState('')
  const [status, setStatus] = useState('')
  const [kw, setKw] = useState('')
  const [page, setPage] = useState(1)
  const size = 12
  const st = useLoad(
    () => biz.get('/t45-safety-doc/tech-docs', { plantId, category, status, kw, page, size }),
    [plantId, category, status, kw, page],
  )
  const [run, busy] = useAct()
  const [editRow, setEditRow] = useState(null) // null | {mode:'create'|'edit', data}
  const [forkRow, setForkRow] = useState(null)
  const [detailRow, setDetailRow] = useState(null)

  const [form, setForm] = useState({
    plantId: '', docCode: '', versionTag: 'v1.0', title: '', category: '工艺规程', author: '', summary: '', fileRef: '',
  })
  const [forkForm, setForkForm] = useState({ versionTag: '', summary: '', fileRef: '' })

  const historySt = useLoad(
    () => detailRow ? biz.get('/t45-safety-doc/tech-docs', { docCode: detailRow.docCode, size: 50 }) : Promise.resolve(null),
    [detailRow?.docCode],
  )

  const chartOption = useMemo(() => {
    if (!chartRows?.length) return null
    return {
      legend: { show: false },
      grid: { left: 42, right: 20, top: 20, bottom: 28 },
      xAxis: { type: 'category', data: chartRows.map(x => x.category) },
      yAxis: { type: 'value', minInterval: 1 },
      series: [
        { name: '文档版本数', type: 'bar', data: chartRows.map(x => x.count), itemStyle: { color: '#1677ff', borderRadius: [4, 4, 0, 0] }, barMaxWidth: 38 },
      ],
    }
  }, [chartRows])

  const openCreate = () => {
    setForm({
      plantId: plantId || (plants[0] ? String(plants[0].id) : ''),
      docCode: '', versionTag: 'v1.0', title: '', category: '工艺规程', author: '', summary: '', fileRef: '',
    })
    setEditRow({ mode: 'create' })
  }

  const openEdit = row => {
    setForm({
      plantId: String(row.plantId),
      docCode: row.docCode,
      versionTag: row.versionTag,
      title: row.title,
      category: row.category,
      author: row.author || '',
      summary: row.summary || '',
      fileRef: row.fileRef || '',
    })
    setEditRow({ mode: 'edit', data: row })
  }

  const submitForm = async () => {
    if (editRow?.mode === 'edit') {
      const r = await run(() => biz.put(`/t45-safety-doc/tech-docs/${editRow.data.id}`, {
        title: form.title,
        category: form.category,
        author: form.author,
        summary: form.summary,
        fileRef: form.fileRef,
      }), '草稿文档已更新')
      if (r) {
        setEditRow(null)
        st.reload()
        onChanged?.()
      }
    } else {
      const r = await run(() => biz.post('/t45-safety-doc/tech-docs', {
        plantId: Number(form.plantId),
        docCode: form.docCode,
        versionTag: form.versionTag,
        title: form.title,
        category: form.category,
        author: form.author,
        summary: form.summary,
        fileRef: form.fileRef,
      }), '已新建技术文档草稿')
      if (r) {
        setEditRow(null)
        st.reload()
        onChanged?.()
      }
    }
  }

  const doPublish = async row => {
    if (!window.confirm(`确认发布「${row.title} (${row.versionTag})」？同编码旧版已发布文档将自动置为已替代。`)) return
    const r = await run(() => biz.post(`/t45-safety-doc/tech-docs/${row.id}/publish`, {}), '已发布生效并替代旧版本')
    if (r) {
      st.reload()
      onChanged?.()
    }
  }

  const openFork = row => {
    setForkForm({ versionTag: '', summary: row.summary || '', fileRef: row.fileRef || '' })
    setForkRow(row)
  }

  const submitFork = async () => {
    if (!forkRow) return
    const r = await run(() => biz.post(`/t45-safety-doc/tech-docs/${forkRow.id}/fork`, forkForm), '已派生新版本草稿')
    if (r) {
      setForkRow(null)
      st.reload()
      onChanged?.()
    }
  }

  const doExport = () => {
    const rows = st.data?.list || []
    exportCsv('工艺规程与竣工图纸版本库.csv',
      ['文档编码', '版本', '厂站', '标题', '分类', '编写人', '发布人', '发布时间', '文件引用', '状态'],
      rows.map(r => [
        r.docCode, r.versionTag, r.plantName || r.plantId, r.title, r.category,
        r.author || '--', r.publishedBy || '--', fmtT(r.publishedAt), r.fileRef || '--', DOC_STATUS[r.status]?.[1] || r.status,
      ]))
  }

  const columns = [
    { k: 'docCode', t: '文档编码', w: 185, r: r => <div style={{ display: 'flex', alignItems: 'center', gap: 6, flexWrap: 'wrap' }}><span style={NUM_STYLE}>{r.docCode}</span><FocusBadge id={r.id} focusId={focusId} /></div> },
    { k: 'versionTag', t: '版本', w: 80, r: r => <Tag c={r.status === 'published' ? 'green' : r.status === 'draft' ? 'blue' : 'gray'}>{r.versionTag}</Tag> },
    { k: 'plantName', t: '厂站', w: 105, r: r => r.plantName || '--' },
    { k: 'title', t: '标题', r: r => <b>{r.title}</b> },
    { k: 'category', t: '分类', w: 100, r: r => <Tag c="purple">{r.category}</Tag> },
    { k: 'author', t: '编写人', w: 95, r: r => r.author || '--' },
    { k: 'publishedAt', t: '发布人 / 时间', w: 165, r: r => r.publishedAt ? <div>{r.publishedBy || '--'}<div className="biz-muted" style={{ fontSize: 12, ...NUM_STYLE }}>{fmtT(r.publishedAt)}</div></div> : <span className="biz-muted">--</span> },
    { k: 'status', t: '状态', w: 110, r: r => statusBadge(DOC_STATUS, r.status) },
    {
      k: 'op', t: '操作', w: 235, fixed: 'right',
      r: r => <div style={{ display: 'flex', gap: 6 }}>
        <Btn sm icon="eye" onClick={() => setDetailRow(r)}>详情</Btn>
        {canEdit && r.status === 'draft' && <Btn sm onClick={() => openEdit(r)}>编辑</Btn>}
        {canEdit && r.status === 'draft' && <Btn sm kind="ok" loading={busy} onClick={() => doPublish(r)}>发布</Btn>}
        {canEdit && <Btn sm kind="soft" onClick={() => openFork(r)}>派生新版</Btn>}
      </div>,
    },
  ]

  return <>
    <Card title="技术文档分类分布" icon="chart" style={{ marginBottom: 14 }}>
      <BizChart option={chartOption} height={190} />
    </Card>
    <div className="biz-alert" style={{ marginBottom: 12 }}>
      版本控制硬门禁：已发布（published）或已替代（superseded）文档严禁直接修改，须点击「派生新版（fork）」生成草稿后修订并发布；发布时事务内自动替代同编码旧版。
    </div>
    <Card title="工程竣工图纸与工艺规程 SOP 版本库" icon="book" flush>
      <div style={{ padding: '12px 16px 0' }}>
        <FilterBar right={<>
          <Btn icon="refresh" onClick={() => { st.reload(); onChanged?.() }}>刷新</Btn>
          <Btn onClick={doExport}>导出 CSV</Btn>
          {canEdit && <Btn kind="pri" icon="plus" onClick={openCreate}>新建文档</Btn>}
        </>}>
          <PlantSelect value={plantId} onChange={v => { setPlantId(v); setPage(1) }} plants={plants} />
          <Select value={category} onChange={v => { setCategory(v); setPage(1) }} all="全部分类" options={DOC_CATS} />
          <Select value={status} onChange={v => { setStatus(v); setPage(1) }} all="全部状态" options={[{ v: 'draft', n: '草稿' }, { v: 'published', n: '已发布生效' }, { v: 'superseded', n: '已替代' }]} />
          <Search value={kw} onChange={v => { setKw(v); setPage(1) }} placeholder="编码 / 标题 / 版本" />
        </FilterBar>
      </div>
      <Table columns={columns} rows={sortFocusTop(st.data?.list, focusId)}
        rowClass={r => focusId > 0 && Number(r.id) === focusId ? 'biz-row-on' : undefined}
        loading={st.loading} empty="暂无技术文档记录" />
      <div style={{ padding: '8px 16px 12px' }}>
        <Pager page={page} size={size} total={st.data?.total} onChange={setPage} />
      </div>
    </Card>

    {editRow && (
      <Modal
        title={editRow.mode === 'edit' ? `编辑文档草稿 · ${editRow.data.docCode} (${editRow.data.versionTag})` : '新建技术文档草稿'}
        onClose={() => setEditRow(null)}
        footer={<>
          <Btn onClick={() => setEditRow(null)}>取消</Btn>
          <Btn kind="pri" loading={busy} onClick={submitForm}>保存草稿</Btn>
        </>}
      >
        <div className="biz-grid2">
          {editRow.mode === 'create' && <>
            <Field label="所属厂站" req><PlantSelect value={form.plantId} onChange={v => setForm(x => ({ ...x, plantId: v }))} all={false} plants={plants} /></Field>
            <Field label="文档分类" req><Select value={form.category} onChange={v => setForm(x => ({ ...x, category: v }))} options={DOC_CATS} /></Field>
            <Field label="文档编码（留空自动生成）"><Input value={form.docCode} onChange={v => setForm(x => ({ ...x, docCode: v }))} placeholder="如：SOP-MBR-002" /></Field>
            <Field label="版本号"><Input value={form.versionTag} onChange={v => setForm(x => ({ ...x, versionTag: v }))} placeholder="如：v1.0" /></Field>
          </>}
          {editRow.mode === 'edit' && (
            <Field label="文档分类" req><Select value={form.category} onChange={v => setForm(x => ({ ...x, category: v }))} options={DOC_CATS} /></Field>
          )}
          <Field label="编写人"><Input value={form.author} onChange={v => setForm(x => ({ ...x, author: v }))} placeholder="默认当前操作人" /></Field>
          <Field label="文档标题" req full><Input value={form.title} onChange={v => setForm(x => ({ ...x, title: v }))} placeholder="请输入规范完整的规程/图纸标题" /></Field>
          <Field label="文件引用路径 / 归档地址" full><Input value={form.fileRef} onChange={v => setForm(x => ({ ...x, fileRef: v }))} placeholder="/docs/sop/xxx_v1.0.pdf" /></Field>
          <Field label="修订摘要 / 内容说明" full><Area rows={3} value={form.summary} onChange={v => setForm(x => ({ ...x, summary: v }))} placeholder="说明本次版本要点" /></Field>
        </div>
      </Modal>
    )}

    {forkRow && (
      <Modal
        title={`派生新版本 · ${forkRow.docCode}`}
        onClose={() => setForkRow(null)}
        footer={<>
          <Btn onClick={() => setForkRow(null)}>取消</Btn>
          <Btn kind="pri" loading={busy} onClick={submitFork}>派生草稿</Btn>
        </>}
      >
        <div className="biz-muted" style={{ marginBottom: 10 }}>
          基线版本：{forkRow.versionTag}（{forkRow.title}）
        </div>
        <div className="biz-grid2">
          <Field label="新版本号（留空自动递增）" full><Input value={forkForm.versionTag} onChange={v => setForkForm(x => ({ ...x, versionTag: v }))} placeholder="如：v2.1" /></Field>
          <Field label="新文件引用路径" full><Input value={forkForm.fileRef} onChange={v => setForkForm(x => ({ ...x, fileRef: v }))} /></Field>
          <Field label="修订说明" full><Area rows={3} value={forkForm.summary} onChange={v => setForkForm(x => ({ ...x, summary: v }))} /></Field>
        </div>
      </Modal>
    )}

    {detailRow && (
      <Drawer title={`${detailRow.docCode} · ${detailRow.versionTag}`} sub={detailRow.title} onClose={() => setDetailRow(null)} width={580}>
        <div className="biz-kv">
          <div><span>所属厂站</span><b>{detailRow.plantName || '--'}</b></div>
          <div><span>版本状态</span>{statusBadge(DOC_STATUS, detailRow.status)}</div>
          <div><span>文档分类</span><b>{detailRow.category}</b></div>
          <div><span>编写人</span><b>{detailRow.author || '--'}</b></div>
          <div><span>发布人</span><b>{detailRow.publishedBy || '--'}</b></div>
          <div><span>发布时间</span><b style={NUM_STYLE}>{fmtT(detailRow.publishedAt, true)}</b></div>
        </div>
        <div style={{ marginTop: 14 }}>
          <div className="biz-muted" style={{ marginBottom: 4 }}>文件引用路径</div>
          <div style={{ padding: '8px 12px', borderRadius: 6, background: '#f8fafc', border: '1px solid #e2e8f0', wordBreak: 'break-all', ...NUM_STYLE }}>
            {detailRow.fileRef || '--'}
          </div>
        </div>
        <div style={{ marginTop: 14 }}>
          <div className="biz-muted" style={{ marginBottom: 4 }}>修订摘要</div>
          <div style={{ padding: 12, borderRadius: 6, background: '#f8fafc', border: '1px solid #e2e8f0', minHeight: 60 }}>
            {detailRow.summary || '暂无摘要说明'}
          </div>
        </div>
        <div style={{ marginTop: 18 }}>
          <div style={{ fontWeight: 600, marginBottom: 8 }}>同编码版本历史（{detailRow.docCode}）</div>
          <div style={{ display: 'flex', flexDirection: 'column', gap: 8 }}>
            {(historySt.data?.list || []).map(v => (
              <div key={v.id} style={{ padding: 10, borderRadius: 8, border: '1px solid #e2e8f0', background: v.id === detailRow.id ? '#eff6ff' : '#fff' }}>
                <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', marginBottom: 4 }}>
                  <span style={{ fontWeight: 600, ...NUM_STYLE }}>{v.versionTag}</span>
                  {statusBadge(DOC_STATUS, v.status)}
                </div>
                <div className="biz-muted" style={{ fontSize: 12 }}>{v.summary || '无修订说明'}</div>
                <div className="biz-muted" style={{ fontSize: 12, marginTop: 4 }}>
                  编写：{v.author || '--'} · 发布：{v.publishedBy || '--'} {v.publishedAt ? `(${fmtT(v.publishedAt)})` : ''}
                </div>
              </div>
            ))}
          </div>
        </div>
      </Drawer>
    )}
  </>
}

// ---------------------------------------------------------------- Tab 2: 工程数字化移交四项齐套验收

function HandoverTab({ plants, plantId, setPlantId, onChanged, canEdit, focusId }) {
  const [status, setStatus] = useState('')
  const [kw, setKw] = useState('')
  const [page, setPage] = useState(1)
  const size = 12
  const st = useLoad(
    () => biz.get('/t45-safety-doc/handovers', { plantId, status, kw, page, size }),
    [plantId, status, kw, page],
  )
  const [run, busy] = useAct()
  const [editRow, setEditRow] = useState(null) // null | {mode:'create'|'edit', data}
  const [form, setForm] = useState({
    plantId: '', projectCode: '', projectName: '',
    hasAsBuiltDrawings: false, hasEquipLedger: false, hasIoPointTable: false, hasTwin3dModel: false,
    checklistNote: '',
  })

  const openCreate = () => {
    setForm({
      plantId: plantId || (plants[0] ? String(plants[0].id) : ''),
      projectCode: '', projectName: '',
      hasAsBuiltDrawings: false, hasEquipLedger: false, hasIoPointTable: false, hasTwin3dModel: false,
      checklistNote: '',
    })
    setEditRow({ mode: 'create' })
  }

  const openEdit = row => {
    setForm({
      plantId: String(row.plantId),
      projectCode: row.projectCode,
      projectName: row.projectName,
      hasAsBuiltDrawings: !!row.hasAsBuiltDrawings,
      hasEquipLedger: !!row.hasEquipLedger,
      hasIoPointTable: !!row.hasIoPointTable,
      hasTwin3dModel: !!row.hasTwin3dModel,
      checklistNote: row.checklistNote || '',
    })
    setEditRow({ mode: 'edit', data: row })
  }

  const submitForm = async () => {
    if (editRow?.mode === 'edit') {
      const r = await run(() => biz.put(`/t45-safety-doc/handovers/${editRow.data.id}`, {
        projectCode: form.projectCode,
        projectName: form.projectName,
        hasAsBuiltDrawings: form.hasAsBuiltDrawings,
        hasEquipLedger: form.hasEquipLedger,
        hasIoPointTable: form.hasIoPointTable,
        hasTwin3dModel: form.hasTwin3dModel,
        checklistNote: form.checklistNote,
      }), '移交清单已更新')
      if (r) {
        setEditRow(null)
        st.reload()
        onChanged?.()
      }
    } else {
      const r = await run(() => biz.post('/t45-safety-doc/handovers', {
        plantId: Number(form.plantId),
        projectCode: form.projectCode,
        projectName: form.projectName,
        hasAsBuiltDrawings: form.hasAsBuiltDrawings,
        hasEquipLedger: form.hasEquipLedger,
        hasIoPointTable: form.hasIoPointTable,
        hasTwin3dModel: form.hasTwin3dModel,
        checklistNote: form.checklistNote,
      }), '已新建数字化移交清单')
      if (r) {
        setEditRow(null)
        st.reload()
        onChanged?.()
      }
    }
  }

  const doSubmit = async row => {
    const r = await run(() => biz.post(`/t45-safety-doc/handovers/${row.id}/submit`, {}), '已提交待终验归档')
    if (r) {
      st.reload()
      onChanged?.()
    }
  }

  const doArchive = async row => {
    if (!window.confirm(`确认对「${row.projectName}」执行数字化移交终验归档？服务端将强制核验四项必交件齐套与异人审批。`)) return
    const r = await run(() => biz.post(`/t45-safety-doc/handovers/${row.id}/archive`, {}), '已完成终验归档')
    if (r) {
      st.reload()
      onChanged?.()
    }
  }

  const doExport = () => {
    const rows = st.data?.list || []
    exportCsv('工程数字化移交验收清单.csv',
      ['移交编号', '厂站', '工程编码', '工程名称', '竣工图纸', '设备台账', '点位表', '3D/BIM模型', '齐套率', '状态', '提交人', '验收人', '归档时间'],
      rows.map(r => {
        const c = completenessOf(r)
        return [
          r.handoverCode, r.plantName || r.plantId, r.projectCode, r.projectName,
          r.hasAsBuiltDrawings ? '齐' : '缺', r.hasEquipLedger ? '齐' : '缺', r.hasIoPointTable ? '齐' : '缺', r.hasTwin3dModel ? '齐' : '缺',
          `${c.pct}%`, HO_STATUS[r.status]?.[1] || r.status, r.submittedBy || '--', r.acceptedBy || '--', fmtT(r.acceptedAt),
        ]
      }))
  }

  const columns = [
    { k: 'handoverCode', t: '移交编号', w: 185, r: r => <div style={{ display: 'flex', alignItems: 'center', gap: 6, flexWrap: 'wrap' }}><span style={NUM_STYLE}>{r.handoverCode}</span><FocusBadge id={r.id} focusId={focusId} /></div> },
    { k: 'plantName', t: '厂站', w: 105, r: r => r.plantName || '--' },
    {
      k: 'projectName', t: '关联工程',
      r: r => <div><b>{r.projectName}</b><div className="biz-muted" style={{ fontSize: 12, ...NUM_STYLE }}>{r.projectCode}</div></div>,
    },
    {
      k: 'items', t: '四项必交件齐套核验', w: 280,
      r: r => <div style={{ display: 'flex', flexWrap: 'wrap', gap: 4 }}>
        {HANDOVER_ITEMS.map(([k, label]) => (
          <Tag key={k} c={r[k] ? 'green' : 'gray'} icon={r[k] ? 'check' : undefined}>{label}</Tag>
        ))}
      </div>,
    },
    {
      k: 'pct', t: '齐套率', w: 135,
      r: r => {
        const c = completenessOf(r)
        const barColor = c.pct === 100 ? '#10b981' : c.pct >= 50 ? '#f59e0b' : '#ef4444'
        return <div style={{ minWidth: 110 }}>
          <div style={{ display: 'flex', justifyContent: 'space-between', fontSize: 12, marginBottom: 4, ...NUM_STYLE }}>
            <span>{c.ok}/4 项</span><b>{c.pct}%</b>
          </div>
          <div style={{ height: 6, borderRadius: 99, background: '#e2e8f0', overflow: 'hidden' }}>
            <div style={{ width: `${c.pct}%`, height: '100%', background: barColor, transition: 'width .2s' }} />
          </div>
        </div>
      },
    },
    { k: 'status', t: '状态', w: 115, r: r => statusBadge(HO_STATUS, r.status) },
    { k: 'submittedBy', t: '提交人 / 终验人', w: 155, r: r => <div><div>提：{r.submittedBy || '--'}</div><div className="biz-muted" style={{ fontSize: 12 }}>验：{r.acceptedBy || '--'}</div></div> },
    {
      k: 'op', t: '操作', w: 220, fixed: 'right',
      r: r => r.status === 'archived'
        ? <Tag c="green" icon="lock">已锁档</Tag>
        : !canEdit
          ? <span className="biz-muted">只读</span>
          : <div style={{ display: 'flex', gap: 6 }}>
            <Btn sm onClick={() => openEdit(r)}>编辑清单</Btn>
            {r.status === 'preparing' && <Btn sm kind="pri" loading={busy} onClick={() => doSubmit(r)}>提交验收</Btn>}
            {r.status === 'submitted' && <Btn sm kind="ok" loading={busy} onClick={() => doArchive(r)}>终验归档</Btn>}
          </div>,
    },
  ]

  return <>
    <div className="biz-alert" style={{ marginBottom: 12 }}>
      终验归档硬门禁：① 竣工图纸、设备台账、点位表、3D/BIM 模型 4 项必交件必须全部齐套；② 严禁同人自提自验（提交人与终验归档人不得为同一人）。
    </div>
    <Card title="工程数字化移交清单与四项齐套验收" icon="layers" flush>
      <div style={{ padding: '12px 16px 0' }}>
        <FilterBar right={<>
          <Btn icon="refresh" onClick={() => { st.reload(); onChanged?.() }}>刷新</Btn>
          <Btn onClick={doExport}>导出 CSV</Btn>
          {canEdit && <Btn kind="pri" icon="plus" onClick={openCreate}>新建移交清单</Btn>}
        </>}>
          <PlantSelect value={plantId} onChange={v => { setPlantId(v); setPage(1) }} plants={plants} />
          <Select value={status} onChange={v => { setStatus(v); setPage(1) }} all="全部状态" options={[{ v: 'preparing', n: '筹备中' }, { v: 'submitted', n: '待验收归档' }, { v: 'archived', n: '已终验归档' }]} />
          <Search value={kw} onChange={v => { setKw(v); setPage(1) }} placeholder="工程编码 / 名称 / 提交人" />
        </FilterBar>
      </div>
      <Table columns={columns} rows={sortFocusTop(st.data?.list, focusId)}
        rowClass={r => focusId > 0 && Number(r.id) === focusId ? 'biz-row-on' : undefined}
        loading={st.loading} empty="暂无工程数字化移交清单" />
      <div style={{ padding: '8px 16px 12px' }}>
        <Pager page={page} size={size} total={st.data?.total} onChange={setPage} />
      </div>
    </Card>

    {editRow && (
      <Modal
        title={editRow.mode === 'edit' ? `编辑数字化移交清单 · ${editRow.data.handoverCode}` : '新建工程数字化移交清单'}
        onClose={() => setEditRow(null)}
        footer={<>
          <Btn onClick={() => setEditRow(null)}>取消</Btn>
          <Btn kind="pri" loading={busy} onClick={submitForm}>保存</Btn>
        </>}
      >
        <div className="biz-grid2">
          {editRow.mode === 'create' && (
            <Field label="所属厂站" req full><PlantSelect value={form.plantId} onChange={v => setForm(x => ({ ...x, plantId: v }))} all={false} plants={plants} /></Field>
          )}
          <Field label="关联工程编码" req><Input value={form.projectCode} onChange={v => setForm(x => ({ ...x, projectCode: v }))} placeholder="如：GC-2026-SZ04" /></Field>
          <Field label="关联工程名称" req><Input value={form.projectName} onChange={v => setForm(x => ({ ...x, projectName: v }))} placeholder="请输入工程全称" /></Field>
          <Field label="四项必交件齐套勾选" full>
            <div style={{ display: 'grid', gridTemplateColumns: '1fr 1fr', gap: 10, padding: '8px 12px', borderRadius: 8, background: '#f8fafc', border: '1px solid #e2e8f0' }}>
              {HANDOVER_ITEMS.map(([k, label]) => (
                <Check key={k} checked={form[k]} onChange={v => setForm(x => ({ ...x, [k]: v }))}>{label}</Check>
              ))}
            </div>
          </Field>
          <Field label="移交清单说明" full>
            <Area rows={3} value={form.checklistNote} onChange={v => setForm(x => ({ ...x, checklistNote: v }))} placeholder="记录资料核查意见、缺件补交计划等" />
          </Field>
        </div>
      </Modal>
    )}
  </>
}
