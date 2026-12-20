// T43-02 数据治理增强闭环：元数据血缘影响分析 · 指标语义版本发布锁定 · 质量巡检调度与月报反向解锁门禁
import React, { useEffect, useMemo, useState } from 'react'
import {
  biz, useLoad, useQS, useAct, useBiz, usePlants, BizIcon,
  Card, Stat, Tag, Btn, Tabs, Table, Pager, Drawer, Modal,
  Field, Input, Area, Select, PlantSelect, Search, FilterBar,
  BizChart, toast, fmtN, fmtT, thisMonth,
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

const PAGE_SIZE = 12

const RISK_META = {
  high: ['red', '高风险 · 波及月报'],
  medium: ['orange', '中风险 · 影响汇总'],
  low: ['green', '低风险 · 局部影响'],
}

const VER_STATUS_META = {
  locked: ['green', '已锁定发布'],
  draft: ['blue', '草稿编辑中'],
  deprecated: ['gray', '已废止归档'],
}

const LOCK_META = {
  locked: ['red', '月报已锁定'],
  unlocked: ['green', '已解锁放行'],
}

const GATE_META = {
  pass: ['green', '巡检达标'],
  blocked: ['red', '触发锁定'],
}

const ISSUE_ST_META = {
  open: ['red', '待整改'],
  fixing: ['orange', '整改中'],
  closed: ['green', '已闭环'],
}

function safeParseList(raw) {
  if (!raw) return []
  try {
    const arr = typeof raw === 'string' ? JSON.parse(raw) : raw
    return Array.isArray(arr) ? arr : []
  } catch {
    return []
  }
}

export default function DataGovernancePro() {
  const { can } = useBiz() || { can: () => true }
  const canEdit = can('data.quality.fix') || can('data.share.approve')
  const [qs, setQs] = useQS()
  const rawTab = qs('tab')
  const tab = rawTab === 'metrics' || rawTab === 'quality' ? rawTab : 'lineage'
  const focusId = Number(qs('id')) || null

  return <>
    <div className="biz-page-hd">
      <div>
        <h2 className="biz-page-t">数据治理闭环中心 · 血缘影响 / 指标锁版 / 质量门禁</h2>
        <div className="biz-page-s">元数据上下游血缘影响评估 · 指标语义版本发布与 HTTP 400 防篡改硬门禁 · 数据质量扣分反向锁定运行月报审核</div>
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
        { k: 'lineage', n: '元数据血缘影响分析', icon: 'layers' },
        { k: 'metrics', n: '指标语义版本发布锁定', icon: 'lock' },
        { k: 'quality', n: '质量巡检与月报解锁门禁', icon: 'shield' },
      ]}
    />

    {tab === 'lineage' && <LineageImpactTab canEdit={canEdit} focusId={focusId} />}
    {tab === 'metrics' && <MetricVersionTab canEdit={canEdit} focusId={focusId} />}
    {tab === 'quality' && <QualityGateTab canEdit={canEdit} focusId={focusId} />}
  </>
}

// ---------------------------------------------------------------- Tab 1：元数据血缘影响分析

