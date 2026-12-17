// T29-B5 驾驶舱指挥与控制采纳统一台账（只读追溯）：
//   1. 智能控制采纳日志（WwControlLog）：/api/biz/work/cockpit-cmds/controls
//   2. 防汛应急响应台账（HydFloodResponse + HydFloodLog）：/api/biz/work/cockpit-cmds/floods
//   3. AI 视觉事件处置台账（AIVisionEvent）：/api/biz/work/cockpit-cmds/vision
import React, { useState } from 'react'
import { useNavigate } from 'react-router-dom'
import {
  biz, useLoad, useQS, Card, Stat, Tag, Btn, Tabs, Loading, Empty, Table, Pager, Drawer,
  FilterBar, PlantSelect, Select, Search, fmtT, fmtN, today, toast, BizIcon,
} from '../kit'
import { exportCsv } from '../ReportMonthly'
import { AlarmLevelBadge, alarmLevelMeta } from './alarmMeta'
import './work.css'

const NUM_STYLE = { fontVariantNumeric: 'tabular-nums' }

async function fetchAllCmdRows(endpoint, params, totalHint) {
  const pageSize = 200
  const maxPages = Math.min(5, Math.max(1, Math.ceil((totalHint || pageSize) / pageSize)))
  const all = []
  for (let p = 1; p <= maxPages; p++) {
    const res = await biz.get(endpoint, { ...params, page: p, size: pageSize })
    const chunk = res?.list || []
    all.push(...chunk)
    if (chunk.length < pageSize || all.length >= (res?.total || all.length)) break
  }
  return all
}

function useCmdCsvExport() {
  const [exporting, setExporting] = useState(false)
  const runExport = async ({ endpoint, params, currentList, total, filename, headers, mapRow }) => {
    if (exporting) return
    let rows = currentList || []
    if ((total || 0) > rows.length) {
      setExporting(true)
      try {
        rows = await fetchAllCmdRows(endpoint, params, total)
      } catch (e) {
        toast.err((e?.message || '拉取全量台账失败') + '，已改用当前页数据')
      } finally {
        setExporting(false)
      }
    }
    if (!rows.length) {
      toast.err('当前筛选条件下无可导出的指令记录')
      return
    }
    exportCsv(filename, headers, rows.map(mapRow))
    toast.ok(`已导出 ${rows.length} 条指令记录`)
  }
  return [exporting, runExport]
}

const LOOP_OPTS = [
  { v: 'aeration', n: '精准曝气' },
  { v: 'pac', n: '除磷加药' },
  { v: 'carbon', n: '碳源投加' },
  { v: 'sludge', n: '污泥回流' },
]
const MODE_OPTS = [
  { v: '采纳建议', n: '采纳建议' },
  { v: '人工修改', n: '人工修改' },
]
const FLOOD_ST = { active: ['red', '生效中'], lifted: ['gray', '已解除'] }
const FLOOD_LV = { 1: ['red', 'Ⅰ级响应'], 2: ['orange', 'Ⅱ级响应'], 3: ['blue', 'Ⅲ级响应'], 4: ['gray', 'Ⅳ级响应'] }
const FLOOD_ACT = { launch: ['red', '启动响应'], upgrade: ['orange', '升级'], downgrade: ['blue', '降级'], lift: ['gray', '解除响应'] }

const VISION_ST = {
  pending: ['orange', '待复核'],
  confirmed: ['blue', '已确认属实'],
  workorder: ['green', '已转工单'],
  false: ['gray', '已标记误报'],
}
const VISION_ALGO = [
  { v: 'helmet', n: '安全帽佩戴识别' },
  { v: 'intrusion', n: '人员闯入识别' },
  { v: 'fire', n: '烟火识别' },
  { v: 'float', n: '漂浮物/浮泥识别' },
  { v: 'cover', n: '井盖缺失识别' },
  { v: 'overflow', n: '溢流识别' },
]
const LV_TAG = { 1: ['red', '紧急'], 2: ['orange', '重要'], 3: ['gray', '一般'] }

