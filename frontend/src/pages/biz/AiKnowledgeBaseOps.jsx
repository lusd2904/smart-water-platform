import React, { useEffect, useMemo, useState } from 'react'
import {
  biz, useLoad, useAct, usePlants, toast, PlantSelect, FilterBar,
  Stat, Tabs, Card, Table, Tag, Btn, Modal, Field, Input, Area, Select, fmtT, thisMonth,
} from './kit'

const TABS = [
  { k: 'docs', n: '知识文档审签' },
  { k: 'chunks', n: 'RAG 切片门禁' },
  { k: 'corrections', n: '幻觉纠偏锁定' },
  { k: 'audits', n: '月度合规抽检' },
]

const DOMAIN_OPTIONS = [
  { v: '供水', n: '供水' },
  { v: '污水', n: '污水' },
  { v: '排水', n: '排水' },
  { v: '水利', n: '水利' },
  { v: '安环', n: '安环' },
]

const STATUS_LABEL = {
  待审签: '待审签',
  已生效: '已生效',
  已驳回: '已驳回',
  已归档: '已归档',
  待审核: '待审核',
  已发布: '已发布',
  已纠偏锁定: '已纠偏锁定',
  待核准: '待核准',
  待定稿: '待定稿',
  已锁定: '已锁定',
}

const STATUS_TONE = {
  待审签: 'orange',
  已生效: 'green',
  已驳回: 'red',
  已归档: 'gray',
  待审核: 'orange',
  已发布: 'green',
  已纠偏锁定: 'red',
  待核准: 'orange',
  待定稿: 'blue',
  已锁定: 'purple',
}

const showText = v => (v == null || v === '' ? '—' : String(v))
const renderStatus = s => <Tag c={STATUS_TONE[s] || 'gray'} dot>{STATUS_LABEL[s] || '其他状态'}</Tag>

function makeBlankForm(plantId) {
  return {
    plantId: plantId ? String(plantId) : '',
    docCode: '',
    title: '',
    domainTag: '供水',
    versionTag: 'V1.0',
    contentHash: '',
    docId: '',
    chunkCode: '',
    seqNo: '1',
    overlapPct: '10',
    content: '',
    chunkId: '',
    correctionNo: '',
    hallucinationDesc: '',
    fixedText: '',
    periodMonth: thisMonth(),
  }
}