function LineageImpactTab({ canEdit, focusId }) {
  const [layer, setLayer] = useState('')
  const [assetKw, setAssetKw] = useState('')
  const [selectedCode, setSelectedCode] = useState('')
  const [changeDesc, setChangeDesc] = useState('')
  const [impact, setImpact] = useState(null)
  const [impactLoading, setImpactLoading] = useState(false)
  const [impactError, setImpactError] = useState('')
  const [histPage, setHistPage] = useState(1)
  const [histRisk, setHistRisk] = useState('')
  const [histDetail, setHistDetail] = useState(null)
  const [run, busy] = useAct()

  const assetsSt = useLoad(() => biz.get('/t43-data/lineage/assets', { layer, keyword: assetKw }), [layer, assetKw])
  const assets = assetsSt.data?.list || []

  const histSt = useLoad(
    () => biz.get('/t43-data/lineage/impacts', { riskLevel: histRisk, page: histPage, size: PAGE_SIZE }),
    [histRisk, histPage],
  )
  const histRows = histSt.data?.list || []
  const histTotal = histSt.data?.total ?? 0

  const analyzeCode = async code => {
    const target = (code || '').trim()
    if (!target) return
    setSelectedCode(target)
    setImpactLoading(true)
    setImpactError('')
    try {
      const res = await biz.get('/t43-data/lineage/impact', { assetCode: target })
      setImpact(res)
    } catch (e) {
      setImpactError(e?.message || '血缘影响分析失败')
      toast.err(e?.message || '血缘影响分析失败')
    } finally {
      setImpactLoading(false)
    }
  }

  useEffect(() => {
    if (!selectedCode && assets.length > 0) {
      const preferred = assets.find(a => a.layer === 'DWD') || assets[0]
      if (preferred?.code) analyzeCode(preferred.code)
    }
  }, [assets, selectedCode])

  const saveAssess = () => {
    if (!selectedCode) {
      toast.err('请先选择一个数据资产节点')
      return
    }
    run(async () => {
      const r = await biz.post('/t43-data/lineage/assess', {
        assetCode: selectedCode,
        changeDesc: changeDesc.trim(),
      })
      if (r?.report) setImpact(r.report)
      setChangeDesc('')
      histSt.reload()
      return r
    }, '已生成并归档血缘影响分析评审单')
  }

  const riskMeta = RISK_META[impact?.riskLevel] || ['gray', '待分析']

  return <>
    <div style={{ display: 'grid', gridTemplateColumns: 'repeat(4, minmax(0, 1fr))', gap: 12, marginBottom: 12 }}>
      <Stat
        k="当前分析资产"
        v={impact?.rootAsset?.layer || '--'}
        sub={impact?.rootAsset ? `${impact.rootAsset.name} (${impact.rootAsset.table})` : '请在左侧选择数据节点'}
        icon="layers"
        tone="blue"
      />
      <Stat
        k="上游依赖血缘节点"
        v={fmtN(impact?.upstream?.length ?? 0, 0)}
        unit="个"
        sub="BFS 溯源（含环路保护）"
        icon="route"
        tone="aqua"
      />
      <Stat
        k="下游受波及节点"
        v={fmtN(impact?.downstream?.length ?? 0, 0)}
        unit="个"
        sub={impact?.cycleDetected ? '检测到血缘环路并已安全截断' : '已遍历全部分支下游'}
        icon="alert"
        tone={(impact?.downstream?.length ?? 0) >= 3 ? 'orange' : 'green'}
      />
      <Stat
        k="受影响月报指标"
        v={fmtN(impact?.affectedMetrics?.length ?? 0, 0)}
        unit="项"
        sub={riskMeta[1]}
        icon="chart"
        tone={impact?.riskLevel === 'high' ? 'red' : impact?.riskLevel === 'medium' ? 'orange' : 'green'}
      />
    </div>

    <div className="biz-grid2" style={{ marginBottom: 12 }}>
      <Card
        title="数据资产目录（选择节点发起 BFS 血缘分析）"
        sub="点击任意资产节点即可实时追溯上游来源与下游影响范围"
        icon="list"
      >
        <FilterBar right={<Btn sm icon="refresh" onClick={assetsSt.reload}>刷新</Btn>}>
          <Select
            value={layer}
            onChange={setLayer}
            all="全部数仓层级"
            options={['ODS', 'DWD', 'DWS', 'ADS']}
          />
          <Search value={assetKw} onChange={setAssetKw} placeholder="编码/名称/表名" />
        </FilterBar>
        <Table
          loading={assetsSt.loading}
          rows={assets}
          rowKey="code"
          selected={selectedCode}
          maxH={340}
          onRow={r => analyzeCode(r.code)}
          empty="暂无数据资产，请先在数据资产目录初始化"
          columns={[
            { k: 'layer', t: '层级', w: 68, r: r => <Tag c={r.layer === 'ADS' ? 'purple' : r.layer === 'DWS' ? 'green' : r.layer === 'DWD' ? 'blue' : 'gray'}>{r.layer}</Tag> },
            { k: 'name', t: '资产名称', w: 165 },
            { k: 'table', t: '物理表名', w: 145 },
            { k: 'topic', t: '主题', w: 68 },
            { k: 'owner', t: '负责人', w: 76 },
            { k: 'op', t: '操作', w: 88, r: r => <Btn sm kind={selectedCode === r.code ? 'pri' : 'soft'} onClick={e => { e.stopPropagation(); analyzeCode(r.code) }}>分析</Btn> },
          ]}
        />
      </Card>

      <Card
        title={impact?.rootAsset ? `血缘影响画像 · ${impact.rootAsset.name}` : '血缘影响画像'}
        sub={impact?.rootAsset ? `${impact.rootAsset.code} · ${impact.rootAsset.table}` : '等待选择资产节点'}
        icon="layers"
        ext={impact && <Tag c={riskMeta[0]} dot>{riskMeta[1]}</Tag>}
      >
        {impactError && <div className="biz-alert biz-err" style={{ marginBottom: 10 }}>{impactError}</div>}
        {impactLoading && <div className="biz-muted" style={{ padding: '24px 0' }}>正在执行双向 DAG 血缘 BFS 遍历…</div>}
        {!impactLoading && impact && <>
          <div className={impact.riskLevel === 'high' ? 'biz-alert biz-err' : 'biz-alert'} style={{ marginBottom: 10 }}>
            <b>月报风险研判：</b>{impact.monthlyImpactNote}
          </div>

          <div style={{ marginBottom: 10 }}>
            <div style={{ fontWeight: 600, fontSize: 13, marginBottom: 6 }}>上游血缘溯源链（{impact.upstream?.length ?? 0} 个）</div>
            {impact.upstream?.length ? (
              <div style={{ display: 'flex', flexWrap: 'wrap', gap: 6 }}>
                {impact.upstream.map(n => (
                  <Tag key={n.code} c="blue">[{n.layer}] {n.name} ({n.table}) · D{n.depth}</Tag>
                ))}
              </div>
            ) : <span className="biz-muted" style={{ fontSize: 12 }}>当前节点为源头贴源节点，无更上游表</span>}
          </div>

          <div style={{ marginBottom: 10 }}>
            <div style={{ fontWeight: 600, fontSize: 13, marginBottom: 6 }}>下游受波及衍生表（{impact.downstream?.length ?? 0} 个）</div>
            {impact.downstream?.length ? (
              <div style={{ display: 'flex', flexWrap: 'wrap', gap: 6 }}>
                {impact.downstream.map(n => (
                  <Tag key={n.code} c={n.layer === 'ADS' ? 'red' : 'orange'}>[{n.layer}] {n.name} ({n.table}) · D{n.depth}</Tag>
                ))}
              </div>
            ) : <span className="biz-muted" style={{ fontSize: 12 }}>当前节点暂无下游依赖资产</span>}
          </div>

          <div style={{ marginBottom: 12 }}>
            <div style={{ fontWeight: 600, fontSize: 13, marginBottom: 6 }}>关联指标调度与口径（{impact.affectedMetrics?.length ?? 0} 项）</div>
            {impact.affectedMetrics?.length ? (
              <Table
                rows={impact.affectedMetrics}
                rowKey="metricCode"
                maxH={150}
                columns={[
                  { k: 'metricCode', t: '指标编码', w: 120 },
                  { k: 'metricName', t: '指标名称', w: 120 },
                  { k: 'mode', t: '周期', w: 56 },
                  { k: 'version', t: '版本', w: 68 },
                  { k: 'published', t: '发布态', w: 80, r: r => r.published ? <Tag c="green">已发布</Tag> : <Tag c="gray">未发布</Tag> },
                  { k: 'matchSource', t: '匹配依据', w: 125 },
                ]}
              />
            ) : <span className="biz-muted" style={{ fontSize: 12 }}>未匹配到直接依赖指标</span>}
          </div>

          {canEdit && (
            <div className="biz-form biz-one" style={{ borderTop: '1px solid #eef2f6', paddingTop: 10 }}>
              <Field label="拟变更内容说明（用于留痕评审）">
                <Input
                  value={changeDesc}
                  onChange={setChangeDesc}
                  placeholder="例如：修改 dwd_wq_hour 氨氮超量程剔除规则并重算日汇总"
                />
              </Field>
              <div style={{ display: 'flex', justifyContent: 'flex-end' }}>
                <Btn kind="pri" icon="file" loading={busy} onClick={saveAssess}>保存血缘影响评审单</Btn>
              </div>
            </div>
          )}
        </>}
      </Card>
    </div>

    <Card title="血缘影响分析评审单台账" sub="点击任意评审单可查看归档快照中的上下游拓扑与受波及指标" icon="book">
      <FilterBar right={<Btn sm icon="refresh" onClick={histSt.reload}>刷新</Btn>}>
        <Select
          value={histRisk}
          onChange={v => { setHistRisk(v); setHistPage(1) }}
          all="全部风险等级"
          options={[
            { v: 'high', n: '高风险' },
            { v: 'medium', n: '中风险' },
            { v: 'low', n: '低风险' },
          ]}
        />
      </FilterBar>
      <Table
        loading={histSt.loading}
        rows={sortFocusTop(histRows, focusId)}
        rowClass={r => focusId > 0 && Number(r.id) === focusId ? 'biz-row-on' : undefined}
        empty="暂无血缘影响评审单"
        onRow={r => setHistDetail(r)}
        columns={[
          { k: 'assessCode', t: '评审单号', w: 195, r: r => <div style={{ display: 'flex', alignItems: 'center', gap: 6, flexWrap: 'wrap' }}><span>{r.assessCode}</span><FocusBadge id={r.id} focusId={focusId} /></div> },
          { k: 'rootAssetCode', t: '根资产编码', w: 145 },
          { k: 'rootAssetName', t: '资产名称', w: 165 },
          { k: 'riskLevel', t: '风险等级', w: 120, r: r => { const m = RISK_META[r.riskLevel] || ['gray', r.riskLevel]; return <Tag c={m[0]}>{m[1]}</Tag> } },
          { k: 'changeDesc', t: '变更说明', w: 260 },
          { k: 'assessedBy', t: '评审人', w: 96 },
          { k: 'assessedAt', t: '评审时间', w: 145, r: r => fmtT(r.assessedAt) },
          { k: 'op', t: '操作', w: 90, r: r => <Btn sm kind="soft" onClick={e => { e.stopPropagation(); setHistDetail(r) }}>详情</Btn> },
        ]}
      />
      <Pager page={histPage} size={PAGE_SIZE} total={histTotal} onChange={setHistPage} />
    </Card>

    {histDetail && (
      <Drawer
        title={`血缘影响评审单 · ${histDetail.assessCode}`}
        sub={`${histDetail.rootAssetName} (${histDetail.rootAssetCode}) · 评审人 ${histDetail.assessedBy}`}
        onClose={() => setHistDetail(null)}
        width={680}
      >
        <div className="biz-alert" style={{ marginBottom: 12 }}>
          <b>变更说明：</b>{histDetail.changeDesc}
        </div>
        <div style={{ fontWeight: 600, marginBottom: 6 }}>上游血缘快照</div>
        <div style={{ display: 'flex', flexWrap: 'wrap', gap: 6, marginBottom: 14 }}>
          {safeParseList(histDetail.upstreamJson).map((u, idx) => (
            <Tag key={u.code || idx} c="blue">[{u.layer}] {u.name} ({u.code})</Tag>
          ))}
          {!safeParseList(histDetail.upstreamJson).length && <span className="biz-muted">无上游节点</span>}
        </div>
        <div style={{ fontWeight: 600, marginBottom: 6 }}>下游受波及快照</div>
        <div style={{ display: 'flex', flexWrap: 'wrap', gap: 6, marginBottom: 14 }}>
          {safeParseList(histDetail.downstreamJson).map((d, idx) => (
            <Tag key={d.code || idx} c={d.layer === 'ADS' ? 'red' : 'orange'}>[{d.layer}] {d.name} ({d.code})</Tag>
          ))}
          {!safeParseList(histDetail.downstreamJson).length && <span className="biz-muted">无下游节点</span>}
        </div>
        <div style={{ fontWeight: 600, marginBottom: 6 }}>受波及指标快照</div>
        <Table
          rows={safeParseList(histDetail.affectedMetricsJson)}
          rowKey="metricCode"
          empty="无受波及指标"
          columns={[
            { k: 'metricCode', t: '指标编码', w: 140 },
            { k: 'metricName', t: '指标名称', w: 140 },
            { k: 'mode', t: '周期', w: 70 },
            { k: 'version', t: '版本', w: 80 },
            { k: 'published', t: '已发布', w: 80, r: r => r.published ? <Tag c="green">是</Tag> : <Tag c="gray">否</Tag> },
          ]}
        />
      </Drawer>
    )}
  </>
}