export default function CockpitCmds({ embedded = false, initialTab = 'control' }) {
  const [qs, setQs] = useQS()
  const [localTab, setLocalTab] = useState(initialTab)
  const tab = embedded ? localTab : (qs('tab') || 'control')
  const setTab = k => {
    if (embedded) setLocalTab(k)
    else setQs({ tab: k })
  }

  const sumSt = useLoad(() => biz.get('/work/cockpit-cmds/summary'), [])
  const s = sumSt.data

  return <>
    <div className="biz-stats">
      <Stat
        k="智能控制采纳"
        v={s ? s.control?.total ?? 0 : null}
        unit="次"
        icon="sliders"
        tone="blue"
        sub={s ? `采纳建议 ${s.control?.adoptCount ?? 0} · 人工修改 ${s.control?.modifyCount ?? 0}` : '加载中…'}
        onClick={() => setTab('control')}
      />
      <Stat
        k="平均节耗预期"
        v={s ? (s.control?.total ? fmtN(s.control.avgSavingPct, 1) : '0.0') : null}
        unit="%"
        icon="zap"
        tone="green"
        sub="来自驾驶舱控制采纳记录"
        onClick={() => setTab('control')}
      />
      <Stat
        k="防汛应急响应"
        v={s ? s.flood?.total ?? 0 : null}
        unit="次"
        icon="shield"
        tone="orange"
        color={s?.flood?.activeCount ? '#dc2626' : undefined}
        sub={s ? `生效中 ${s.flood?.activeCount ?? 0} · 已解除 ${s.flood?.liftedCount ?? 0}` : '加载中…'}
        onClick={() => setTab('flood')}
      />
      <Stat
        k="AI 视觉处置"
        v={s ? s.vision?.total ?? 0 : null}
        unit="条"
        icon="eye"
        tone="purple"
        sub={s ? `已转工单 ${s.vision?.workorderCount ?? 0} · 待复核 ${s.vision?.pendingCount ?? 0}` : '加载中…'}
        onClick={() => setTab('vision')}
      />
    </div>

    <div className="biz-alert" style={{ marginBottom: 12, display: 'flex', flexWrap: 'wrap', alignItems: 'center', gap: 8 }}>
      <BizIcon n="info" s={15} />
      <span><b>只读留痕台账</b> · 集中追溯驾驶舱智能控制采纳、防汛应急响应与 AI 视觉处置记录（按当前组织与厂站权限隔离）；参数下发与应急指令仍在驾驶舱或对应办理页操作。</span>
      <span className="biz-sp" />
      <Btn sm icon="refresh" onClick={sumSt.reload}>刷新汇总</Btn>
    </div>

    <Tabs
      value={tab}
      onChange={setTab}
      items={[
        { k: 'control', n: '智能控制采纳', c: s?.control?.total },
        { k: 'flood', n: '防汛应急响应', c: s?.flood?.total },
        { k: 'vision', n: 'AI 视觉处置', c: s?.vision?.total },
      ]}
    />

    {tab === 'control' && <ControlLogTab onRefreshSummary={sumSt.reload} />}
    {tab === 'flood' && <FloodRespTab onRefreshSummary={sumSt.reload} />}
    {tab === 'vision' && <VisionEventTab onRefreshSummary={sumSt.reload} />}
  </>
}

