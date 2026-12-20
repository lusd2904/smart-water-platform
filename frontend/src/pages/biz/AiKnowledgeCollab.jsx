// T43-03：AI 知识库 RAG 切片检索与研判建议人机审签反哺闭环
// 严格遵循 kit.jsx 契约，所有写接口仅使用 POST / PUT。
import React, { useMemo, useState } from 'react'
import {
  biz, useLoad, useAct, useBiz, useQS, usePlants, BizIcon, Card, Stat, Tag, Btn, Tabs, Table,
  Drawer, Modal, Field, Input, Area, Select, Check, FilterBar, Search, PlantSelect,
  Steps, BizChart, Empty, toast, fmtN, fmtT,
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

const DOC_CATEGORIES = ['规程', '手册', '预案', '标准', '案例']
const PROPOSAL_DOMAINS = ['供水调度', '污水工艺', '排水防汛', '设备运维']

const DOC_STATUS = {
  indexed: ['green', '已索引'],
  archived: ['gray', '已归档'],
}

const PROPOSAL_STATUS = {
  draft: ['gray', '草稿'],
  pending_review: ['orange', '待审签'],
  approved: ['blue', '已放行'],
  rejected: ['red', '已驳回'],
  executed: ['green', '已闭环反哺'],
}

const TARGET_TYPES = {
  work_order: '自动派发工艺工单',
  dispatch_draft: '生成调度建议草稿',
}

const OUTCOME_RATINGS = {
  effective: ['green', '显著有效'],
  partial: ['orange', '部分改善'],
  ineffective: ['red', '未达预期'],
}

function toNum(v) {
  if (v == null || v === '') return 0
  const n = Number(v)
  return Number.isFinite(n) ? n : 0
}

function parseJsonArr(raw) {
  if (!raw) return []
  try {
    const arr = JSON.parse(raw)
    return Array.isArray(arr) ? arr : []
  } catch {
    return []
  }
}

function parseJsonObj(raw) {
  if (!raw) return {}
  try {
    const obj = JSON.parse(raw)
    return obj && typeof obj === 'object' ? obj : {}
  } catch {
    return {}
  }
}

// HighlightText 安全高亮命中词元，避免字符串 HTML 拼接
function HighlightText({ text, terms }) {
  const content = String(text ?? '')
  const keywords = useMemo(() => {
    const uniq = Array.from(new Set((terms || []).map(t => String(t || '').trim()).filter(t => t.length >= 2)))
    uniq.sort((a, b) => b.length - a.length)
    return uniq.slice(0, 12)
  }, [terms])

  if (!content || !keywords.length) return <span>{content}</span>

  const escaped = keywords.map(k => k.replace(/[.*+?^${}()|[\]\\]/g, '\\$&'))
  const re = new RegExp(`(${escaped.join('|')})`, 'gi')
  const parts = content.split(re)
  return (
    <span>
      {parts.map((part, idx) => {
        const hit = keywords.some(k => k.toLowerCase() === part.toLowerCase())
        return hit ? (
          <mark
            key={idx}
            style={{
              background: '#fef08a',
              color: '#854d0e',
              padding: '0 2px',
              borderRadius: 3,
              fontWeight: 600,
            }}
          >
            {part}
          </mark>
        ) : (
          <React.Fragment key={idx}>{part}</React.Fragment>
        )
      })}
    </span>
  )
}

export default function AiKnowledgeCollab() {
  const { can } = useBiz() || { can: () => true }
  const canEdit = can('config.edit')
  const [qs, setQs] = useQS()
  const rawTab = qs('tab')
  const tab = rawTab === 'proposals' || rawTab === 'feedback' ? rawTab : 'rag'
  const focusId = Number(qs('id')) || null
  const [plantId, setPlantId] = useState('')
  const [presetProposalEvidences, setPresetProposalEvidences] = useState(null)
  const [presetFeedbackProposal, setPresetFeedbackProposal] = useState(null)

  const plants = usePlants()
  const plantMap = useMemo(
    () => Object.fromEntries(plants.map(p => [String(p.id), p.shortName || p.name])),
    [plants]
  )

  const overview = useLoad(() => biz.get('/t43-ai/overview', { plantId }), [plantId])
  const ov = overview.data

  const refreshAll = () => {
    overview.reload()
  }

  const jumpToCreateProposal = hit => {
    setPresetProposalEvidences([
      {
        chunkId: hit.chunkId,
        chunkCode: hit.chunkCode,
        docId: hit.docId,
        docTitle: hit.docTitle,
        category: hit.category,
        snippet: hit.content,
        score: hit.score,
      },
    ])
    setQs({ tab: 'proposals' })
  }

  const jumpToFeedback = proposal => {
    setPresetFeedbackProposal(proposal)
    setQs({ tab: 'feedback' })
  }

  return (
    <>
      <div className="biz-page-hd">
        <div>
          <h2 className="biz-page-t">AI 知识库 RAG 切片检索与研判审签闭环</h2>
          <div className="biz-page-s">
            规程预案滑窗切片与词频召回 · 依据/安全约束硬门禁 · 异人审签自动派发 AI 工单 · 成效复盘一键反哺案例库
          </div>
        </div>
        <span className="biz-sp" />
        <PlantSelect value={plantId} onChange={v => setPlantId(v)} />
        <Btn sm icon="refresh" loading={overview.loading} onClick={refreshAll}>刷新总览</Btn>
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

      <div className="biz-stats">
        <Stat
          k="RAG 知识文档 / 切片"
          v={ov ? `${fmtN(ov.docCount, 0)} / ${fmtN(ov.chunkCount, 0)}` : null}
          unit="篇/块"
          icon="book"
          tone="blue"
          sub="支持自然段优先 + 滑窗重叠切片"
          onClick={() => setQs({ tab: 'rag' })}
        />
        <Stat
          k="待审签 AI 研判单"
          v={ov ? fmtN(ov.pendingReviewCount, 0) : null}
          unit="份"
          icon="bot"
          tone={ov && ov.pendingReviewCount > 0 ? 'orange' : 'green'}
          color={ov && ov.pendingReviewCount > 0 ? '#d97706' : undefined}
          sub={ov ? `累计建议单 ${fmtN(ov.proposalTotal, 0)} 份 · 驳回 ${fmtN(ov.rejectedCount, 0)} 份` : undefined}
          onClick={() => setQs({ tab: 'proposals' })}
        />
        <Stat
          k="人机审签采纳率"
          v={ov ? fmtN(ov.adoptionRatePct, 1) : null}
          unit="%"
          icon="shield"
          tone="green"
          sub={ov ? `事务派发 AI 工单 ${fmtN(ov.workOrderCount, 0)} 宗` : undefined}
          onClick={() => setQs({ tab: 'proposals' })}
        />
        <Stat
          k="反哺案例库沉淀"
          v={ov ? fmtN(ov.promotedKbCount, 0) : null}
          unit="篇"
          icon="spark"
          tone="purple"
          sub={ov ? `累计成效复盘 ${fmtN(ov.feedbackTotal, 0)} 份` : undefined}
          onClick={() => setQs({ tab: 'feedback' })}
        />
      </div>

      <Tabs
        value={tab}
        onChange={next => setQs({ tab: next })}
        items={[
          { k: 'rag', n: 'RAG 文档切片与召回检索', icon: 'book', c: ov?.chunkCount ? ov.chunkCount : null },
          { k: 'proposals', n: 'AI 研判建议单人机审签', icon: 'shield', c: ov?.pendingReviewCount ? ov.pendingReviewCount : null },
          { k: 'feedback', n: '处置复盘与反哺案例库', icon: 'spark', c: ov?.feedbackTotal ? ov.feedbackTotal : null },
        ]}
      />

      {tab === 'rag' && (
        <RagKnowledgeTab
          ov={ov}
          onChanged={refreshAll}
          onUseForProposal={jumpToCreateProposal}
          canEdit={canEdit}
          focusId={focusId}
        />
      )}
      {tab === 'proposals' && (
        <ProposalsTab
          plantId={plantId}
          plantMap={plantMap}
          presetEvidences={presetProposalEvidences}
          onClearPreset={() => setPresetProposalEvidences(null)}
          onChanged={refreshAll}
          onGoFeedback={jumpToFeedback}
          canEdit={canEdit}
          focusId={focusId}
        />
      )}
      {tab === 'feedback' && (
        <FeedbackTab
          plantId={plantId}
          plantMap={plantMap}
          ov={ov}
          presetProposal={presetFeedbackProposal}
          onClearPreset={() => setPresetFeedbackProposal(null)}
          onChanged={refreshAll}
          canEdit={canEdit}
          focusId={focusId}
        />
      )}
    </>
  )
}

// ---------------------------------------------------------------- Tab 1：RAG 文档切片与召回检索

function RagKnowledgeTab({ ov, onChanged, onUseForProposal, canEdit, focusId }) {
  const [catFilter, setCatFilter] = useState('')
  const [statusFilter, setStatusFilter] = useState('')
  const [kw, setKw] = useState('')

  const [searchQuery, setSearchQuery] = useState('出水总氮超标 碳源投加 内回流')
  const [searchCat, setSearchCat] = useState('')
  const [searchHits, setSearchHits] = useState(null)
  const [searchErr, setSearchErr] = useState('')

  const [createOpen, setCreateOpen] = useState(false)
  const [chunksDrawerDoc, setChunksDrawerDoc] = useState(null)
  const [run, busy] = useAct()

  const docsLoad = useLoad(
    () => biz.get('/t43-ai/rag/docs', { category: catFilter, status: statusFilter, kw, size: 50 }),
    [catFilter, statusFilter, kw]
  )
  const docs = docsLoad.data?.list || []

  const catChartOption = useMemo(() => {
    const dist = ov?.categoryDist || []
    if (!dist.length) return null
    return {
      tooltip: { trigger: 'axis', axisPointer: { type: 'shadow' } },
      legend: { top: 0, right: 10 },
      grid: { left: 46, right: 20, top: 36, bottom: 28 },
      xAxis: { type: 'category', data: dist.map(d => d.category) },
      yAxis: { type: 'value', name: '数量' },
      series: [
        { name: '文档数 (篇)', type: 'bar', barMaxWidth: 26, data: dist.map(d => toNum(d.docCount)) },
        { name: '切片数 (块)', type: 'bar', barMaxWidth: 26, data: dist.map(d => toNum(d.chunkCount)) },
      ],
    }
  }, [ov])

  const executeSearch = () => {
    setSearchErr('')
    const q = searchQuery.trim()
    if (!q) {
      setSearchErr('请输入检索关键词或问题场景')
      return
    }
    run(async () => {
      try {
        const res = await biz.post('/t43-ai/rag/search', {
          query: q,
          category: searchCat,
          topK: 8,
        })
        setSearchHits(res?.hits || [])
        return res
      } catch (e) {
        setSearchErr(e.message)
        throw e
      }
    })
  }

  const syncFromKb = () => {
    run(async () => {
      const res = await biz.post('/t43-ai/rag/sync-kb', {})
      toast.ok(`同步完成：新增 ${toNum(res?.syncedDocs)} 篇文档、${toNum(res?.createdChunks)} 块切片`)
      docsLoad.reload()
      onChanged()
      return res
    })
  }

  const toggleDocStatus = doc => {
    const nextStatus = doc.status === 'archived' ? 'indexed' : 'archived'
    run(async () => {
      await biz.put(`/t43-ai/rag/docs/${doc.id}`, { status: nextStatus })
      docsLoad.reload()
      onChanged()
    }, nextStatus === 'archived' ? '知识文档已归档' : '知识文档已重新启用索引')
  }

  return (
    <>
      <div style={{ display: 'grid', gridTemplateColumns: '1.35fr 1fr', gap: 14, marginBottom: 14 }}>
        <Card
          title="RAG 切片实时语义召回检索"
          sub="基于中文二元/三元词频 + 标题加权 BM25 召回排序，命中片段可直接作为研判依据"
          icon="search"
          ext={canEdit ? (
            <div style={{ display: 'flex', gap: 8 }}>
              <Btn sm icon="refresh" loading={busy} onClick={syncFromKb}>从既有制度同步切片</Btn>
              <Btn sm kind="pri" icon="plus" onClick={() => setCreateOpen(true)}>录入文档并切片</Btn>
            </div>
          ) : null}
        >
          <div style={{ display: 'flex', gap: 8, flexWrap: 'wrap', marginBottom: 10 }}>
            <div style={{ flex: 1, minWidth: 220 }}>
              <Input
                value={searchQuery}
                onChange={setSearchQuery}
                placeholder="输入工艺问题、报警特征或规程关键字，如：出水总氮超标 碳源投加"
                onKeyDown={e => e.key === 'Enter' && executeSearch()}
              />
            </div>
            <Select
              value={searchCat}
              onChange={setSearchCat}
              all="全部分类"
              style={{ width: 120 }}
              options={DOC_CATEGORIES.map(c => ({ v: c, n: c }))}
            />
            <Btn kind="pri" icon="search" loading={busy} onClick={executeSearch}>语义召回</Btn>
          </div>

          {searchErr && <div className="biz-alert biz-err" style={{ marginBottom: 10 }}>{searchErr}</div>}

          {searchHits === null ? (
            <div className="biz-alert" style={{ fontSize: 13 }}>
              点击「语义召回」测试多篇规程、预案与反哺案例的切片相关性排序；支持点击命中卡片直接发起 AI 研判建议。
            </div>
          ) : searchHits.length === 0 ? (
            <Empty text="未召回匹配的知识切片" sub="可尝试更换关键词或点击右上角「从既有制度同步切片」" />
          ) : (
            <div style={{ display: 'flex', flexDirection: 'column', gap: 10, maxHeight: 360, overflowY: 'auto' }}>
              {searchHits.map((hit, idx) => (
                <div
                  key={hit.chunkId}
                  style={{
                    padding: 12,
                    borderRadius: 10,
                    border: '1px solid #dbeafe',
                    background: idx === 0 ? '#f8fbff' : '#fff',
                  }}
                >
                  <div style={{ display: 'flex', alignItems: 'center', gap: 8, flexWrap: 'wrap', marginBottom: 6 }}>
                    <Tag c={idx === 0 ? 'blue' : 'gray'}>TOP {idx + 1}</Tag>
                    <Tag c="green">BM25 得分 {fmtN(hit.score, 2)}</Tag>
                    <Tag c="purple">{hit.category}</Tag>
                    <b style={{ fontSize: 13 }}>{hit.docTitle}</b>
                    <span className="biz-muted" style={{ fontSize: 12 }}>{hit.chunkCode}</span>
                    <span className="biz-sp" />
                    {canEdit && (
                      <Btn sm kind="soft" icon="bot" onClick={() => onUseForProposal(hit)}>
                        以此切片发起 AI 研判
                      </Btn>
                    )}
                  </div>
                  <div style={{ fontSize: 13, lineHeight: 1.6, color: '#1e293b', marginBottom: 6 }}>
                    <HighlightText text={hit.content} terms={[...(hit.matchedTerms || []), searchQuery]} />
                  </div>
                  <div style={{ display: 'flex', gap: 6, flexWrap: 'wrap', fontSize: 11, color: '#64748b' }}>
                    <span>词元数：{hit.tokenCount}</span>
                    <span>· 命中词元：</span>
                    {(hit.matchedTerms || []).slice(0, 8).map(t => (
                      <span
                        key={t}
                        style={{ background: '#f1f5f9', padding: '1px 6px', borderRadius: 4, color: '#334155' }}
                      >
                        {t}
                      </span>
                    ))}
                  </div>
                </div>
              ))}
            </div>
          )}
        </Card>

        <Card
          title="知识库分类切片分布"
          sub="统计已索引文档数与滑窗切片规模"
          icon="chart"
        >
          <BizChart option={catChartOption} height={260} />
          <div style={{ marginTop: 10, display: 'flex', flexWrap: 'wrap', gap: 8 }}>
            {(ov?.categoryDist || []).map(item => (
              <div
                key={item.category}
                style={{
                  flex: '1 1 90px',
                  padding: '8px 10px',
                  borderRadius: 8,
                  background: '#f8fafc',
                  border: '1px solid #e2e8f0',
                  fontSize: 12,
                }}
              >
                <div className="biz-muted">{item.category}</div>
                <div style={{ fontWeight: 700, fontSize: 15, marginTop: 2 }}>
                  {item.docCount} 篇 / {item.chunkCount} 块
                </div>
              </div>
            ))}
          </div>
        </Card>
      </div>

      <Card
        title="RAG 知识文档与切片台账"
        sub="点击任意行查看滑窗切分结果与中文二元/三元词频索引"
        icon="layers"
      >
        <FilterBar right={<Btn sm icon="refresh" onClick={docsLoad.reload}>刷新台账</Btn>}>
          <Select
            value={catFilter}
            onChange={setCatFilter}
            all="全部分类"
            options={DOC_CATEGORIES.map(c => ({ v: c, n: c }))}
          />
          <Select
            value={statusFilter}
            onChange={setStatusFilter}
            all="全部状态"
            options={[{ v: 'indexed', n: '已索引' }, { v: 'archived', n: '已归档' }]}
          />
          <Search value={kw} onChange={setKw} placeholder="编号/标题/来源/正文" />
        </FilterBar>

        {docsLoad.error && !docsLoad.data && (
          <div className="biz-alert biz-err">加载知识文档失败：{docsLoad.error}</div>
        )}

        <Table
          loading={docsLoad.loading}
          rows={sortFocusTop(docs, focusId)}
          rowClass={r => focusId > 0 && Number(r.id) === focusId ? 'biz-row-on' : undefined}
          onRow={r => setChunksDrawerDoc(r)}
          empty="暂无 RAG 知识文档，可点击上方「从既有制度同步切片」或「录入文档并切片」"
          columns={[
            { k: 'docCode', t: '文档编号', w: 185, r: r => <div style={{ display: 'flex', alignItems: 'center', gap: 6, flexWrap: 'wrap' }}><span>{r.docCode}</span><FocusBadge id={r.id} focusId={focusId} /></div> },
            {
              k: 'title',
              t: '文档标题',
              r: r => (
                <div>
                  <b>{r.title}</b>
                  <div className="biz-muted" style={{ fontSize: 11 }}>
                    来源：{r.source || '--'} · 版本：{r.version || 'V1.0'}
                  </div>
                </div>
              ),
            },
            { k: 'category', t: '分类', w: 80, r: r => <Tag c="blue">{r.category}</Tag> },
            { k: 'chunkCount', t: '切片数', w: 82, num: true, r: r => `${fmtN(r.chunkCount, 0)} 块` },
            { k: 'createdBy', t: '维护人', w: 100 },
            {
              k: 'status',
              t: '状态',
              w: 92,
              r: r => {
                const st = DOC_STATUS[r.status] || ['gray', r.status]
                return <Tag c={st[0]} dot>{st[1]}</Tag>
              },
            },
            {
              k: 'op',
              t: '操作',
              w: 170,
              r: r => (
                <span style={{ display: 'inline-flex', gap: 6 }} onClick={e => e.stopPropagation()}>
                  <Btn sm icon="eye" onClick={() => setChunksDrawerDoc(r)}>切片明细</Btn>
                  {canEdit && (
                    <Btn sm kind="soft" loading={busy} onClick={() => toggleDocStatus(r)}>
                      {r.status === 'archived' ? '恢复索引' : '归档'}
                    </Btn>
                  )}
                </span>
              ),
            },
          ]}
        />
      </Card>

      {createOpen && (
        <CreateDocModal
          onClose={() => setCreateOpen(false)}
          onDone={() => {
            setCreateOpen(false)
            docsLoad.reload()
            onChanged()
          }}
        />
      )}

      {chunksDrawerDoc && (
        <DocChunksDrawer
          doc={chunksDrawerDoc}
          onClose={() => setChunksDrawerDoc(null)}
        />
      )}
    </>
  )
}

function CreateDocModal({ onClose, onDone }) {
  const [form, setForm] = useState({
    title: '',
    category: '规程',
    version: 'V1.0',
    source: '水务生产技术部',
    targetRunes: '260',
    overlapRunes: '40',
    content: '',
  })
  const [errMsg, setErrMsg] = useState('')
  const [run, busy] = useAct()
  const set = (k, v) => setForm(s => ({ ...s, [k]: v }))

  const fillSample = () => {
    setForm(s => ({
      ...s,
      title: s.title || '二级生化系统抗进水冲击运行调控规程',
      content:
        '第一条 当进水 COD 超过设计均值 20% 或氨氮瞬间升高超过 35 mg/L 时，判定发生水质冲击负荷。值班班组应立即开启调节池事故旁通调蓄削峰，并将二期好氧段溶解氧 DO 设定值由 1.8 mg/L 阶段性上调至 2.4 mg/L，确保硝化反应供氧充足。\n' +
        '第二条 如出水总氮同步攀升超过限值 80%（8.0 mg/L），按乙酸钠碳源投加曲线梯度上调 15%～20%，并将内回流比由 200% 提高至 260%。严禁盲目停运外回流泵，二沉池泥位须全程控制在 1.2 m 以下。\n' +
        '第三条 冲击期间加密每 2 小时人工取样比对频次，核验在线仪表与化验室数据偏差；同时通知排水管网巡查组沿上游工业排水户开展夜间溯源排查。',
    }))
  }

  const submit = () => {
    setErrMsg('')
    run(async () => {
      try {
        const res = await biz.post('/t43-ai/rag/docs', {
          title: form.title.trim(),
          category: form.category,
          version: form.version.trim(),
          source: form.source.trim(),
          targetRunes: toNum(form.targetRunes),
          overlapRunes: toNum(form.overlapRunes),
          content: form.content.trim(),
        })
        toast.ok(`文档已入库并切分为 ${toNum(res?.doc?.chunkCount)} 个切片`)
        onDone(res)
        return res
      } catch (e) {
        setErrMsg(e.message)
        throw e
      }
    })
  }

  return (
    <Modal
      title="录入知识文档并执行滑窗切片"
      onClose={onClose}
      width={680}
      dirty
      footer={
        <>
          <Btn onClick={onClose}>取消</Btn>
          <Btn kind="pri" loading={busy} onClick={submit}>保存并自动切片</Btn>
        </>
      }
    >
      {errMsg && <div className="biz-alert biz-err" style={{ marginBottom: 10 }}>{errMsg}</div>}
      <div className="biz-form">
        <Field label="文档标题" req full>
          <Input value={form.title} onChange={v => set('title', v)} placeholder="如：二级生化系统抗冲击调控规程" />
        </Field>
        <Field label="知识分类" req>
          <Select value={form.category} onChange={v => set('category', v)} options={DOC_CATEGORIES.map(c => ({ v: c, n: c }))} />
        </Field>
        <Field label="版本号">
          <Input value={form.version} onChange={v => set('version', v)} placeholder="如：V3.5" />
        </Field>
        <Field label="来源/编制部门" full>
          <Input value={form.source} onChange={v => set('source', v)} placeholder="如：集团生产技术部" />
        </Field>
        <Field label="目标切片长度 (字符)">
          <Input type="number" min="60" max="800" value={form.targetRunes} onChange={v => set('targetRunes', v)} />
        </Field>
        <Field label="相邻重叠长度 (字符)">
          <Input type="number" min="0" max="200" value={form.overlapRunes} onChange={v => set('overlapRunes', v)} />
        </Field>
        <Field
          label="制度 / 预案 / 案例正文"
          req
          full
          hint="系统将按自然段优先 + 滑窗重叠切分，并自动提取中文二元/三元及英文词频"
        >
          <div style={{ marginBottom: 6 }}>
            <Btn sm kind="soft" onClick={fillSample}>填入水务长篇规程示例</Btn>
          </div>
          <Area rows={7} value={form.content} onChange={v => set('content', v)} placeholder="粘贴规程、应急预案或运维手册正文..." />
        </Field>
      </div>
    </Modal>
  )
}

function DocChunksDrawer({ doc, onClose }) {
  const q = useLoad(() => biz.get(`/t43-ai/rag/docs/${doc.id}/chunks`), [doc.id])
  const chunks = q.data?.chunks || []

  return (
    <Drawer
      title={`切片明细 · ${doc.title}`}
      sub={`${doc.docCode} · ${doc.category} · 共 ${doc.chunkCount} 个切片`}
      onClose={onClose}
      width={680}
      footer={<Btn onClick={onClose}>关闭</Btn>}
    >
      {q.loading ? (
        <div className="biz-muted">加载切片详情中…</div>
      ) : chunks.length === 0 ? (
        <Empty text="暂无切片记录" />
      ) : (
        <div style={{ display: 'flex', flexDirection: 'column', gap: 12 }}>
          {chunks.map(ch => {
            const termsObj = parseJsonObj(ch.termsJson)
            const topTerms = Object.entries(termsObj)
              .sort((a, b) => toNum(b[1]) - toNum(a[1]))
              .slice(0, 10)
            return (
              <div
                key={ch.id}
                style={{ padding: 12, borderRadius: 10, border: '1px solid #e2e8f0', background: '#fff' }}
              >
                <div style={{ display: 'flex', alignItems: 'center', gap: 8, marginBottom: 6 }}>
                  <Tag c="blue">#{ch.seqNo}</Tag>
                  <b style={{ fontSize: 13 }}>{ch.chunkCode}</b>
                  <span className="biz-sp" />
                  <span className="biz-muted" style={{ fontSize: 12 }}>词元总频次：{ch.tokenCount}</span>
                </div>
                <div style={{ fontSize: 13, lineHeight: 1.65, color: '#0f172a', marginBottom: 8 }}>{ch.content}</div>
                <div style={{ display: 'flex', gap: 6, flexWrap: 'wrap', fontSize: 11 }}>
                  <span className="biz-muted">高频索引词元：</span>
                  {topTerms.map(([term, cnt]) => (
                    <span
                      key={term}
                      style={{ background: '#f1f5f9', padding: '1px 6px', borderRadius: 4, color: '#475569' }}
                    >
                      {term} ({cnt})
                    </span>
                  ))}
                </div>
              </div>
            )
          })}
        </div>
      )}
    </Drawer>
  )
}

// ---------------------------------------------------------------- Tab 2：AI 研判建议单人机审签

function ProposalsTab({ plantId, plantMap, presetEvidences, onClearPreset, onChanged, onGoFeedback, canEdit, focusId }) {
  const [domain, setDomain] = useState('')
  const [status, setStatus] = useState('')
  const [kw, setKw] = useState('')
  const [formModal, setFormModal] = useState(null) // null | { mode: 'create'|'edit', row?, evidences? }
  const [detailRow, setDetailRow] = useState(null)
  const [run, busy] = useAct()

  const q = useLoad(
    () => biz.get('/t43-ai/proposals', { plantId, domain, status, kw, size: 50 }),
    [plantId, domain, status, kw]
  )
  const rows = q.data?.list || []

  const effectiveModal = useMemo(() => {
    if (formModal) return formModal
    if (presetEvidences && presetEvidences.length) {
      return { mode: 'create', evidences: presetEvidences }
    }
    return null
  }, [formModal, presetEvidences])

  const closeModal = () => {
    setFormModal(null)
    if (presetEvidences) onClearPreset()
  }

  const reloadBoth = () => {
    q.reload()
    onChanged()
  }

  const submitForReview = row => {
    run(async () => {
      const updated = await biz.post(`/t43-ai/proposals/${row.id}/submit`, {})
      toast.ok('已校验依据与安全约束，成功提交审签')
      if (detailRow && detailRow.id === row.id) setDetailRow(updated)
      reloadBoth()
      return updated
    })
  }

  return (
    <>
      <Card
        title="AI 研判建议单与人机审签闭环"
        sub="硬门禁：无知识库真实切片依据或无安全约束禁提交 (400)；严禁同人自审自批 (400)；审批放行事务内自动派发 WorkOrder(FromAI=true)"
        icon="shield"
        ext={canEdit ? (
          <Btn kind="pri" icon="plus" onClick={() => setFormModal({ mode: 'create', evidences: [] })}>
            新建 AI 研判建议单
          </Btn>
        ) : null}
      >
        <FilterBar right={<Btn sm icon="refresh" onClick={q.reload}>刷新列表</Btn>}>
          <Select
            value={domain}
            onChange={setDomain}
            all="全部业务域"
            options={PROPOSAL_DOMAINS.map(d => ({ v: d, n: d }))}
          />
          <Select
            value={status}
            onChange={setStatus}
            all="全部审签状态"
            options={[
              { v: 'draft', n: '草稿' },
              { v: 'pending_review', n: '待审签' },
              { v: 'approved', n: '已放行' },
              { v: 'rejected', n: '已驳回' },
              { v: 'executed', n: '已闭环反哺' },
            ]}
          />
          <Search value={kw} onChange={setKw} placeholder="单号/标题/诊断/工单号" />
        </FilterBar>

        {q.error && !q.data && (
          <div className="biz-alert biz-err">加载研判建议单失败：{q.error}</div>
        )}

        <Table
          loading={q.loading}
          rows={sortFocusTop(rows, focusId)}
          rowClass={r => focusId > 0 && Number(r.id) === focusId ? 'biz-row-on' : undefined}
          onRow={r => setDetailRow(r)}
          empty="暂无 AI 研判建议单，可点击右上角「新建 AI 研判建议单」"
          columns={[
            { k: 'proposalCode', t: '研判单号', w: 185, r: r => <div style={{ display: 'flex', alignItems: 'center', gap: 6, flexWrap: 'wrap' }}><span>{r.proposalCode}</span><FocusBadge id={r.id} focusId={focusId} /></div> },
            { k: 'plantId', t: '所属厂站', w: 105, r: r => plantMap[String(r.plantId)] || `厂站 #${r.plantId}` },
            { k: 'domain', t: '业务域', w: 92, r: r => <Tag c="blue">{r.domain}</Tag> },
            {
              k: 'title',
              t: '研判建议主题',
              r: r => (
                <div>
                  <b>{r.title}</b>
                  <div className="biz-muted" style={{ fontSize: 11 }}>
                    拟制：{r.proposedBy || '--'} · 置信度 {fmtN(r.confidencePct, 1)}%
                  </div>
                </div>
              ),
            },
            {
              k: 'evidenceJson',
              t: '知识依据',
              w: 92,
              num: true,
              r: r => {
                const cnt = parseJsonArr(r.evidenceJson).length
                return cnt > 0 ? <Tag c="green">{cnt} 条切片</Tag> : <Tag c="red">0 条</Tag>
              },
            },
            {
              k: 'workOrderCode',
              t: '派发 AI 工单',
              w: 175,
              r: r => r.workOrderCode ? (
                <span style={{ display: 'inline-flex', alignItems: 'center', gap: 4 }}>
                  <Tag c="purple">FromAI</Tag>
                  <b style={{ fontSize: 12 }}>{r.workOrderCode}</b>
                </span>
              ) : (
                <span className="biz-muted">{TARGET_TYPES[r.targetType] || '--'}</span>
              ),
            },
            {
              k: 'status',
              t: '审签状态',
              w: 105,
              r: r => {
                const st = PROPOSAL_STATUS[r.status] || ['gray', r.status]
                return <Tag c={st[0]} dot>{st[1]}</Tag>
              },
            },
            {
              k: 'op',
              t: '操作',
              w: 225,
              r: r => (
                <span style={{ display: 'inline-flex', gap: 6 }} onClick={e => e.stopPropagation()}>
                  <Btn sm icon="eye" onClick={() => setDetailRow(r)}>{canEdit ? '审签/详情' : '查看详情'}</Btn>
                  {canEdit && (r.status === 'draft' || r.status === 'rejected') && (
                    <>
                      <Btn sm kind="soft" onClick={() => setFormModal({ mode: 'edit', row: r })}>编辑</Btn>
                      <Btn sm kind="pri" loading={busy} onClick={() => submitForReview(r)}>提交</Btn>
                    </>
                  )}
                  {canEdit && (r.status === 'approved' || r.status === 'executed') && (
                    <Btn sm kind="ok" onClick={() => onGoFeedback(r)}>复盘反哺</Btn>
                  )}
                </span>
              ),
            },
          ]}
        />
      </Card>

      {effectiveModal && (
        <ProposalFormModal
          mode={effectiveModal.mode}
          row={effectiveModal.row}
          presetEvidences={effectiveModal.evidences}
          defaultPlantId={plantId}
          onClose={closeModal}
          onDone={() => {
            closeModal()
            reloadBoth()
          }}
        />
      )}

      {detailRow && (
        <ProposalDrawer
          row={detailRow}
          plantName={plantMap[String(detailRow.plantId)] || `厂站 #${detailRow.plantId}`}
          canEdit={canEdit}
          onClose={() => setDetailRow(null)}
          onUpdated={updated => {
            setDetailRow(updated)
            reloadBoth()
          }}
          onGoFeedback={p => {
            setDetailRow(null)
            onGoFeedback(p)
          }}
        />
      )}
    </>
  )
}

function ProposalFormModal({ mode, row, presetEvidences, defaultPlantId, onClose, onDone }) {
  const plants = usePlants()
  const isEdit = mode === 'edit' && row

  const [form, setForm] = useState(() => ({
    plantId: isEdit ? String(row.plantId) : (defaultPlantId || (plants[0] ? String(plants[0].id) : '')),
    domain: isEdit ? row.domain : '污水工艺',
    targetType: isEdit ? row.targetType : 'work_order',
    title: isEdit ? row.title : '',
    diagnosis: isEdit ? row.diagnosis : '',
    actionPlan: isEdit ? row.actionPlan : '',
    safetyConstraints: isEdit ? (row.safetyConstraints || '') : '',
    confidencePct: isEdit ? String(row.confidencePct || 90) : '91.5',
    proposedBy: isEdit ? (row.proposedBy || '') : '',
  }))

  const [selectedEvs, setSelectedEvs] = useState(() => {
    if (isEdit) return parseJsonArr(row.evidenceJson)
    return presetEvidences || []
  })
  const [ragKw, setRagKw] = useState('总氮 碳源 鼓风机 振动')
  const [ragHits, setRagHits] = useState([])
  const [errMsg, setErrMsg] = useState('')
  const [run, busy] = useAct()
  const set = (k, v) => setForm(s => ({ ...s, [k]: v }))

  const searchEvidences = () => {
    const q = ragKw.trim()
    if (!q) return
    run(async () => {
      try {
        const res = await biz.post('/t43-ai/rag/search', { query: q, topK: 6 })
        setRagHits(res?.hits || [])
        return res
      } catch (e) {
        setErrMsg(e.message)
        throw e
      }
    })
  }

  const toggleEvidence = hit => {
    setSelectedEvs(prev => {
      const exists = prev.some(x => x.chunkId === hit.chunkId)
      if (exists) return prev.filter(x => x.chunkId !== hit.chunkId)
      return [
        ...prev,
        {
          chunkId: hit.chunkId,
          chunkCode: hit.chunkCode,
          docId: hit.docId,
          docTitle: hit.docTitle,
          category: hit.category,
          snippet: hit.content,
          score: hit.score,
        },
      ]
    })
  }

  const saveProposal = andSubmit => {
    setErrMsg('')
    run(async () => {
      try {
        const pid = form.plantId ? Number(form.plantId) : (plants[0] ? plants[0].id : 0)
        const payload = {
          plantId: pid,
          domain: form.domain,
          targetType: form.targetType,
          title: form.title.trim(),
          diagnosis: form.diagnosis.trim(),
          actionPlan: form.actionPlan.trim(),
          safetyConstraints: form.safetyConstraints.trim(),
          confidencePct: toNum(form.confidencePct),
          proposedBy: form.proposedBy.trim(),
          evidenceChunkIds: selectedEvs.map(e => e.chunkId),
          evidences: selectedEvs,
          hasEvidencePatch: true,
        }
        const saved = isEdit
          ? await biz.put(`/t43-ai/proposals/${row.id}`, payload)
          : await biz.post('/t43-ai/proposals', payload)

        if (andSubmit) {
          await biz.post(`/t43-ai/proposals/${saved.id}/submit`, {
            evidenceChunkIds: selectedEvs.map(e => e.chunkId),
            safetyConstraints: form.safetyConstraints.trim(),
          })
          toast.ok('研判单已保存并提交人机审签')
        } else {
          toast.ok('研判建议草稿已保存')
        }
        onDone(saved)
        return saved
      } catch (e) {
        setErrMsg(e.message)
        throw e
      }
    })
  }

  return (
    <Modal
      title={isEdit ? `编辑 AI 研判建议单 · ${row.proposalCode}` : '新建 AI 研判建议单'}
      onClose={onClose}
      width={740}
      dirty
      footer={
        <>
          <Btn onClick={onClose}>取消</Btn>
          <Btn kind="soft" loading={busy} onClick={() => saveProposal(false)}>保存草稿</Btn>
          <Btn kind="pri" loading={busy} onClick={() => saveProposal(true)}>保存并提交审签</Btn>
        </>
      }
    >
      {errMsg && <div className="biz-alert biz-err" style={{ marginBottom: 10 }}>服务端门禁拦截：{errMsg}</div>}
      <div className="biz-form">
        <Field label="所属厂站" req>
          <PlantSelect value={form.plantId} onChange={v => set('plantId', v)} all={false} plants={plants} />
        </Field>
        <Field label="业务域" req>
          <Select value={form.domain} onChange={v => set('domain', v)} options={PROPOSAL_DOMAINS.map(d => ({ v: d, n: d }))} />
        </Field>
        <Field label="放行落地方式" req>
          <Select
            value={form.targetType}
            onChange={v => set('targetType', v)}
            options={[
              { v: 'work_order', n: '自动派发工艺调整工单 (WorkOrder)' },
              { v: 'dispatch_draft', n: '生成调度建议草稿' },
            ]}
          />
        </Field>
        <Field label="模型置信度 (%)">
          <Input type="number" min="1" max="100" step="0.1" value={form.confidencePct} onChange={v => set('confidencePct', v)} />
        </Field>
        <Field label="研判建议标题" req full>
          <Input value={form.title} onChange={v => set('title', v)} placeholder="如：二期生物池总氮偏高碳源调控建议" />
        </Field>
        <Field label="拟制人 (留空取当前登录人)">
          <Input value={form.proposedBy} onChange={v => set('proposedBy', v)} placeholder="如：AI智能研判助手（同人不可自审）" />
        </Field>
        <Field label="安全约束条件 (提交审签必填)" req full>
          <Input
            value={form.safetyConstraints}
            onChange={v => set('safetyConstraints', v)}
            placeholder="如：好氧段 DO 严禁低于 1.2 mg/L，碳源单次上调不超过 25%"
          />
        </Field>
        <Field label="问题诊断与研判分析" req full>
          <Area rows={3} value={form.diagnosis} onChange={v => set('diagnosis', v)} placeholder="描述进水负荷、水质/设备波动趋势及机理判断" />
        </Field>
        <Field label="推荐处置与调控方案" req full>
          <Area rows={3} value={form.actionPlan} onChange={v => set('actionPlan', v)} placeholder="分步骤列出参数调控幅度、倒机顺序及复核要求" />
        </Field>

        <Field
          label={`引用 RAG 知识切片依据 (已选 ${selectedEvs.length} 条，提交审签至少需 1 条)`}
          full
        >
          <div style={{ display: 'flex', gap: 8, marginBottom: 8 }}>
            <div style={{ flex: 1 }}>
              <Input
                value={ragKw}
                onChange={setRagKw}
                placeholder="输入关键词检索可引用的知识切片"
                onKeyDown={e => e.key === 'Enter' && searchEvidences()}
              />
            </div>
            <Btn sm kind="pri" icon="search" loading={busy} onClick={searchEvidences}>检索切片</Btn>
            {selectedEvs.length > 0 && (
              <Btn sm kind="soft" onClick={() => setSelectedEvs([])}>清空已选(测无依据拦截)</Btn>
            )}
          </div>

          {selectedEvs.length > 0 && (
            <div style={{ display: 'flex', flexWrap: 'wrap', gap: 6, marginBottom: 8 }}>
              {selectedEvs.map(ev => (
                <Tag key={ev.chunkId} c="green">
                  {ev.chunkCode} · {ev.docTitle}
                  <span
                    style={{ marginLeft: 6, cursor: 'pointer', fontWeight: 700 }}
                    onClick={() => setSelectedEvs(prev => prev.filter(x => x.chunkId !== ev.chunkId))}
                  >
                    ×
                  </span>
                </Tag>
              ))}
            </div>
          )}

          {ragHits.length > 0 && (
            <div
              style={{
                maxHeight: 170,
                overflowY: 'auto',
                border: '1px solid #e2e8f0',
                borderRadius: 8,
                padding: 8,
                background: '#f8fafc',
                display: 'flex',
                flexDirection: 'column',
                gap: 6,
              }}
            >
              {ragHits.map(hit => {
                const checked = selectedEvs.some(x => x.chunkId === hit.chunkId)
                return (
                  <div
                    key={hit.chunkId}
                    onClick={() => toggleEvidence(hit)}
                    style={{
                      padding: 8,
                      borderRadius: 6,
                      background: checked ? '#eff6ff' : '#fff',
                      border: checked ? '1px solid #93c5fd' : '1px solid #e2e8f0',
                      cursor: 'pointer',
                      fontSize: 12,
                    }}
                  >
                    <div style={{ display: 'flex', alignItems: 'center', gap: 6 }}>
                      <Check checked={checked} onChange={() => {}} />
                      <b>{hit.docTitle}</b>
                      <Tag c="blue">{hit.chunkCode}</Tag>
                      <span className="biz-muted">得分 {fmtN(hit.score, 2)}</span>
                    </div>
                    <div className="biz-muted" style={{ marginTop: 3 }}>{hit.content}</div>
                  </div>
                )
              })}
            </div>
          )}
        </Field>
      </div>
    </Modal>
  )
}

function ProposalDrawer({ row, plantName, canEdit, onClose, onUpdated, onGoFeedback }) {
  const detailLoad = useLoad(() => biz.get(`/t43-ai/proposals/${row.id}`), [row.id])
  const cur = detailLoad.data?.proposal || row
  const evidences = detailLoad.data?.evidences || parseJsonArr(cur.evidenceJson)
  const feedbacks = detailLoad.data?.feedbacks || []

  const [reviewNote, setReviewNote] = useState('')
  const [assignee, setAssignee] = useState('工艺运行班组')
  const [errMsg, setErrMsg] = useState('')
  const [run, busy] = useAct()

  const st = PROPOSAL_STATUS[cur.status] || ['gray', cur.status]
  const stepIdx = cur.status === 'draft' || cur.status === 'rejected'
    ? 0
    : cur.status === 'pending_review'
      ? 1
      : cur.status === 'approved'
        ? 2
        : 3

  const doSubmit = () => {
    setErrMsg('')
    run(async () => {
      try {
        const updated = await biz.post(`/t43-ai/proposals/${cur.id}/submit`, {})
        toast.ok('已提交人机审签')
        detailLoad.reload()
        onUpdated(updated)
        return updated
      } catch (e) {
        setErrMsg(e.message)
        throw e
      }
    })
  }

  const doApprove = () => {
    setErrMsg('')
    run(async () => {
      try {
        const res = await biz.post(`/t43-ai/proposals/${cur.id}/approve`, {
          reviewNote: reviewNote.trim(),
          assignee: assignee.trim(),
        })
        const woCode = res?.workOrder?.code || res?.proposal?.workOrderCode
        toast.ok(woCode ? `异人审批放行成功，已自动派发 AI 工单 ${woCode}` : '异人审批放行成功')
        detailLoad.reload()
        if (res?.proposal) onUpdated(res.proposal)
        return res
      } catch (e) {
        setErrMsg(e.message)
        throw e
      }
    })
  }

  const doReject = () => {
    setErrMsg('')
    run(async () => {
      try {
        const updated = await biz.post(`/t43-ai/proposals/${cur.id}/reject`, {
          reviewNote: reviewNote.trim(),
        })
        toast.ok('已驳回该研判建议单')
        detailLoad.reload()
        onUpdated(updated)
        return updated
      } catch (e) {
        setErrMsg(e.message)
        throw e
      }
    })
  }

  return (
    <Drawer
      title={`AI 研判建议单审签 · ${cur.proposalCode}`}
      sub={`${plantName} · ${cur.domain} · ${TARGET_TYPES[cur.targetType] || cur.targetType}`}
      onClose={onClose}
      width={680}
      footer={
        <>
          <Btn onClick={onClose}>关闭</Btn>
          {canEdit && (cur.status === 'draft' || cur.status === 'rejected') && (
            <Btn kind="pri" loading={busy} onClick={doSubmit}>提交审签</Btn>
          )}
          {canEdit && cur.status === 'pending_review' && (
            <>
              <Btn kind="danger" loading={busy} onClick={doReject}>驳回建议单</Btn>
              <Btn kind="ok" loading={busy} onClick={doApprove}>异人审批放行并派单</Btn>
            </>
          )}
          {canEdit && (cur.status === 'approved' || cur.status === 'executed') && (
            <Btn kind="pri" icon="spark" onClick={() => onGoFeedback(cur)}>前往成效复盘与反哺</Btn>
          )}
        </>
      }
    >
      <Steps
        cur={stepIdx}
        finished={cur.status === 'executed'}
        items={[
          { n: '草稿拟制', sub: cur.proposedBy || '--' },
          { n: '待人机审签', sub: `${evidences.length} 条依据` },
          { n: '异人放行派单', sub: cur.workOrderCode || '待放行' },
          { n: '复盘反哺', sub: cur.feedbackCaseId ? `案例 #${cur.feedbackCaseId}` : '待复盘' },
        ]}
      />

      {errMsg && <div className="biz-alert biz-err" style={{ margin: '12px 0' }}>硬门禁拦截：{errMsg}</div>}

      <div style={{ display: 'grid', gridTemplateColumns: 'repeat(4, minmax(0, 1fr))', gap: 10, margin: '14px 0' }}>
        <Stat k="当前状态" v={st[1]} />
        <Stat k="模型置信度" v={fmtN(cur.confidencePct, 1)} unit="%" />
        <Stat k="引用切片" v={fmtN(evidences.length, 0)} unit="条" />
        <Stat k="关联 AI 工单" v={cur.workOrderCode || '--'} />
      </div>

      <div style={{ padding: 12, borderRadius: 10, border: '1px solid #e2e8f0', background: '#fff', marginBottom: 12 }}>
        <div style={{ fontWeight: 600, fontSize: 14, marginBottom: 6 }}>{cur.title}</div>
        <div style={{ fontSize: 13, marginBottom: 8 }}>
          <span className="biz-muted">问题研判：</span>{cur.diagnosis}
        </div>
        <div style={{ fontSize: 13, marginBottom: 8, whiteSpace: 'pre-line' }}>
          <span className="biz-muted">推荐方案：</span>{cur.actionPlan}
        </div>
        <div
          style={{
            padding: 8,
            borderRadius: 6,
            background: cur.safetyConstraints ? '#fffbeb' : '#fef2f2',
            border: cur.safetyConstraints ? '1px solid #fde68a' : '1px solid #fecaca',
            fontSize: 13,
          }}
        >
          <b>安全约束红线：</b>{cur.safetyConstraints || '未填写安全约束（将被 400 拦截）'}
        </div>
        {cur.workOrderCode && (
          <div style={{ marginTop: 8, display: 'flex', alignItems: 'center', gap: 8, fontSize: 13 }}>
            <Tag c="purple">FromAI = true</Tag>
            <span>已自动派发工艺调整工单：<b>{cur.workOrderCode}</b>（工单 ID #{cur.workOrderId}）</span>
          </div>
        )}
      </div>

      <div style={{ fontSize: 13, fontWeight: 600, marginBottom: 8 }}>引用的知识库切片依据 ({evidences.length})</div>
      {evidences.length === 0 ? (
        <div className="biz-alert biz-err" style={{ marginBottom: 12 }}>暂无引用知识切片，提交审签将被服务端硬门禁拦截。</div>
      ) : (
        <div style={{ display: 'flex', flexDirection: 'column', gap: 8, marginBottom: 12 }}>
          {evidences.map((ev, idx) => (
            <div key={ev.chunkId || idx} style={{ padding: 10, borderRadius: 8, background: '#f8fafc', border: '1px solid #e2e8f0', fontSize: 12 }}>
              <div style={{ display: 'flex', alignItems: 'center', gap: 6, marginBottom: 4 }}>
                <Tag c="blue">{ev.chunkCode}</Tag>
                <Tag c="purple">{ev.category}</Tag>
                <b>{ev.docTitle}</b>
              </div>
              <div className="biz-muted">{ev.snippet}</div>
            </div>
          ))}
        </div>
      )}

      {canEdit && cur.status === 'pending_review' && (
        <Card title="人机审签签发操作（异人校验）" icon="shield">
          <div className="biz-form">
            <Field label="工单接收班组/责任人">
              <Input value={assignee} onChange={setAssignee} placeholder="如：工艺运行班组" />
            </Field>
            <Field label="审签 / 驳回意见" full hint="驳回时必须填写驳回意见；若当前登录人与拟制人同名将被 400 拦截">
              <Area rows={2} value={reviewNote} onChange={setReviewNote} placeholder="填写核验结论、补充安全限制或驳回理由" />
            </Field>
          </div>
        </Card>
      )}

      {cur.reviewedBy && (
        <div className="biz-alert" style={{ marginTop: 12, fontSize: 12 }}>
          <b>审签记录：</b>{cur.reviewedBy} 于 {fmtT(cur.reviewedAt)} 批注：{cur.reviewNote || '--'}
        </div>
      )}

      {feedbacks.length > 0 && (
        <div style={{ marginTop: 12 }}>
          <div style={{ fontSize: 13, fontWeight: 600, marginBottom: 6 }}>已关联成效复盘 ({feedbacks.length})</div>
          {feedbacks.map(fb => {
            const rt = OUTCOME_RATINGS[fb.outcomeRating] || ['gray', fb.outcomeRating]
            return (
              <div key={fb.id} style={{ padding: 10, borderRadius: 8, background: '#ecfdf5', border: '1px solid #a7f3d0', fontSize: 12 }}>
                <div style={{ display: 'flex', gap: 8, alignItems: 'center', marginBottom: 4 }}>
                  <b>{fb.feedbackCode}</b>
                  <Tag c={rt[0]}>{rt[1]}</Tag>
                  {fb.promotedToKb && <Tag c="purple">已反哺案例库 (RAG #{fb.ragDocId})</Tag>}
                </div>
                <div>{fb.actualEffect}</div>
              </div>
            )
          })}
        </div>
      )}
    </Drawer>
  )
}

// ---------------------------------------------------------------- Tab 3：处置复盘与反哺案例库

function FeedbackTab({ plantId, plantMap, ov, presetProposal, onClearPreset, onChanged, canEdit, focusId }) {
  const [ratingFilter, setRatingFilter] = useState('')
  const [promotedFilter, setPromotedFilter] = useState('')
  const [kw, setKw] = useState('')
  const [fbModalProposal, setFbModalProposal] = useState(null)
  const [previewDoc, setPreviewDoc] = useState(null)

  const fbLoad = useLoad(
    () => biz.get('/t43-ai/feedbacks', { plantId, outcomeRating: ratingFilter, promotedToKb: promotedFilter, kw, size: 50 }),
    [plantId, ratingFilter, promotedFilter, kw]
  )
  const propLoad = useLoad(() => biz.get('/t43-ai/proposals', { plantId, size: 50 }), [plantId])

  const feedbacks = fbLoad.data?.list || []
  const proposals = propLoad.data?.list || []

  const activeModalProp = useMemo(() => {
    if (fbModalProposal) return fbModalProposal
    if (presetProposal) return presetProposal
    return null
  }, [fbModalProposal, presetProposal])

  const closeFbModal = () => {
    setFbModalProposal(null)
    if (presetProposal) onClearPreset()
  }

  const domainChartOption = useMemo(() => {
    const doms = ov?.domainDist || []
    if (!doms.length) return null
    return {
      tooltip: { trigger: 'axis', axisPointer: { type: 'shadow' } },
      legend: { top: 0, right: 10 },
      grid: { left: 46, right: 20, top: 36, bottom: 28 },
      xAxis: { type: 'category', data: doms.map(d => d.domain) },
      yAxis: { type: 'value', name: '建议单数' },
      series: [
        { name: '研判建议总数', type: 'bar', barMaxWidth: 26, data: doms.map(d => toNum(d.total)) },
        { name: '已放行/闭环数', type: 'bar', barMaxWidth: 26, data: doms.map(d => toNum(d.approved)) },
      ],
    }
  }, [ov])

  const outcomeChartOption = useMemo(() => {
    const st = ov?.outcomeStats
    if (!st) return null
    const eff = toNum(st.effective)
    const part = toNum(st.partial)
    const ineff = toNum(st.ineffective)
    if (eff + part + ineff === 0) return null
    return {
      tooltip: { trigger: 'item' },
      legend: { bottom: 0 },
      series: [
        {
          name: '复盘成效分布',
          type: 'pie',
          radius: ['42%', '68%'],
          center: ['50%', '44%'],
          label: { formatter: '{b}: {c} ({d}%)' },
          data: [
            { name: '显著有效', value: eff },
            { name: '部分改善', value: part },
            { name: '未达预期', value: ineff },
          ],
        },
      ],
    }
  }, [ov])

  return (
    <>
      <div style={{ display: 'grid', gridTemplateColumns: '1.2fr 1fr', gap: 14, marginBottom: 14 }}>
        <Card
          title="各业务域研判采纳与闭环成效统计"
          sub="对比各业务域 AI 建议产出总量与人工审签放行/执行闭环量"
          icon="chart"
        >
          <BizChart option={domainChartOption} height={240} />
        </Card>
        <Card
          title="处置成效复盘评价分布"
          sub="复盘后一键反哺沉淀为可检索 RAG 案例切片，持续强化知识库召回精度"
          icon="target"
        >
          <BizChart option={outcomeChartOption} height={240} />
        </Card>
      </div>

      <Card
        title="处置复盘与案例反哺台账"
        sub="硬门禁：仅已审签放行（approved）或已执行（executed）的建议单允许复盘；勾选反哺后事务回写 AIKnowledge 与 RAG 切片"
        icon="spark"
        ext={canEdit ? (
          <Btn
            kind="pri"
            icon="plus"
            onClick={() => setFbModalProposal(proposals.find(p => p.status === 'approved' || p.status === 'executed') || proposals[0] || { id: 0 })}
          >
            填报处置复盘并反哺
          </Btn>
        ) : null}
      >
        <FilterBar right={<Btn sm icon="refresh" onClick={fbLoad.reload}>刷新台账</Btn>}>
          <Select
            value={ratingFilter}
            onChange={setRatingFilter}
            all="全部成效评级"
            options={[
              { v: 'effective', n: '显著有效' },
              { v: 'partial', n: '部分改善' },
              { v: 'ineffective', n: '未达预期' },
            ]}
          />
          <Select
            value={promotedFilter}
            onChange={setPromotedFilter}
            all="全部反哺状态"
            options={[{ v: 'true', n: '已反哺案例库' }, { v: 'false', n: '仅复盘记录' }]}
          />
          <Search value={kw} onChange={setKw} placeholder="复盘单号/实际成效/偏差说明" />
        </FilterBar>

        {fbLoad.error && !fbLoad.data && (
          <div className="biz-alert biz-err">加载复盘台账失败：{fbLoad.error}</div>
        )}

        <Table
          loading={fbLoad.loading}
          rows={sortFocusTop(feedbacks, focusId)}
          rowClass={r => focusId > 0 && Number(r.id) === focusId ? 'biz-row-on' : undefined}
          empty="暂无处置复盘与反哺案例记录，可点击右上角「填报处置复盘并反哺」"
          columns={[
            { k: 'feedbackCode', t: '复盘单号', w: 185, r: r => <div style={{ display: 'flex', alignItems: 'center', gap: 6, flexWrap: 'wrap' }}><span>{r.feedbackCode}</span><FocusBadge id={r.id} focusId={focusId} /></div> },
            {
              k: 'proposalCode',
              t: '关联研判建议单',
              r: r => (
                <div>
                  <b>{r.proposalTitle || `建议单 #${r.proposalId}`}</b>
                  <div className="biz-muted" style={{ fontSize: 11 }}>
                    {r.proposalCode || `#${r.proposalId}`} · {plantMap[String(r.plantId)] || `厂站 #${r.plantId}`}
                    {r.domain ? ` · ${r.domain}` : ''}
                  </div>
                </div>
              ),
            },
            {
              k: 'outcomeRating',
              t: '成效评级',
              w: 98,
              r: r => {
                const rt = OUTCOME_RATINGS[r.outcomeRating] || ['gray', r.outcomeRating]
                return <Tag c={rt[0]} dot>{rt[1]}</Tag>
              },
            },
            { k: 'actualEffect', t: '实际处置成效' },
            {
              k: 'promotedToKb',
              t: '反哺案例库 / RAG 切片',
              w: 185,
              r: r => r.promotedToKb ? (
                <div style={{ display: 'flex', alignItems: 'center', gap: 6, flexWrap: 'wrap' }}>
                  <Tag c="purple">KB #{r.knowledgeId} · RAG #{r.ragDocId}</Tag>
                  {r.ragDocId > 0 && (
                    <Btn
                      sm
                      kind="link"
                      onClick={() => setPreviewDoc({ id: r.ragDocId, title: r.proposalTitle || r.feedbackCode, docCode: `RAG #${r.ragDocId}`, category: '案例', chunkCount: 1 })}
                    >
                      看切片
                    </Btn>
                  )}
                </div>
              ) : (
                <Tag c="gray">未反哺</Tag>
              ),
            },
            { k: 'createdBy', t: '复盘人', w: 96 },
            { k: 'createdAt', t: '复盘时间', w: 140, r: r => fmtT(r.createdAt) },
          ]}
        />
      </Card>

      {activeModalProp && (
        <FeedbackModal
          initialProposal={activeModalProp}
          proposals={proposals}
          onClose={closeFbModal}
          onDone={() => {
            closeFbModal()
            fbLoad.reload()
            propLoad.reload()
            onChanged()
          }}
        />
      )}

      {previewDoc && (
        <DocChunksDrawer doc={previewDoc} onClose={() => setPreviewDoc(null)} />
      )}
    </>
  )
}

function FeedbackModal({ initialProposal, proposals, onClose, onDone }) {
  const [proposalId, setProposalId] = useState(
    initialProposal?.id ? String(initialProposal.id) : (proposals[0] ? String(proposals[0].id) : '')
  )
  const [outcomeRating, setOutcomeRating] = useState('effective')
  const [actualEffect, setActualEffect] = useState('')
  const [paramDiffNote, setParamDiffNote] = useState('')
  const [promoteToKb, setPromoteToKb] = useState(true)
  const [errMsg, setErrMsg] = useState('')
  const [run, busy] = useAct()

  const selectedProp = useMemo(
    () => proposals.find(p => String(p.id) === String(proposalId)) || initialProposal,
    [proposals, proposalId, initialProposal]
  )

  const submit = () => {
    setErrMsg('')
    if (!proposalId || Number(proposalId) <= 0) {
      setErrMsg('请先选择一条 AI 研判建议单')
      return
    }
    run(async () => {
      try {
        const res = await biz.post(`/t43-ai/proposals/${proposalId}/feedback`, {
          outcomeRating,
          actualEffect: actualEffect.trim(),
          paramDiffNote: paramDiffNote.trim(),
          promoteToKb,
        })
        toast.ok(
          promoteToKb
            ? `复盘完成，已反哺案例库 (KB #${res?.feedback?.knowledgeId} / RAG #${res?.feedback?.ragDocId})`
            : '处置成效复盘已保存'
        )
        onDone(res)
        return res
      } catch (e) {
        setErrMsg(e.message)
        throw e
      }
    })
  }

  return (
    <Modal
      title="处置成效复盘与反哺案例库"
      onClose={onClose}
      width={640}
      dirty
      footer={
        <>
          <Btn onClick={onClose}>取消</Btn>
          <Btn kind="pri" loading={busy} onClick={submit}>提交复盘并闭环</Btn>
        </>
      }
    >
      {errMsg && <div className="biz-alert biz-err" style={{ marginBottom: 10 }}>服务端门禁拦截：{errMsg}</div>}
      <div className="biz-form">
        <Field label="选择研判建议单" req full hint="选择未放行（草稿/待审签/已驳回）建议单提交将被服务端 400 拦截">
          <Select
            value={proposalId}
            onChange={setProposalId}
            options={proposals.map(p => ({
              v: String(p.id),
              n: `[${(PROPOSAL_STATUS[p.status] || ['', p.status])[1]}] ${p.proposalCode} · ${p.title}`,
            }))}
          />
        </Field>
        {selectedProp && selectedProp.id > 0 && (
          <div className="biz-full" style={{ padding: 10, borderRadius: 8, background: '#f8fafc', border: '1px solid #e2e8f0', fontSize: 12 }}>
            <div><b>当前状态：</b>{(PROPOSAL_STATUS[selectedProp.status] || ['', selectedProp.status])[1]} · <b>业务域：</b>{selectedProp.domain}</div>
            <div className="biz-muted" style={{ marginTop: 4 }}>安全约束：{selectedProp.safetyConstraints || '--'}</div>
          </div>
        )}
        <Field label="实际成效评价" req>
          <Select
            value={outcomeRating}
            onChange={setOutcomeRating}
            options={[
              { v: 'effective', n: '显著有效（指标稳定达标）' },
              { v: 'partial', n: '部分改善（需继续调优）' },
              { v: 'ineffective', n: '未达预期（需修正模型参数）' },
            ]}
          />
        </Field>
        <Field label="知识沉淀反哺">
          <div style={{ paddingTop: 6 }}>
            <Check checked={promoteToKb} onChange={setPromoteToKb}>
              一键反哺案例库（写入 AIKnowledge + 自动切片入 RAG）
            </Check>
          </div>
        </Field>
        <Field label="实际处置成效说明" req full>
          <Area
            rows={4}
            value={actualEffect}
            onChange={setActualEffect}
            placeholder="填写水质、电耗、设备振动等实测指标改善幅度与执行闭环情况"
          />
        </Field>
        <Field label="参数偏差与模型修正说明" full>
          <Area
            rows={2}
            value={paramDiffNote}
            onChange={setParamDiffNote}
            placeholder="记录现场实际调整量与 AI 初始建议的差异，用于后续 RAG 检索参考"
          />
        </Field>
      </div>
    </Modal>
  )
}