// ---------------------------------------------------------------- Tab 2：指标语义版本发布锁定

function MetricVersionTab({ canEdit, focusId }) {
  const [statusFilter, setStatusFilter] = useState('')
  const [kw, setKw] = useState('')
  const [page, setPage] = useState(1)
  const [editing, setEditing] = useState(null)
  const [creating, setCreating] = useState(null)
  const [gateErr, setGateErr] = useState('')
  const [run, busy] = useAct()

  const st = useLoad(
    () => biz.get('/t43-data/metric-versions', { status: statusFilter, keyword: kw, page, size: PAGE_SIZE }),
    [statusFilter, kw, page],
  )
  const rows = st.data?.list || []
  const total = st.data?.total ?? 0
  const sum = st.data?.summary || {}
  const catalog = st.data?.catalog || []

  const openCreate = () => {
    const first = catalog[0]
    setCreating({
      metricCode: first?.metricCode || '',
      metricName: first?.metricName || '',
      versionTag: '',
      formulaSql: 'SELECT plant_id, day, AVG(val) AS metric_val FROM dws_ops_day GROUP BY plant_id, day',
      caliberDesc: '',
      changeNote: '',
    })
  }

  const submitCreate = () => {
    if (!creating?.metricCode?.trim() || !creating?.metricName?.trim()) {
      toast.err('请填写指标编码与指标名称')
      return
    }
    run(async () => {
      await biz.post('/t43-data/metric-versions', creating)
      setCreating(null)
      st.reload()
    }, '已创建指标版本草稿')
  }

  const submitEdit = async () => {
    if (!editing) return
    setGateErr('')
    try {
      await biz.put(`/t43-data/metric-versions/${editing.id}`, {
        metricName: editing.metricName,
        versionTag: editing.versionTag,
        formulaSql: editing.formulaSql,
        caliberDesc: editing.caliberDesc,
        changeNote: editing.changeNote,
      })
      toast.ok('已保存指标版本草稿')
      setEditing(null)
      st.reload()
    } catch (e) {
      const msg = e?.message || '修改指标版本被拦截'
      setGateErr(msg)
      toast.err(msg)
    }
  }

  const lockVersion = row => {
    if (!window.confirm(`确认锁定发布「${row.metricName} (${row.metricCode}) ${row.versionTag}」？\n\n提示：锁定后同指标原有 locked 版本将自动切换为 deprecated 废止状态，并同步更新 dp_metric_jobs 生产调度版本。`)) return
    run(async () => {
      const r = await biz.post(`/t43-data/metric-versions/${row.id}/lock`, {})
      const dep = r?.deprecatedCount ?? 0
      toast.ok(dep > 0 ? `已锁定发布 ${row.versionTag}，并将 ${dep} 个旧版自动置为已废止` : `已锁定发布 ${row.versionTag}`)
      st.reload()
      return r
    })
  }

  const forkVersion = row => {
    run(async () => {
      const r = await biz.post(`/t43-data/metric-versions/${row.id}/fork`, {})
      toast.ok(`已从 ${row.versionTag} 派生新草稿 ${r?.versionTag || ''}`)
      st.reload()
      return r
    })
  }

  return <>
    <div style={{ display: 'grid', gridTemplateColumns: 'repeat(4, minmax(0, 1fr))', gap: 12, marginBottom: 12 }}>
      <Stat k="指标版本台账" v={fmtN(sum.total ?? total, 0)} unit="个" sub="覆盖全周期口径版本" icon="book" tone="blue" />
      <Stat k="已锁定生产版本" v={fmtN(sum.locked ?? 0, 0)} unit="个" sub="修改触发 HTTP 400 硬拦截" icon="lock" tone="green" />
      <Stat k="草稿待发布版本" v={fmtN(sum.draft ?? 0, 0)} unit="个" sub="支持 SQL 与口径持续迭代" icon="file" tone="aqua" />
      <Stat k="历史废止版本" v={fmtN(sum.deprecated ?? 0, 0)} unit="个" sub="只读留痕，可派生新草稿" icon="clock" tone="gray" />
    </div>

    <Card
      title="指标语义版本发布与防篡改门禁台账"
      sub="同一指标仅允许存在 1 个 locked 生产版本；锁定发布时自动废止旧版并同步 dp_metric_jobs"
      icon="lock"
    >
      <FilterBar right={<>
        <Btn sm icon="refresh" onClick={st.reload}>刷新</Btn>
        {canEdit && <Btn sm kind="pri" icon="plus" onClick={openCreate}>新建版本草稿</Btn>}
      </>}>
        <Select
          value={statusFilter}
          onChange={v => { setStatusFilter(v); setPage(1) }}
          all="全部版本状态"
          options={[
            { v: 'locked', n: '已锁定发布 (locked)' },
            { v: 'draft', n: '草稿编辑中 (draft)' },
            { v: 'deprecated', n: '已废止归档 (deprecated)' },
          ]}
        />
        <Search value={kw} onChange={v => { setKw(v); setPage(1) }} placeholder="指标编码/名称/版本号" />
      </FilterBar>

      <Table
        loading={st.loading}
        rows={sortFocusTop(rows, focusId)}
        rowClass={r => focusId > 0 && Number(r.id) === focusId ? 'biz-row-on' : undefined}
        empty="暂无指标版本记录，可点击右上角「新建版本草稿」"
        columns={[
          { k: 'metricCode', t: '指标编码', w: 165, r: r => <div style={{ display: 'flex', alignItems: 'center', gap: 6, flexWrap: 'wrap' }}><span>{r.metricCode}</span><FocusBadge id={r.id} focusId={focusId} /></div> },
          { k: 'metricName', t: '指标名称', w: 145 },
          { k: 'versionTag', t: '版本号', w: 80, r: r => <Tag c="purple">{r.versionTag}</Tag> },
          {
            k: 'status', t: '版本状态', w: 120,
            r: r => { const m = VER_STATUS_META[r.status] || ['gray', r.status]; return <Tag c={m[0]} dot>{m[1]}</Tag> },
          },
          {
            k: 'jobVersion', t: '调度同步态', w: 135,
            r: r => r.jobVersion
              ? <Tag c={r.jobPublished ? 'green' : 'gray'}>{r.jobVersion} · {r.jobPublished ? '已发布' : '未发布'}</Tag>
              : <span className="biz-muted">未绑定调度</span>,
          },
          { k: 'caliberDesc', t: '口径定义说明', w: 230 },
          { k: 'lockedBy', t: '锁定人/时间', w: 155, r: r => r.lockedBy ? `${r.lockedBy} · ${fmtT(r.lockedAt)}` : <span className="biz-muted">未锁定</span> },
          {
            k: 'op', t: '操作', w: 225,
            r: r => !canEdit ? (
              <span className="biz-muted">只读</span>
            ) : <div style={{ display: 'flex', gap: 6, flexWrap: 'wrap' }}>
              {r.status === 'draft' ? <>
                <Btn sm kind="soft" onClick={() => { setGateErr(''); setEditing({ ...r }) }}>编辑</Btn>
                <Btn sm kind="pri" loading={busy} onClick={() => lockVersion(r)}>锁定发布</Btn>
              </> : <>
                <Btn sm kind="soft" onClick={() => { setGateErr(''); setEditing({ ...r }) }}>查看/门禁试改</Btn>
                <Btn sm kind="ok" loading={busy} onClick={() => forkVersion(r)}>Fork 派生草稿</Btn>
              </>}
            </div>,
          },
        ]}
      />
      <Pager page={page} size={PAGE_SIZE} total={total} onChange={setPage} />
    </Card>

    {creating && (
      <Modal
        title="新建指标语义版本草稿"
        onClose={() => setCreating(null)}
        width={600}
        footer={<>
          <Btn onClick={() => setCreating(null)}>取消</Btn>
          <Btn kind="pri" loading={busy} onClick={submitCreate}>创建草稿</Btn>
        </>}
      >
        <div className="biz-form biz-one">
          {catalog.length > 0 && (
            <Field label="快速选择指标目录">
              <Select
                value={creating.metricCode}
                onChange={v => {
                  const found = catalog.find(c => c.metricCode === v)
                  setCreating(x => ({ ...x, metricCode: v, metricName: found ? found.metricName : x.metricName }))
                }}
                all="自定义指标编码"
                options={catalog.map(c => ({ v: c.metricCode, n: `${c.metricName} (${c.metricCode})` }))}
              />
            </Field>
          )}
          <Field label="指标编码" req>
            <Input value={creating.metricCode} onChange={v => setCreating(x => ({ ...x, metricCode: v }))} placeholder="例如 effluent_cod" />
          </Field>
          <Field label="指标名称" req>
            <Input value={creating.metricName} onChange={v => setCreating(x => ({ ...x, metricName: v }))} placeholder="例如 出水COD日均值" />
          </Field>
          <Field label="版本号（留空自动递增）">
            <Input value={creating.versionTag} onChange={v => setCreating(x => ({ ...x, versionTag: v }))} placeholder="例如 v1.0 或留空自动生成" />
          </Field>
          <Field label="指标计算 SQL" req>
            <Area rows={3} value={creating.formulaSql} onChange={v => setCreating(x => ({ ...x, formulaSql: v }))} style={{ fontFamily: 'monospace', fontSize: 12 }} />
          </Field>
          <Field label="口径定义说明" req>
            <Area rows={2} value={creating.caliberDesc} onChange={v => setCreating(x => ({ ...x, caliberDesc: v }))} placeholder="说明统计口径、过滤条件与异常剔除逻辑" />
          </Field>
          <Field label="版本变更备注">
            <Input value={creating.changeNote} onChange={v => setCreating(x => ({ ...x, changeNote: v }))} placeholder="例如 新增夜间低流量加权逻辑" />
          </Field>
        </div>
      </Modal>
    )}

    {editing && (
      <Drawer
        title={`${editing.status === 'draft' ? '编辑指标版本草稿' : '已冻结指标版本（硬门禁保护）'} · ${editing.metricCode} ${editing.versionTag}`}
        sub={`当前状态：${VER_STATUS_META[editing.status]?.[1] || editing.status}`}
        onClose={() => { setEditing(null); setGateErr('') }}
        width={620}
        footer={<>
          <Btn onClick={() => { setEditing(null); setGateErr('') }}>关闭</Btn>
          {editing.status !== 'draft' && (
            <Btn kind="ok" loading={busy} onClick={() => { const row = editing; setEditing(null); forkVersion(row) }}>派生新草稿 (Fork)</Btn>
          )}
          <Btn kind={editing.status === 'draft' ? 'pri' : 'danger'} onClick={submitEdit}>
            {editing.status === 'draft' ? '保存草稿' : '提交修改（触发400门禁校验）'}
          </Btn>
        </>}
      >
        {editing.status !== 'draft' && (
          <div className="biz-alert" style={{ marginBottom: 12 }}>
            <b>只读锁定提示：</b>已锁定或已废止版本受后端 HTTP 400 硬门禁保护，禁止直接修改口径与 SQL；如需调整请点击「派生新草稿」。
          </div>
        )}
        {gateErr && (
          <div className="biz-alert biz-err" style={{ marginBottom: 12 }}>
            <b>硬门禁拦截（HTTP 400）：</b>{gateErr}
          </div>
        )}
        <div className="biz-form biz-one">
          <Field label="指标名称" req>
            <Input value={editing.metricName} onChange={v => setEditing(x => ({ ...x, metricName: v }))} />
          </Field>
          <Field label="版本号" req>
            <Input value={editing.versionTag} onChange={v => setEditing(x => ({ ...x, versionTag: v }))} />
          </Field>
          <Field label="指标计算 SQL" req>
            <Area rows={4} value={editing.formulaSql} onChange={v => setEditing(x => ({ ...x, formulaSql: v }))} style={{ fontFamily: 'monospace', fontSize: 12 }} />
          </Field>
          <Field label="口径定义说明" req>
            <Area rows={3} value={editing.caliberDesc} onChange={v => setEditing(x => ({ ...x, caliberDesc: v }))} />
          </Field>
          <Field label="版本变更备注">
            <Input value={editing.changeNote} onChange={v => setEditing(x => ({ ...x, changeNote: v }))} />
          </Field>
        </div>
      </Drawer>
    )}
  </>
}