export default function AiKnowledgeBaseOps() {
  const plants = usePlants()
  const [plantId, setPlantId] = useState('')
  const [tab, setTab] = useState('docs')
  const [modal, setModal] = useState('')
  const [form, setForm] = useState(() => makeBlankForm(''))
  const [run, busy] = useAct()

  const query = plantId ? { plantId } : {}
  const docsSt = useLoad(() => biz.get('/t76-knowledge-base/docs', query), [plantId])
  const chunksSt = useLoad(() => biz.get('/t76-knowledge-base/chunks', query), [plantId])
  const corrsSt = useLoad(() => biz.get('/t76-knowledge-base/corrections', query), [plantId])
  const auditsSt = useLoad(() => biz.get('/t76-knowledge-base/audits', query), [plantId])

  const docs = docsSt.data?.list || []
  const chunks = chunksSt.data?.list || []
  const corrections = corrsSt.data?.list || []
  const audits = auditsSt.data?.list || []

  const plantNameMap = useMemo(() => {
    const m = {}
    plants.forEach(p => { m[p.id] = p.shortName || p.name || `厂站#${p.id}` })
    return m
  }, [plants])

  const docNameMap = useMemo(() => {
    const m = {}
    docs.forEach(d => { m[d.id] = `${d.docCode} ${d.title}` })
    return m
  }, [docs])

  const chunkNameMap = useMemo(() => {
    const m = {}
    chunks.forEach(c => { m[c.id] = c.chunkCode })
    return m
  }, [chunks])

  const reloadAll = () => {
    docsSt.reload()
    chunksSt.reload()
    corrsSt.reload()
    auditsSt.reload()
  }

  const openModal = kind => {
    const defaultPlant = String(plantId || plants[0]?.id || '')
    setForm(makeBlankForm(defaultPlant))
    setModal(kind)
  }

  useEffect(() => {
    if (modal && !form.plantId && plants.length > 0) {
      setForm(prev => (prev.plantId ? prev : { ...prev, plantId: String(plantId || plants[0].id) }))
    }
  }, [modal, form.plantId, plants, plantId])

  const submitForm = async () => {
    const pid = Number(form.plantId)
    if (!pid) {
      toast.err('请先选择归属厂站')
      return
    }
    let ok = false
    if (modal === 'doc') {
      ok = await run(() => biz.post('/t76-knowledge-base/docs', {
        plantId: pid,
        docCode: form.docCode,
        title: form.title,
        domainTag: form.domainTag,
        versionTag: form.versionTag,
        contentHash: form.contentHash,
      }), '知识文档已提交审签')
    } else if (modal === 'chunk') {
      ok = await run(() => biz.post('/t76-knowledge-base/chunks', {
        plantId: pid,
        docId: Number(form.docId),
        chunkCode: form.chunkCode,
        seqNo: Number(form.seqNo),
        overlapPct: Number(form.overlapPct),
        content: form.content,
      }), 'RAG 切片已登记，等待异人审核')
    } else if (modal === 'correction') {
      ok = await run(() => biz.post('/t76-knowledge-base/corrections', {
        plantId: pid,
        chunkId: Number(form.chunkId),
        correctionNo: form.correctionNo,
        hallucinationDesc: form.hallucinationDesc,
        fixedText: form.fixedText,
      }), '幻觉纠偏单已提交核准')
    } else if (modal === 'audit') {
      ok = await run(() => biz.post('/t76-knowledge-base/audits', {
        plantId: pid,
        periodMonth: form.periodMonth,
      }), '月度合规抽检已生成')
    }
    if (ok) {
      setModal('')
      reloadAll()
    }
  }

  const runAction = async (path, okMsg) => {
    if (await run(() => biz.put(path, {}), okMsg)) {
      reloadAll()
    }
  }

  const activeDocOptions = useMemo(() => {
    const pid = Number(form.plantId)
    const list = docs.filter(d => d.status === '已生效' && (!pid || Number(d.plantId) === pid))
    return [{ v: '', n: '请选择已生效文档' }, ...list.map(d => ({ v: String(d.id), n: `${d.docCode} - ${d.title}` }))]
  }, [docs, form.plantId])

  const openChunkOptions = useMemo(() => {
    const pid = Number(form.plantId)
    const list = chunks.filter(c => c.status !== '已纠偏锁定' && (!pid || Number(c.plantId) === pid))
    return [{ v: '', n: '请选择关联切片' }, ...list.map(c => ({ v: String(c.id), n: `${c.chunkCode}（序号 ${c.seqNo}）` }))]
  }, [chunks, form.plantId])

  const columns = {
    docs: [
      { k: 'docCode', t: '文档编号', r: r => showText(r.docCode) },
      { k: 'plantId', t: '所属厂站', r: r => plantNameMap[r.plantId] || `厂站#${r.plantId}` },
      { k: 'title', t: '文档标题', r: r => showText(r.title) },
      { k: 'domainTag', t: '水务领域', r: r => <Tag c="blue">{showText(r.domainTag)}</Tag> },
      { k: 'versionTag', t: '版本', r: r => showText(r.versionTag) },
      { k: 'author', t: '编制人', r: r => showText(r.author) },
      { k: 'reviewer', t: '审签人', r: r => showText(r.reviewer) },
      { k: 'approvedAt', t: '审签时间', r: r => fmtT(r.approvedAt) },
      { k: 'status', t: '状态', r: r => renderStatus(r.status) },
      {
        k: 'op',
        t: '操作',
        r: r => r.status === '待审签'
          ? <Btn sm kind="pri" loading={busy} onClick={() => runAction(`/t76-knowledge-base/docs/${r.id}/approve`, '知识文档已异人审签生效')}>异人审签</Btn>
          : null,
      },
    ],
    chunks: [
      { k: 'chunkCode', t: '切片编号', r: r => showText(r.chunkCode) },
      { k: 'plantId', t: '所属厂站', r: r => plantNameMap[r.plantId] || `厂站#${r.plantId}` },
      { k: 'docId', t: '所属文档', r: r => docNameMap[r.docId] || `文档#${r.docId}` },
      { k: 'seqNo', t: '序号', num: true, r: r => Number(r.seqNo || 0) },
      { k: 'charLen', t: '字符长度', num: true, r: r => Number(r.charLen || 0) },
      { k: 'overlapPct', t: '重叠率(%)', num: true, r: r => Number(r.overlapPct || 0).toFixed(1) },
      { k: 'creator', t: '创建人', r: r => showText(r.creator) },
      { k: 'reviewer', t: '审核人', r: r => showText(r.reviewer) },
      { k: 'status', t: '状态', r: r => renderStatus(r.status) },
      {
        k: 'op',
        t: '操作',
        r: r => r.status === '待审核'
          ? <Btn sm kind="ok" loading={busy} onClick={() => runAction(`/t76-knowledge-base/chunks/${r.id}/publish`, 'RAG 切片已审核发布')}>异人发布</Btn>
          : null,
      },
    ],
    corrections: [
      { k: 'correctionNo', t: '纠偏单号', r: r => showText(r.correctionNo) },
      { k: 'plantId', t: '所属厂站', r: r => plantNameMap[r.plantId] || `厂站#${r.plantId}` },
      { k: 'chunkId', t: '关联切片', r: r => chunkNameMap[r.chunkId] || `切片#${r.chunkId}` },
      { k: 'hallucinationDesc', t: '幻觉问题描述', r: r => showText(r.hallucinationDesc) },
      { k: 'fixedText', t: '核定修正文本', r: r => showText(r.fixedText) },
      { k: 'reporter', t: '上报人', r: r => showText(r.reporter) },
      { k: 'reviewer', t: '核准人', r: r => showText(r.reviewer) },
      { k: 'reportedAt', t: '上报时间', r: r => fmtT(r.reportedAt) },
      { k: 'status', t: '状态', r: r => renderStatus(r.status) },
      {
        k: 'op',
        t: '操作',
        r: r => r.status === '待核准'
          ? <Btn sm kind="danger" loading={busy} onClick={() => runAction(`/t76-knowledge-base/corrections/${r.id}/approve`, '纠偏已核准并原子锁定错误切片')}>核准锁定</Btn>
          : null,
      },
    ],
    audits: [
      { k: 'periodMonth', t: '抽检月份', r: r => showText(r.periodMonth) },
      { k: 'plantId', t: '所属厂站', r: r => plantNameMap[r.plantId] || `厂站#${r.plantId}` },
      { k: 'docCount', t: '知识文档数', num: true, r: r => Number(r.docCount || 0) },
      { k: 'publishedChunkCount', t: '已发布切片', num: true, r: r => Number(r.publishedChunkCount || 0) },
      { k: 'openCorrectionCount', t: '待核准纠偏', num: true, r: r => Number(r.openCorrectionCount || 0) },
      { k: 'creator', t: '发起人', r: r => showText(r.creator) },
      { k: 'approver', t: '定稿审批人', r: r => showText(r.approver) },
      { k: 'lockedAt', t: '锁定时间', r: r => fmtT(r.lockedAt) },
      { k: 'status', t: '状态', r: r => renderStatus(r.status) },
      {
        k: 'op',
        t: '操作',
        r: r => r.status === '待定稿'
          ? <Btn sm kind="pri" loading={busy} onClick={() => runAction(`/t76-knowledge-base/audits/${r.id}/lock`, '月度合规抽检已审批锁定')}>审批锁定</Btn>
          : null,
      },
    ],
  }

  const activeRows = { docs, chunks, corrections, audits }[tab]
  const activeLoading = [docsSt, chunksSt, corrsSt, auditsSt].some(x => x.loading)
  const addKindMap = { docs: 'doc', chunks: 'chunk', corrections: 'correction', audits: 'audit' }
  const addBtnText = { docs: '+ 新增知识文档', chunks: '+ 新增 RAG 切片', corrections: '+ 登记幻觉纠偏', audits: '+ 生成月度抽检' }
  const modalTitles = { doc: '新增知识文档', chunk: '新增 RAG 知识切片', correction: '登记 AI 幻觉纠偏单', audit: '生成月度合规抽检' }

  const activeDocCount = docs.filter(d => d.status === '已生效').length
  const publishedChunkCount = chunks.filter(c => c.status === '已发布').length
  const openCorrCount = corrections.filter(c => c.status === '待核准').length
  const lockedAuditCount = audits.filter(a => a.status === '已锁定').length

  return (
    <div className="biz-page">
      <div className="biz-page-hd">
        <div>
          <h2 className="biz-page-t">水务 AI 知识库与幻觉纠偏运营</h2>
          <p className="biz-muted">知识文档异人审签生效 · RAG 切片长度与重叠门禁 · 幻觉纠偏原子锁定 · 月度合规抽检定稿</p>
        </div>
      </div>

      <div className="biz-stats">
        <Stat k="已生效知识文档" v={activeDocCount} unit="份" tone="blue" icon="file" sub={`共 ${docs.length} 份文档`} />
        <Stat k="已发布 RAG 切片" v={publishedChunkCount} unit="条" tone="green" icon="checkCircle" sub={`共 ${chunks.length} 条切片`} />
        <Stat k="待核准幻觉纠偏" v={openCorrCount} unit="单" tone={openCorrCount > 0 ? 'orange' : 'aqua'} icon="alert" sub="未闭环禁锁月报" />
        <Stat k="已锁定合规月报" v={lockedAuditCount} unit="期" tone="purple" icon="lock" sub={`共 ${audits.length} 期抽检`} />
      </div>

      <FilterBar right={<>
        <Btn kind="soft" icon="refresh" onClick={reloadAll}>刷新</Btn>
        <Btn kind="pri" onClick={() => openModal(addKindMap[tab])}>{addBtnText[tab]}</Btn>
      </>}>
        <PlantSelect plants={plants} value={plantId} onChange={setPlantId} />
      </FilterBar>

      <Tabs items={TABS} value={tab} onChange={setTab} />

      <Card title={TABS.find(t => t.k === tab)?.n} flush>
        <Table columns={columns[tab]} rows={activeRows} loading={activeLoading} empty="暂无记录" />
      </Card>

      {modal && (
        <Modal
          title={modalTitles[modal]}
          onClose={() => !busy && setModal('')}
          footer={<>
            <Btn onClick={() => setModal('')}>取消</Btn>
            <Btn kind="pri" loading={busy} onClick={submitForm}>提交</Btn>
          </>}
        >
          <div className="biz-grid">
            <Field label="所属厂站" req>
              <PlantSelect
                all="请选择归属厂站"
                plants={plants}
                value={form.plantId}
                onChange={v => setForm(x => ({ ...x, plantId: v, docId: '', chunkId: '' }))}
              />
            </Field>

            {modal === 'doc' && <>
              <Field label="文档编号" req>
                <Input placeholder="例如 KB-DOC-2026-01" value={form.docCode} onChange={v => setForm(x => ({ ...x, docCode: v }))} />
              </Field>
              <Field label="文档标题" req full>
                <Input placeholder="请输入知识文档标题" value={form.title} onChange={v => setForm(x => ({ ...x, title: v }))} />
              </Field>
              <Field label="水务领域" req>
                <Select value={form.domainTag} onChange={v => setForm(x => ({ ...x, domainTag: v }))} options={DOMAIN_OPTIONS} />
              </Field>
              <Field label="版本标识" req>
                <Input placeholder="例如 V1.0" value={form.versionTag} onChange={v => setForm(x => ({ ...x, versionTag: v }))} />
              </Field>
              <Field label="内容摘要哈希" req full>
                <Input placeholder="请输入文档内容 SHA256 摘要" value={form.contentHash} onChange={v => setForm(x => ({ ...x, contentHash: v }))} />
              </Field>
            </>}

            {modal === 'chunk' && <>
              <Field label="关联已生效文档" req>
                <Select value={form.docId} onChange={v => setForm(x => ({ ...x, docId: v }))} options={activeDocOptions} />
              </Field>
              <Field label="切片编号" req>
                <Input placeholder="例如 KB-CHK-001-03" value={form.chunkCode} onChange={v => setForm(x => ({ ...x, chunkCode: v }))} />
              </Field>
              <Field label="切片序号" req>
                <Input type="number" min="1" value={form.seqNo} onChange={v => setForm(x => ({ ...x, seqNo: v }))} />
              </Field>
              <Field label="字符长度（50-2000，按正文自动统计）">
                <Input readOnly disabled value={String(form.content.trim().length)} onChange={() => {}} />
              </Field>
              <Field label="切片重叠率（0-30%）" req>
                <Input type="number" min="0" max="30" step="0.5" value={form.overlapPct} onChange={v => setForm(x => ({ ...x, overlapPct: v }))} />
              </Field>
              <Field label="切片正文内容" req full>
                <Area
                  rows={4}
                  placeholder="请输入经校核的水务知识切片文本（50-2000字）"
                  value={form.content}
                  onChange={v => setForm(x => ({ ...x, content: v }))}
                />
              </Field>
            </>}

            {modal === 'correction' && <>
              <Field label="关联知识切片" req>
                <Select value={form.chunkId} onChange={v => setForm(x => ({ ...x, chunkId: v }))} options={openChunkOptions} />
              </Field>
              <Field label="纠偏单号" req>
                <Input placeholder="例如 KB-COR-2026-01" value={form.correctionNo} onChange={v => setForm(x => ({ ...x, correctionNo: v }))} />
              </Field>
              <Field label="AI 幻觉问题描述" req full>
                <Area rows={3} placeholder="请描述模型错误回答表现及偏差风险" value={form.hallucinationDesc} onChange={v => setForm(x => ({ ...x, hallucinationDesc: v }))} />
              </Field>
              <Field label="核定修正文本" req full>
                <Area rows={3} placeholder="请输入依据规程核定的准确知识文本" value={form.fixedText} onChange={v => setForm(x => ({ ...x, fixedText: v }))} />
              </Field>
            </>}

            {modal === 'audit' && <>
              <Field label="抽检月份（YYYY-MM）" req>
                <Input placeholder="例如 2026-12" value={form.periodMonth} onChange={v => setForm(x => ({ ...x, periodMonth: v }))} />
              </Field>
            </>}
          </div>
        </Modal>
      )}
    </div>
  )
}