function ControlLogTab({ onRefreshSummary }) {
  const go = useNavigate()
  const [f, setF] = useState({ plantId: '', loop: '', mode: '', kw: '', page: 1 })
  const [sel, setSel] = useState(null)
  const [exporting, runExport] = useCmdCsvExport()
  const st = useLoad(() => biz.get('/work/cockpit-cmds/controls', { ...f, size: 15 }), [f.plantId, f.loop, f.mode, f.kw, f.page])
  const d = st.data
  const pick = patch => setF(x => ({ ...x, ...patch, page: 1 }))

  const onExport = () => runExport({
    endpoint: '/work/cockpit-cmds/controls',
    params: { plantId: f.plantId, loop: f.loop, mode: f.mode, kw: f.kw },
    currentList: d?.list,
    total: d?.total,
    filename: `智能控制调控指令_${today()}.csv`,
    headers: ['指令编号', '厂站', '来源建议/模型', '指令内容', '原设定', 'AI建议', '执行设定', '节能/节药(%)', '下发人', '执行回执状态', '时间'],
    mapRow: r => {
      const unit = r.unit ? ` ${r.unit}` : ''
      const beforeTxt = r.before != null ? `${fmtN(r.before)}${unit}` : '--'
      const suggestTxt = r.suggest != null ? `${fmtN(r.suggest)}${unit}` : '--'
      const afterTxt = r.after != null ? `${fmtN(r.after)}${unit}` : '--'
      const srcTxt = [
        r.mode,
        r.loopName || r.loop,
        r.confidence ? `置信度 ${Math.round(r.confidence * 100)}%` : '',
      ].filter(Boolean).join(' · ') || '--'
      const cmdTxt = `${r.loopName || r.loop || '--'}${r.param ? `（${r.param}）` : ''}：${beforeTxt} → ${afterTxt}${r.reason ? `；${r.reason}` : ''}`
      return [
        r.code || (r.id ? `CTRL-${r.id}` : '--'),
        r.plantName || (r.plantId ? `厂站 #${r.plantId}` : '--'),
        srcTxt,
        cmdTxt,
        beforeTxt,
        suggestTxt,
        afterTxt,
        r.savingPct ? fmtN(r.savingPct, 1) : '--',
        r.user || '--',
        r.status || '已记录',
        r.createdAt ? fmtT(r.createdAt, true) : '--',
      ]
    },
  })

  return <>
    <Card flush title="智能控制采纳日志" sub="污水厂数字孪生 / 工艺优化控制采纳留痕">
      <FilterBar right={<>
        <Btn sm icon="file" loading={exporting} disabled={!d?.total && !(d?.list?.length)} onClick={onExport} title="导出当前筛选后的调控指令台账（UTF-8 BOM，缺值显示 --）">导出指令 CSV</Btn>
        <Btn sm icon="refresh" onClick={() => { st.reload(); onRefreshSummary?.() }}>刷新</Btn>
        <Btn sm kind="soft" onClick={() => go('/wwtp/twin')}>前往污水厂驾驶舱 ›</Btn>
      </>}>
        <PlantSelect value={f.plantId} onChange={v => pick({ plantId: v })} />
        <Select value={f.loop} onChange={v => pick({ loop: v })} all="全部回路" options={LOOP_OPTS} />
        <Select value={f.mode} onChange={v => pick({ mode: v })} all="全部方式" options={MODE_OPTS} />
        <Search value={f.kw} onChange={v => pick({ kw: v })} placeholder="回路/参数/操作人/原因" />
      </FilterBar>
      {!d ? <Loading st={st} /> : <div className="bw-table-fit" style={NUM_STYLE}>
        <Table
          rows={d.list || []}
          selected={sel?.id}
          onRow={setSel}
          empty="暂无智能控制采纳记录"
          columns={[
            { k: 'createdAt', t: '采纳时间', w: 132, r: r => <span style={NUM_STYLE}>{fmtT(r.createdAt)}</span> },
            { k: 'plantName', t: '厂站', w: 96, r: r => r.plantName || (r.plantId ? `#${r.plantId}` : '--') },
            { k: 'loopName', t: '控制回路', w: 120, r: r => <><b>{r.loopName}</b><div className="biz-muted" style={{ fontSize: 12 }}>{r.param}</div></> },
            { k: 'before', t: '原设定', w: 86, num: true, r: r => <span style={NUM_STYLE}>{`${fmtN(r.before)} ${r.unit || ''}`}</span> },
            { k: 'suggest', t: 'AI 建议', w: 86, num: true, r: r => <span style={NUM_STYLE}>{`${fmtN(r.suggest)} ${r.unit || ''}`}</span> },
            { k: 'after', t: '执行设定', w: 90, num: true, r: r => <b style={NUM_STYLE}>{fmtN(r.after)} {r.unit || ''}</b> },
            { k: 'savingPct', t: '节能/药', w: 78, num: true, r: r => r.savingPct ? <Tag c="green"><span style={NUM_STYLE}>{fmtN(r.savingPct, 1)}%</span></Tag> : '--' },
            { k: 'mode', t: '方式', w: 88, r: r => <Tag c={r.mode === '采纳建议' ? 'blue' : 'orange'}>{r.mode}</Tag> },
            { k: 'user', t: '操作人', w: 76, r: r => r.user || '--' },
            { k: 'reason', t: '原因说明', r: r => r.reason || '--' },
            { k: 'status', t: '状态', w: 96, r: r => <Tag c="gray">{r.status || '已记录'}</Tag> },
          ]}
        />
        <Pager page={f.page} size={15} total={d.total || 0} onChange={page => setF(x => ({ ...x, page }))} />
      </div>}
    </Card>

    {sel && <Drawer
      title={`控制采纳详情 · ${sel.loopName}`}
      sub={`${sel.plantName || `厂站 #${sel.plantId}`} · ${fmtT(sel.createdAt)}`}
      onClose={() => setSel(null)}
      width={600}
      footer={<Btn kind="soft" onClick={() => go('/wwtp/twin')}>在污水厂孪生驾驶舱查看 ›</Btn>}
    >
      <dl className="biz-desc" style={NUM_STYLE}>
        <div><dt>厂站</dt><dd>{sel.plantName || `#${sel.plantId}`}</dd></div>
        <div><dt>控制回路</dt><dd>{sel.loopName}（{sel.loop}）</dd></div>
        <div><dt>控制参数</dt><dd>{sel.param}</dd></div>
        <div><dt>执行方式</dt><dd><Tag c={sel.mode === '采纳建议' ? 'blue' : 'orange'}>{sel.mode}</Tag></dd></div>
        <div><dt>原设定值</dt><dd>{fmtN(sel.before)} {sel.unit}</dd></div>
        <div><dt>AI 建议值</dt><dd>{fmtN(sel.suggest)} {sel.unit}</dd></div>
        <div><dt>实际执行值</dt><dd><b>{fmtN(sel.after)} {sel.unit}</b></dd></div>
        <div><dt>节能/节药预期</dt><dd>{sel.savingPct ? `${fmtN(sel.savingPct, 1)}%` : '--'}</dd></div>
        <div><dt>模型置信度</dt><dd>{sel.confidence ? `${Math.round(sel.confidence * 100)}%` : '--'}</dd></div>
        <div><dt>操作人</dt><dd>{sel.user || '--'}</dd></div>
        <div><dt>状态</dt><dd>{sel.status || '--'}</dd></div>
        <div><dt>记录时间</dt><dd>{fmtT(sel.createdAt, true)}</dd></div>
        <div className="biz-full"><dt>采纳/修改原因</dt><dd style={{ whiteSpace: 'pre-wrap' }}>{sel.reason || '--'}</dd></div>
      </dl>
    </Drawer>}
  </>
}

function FloodRespTab({ onRefreshSummary }) {
  const go = useNavigate()
  const [f, setF] = useState({ status: '', level: '', kw: '', page: 1 })
  const [sel, setSel] = useState(null)
  const [exporting, runExport] = useCmdCsvExport()
  const st = useLoad(() => biz.get('/work/cockpit-cmds/floods', { ...f, size: 15 }), [f.status, f.level, f.kw, f.page])
  const d = st.data
  const pick = patch => setF(x => ({ ...x, ...patch, page: 1 }))

  const onExport = () => runExport({
    endpoint: '/work/cockpit-cmds/floods',
    params: { status: f.status, level: f.level, kw: f.kw },
    currentList: d?.list,
    total: d?.total,
    filename: `防汛应急响应指令_${today()}.csv`,
    headers: ['指令编号', '厂站/覆盖组织', '来源建议/模型', '指令内容', '下发人', '执行回执状态', '时间', '解除人', '解除时间'],
    mapRow: r => [
      r.code || (r.id ? `FL-${r.id}` : '--'),
      r.orgName || '--',
      '防汛应急响应调度',
      `${FLOOD_LV[r.level]?.[1] || (r.level ? `级别 ${r.level}` : '--')}${r.reason ? `：${r.reason}` : ''}`,
      r.launcher || '--',
      FLOOD_ST[r.status]?.[1] || r.status || '--',
      r.createdAt ? fmtT(r.createdAt, true) : '--',
      r.liftedBy || '--',
      r.liftedAt ? fmtT(r.liftedAt, true) : '--',
    ],
  })

  return <>
    <Card flush title="防汛应急响应台账" sub="水利调度中心启动/升降级/解除响应与过程轨迹">
      <FilterBar right={<>
        <Btn sm icon="file" loading={exporting} disabled={!d?.total && !(d?.list?.length)} onClick={onExport} title="导出当前筛选后的防汛应急指令（UTF-8 BOM，缺值显示 --）">导出指令 CSV</Btn>
        <Btn sm icon="refresh" onClick={() => { st.reload(); onRefreshSummary?.() }}>刷新</Btn>
        <Btn sm kind="soft" onClick={() => go('/hydro/reservoir')}>前往原水水利驾驶舱 ›</Btn>
      </>}>
        <Select value={f.status} onChange={v => pick({ status: v })} all="全部状态" options={[{ v: 'active', n: '生效中' }, { v: 'lifted', n: '已解除' }]} />
        <Select value={f.level} onChange={v => pick({ level: v })} all="全部级别" options={Object.entries(FLOOD_LV).map(([v, [, n]]) => ({ v, n }))} />
        <Search value={f.kw} onChange={v => pick({ kw: v })} placeholder="编号/组织/启动人/依据" />
      </FilterBar>
      {!d ? <Loading st={st} /> : <div className="bw-table-fit" style={NUM_STYLE}>
        <Table
          rows={d.list || []}
          selected={sel?.id}
          onRow={setSel}
          empty="暂无防汛应急响应记录"
          columns={[
            { k: 'code', t: '响应编号', w: 130, r: r => <span style={NUM_STYLE}>{r.code || '--'}</span> },
            { k: 'orgName', t: '覆盖组织', w: 118 },
            { k: 'level', t: '响应级别', w: 96, r: r => <Tag c={FLOOD_LV[r.level]?.[0] || 'gray'}>{FLOOD_LV[r.level]?.[1] || `级别 ${r.level}`}</Tag> },
            { k: 'status', t: '状态', w: 84, r: r => <Tag c={FLOOD_ST[r.status]?.[0] || 'gray'}>{FLOOD_ST[r.status]?.[1] || r.status}</Tag> },
            { k: 'launcher', t: '启动人', w: 88, r: r => r.launcher || '--' },
            { k: 'createdAt', t: '启动时间', w: 134, r: r => <span style={NUM_STYLE}>{fmtT(r.createdAt)}</span> },
            { k: 'reason', t: '启动依据', r: r => r.reason || '--' },
            { k: 'liftedAt', t: '解除信息', w: 145, r: r => r.liftedAt ? <>{r.liftedBy || '--'}<div className="biz-muted" style={{ fontSize: 12, ...NUM_STYLE }}>{fmtT(r.liftedAt)}</div></> : <span className="biz-muted">尚未解除</span> },
          ]}
        />
        <Pager page={f.page} size={15} total={d.total || 0} onChange={page => setF(x => ({ ...x, page }))} />
      </div>}
    </Card>

    {sel && <Drawer
      title={`防汛响应 · ${sel.code}`}
      sub={`${sel.orgName} · ${FLOOD_LV[sel.level]?.[1] || `级别 ${sel.level}`}`}
      onClose={() => setSel(null)}
      width={640}
      footer={<>
        <Btn onClick={() => go('/biz/safety/flood-launch')}>查看防汛启动单 ›</Btn>
        <Btn kind="soft" onClick={() => go('/hydro/reservoir')}>前往原水水利驾驶舱 ›</Btn>
      </>}
    >
      <dl className="biz-desc" style={NUM_STYLE}>
        <div><dt>响应编号</dt><dd>{sel.code}</dd></div>
        <div><dt>覆盖组织</dt><dd>{sel.orgName}</dd></div>
        <div><dt>响应级别</dt><dd><Tag c={FLOOD_LV[sel.level]?.[0] || 'gray'}>{FLOOD_LV[sel.level]?.[1] || sel.level}</Tag></dd></div>
        <div><dt>当前状态</dt><dd><Tag c={FLOOD_ST[sel.status]?.[0] || 'gray'}>{FLOOD_ST[sel.status]?.[1] || sel.status}</Tag></dd></div>
        <div><dt>启动人</dt><dd>{sel.launcher || '--'}</dd></div>
        <div><dt>启动时间</dt><dd>{fmtT(sel.createdAt, true)}</dd></div>
        <div><dt>解除人</dt><dd>{sel.liftedBy || '--'}</dd></div>
        <div><dt>解除时间</dt><dd>{sel.liftedAt ? fmtT(sel.liftedAt, true) : '--'}</dd></div>
        <div className="biz-full"><dt>启动依据</dt><dd style={{ whiteSpace: 'pre-wrap' }}>{sel.reason || '--'}</dd></div>
      </dl>

      <h4 className="bw-h4">应急响应过程记录</h4>
      {!(sel.logs || []).length ? <Empty text="暂无过程记录" /> : (
        <div className="bw-ev">
          {sel.logs.map((lg, idx) => {
            const [c, lbl] = FLOOD_ACT[lg.action] || ['gray', lg.action]
            const lvTxt = lg.action === 'launch' ? `启动 ${FLOOD_LV[lg.toLv]?.[1] || lg.toLv}`
              : lg.action === 'lift' ? `解除（原 ${FLOOD_LV[lg.fromLv]?.[1] || lg.fromLv}）`
              : `${FLOOD_LV[lg.fromLv]?.[1] || lg.fromLv} → ${FLOOD_LV[lg.toLv]?.[1] || lg.toLv}`
            return <div key={lg.id || idx} className="bw-ev-c">
              <div className="bw-ev-ty"><Tag c={c}>{lbl}</Tag><span>{lvTxt}</span></div>
              <div className="bw-ev-rf" style={NUM_STYLE}>{lg.by || '--'} · {fmtT(lg.createdAt)}</div>
              {lg.reason && <div className="bw-ev-ds">{lg.reason}</div>}
            </div>
          })}
        </div>
      )}
    </Drawer>}
  </>
}

function VisionEventTab({ onRefreshSummary }) {
  const go = useNavigate()
  const [f, setF] = useState({ plantId: '', algo: '', status: '', kw: '', page: 1 })
  const [sel, setSel] = useState(null)
  const [exporting, runExport] = useCmdCsvExport()
  const st = useLoad(() => biz.get('/work/cockpit-cmds/vision', { ...f, size: 15 }), [f.plantId, f.algo, f.status, f.kw, f.page])
  const d = st.data
  const pick = patch => setF(x => ({ ...x, ...patch, page: 1 }))

  const onExport = () => runExport({
    endpoint: '/work/cockpit-cmds/vision',
    params: { plantId: f.plantId, algo: f.algo, status: f.status, kw: f.kw },
    currentList: d?.list,
    total: d?.total,
    filename: `AI视觉处置指令_${today()}.csv`,
    headers: ['指令编号', '厂站', '来源建议/模型', '指令内容', '下发人', '执行回执状态', '时间'],
    mapRow: r => {
      const lvMeta = alarmLevelMeta(r.level)
      return [
        r.woCode || (r.woId > 0 ? `#${r.woId}` : (r.id ? `VIS-${r.id}` : '--')),
        r.plantName || (r.plantId ? `厂站 #${r.plantId}` : '--'),
        `${r.algoName || r.algo || '--'}${r.confidence ? `（置信度 ${Math.round(r.confidence * 100)}%）` : ''}`,
        `${r.cameraName || '--'}${r.location ? `（${r.location}）` : ''} · ${lvMeta.short} ${lvMeta.label}`,
        r.reviewer || '--',
        VISION_ST[r.status]?.[1] || r.status || '--',
        r.createdAt ? fmtT(r.createdAt, true) : '--',
      ]
    },
  })

  return <>
    <Card flush title="AI 视觉事件处置台账" sub="驾驶舱 AI 视觉识别复核、误报标记与派单追溯">
      <FilterBar right={<>
        <Btn sm icon="file" loading={exporting} disabled={!d?.total && !(d?.list?.length)} onClick={onExport} title="导出当前筛选后的 AI 视觉处置指令（UTF-8 BOM，缺值显示 --）">导出指令 CSV</Btn>
        <Btn sm icon="refresh" onClick={() => { st.reload(); onRefreshSummary?.() }}>刷新</Btn>
        <Btn sm kind="soft" onClick={() => go('/ai/vision')}>前往 AI 视觉驾驶舱 ›</Btn>
      </>}>
        <PlantSelect value={f.plantId} onChange={v => pick({ plantId: v })} />
        <Select value={f.algo} onChange={v => pick({ algo: v })} all="全部算法" options={VISION_ALGO} />
        <Select value={f.status} onChange={v => pick({ status: v })} all="全部状态" options={Object.entries(VISION_ST).map(([v, [, n]]) => ({ v, n }))} />
        <Search value={f.kw} onChange={v => pick({ kw: v })} placeholder="摄像头/算法/位置/复核人" />
      </FilterBar>
      {!d ? <Loading st={st} /> : <div className="bw-table-fit" style={NUM_STYLE}>
        <Table
          rows={d.list || []}
          selected={sel?.id}
          onRow={setSel}
          empty="暂无 AI 视觉处置记录"
          columns={[
            { k: 'createdAt', t: '识别时间', w: 132, r: r => <span style={NUM_STYLE}>{fmtT(r.createdAt)}</span> },
            { k: 'plantName', t: '厂站', w: 98, r: r => r.plantName || (r.plantId ? `#${r.plantId}` : '--') },
            { k: 'cameraName', t: '位置 / 摄像头', r: r => <><b>{r.cameraName}</b><div className="biz-muted" style={{ fontSize: 12 }}>{r.location || '--'}</div></> },
            { k: 'algoName', t: '识别算法', w: 124 },
            { k: 'level', t: '等级', w: 84, r: r => <AlarmLevelBadge level={r.level} compact /> },
            { k: 'confidence', t: '置信度', w: 72, num: true, r: r => <span style={NUM_STYLE}>{r.confidence ? `${Math.round(r.confidence * 100)}%` : '--'}</span> },
            { k: 'status', t: '处置状态', w: 100, r: r => <Tag c={VISION_ST[r.status]?.[0] || 'gray'}>{VISION_ST[r.status]?.[1] || r.status}</Tag> },
            { k: 'reviewer', t: '复核人', w: 82, r: r => r.reviewer || '--' },
            { k: 'op', t: '联动单据', w: 145, r: r => <span style={{ display: 'flex', flexWrap: 'wrap', gap: 4, ...NUM_STYLE }} onClick={e => e.stopPropagation()}>
              {r.woId > 0 && <Btn sm kind="link" onClick={() => go(`/biz/order/workorders?id=${r.woId}`)}>{r.woCode || `工单 #${r.woId}`}</Btn>}
              {r.alarmId > 0 && <Btn sm kind="link" onClick={() => go(`/biz/work/alarms?status=all&id=${r.alarmId}`)}>预警 #{r.alarmId}</Btn>}
              {!r.woId && !r.alarmId && <span className="biz-muted">--</span>}
            </span> },
          ]}
        />
        <Pager page={f.page} size={15} total={d.total || 0} onChange={page => setF(x => ({ ...x, page }))} />
      </div>}
    </Card>

    {sel && <Drawer
      title={`AI 视觉事件 · #${sel.id}`}
      sub={`${sel.plantName || `厂站 #${sel.plantId}`} · ${sel.algoName}`}
      onClose={() => setSel(null)}
      width={600}
      footer={<>
        {sel.woId > 0 && <Btn kind="pri" onClick={() => go(`/biz/order/workorders?id=${sel.woId}`)}>查看关联工单 ›</Btn>}
        {sel.alarmId > 0 && <Btn onClick={() => go(`/biz/work/alarms?status=all&id=${sel.alarmId}`)}>查看关联预警 ›</Btn>}
        <Btn kind="soft" onClick={() => go('/ai/vision')}>前往 AI 视觉驾驶舱 ›</Btn>
      </>}
    >
      <dl className="biz-desc" style={NUM_STYLE}>
        <div><dt>厂站</dt><dd>{sel.plantName || `#${sel.plantId}`}</dd></div>
        <div><dt>区域位置</dt><dd>{sel.location || '--'}</dd></div>
        <div><dt>摄像头</dt><dd>{sel.cameraName || '--'}</dd></div>
        <div><dt>识别算法</dt><dd>{sel.algoName}（{sel.algo}）</dd></div>
        <div><dt>告警等级</dt><dd><AlarmLevelBadge level={sel.level} /></dd></div>
        <div><dt>置信度</dt><dd>{sel.confidence ? `${Math.round(sel.confidence * 100)}%` : '--'}</dd></div>
        <div><dt>处置状态</dt><dd><Tag c={VISION_ST[sel.status]?.[0] || 'gray'}>{VISION_ST[sel.status]?.[1] || sel.status}</Tag></dd></div>
        <div><dt>复核人</dt><dd>{sel.reviewer || '--'}</dd></div>
        <div><dt>识别时间</dt><dd>{fmtT(sel.createdAt, true)}</dd></div>
        <div><dt>最近更新</dt><dd>{fmtT(sel.updatedAt, true)}</dd></div>
        <div><dt>关联工单</dt><dd>{sel.woId > 0 ? `${sel.woCode || '#' + sel.woId}${sel.woStatus ? `（${sel.woStatus}）` : ''}` : '--'}</dd></div>
        <div><dt>关联预警</dt><dd>{sel.alarmId > 0 ? `#${sel.alarmId}` : '--'}</dd></div>
      </dl>
    </Drawer>}
  </>
}