// ---------------------------------------------------------------- Tab 3：质量巡检调度与月报解锁门禁

function QualityGateTab({ canEdit, focusId }) {
  const plants = usePlants()
  const [plantId, setPlantId] = useState('')
  const [month, setMonth] = useState(() => thisMonth())
  const [thresholdScore, setThresholdScore] = useState('85')
  const [triggerMode, setTriggerMode] = useState('manual')
  const [runPage, setRunPage] = useState(1)
  const [lockPage, setLockPage] = useState(1)
  const [issuePage, setIssuePage] = useState(1)
  const [unlockTarget, setUnlockTarget] = useState(null)
  const [unlockForm, setUnlockForm] = useState({ approvalDocNo: '', overrideReason: '' })
  const [unlockGateErr, setUnlockGateErr] = useState('')
  const [run, busy] = useAct()

  useEffect(() => {
    if (!plantId && plants.length > 0) {
      setPlantId(String(plants[0].id))
    }
  }, [plants, plantId])

  const runsSt = useLoad(
    () => biz.get('/t43-data/quality/runs', { plantId, month, page: runPage, size: 8 }),
    [plantId, month, runPage],
  )
  const locksSt = useLoad(
    () => biz.get('/t43-data/quality/locks', { plantId, page: lockPage, size: 8 }),
    [plantId, lockPage],
  )
  const issuesSt = useLoad(
    () => biz.get('/t43-data/quality/issues', { plantId, status: 'todo', page: issuePage, size: 8 }),
    [plantId, issuePage],
  )

  const runRows = runsSt.data?.list || []
  const runTotal = runsSt.data?.total ?? 0
  const trend = runsSt.data?.trend || []
  const lockRows = locksSt.data?.list || []
  const lockTotal = locksSt.data?.total ?? 0
  const lockSum = locksSt.data?.summary || {}
  const issueRows = issuesSt.data?.list || []
  const issueTotal = issuesSt.data?.total ?? 0

  const chartOpt = useMemo(() => {
    if (!trend.length) return null
    return {
      tooltip: { trigger: 'axis' },
      grid: { left: 46, right: 20, top: 34, bottom: 28 },
      xAxis: { type: 'category', data: trend.map(x => x.day.slice(5)) },
      yAxis: { type: 'value', name: '质量分', min: 50, max: 100 },
      series: [{
        name: '综合质量得分',
        type: 'line',
        smooth: true,
        data: trend.map(x => x.score),
        itemStyle: { color: '#1677ff' },
        areaStyle: { color: 'rgba(22, 119, 255, 0.12)' },
        markLine: {
          silent: true,
          lineStyle: { color: '#ef4444', type: 'dashed' },
          data: [{ yAxis: Number(thresholdScore) || 85, name: '月报解锁线' }],
        },
      }],
    }
  }, [trend, thresholdScore])

  const reloadAll = () => {
    runsSt.reload()
    locksSt.reload()
    issuesSt.reload()
  }

  const triggerQualityRun = () => {
    const pid = Number(plantId)
    if (!pid) {
      toast.err('请先选择需要巡检的厂站')
      return
    }
    const th = Number(thresholdScore)
    if (!Number.isFinite(th) || th < 0 || th > 100) {
      toast.err('合格阈值须在 0~100 之间')
      return
    }
    run(async () => {
      const r = await biz.post('/t43-data/quality/run', {
        plantId: pid,
        month,
        thresholdScore: th,
        triggerMode,
      })
      const g = r?.run?.gateResult
      toast.ok(g === 'blocked' ? `巡检完成：得分 ${fmtN(r?.run?.compositeScore, 1)} 分，已自动锁定月报` : `巡检达标：得分 ${fmtN(r?.run?.compositeScore, 1)} 分，已放行`)
      reloadAll()
      return r
    })
  }

  const submitUnlock = async () => {
    if (!unlockTarget) return
    setUnlockGateErr('')
    try {
      await biz.post(`/t43-data/locks/${unlockTarget.id}/unlock`, unlockForm)
      toast.ok('月报质量锁已成功解锁放行')
      setUnlockTarget(null)
      reloadAll()
    } catch (e) {
      const msg = e?.message || '解锁校验未通过'
      setUnlockGateErr(msg)
      toast.err(msg)
    }
  }

  const dispatchIssueWo = row => {
    run(async () => {
      const r = await biz.post(`/t43-data/issues/${row.id}/to-wo`, {})
      toast.ok(`已生成整改工单 ${r?.workOrder?.code || ''}`)
      reloadAll()
      return r
    })
  }

  const closeIssue = row => {
    run(async () => {
      await biz.post(`/t43-data/issues/${row.id}/resolve`, { status: 'closed' })
      toast.ok(`问题 ${row.code} 已闭环，可重新执行质量巡检或解锁月报`)
      reloadAll()
    })
  }

  return <>
    <div style={{ display: 'grid', gridTemplateColumns: 'repeat(4, minmax(0, 1fr))', gap: 12, marginBottom: 12 }}>
      <Stat k="月报质量锁台账" v={fmtN(lockSum.total ?? lockTotal, 0)} unit="条" sub="月报审核反向联锁" icon="lock" tone="blue" />
      <Stat k="当前锁定中月报" v={fmtN(lockSum.locked ?? 0, 0)} unit="份" sub="阻止不达标月报入库" icon="alert" tone={(lockSum.locked ?? 0) > 0 ? 'red' : 'green'} />
      <Stat k="已解锁放行月报" v={fmtN(lockSum.unlocked ?? 0, 0)} unit="份" sub="达标自动放行或特批放行" icon="check" tone="green" />
      <Stat k="待闭环质量问题" v={fmtN(issueTotal, 0)} unit="条" sub="Level-1 严重问题扣 8 分/条" icon="wrench" tone={issueTotal > 0 ? 'orange' : 'green'} />
    </div>

    <div className="biz-grid2" style={{ marginBottom: 12 }}>
      <Card
        title="质量巡检调度与门禁控制台"
        sub="基于 dp_quality_scores 均分与 dp_quality_issues 未闭环扣分实时评估月报准入"
        icon="play"
      >
        <div className="biz-form">
          <Field label="巡检厂站" req>
            <PlantSelect value={plantId} onChange={v => { setPlantId(v); setRunPage(1); setLockPage(1); setIssuePage(1) }} all="全部可见厂站" />
          </Field>
          <Field label="月报归属月份" req>
            <Input type="month" value={month} onChange={setMonth} />
          </Field>
          <Field label="质量合格阈值（分）" req>
            <Input type="number" value={thresholdScore} onChange={setThresholdScore} />
          </Field>
          <Field label="调度触发模式">
            <Select
              value={triggerMode}
              onChange={setTriggerMode}
              options={[
                { v: 'manual', n: '手动立即巡检' },
                { v: 'scheduled', n: '定时任务模拟调度' },
              ]}
            />
          </Field>
        </div>
        <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', marginTop: 12, gap: 12 }}>
          <span className="biz-muted" style={{ fontSize: 12 }}>
            扣分口径：存在未闭环严重问题（Level-1）每条扣 8 分，其余每条扣 2 分；综合分低于阈值或严重问题数 &gt; 0 时自动锁定对应月报。
          </span>
          {canEdit && <Btn kind="pri" icon="play" loading={busy} onClick={triggerQualityRun}>运行质量巡检</Btn>}
        </div>
      </Card>

      <Card title="最近质量评分趋势（dp_quality_scores）" sub="虚线为当前设定的月报质量门禁合格线" icon="chart">
        <BizChart option={chartOpt} height={210} />
      </Card>
    </div>

    <Card
      title="月报质量反向锁定台账"
      sub="处于「月报已锁定」状态的厂站月份，将拦截 run/ops 月报审核；需完成整改闭环或填写集团特批文号方可解锁"
      icon="lock"
      style={{ marginBottom: 12 }}
    >
      <FilterBar right={<Btn sm icon="refresh" onClick={reloadAll}>刷新台账</Btn>}>
        <span className="biz-muted" style={{ fontSize: 12 }}>支持直接对锁定记录发起硬门禁解锁校验</span>
      </FilterBar>
      <Table
        loading={locksSt.loading}
        rows={sortFocusTop(lockRows, focusId)}
        rowClass={r => focusId > 0 && Number(r.id) === focusId ? 'biz-row-on' : undefined}
        empty="暂无月报质量锁定记录，请先执行一次质量巡检"
        columns={[
          { k: 'plantName', t: '厂站', w: 145, r: r => <div style={{ display: 'flex', alignItems: 'center', gap: 6, flexWrap: 'wrap' }}><span>{r.plantName}</span><FocusBadge id={r.id} focusId={focusId} /></div> },
          { k: 'month', t: '月份', w: 88 },
          { k: 'compositeScore', t: '质量得分', num: true, w: 92, r: r => fmtN(r.compositeScore, 1) },
          { k: 'thresholdScore', t: '合格线', num: true, w: 82, r: r => fmtN(r.thresholdScore, 1) },
          { k: 'openSevereCount', t: '严重问题', num: true, w: 90, r: r => r.openSevereCount > 0 ? <Tag c="red">{r.openSevereCount} 条</Tag> : <Tag c="green">0</Tag> },
          { k: 'status', t: '锁状态', w: 112, r: r => { const m = LOCK_META[r.status] || ['gray', r.status]; return <Tag c={m[0]} dot>{m[1]}</Tag> } },
          { k: 'lockReason', t: '锁定 / 放行依据', w: 280 },
          { k: 'approvalDocNo', t: '特批文号', w: 130, r: r => r.approvalDocNo ? <Tag c="purple">{r.approvalDocNo}</Tag> : <span className="biz-muted">--</span> },
          {
            k: 'op', t: '操作', w: 135,
            r: r => r.status === 'locked'
              ? (canEdit
                ? <Btn sm kind="pri" onClick={() => { setUnlockTarget(r); setUnlockForm({ approvalDocNo: '', overrideReason: '' }); setUnlockGateErr('') }}>解锁门禁</Btn>
                : <span className="biz-muted">只读</span>)
              : <Tag c="green">已放行</Tag>,
          },
        ]}
      />
      <Pager page={lockPage} size={8} total={lockTotal} onChange={setLockPage} />
    </Card>

    <div className="biz-grid2">
      <Card title="未闭环质量问题联动整改派单" sub="派单后将幂等创建维修工单（重复派单或已闭环拦截 HTTP 400）" icon="wrench">
        <Table
          loading={issuesSt.loading}
          rows={issueRows}
          empty="当前范围无待整改质量问题"
          columns={[
            { k: 'code', t: '问题编码', w: 100 },
            { k: 'plantName', t: '厂站', w: 96 },
            { k: 'level', t: '等级', w: 72, r: r => r.level === 1 ? <Tag c="red">严重</Tag> : r.level === 2 ? <Tag c="orange">一般</Tag> : <Tag c="blue">提示</Tag> },
            { k: 'title', t: '问题描述', w: 180 },
            { k: 'status', t: '状态', w: 86, r: r => { const m = ISSUE_ST_META[r.status] || ['gray', r.status]; return <Tag c={m[0]}>{m[1]}</Tag> } },
            {
              k: 'op', t: '联动操作', w: 180,
              r: r => canEdit ? <div style={{ display: 'flex', gap: 6 }}>
                <Btn sm kind="soft" loading={busy} onClick={() => dispatchIssueWo(r)}>
                  {r.dispatched ? `重派校验 (${r.workOrderCode})` : '派整改工单'}
                </Btn>
                <Btn sm kind="ok" loading={busy} onClick={() => closeIssue(r)}>闭环</Btn>
              </div> : <span className="biz-muted">只读</span>,
            },
          ]}
        />
        <Pager page={issuePage} size={8} total={issueTotal} onChange={setIssuePage} />
      </Card>

      <Card title="质量巡检调度历史流水" sub="记录每次手动与定时质量巡检执行摘要" icon="list">
        <Table
          loading={runsSt.loading}
          rows={runRows}
          empty="暂无巡检执行流水"
          columns={[
            { k: 'runCode', t: '巡检单号', w: 155 },
            { k: 'plantName', t: '厂站', w: 96 },
            { k: 'month', t: '月份', w: 82 },
            { k: 'compositeScore', t: '得分', num: true, w: 68, r: r => fmtN(r.compositeScore, 1) },
            { k: 'gateResult', t: '门禁结果', w: 96, r: r => { const m = GATE_META[r.gateResult] || ['gray', r.gateResult]; return <Tag c={m[0]}>{m[1]}</Tag> } },
            { k: 'executedAt', t: '执行时间', w: 135, r: r => fmtT(r.executedAt) },
          ]}
        />
        <Pager page={runPage} size={8} total={runTotal} onChange={setRunPage} />
      </Card>
    </div>

    {unlockTarget && (
      <Modal
        title={`月报质量锁解锁校验 · ${unlockTarget.plantName || ''} (${unlockTarget.month})`}
        onClose={() => { setUnlockTarget(null); setUnlockGateErr('') }}
        width={560}
        footer={<>
          <Btn onClick={() => { setUnlockTarget(null); setUnlockGateErr('') }}>取消</Btn>
          <Btn kind="pri" loading={busy} onClick={submitUnlock}>提交解锁校验</Btn>
        </>}
      >
        <div className="biz-alert" style={{ marginBottom: 12 }}>
          <b>锁定快照：</b>得分 {fmtN(unlockTarget.compositeScore, 1)} 分（阈值 {fmtN(unlockTarget.thresholdScore, 1)} 分），未闭环严重问题 {unlockTarget.openSevereCount} 个。
          若现场已完成全部问题闭环且实时分达标，可直接点击「提交解锁校验」放行；若仍未达标，必须同时填写集团特批文号与特批说明，否则将触发 HTTP 400 硬门禁拒绝。
        </div>
        {unlockGateErr && (
          <div className="biz-alert biz-err" style={{ marginBottom: 12 }}>
            <b>解锁硬门禁拒绝（HTTP 400）：</b>{unlockGateErr}
          </div>
        )}
        <div className="biz-form biz-one">
          <Field label="集团特批文号（未达标强行放行时必填）">
            <Input
              value={unlockForm.approvalDocNo}
              onChange={v => setUnlockForm(x => ({ ...x, approvalDocNo: v }))}
              placeholder="例如：JT-ZL-2026-018"
            />
          </Field>
          <Field label="特批放行说明 / 整改复核备注（未达标时必填）">
            <Area
              rows={3}
              value={unlockForm.overrideReason}
              onChange={v => setUnlockForm(x => ({ ...x, overrideReason: v }))}
              placeholder="说明为何特批放行或现场整改复核情况"
            />
          </Field>
        </div>
      </Modal>
    )}
  </>
}
