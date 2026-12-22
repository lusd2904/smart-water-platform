import React, { useEffect, useMemo, useState } from 'react'
import {
  biz, useLoad, useAct, usePlants, toast,
  PlantSelect, FilterBar, Card, Stat, Tabs, Table, Tag, Btn, Modal, Field, Input, Select, Check, fmtN, fmtT,
} from './kit'

const API = '/t85-rain-outfall'

const OUTFALL_TYPES = ['雨水排口', '合流溢流口', '尾水排放口']
const WEATHER_TYPES = ['晴天', '雨天']
const BLOCK_METHODS = ['砌墙封堵', '气囊封堵', '错接改管', '截流井改造']

const STATUS_TONE = {
  正常受控: 'green',
  晴天异常红牌: 'red',
  封堵整治中: 'orange',
  施工封堵中: 'orange',
  已验收闭环: 'green',
  待审批: 'orange',
  已核准销号: 'green',
  已驳回: 'gray',
}

function renderStatus(v) {
  return <Tag c={STATUS_TONE[v] || 'gray'}>{v || '未知状态'}</Tag>
}

function parseRequiredNum(raw, label) {
  const s = String(raw ?? '').trim()
  if (s === '') {
    toast.err(`请填写${label}`)
    return null
  }
  const n = Number(s)
  if (!Number.isFinite(n)) {
    toast.err(`${label}格式无效`)
    return null
  }
  return n
}

function toLocalDateTimeValue(date = new Date()) {
  const pad = n => String(n).padStart(2, '0')
  return `${date.getFullYear()}-${pad(date.getMonth() + 1)}-${pad(date.getDate())}T${pad(date.getHours())}:${pad(date.getMinutes())}`
}

export default function RiverOutfallTraceOps() {
  const plants = usePlants()
  const [plantId, setPlantId] = useState('')
  const [tab, setTab] = useState('outfalls')
  const [modal, setModal] = useState('')
  const [run, busy] = useAct()

  const outfallsSt = useLoad(() => biz.get(`${API}/outfalls`, { plantId }), [plantId])
  const patrolsSt = useLoad(() => biz.get(`${API}/patrols`, { plantId }), [plantId])
  const blocksSt = useLoad(() => biz.get(`${API}/blocks`, { plantId }), [plantId])
  const clearsSt = useLoad(() => biz.get(`${API}/clears`, { plantId }), [plantId])

  const outfalls = outfallsSt.data?.list || []
  const patrols = patrolsSt.data?.list || []
  const blocks = blocksSt.data?.list || []
  const clears = clearsSt.data?.list || []

  const reloadAll = () => {
    outfallsSt.reload()
    patrolsSt.reload()
    blocksSt.reload()
    clearsSt.reload()
  }

  const plantNameMap = useMemo(() => {
    const m = {}
    plants.forEach(p => { m[p.id] = p.shortName || p.name || `厂站#${p.id}` })
    return m
  }, [plants])

  const outfallMap = useMemo(() => {
    const m = {}
    outfalls.forEach(o => { m[o.id] = o })
    return m
  }, [outfalls])

  const patrolMap = useMemo(() => {
    const m = {}
    patrols.forEach(p => { m[p.id] = p })
    return m
  }, [patrols])

  const makeInitForm = () => ({
    plantId: '',
    outfallNo: '',
    riverName: '',
    outfallType: '雨水排口',
    maxCodMgL: '40',
    maxNh3nMgL: '2',
    outfallId: '',
    patrolNo: '',
    weather: '晴天',
    isFlowing: false,
    codMgL: '',
    nh3nMgL: '',
    patrolledAt: toLocalDateTimeValue(),
    blockNo: '',
    sourceUnit: '',
    blockMethod: '错接改管',
    costYuan: '',
    reqNo: '',
    retestPatrolId: '',
  })

  const [form, setForm] = useState(makeInitForm)
  const setField = (k, v) => setForm(prev => ({ ...prev, [k]: v }))

  const defaultPlantId = String(plantId || plants[0]?.id || '')

  useEffect(() => {
    if (modal && !form.plantId && defaultPlantId) {
      setForm(prev => (prev.plantId ? prev : { ...prev, plantId: defaultPlantId }))
    }
  }, [modal, form.plantId, defaultPlantId])

  const openModal = kind => {
    setForm({
      ...makeInitForm(),
      plantId: defaultPlantId,
    })
    setModal(kind)
  }

  const scopedOutfalls = useMemo(
    () => outfalls.filter(o => !form.plantId || Number(o.plantId) === Number(form.plantId)),
    [outfalls, form.plantId],
  )

  const lockedOutfalls = useMemo(
    () => scopedOutfalls.filter(o => o.status === '晴天异常红牌' || o.status === '封堵整治中'),
    [scopedOutfalls],
  )

  const outfallOptions = useMemo(
    () => scopedOutfalls.map(o => ({
      v: String(o.id),
      n: `${o.outfallNo} · ${o.riverName}（${o.outfallType} / ${o.status}）`,
    })),
    [scopedOutfalls],
  )

  const lockedOutfallOptions = useMemo(
    () => lockedOutfalls.map(o => ({
      v: String(o.id),
      n: `${o.outfallNo} · ${o.riverName}（${o.status}）`,
    })),
    [lockedOutfalls],
  )

  const eligibleRetestOptions = useMemo(() => {
    if (!form.outfallId) return []
    const oid = Number(form.outfallId)
    return patrols
      .filter(p => Number(p.outfallId) === oid && p.weather === '晴天' && !p.abnormal)
      .map(p => ({
        v: String(p.id),
        n: `${p.patrolNo}（COD ${fmtN(p.codMgL)} / 氨氮 ${fmtN(p.nh3nMgL)} · ${fmtT(p.patrolledAt)}）`,
      }))
  }, [patrols, form.outfallId])

  const stats = useMemo(() => {
    const normalCount = outfalls.filter(o => o.status === '正常受控').length
    const redCount = outfalls.filter(o => o.status === '晴天异常红牌').length
    const blockingCount = outfalls.filter(o => o.status === '封堵整治中').length
    const inProgressBlocks = blocks.filter(b => b.status === '施工封堵中').length
    const verifiedBlocks = blocks.filter(b => b.status === '已验收闭环').length
    const pendingClears = clears.filter(c => c.status === '待审批').length
    const approvedClears = clears.filter(c => c.status === '已核准销号').length
    return {
      outfallCount: outfalls.length,
      normalCount,
      redCount,
      blockingCount,
      inProgressBlocks,
      verifiedBlocks,
      pendingClears,
      approvedClears,
    }
  }, [outfalls, blocks, clears])

  const handleSubmit = async () => {
    const pid = Number(form.plantId)
    if (!pid) {
      toast.err('请先选择归属厂站')
      return
    }
    let ok = false
    if (modal === 'outfall') {
      const maxCodMgL = parseRequiredNum(form.maxCodMgL, 'COD限值')
      if (maxCodMgL === null) return
      const maxNh3nMgL = parseRequiredNum(form.maxNh3nMgL, '氨氮限值')
      if (maxNh3nMgL === null) return
      ok = await run(() => biz.post(`${API}/outfalls`, {
        plantId: pid,
        outfallNo: form.outfallNo,
        riverName: form.riverName,
        outfallType: form.outfallType,
        maxCodMgL,
        maxNh3nMgL,
      }), '排口一档台账已登记')
    } else if (modal === 'patrol') {
      const outfallId = Number(form.outfallId)
      if (!outfallId) {
        toast.err('请选择关联排口')
        return
      }
      const codMgL = parseRequiredNum(form.codMgL, '实测COD浓度')
      if (codMgL === null) return
      const nh3nMgL = parseRequiredNum(form.nh3nMgL, '实测氨氮浓度')
      if (nh3nMgL === null) return
      const payload = {
        plantId: pid,
        outfallId,
        patrolNo: form.patrolNo,
        weather: form.weather,
        isFlowing: !!form.isFlowing,
        codMgL,
        nh3nMgL,
      }
      const rawTime = String(form.patrolledAt ?? '').trim()
      if (rawTime !== '') {
        const dt = new Date(rawTime)
        if (Number.isNaN(dt.getTime())) {
          toast.err('巡测时间格式无效')
          return
        }
        payload.patrolledAt = dt.toISOString()
      }
      ok = await run(() => biz.post(`${API}/patrols`, payload), '晴天巡测与水质快检记录已提交')
    } else if (modal === 'block') {
      const outfallId = Number(form.outfallId)
      if (!outfallId) {
        toast.err('请选择关联红牌或整治中排口')
        return
      }
      const costYuan = parseRequiredNum(form.costYuan, '封堵处置费用')
      if (costYuan === null) return
      ok = await run(() => biz.post(`${API}/blocks`, {
        plantId: pid,
        outfallId,
        blockNo: form.blockNo,
        sourceUnit: form.sourceUnit,
        blockMethod: form.blockMethod,
        costYuan,
      }), '排口溯源封堵工单已派发')
    } else if (modal === 'clear') {
      const outfallId = Number(form.outfallId)
      if (!outfallId) {
        toast.err('请选择待销号排口')
        return
      }
      const payload = {
        plantId: pid,
        outfallId,
        reqNo: form.reqNo,
      }
      if (String(form.retestPatrolId ?? '').trim() !== '') {
        payload.retestPatrolId = Number(form.retestPatrolId)
      }
      ok = await run(() => biz.post(`${API}/clears`, payload), '晴天复测达标销号申请已提交')
    }
    if (ok) {
      setModal('')
      reloadAll()
    }
  }

  const handleVerifyBlock = async row => {
    const ok = await run(
      () => biz.put(`${API}/blocks/${row.id}/verify`, {}),
      '溯源封堵工单已异人双签验收闭环',
    )
    if (ok) reloadAll()
  }

  const handleApproveClear = async row => {
    const ok = await run(
      () => biz.put(`${API}/clears/${row.id}/approve`, {}),
      '复测达标销号已核准，排口已恢复正常受控',
    )
    if (ok) reloadAll()
  }

  const handleRejectClear = async row => {
    const ok = await run(
      () => biz.put(`${API}/clears/${row.id}/reject`, {}),
      '排口销号申请已驳回',
    )
    if (ok) reloadAll()
  }

  const columns = useMemo(() => {
    if (tab === 'outfalls') {
      return [
        { k: 'outfallNo', t: '排口编码' },
        { k: 'riverName', t: '受纳水体 / 河段' },
        { k: 'plantId', t: '所属厂站', r: r => plantNameMap[r.plantId] || `厂站#${r.plantId}` },
        { k: 'outfallType', t: '排口类型', r: r => <Tag c="blue">{r.outfallType}</Tag> },
        { k: 'maxCodMgL', t: 'COD限值（mg/L）', num: true, r: r => fmtN(r.maxCodMgL) },
        { k: 'maxNh3nMgL', t: '氨氮限值（mg/L）', num: true, r: r => fmtN(r.maxNh3nMgL) },
        { k: 'lastLocker', t: '最近红牌巡测人', r: r => r.lastLocker || '--' },
        { k: 'lastLockAt', t: '最近红牌时间', r: r => fmtT(r.lastLockAt) },
        { k: 'status', t: '管控状态', r: r => renderStatus(r.status) },
      ]
    }
    if (tab === 'patrols') {
      return [
        { k: 'patrolNo', t: '巡测单号' },
        { k: 'outfallId', t: '关联排口', r: r => outfallMap[r.outfallId]?.outfallNo || `排口#${r.outfallId}` },
        { k: 'plantId', t: '所属厂站', r: r => plantNameMap[r.plantId] || `厂站#${r.plantId}` },
        { k: 'weather', t: '天气', r: r => <Tag c={r.weather === '晴天' ? 'orange' : 'blue'}>{r.weather}</Tag> },
        {
          k: 'isFlowing',
          t: '排口出流',
          r: r => <Tag c={r.isFlowing ? 'orange' : 'green'}>{r.isFlowing ? '有水流' : '无水流'}</Tag>,
        },
        { k: 'codMgL', t: '实测COD（mg/L）', num: true, r: r => fmtN(r.codMgL) },
        { k: 'nh3nMgL', t: '实测氨氮（mg/L）', num: true, r: r => fmtN(r.nh3nMgL) },
        {
          k: 'abnormal',
          t: '巡测判定',
          r: r => <Tag c={r.abnormal ? 'red' : 'green'}>{r.abnormal ? '异常挂红牌' : '达标正常'}</Tag>,
        },
        { k: 'patrolledAt', t: '巡测时间', r: r => fmtT(r.patrolledAt) },
        { k: 'inspector', t: '巡测人' },
      ]
    }
    if (tab === 'blocks') {
      return [
        { k: 'blockNo', t: '封堵工单号' },
        { k: 'outfallId', t: '关联排口', r: r => outfallMap[r.outfallId]?.outfallNo || `排口#${r.outfallId}` },
        { k: 'plantId', t: '所属厂站', r: r => plantNameMap[r.plantId] || `厂站#${r.plantId}` },
        { k: 'sourceUnit', t: '溯源责任单位' },
        { k: 'blockMethod', t: '封堵方式', r: r => <Tag c="blue">{r.blockMethod}</Tag> },
        { k: 'costYuan', t: '处置费用（元）', num: true, r: r => fmtN(r.costYuan) },
        { k: 'creator', t: '派发人' },
        { k: 'verifier', t: '验收人', r: r => r.verifier || '--' },
        { k: 'verifiedAt', t: '验收闭环时间', r: r => fmtT(r.verifiedAt) },
        { k: 'status', t: '工单状态', r: r => renderStatus(r.status) },
        {
          k: 'op',
          t: '操作',
          r: r => r.status === '施工封堵中' ? (
            <Btn sm kind="ok" loading={busy} onClick={() => handleVerifyBlock(r)}>验收闭环</Btn>
          ) : null,
        },
      ]
    }
    return [
      { k: 'reqNo', t: '销号单号' },
      { k: 'outfallId', t: '关联排口', r: r => outfallMap[r.outfallId]?.outfallNo || `排口#${r.outfallId}` },
      { k: 'plantId', t: '所属厂站', r: r => plantNameMap[r.plantId] || `厂站#${r.plantId}` },
      {
        k: 'retestPatrolId',
        t: '复测巡测单',
        r: r => r.retestPatrolId ? (patrolMap[r.retestPatrolId]?.patrolNo || `巡测#${r.retestPatrolId}`) : '自动匹配最新晴天复测',
      },
      { k: 'creator', t: '销号申请人' },
      { k: 'approver', t: '审批人', r: r => r.approver || '--' },
      { k: 'approvedAt', t: '审批时间', r: r => fmtT(r.approvedAt) },
      { k: 'status', t: '审批状态', r: r => renderStatus(r.status) },
      {
        k: 'op',
        t: '操作',
        r: r => r.status === '待审批' ? (
          <div style={{ display: 'flex', gap: 6 }}>
            <Btn sm kind="pri" loading={busy} onClick={() => handleApproveClear(r)}>核准销号</Btn>
            <Btn sm kind="danger" loading={busy} onClick={() => handleRejectClear(r)}>驳回</Btn>
          </div>
        ) : null,
      },
    ]
  }, [tab, plantNameMap, outfallMap, patrolMap, busy])

  const activeState = tab === 'outfalls'
    ? outfallsSt
    : tab === 'patrols'
      ? patrolsSt
      : tab === 'blocks'
        ? blocksSt
        : clearsSt

  const activeRows = tab === 'outfalls'
    ? outfalls
    : tab === 'patrols'
      ? patrols
      : tab === 'blocks'
        ? blocks
        : clears

  const modalTitle = modal === 'outfall'
    ? '登记入河排污口 / 雨水排口'
    : modal === 'patrol'
      ? '录入晴天巡测与水质快检'
      : modal === 'block'
        ? '派发溯源封堵处置工单'
        : '提交晴天复测达标销号申请'

  return (
    <div className="biz-page">
      <div className="biz-page-hd">
        <div>
          <h2 className="biz-page-t">入河排污口晴天排污红牌与溯源封堵销号</h2>
          <p className="biz-muted">雨水排口晴天流水及 COD/氨氮超限自动红牌锁定、溯源封堵异人验收闭环、晴天达标复测三方双签核准销号</p>
        </div>
        <div style={{ display: 'flex', gap: 8 }}>
          {tab === 'outfalls' && <Btn sm kind="pri" onClick={() => openModal('outfall')}>+ 登记排口</Btn>}
          {tab === 'patrols' && <Btn sm kind="pri" onClick={() => openModal('patrol')}>+ 录入巡测</Btn>}
          {tab === 'blocks' && <Btn sm kind="pri" onClick={() => openModal('block')}>+ 派发封堵工单</Btn>}
          {tab === 'clears' && <Btn sm kind="pri" onClick={() => openModal('clear')}>+ 申请销号</Btn>}
        </div>
      </div>

      <FilterBar right={<Btn sm kind="soft" icon="refresh" onClick={reloadAll}>刷新数据</Btn>}>
        <PlantSelect plants={plants} value={plantId} onChange={setPlantId} />
      </FilterBar>

      <div className="biz-stats">
        <Stat
          k="排口一档总数"
          v={stats.outfallCount}
          unit="座"
          tone="blue"
          sub={`正常受控 ${stats.normalCount} / 异常整治 ${stats.redCount + stats.blockingCount}`}
        />
        <Stat
          k="红牌与封堵整治排口"
          v={stats.redCount + stats.blockingCount}
          unit="座"
          tone="red"
          sub={`晴天红牌 ${stats.redCount} / 封堵整治中 ${stats.blockingCount}`}
        />
        <Stat
          k="施工封堵中工单"
          v={stats.inProgressBlocks}
          unit="单"
          tone="orange"
          sub={`已验收闭环 ${stats.verifiedBlocks}`}
        />
        <Stat
          k="待审批复测销号"
          v={stats.pendingClears}
          unit="单"
          tone="purple"
          sub={`已核准销号 ${stats.approvedClears}`}
        />
      </div>

      <Card title="入河排污口晴天排污溯源封堵与销号台账">
        {activeState.error && <div className="biz-alert biz-err">{activeState.error}</div>}
        <Tabs
          value={tab}
          onChange={setTab}
          items={[
            { k: 'outfalls', n: '排口一档台账', c: outfalls.length },
            { k: 'patrols', n: '晴天巡测与快检', c: patrols.length },
            { k: 'blocks', n: '溯源封堵工单', c: blocks.length },
            { k: 'clears', n: '复测达标销号', c: clears.length },
          ]}
        />
        <Table columns={columns} rows={activeRows} loading={activeState.loading} empty="暂无入河排污口晴天巡测与封堵销号记录" />
      </Card>

      {modal && (
        <Modal
          title={modalTitle}
          onClose={() => setModal('')}
          footer={
            <>
              <Btn sm kind="soft" onClick={() => setModal('')}>取消</Btn>
              <Btn sm kind="pri" loading={busy} onClick={handleSubmit}>提交</Btn>
            </>
          }
        >
          <Field label="归属厂站" req>
            <PlantSelect
              all="请选择归属厂站"
              plants={plants}
              value={form.plantId}
              onChange={v => setForm(prev => ({ ...prev, plantId: v, outfallId: '', retestPatrolId: '' }))}
            />
          </Field>

          {modal === 'outfall' && (
            <>
              <Field label="排口编码" req>
                <Input value={form.outfallNo} onChange={v => setField('outfallNo', v)} placeholder="例如 RO-OF-2026-01" />
              </Field>
              <Field label="受纳水体 / 河段名称" req>
                <Input value={form.riverName} onChange={v => setField('riverName', v)} placeholder="请输入入河河道及点位名称" />
              </Field>
              <Field label="排口类型" req>
                <Select value={form.outfallType} onChange={v => setField('outfallType', v)} options={OUTFALL_TYPES} />
              </Field>
              <Field label="COD 排放限值（mg/L）" req hint="必须大于 0（保留两位小数后仍需大于 0）">
                <Input type="number" step="0.01" value={form.maxCodMgL} onChange={v => setField('maxCodMgL', v)} />
              </Field>
              <Field label="氨氮排放限值（mg/L）" req hint="必须大于 0（保留两位小数后仍需大于 0）">
                <Input type="number" step="0.01" value={form.maxNh3nMgL} onChange={v => setField('maxNh3nMgL', v)} />
              </Field>
            </>
          )}

          {modal === 'patrol' && (
            <>
              <Field label="关联排口" req>
                <Select
                  value={form.outfallId}
                  onChange={v => setField('outfallId', v)}
                  all="请选择排口"
                  options={outfallOptions}
                />
              </Field>
              <Field label="巡测单号" req>
                <Input value={form.patrolNo} onChange={v => setField('patrolNo', v)} placeholder="例如 RO-PT-2026-01" />
              </Field>
              <Field label="现场天气" req>
                <Select value={form.weather} onChange={v => setField('weather', v)} options={WEATHER_TYPES} />
              </Field>
              <Field label="排口出流情况" hint="雨水排口晴天有流水将自动判定异常并挂「晴天异常红牌」">
                <Check checked={form.isFlowing} onChange={v => setField('isFlowing', v)}>
                  现场排口存在明显水流
                </Check>
              </Field>
              <Field label="实测 COD 浓度（mg/L）" req>
                <Input type="number" step="0.01" value={form.codMgL} onChange={v => setField('codMgL', v)} />
              </Field>
              <Field label="实测氨氮浓度（mg/L）" req>
                <Input type="number" step="0.01" value={form.nh3nMgL} onChange={v => setField('nh3nMgL', v)} />
              </Field>
              <Field label="巡测时间" hint="不得晚于当前时间，留空默认使用服务端当前时刻">
                <Input type="datetime-local" value={form.patrolledAt} onChange={v => setField('patrolledAt', v)} />
              </Field>
            </>
          )}

          {modal === 'block' && (
            <>
              <Field label="关联排口" req hint="仅处于晴天异常红牌或封堵整治中的排口可派发工单">
                <Select
                  value={form.outfallId}
                  onChange={v => setField('outfallId', v)}
                  all="请选择异常排口"
                  options={lockedOutfallOptions}
                />
              </Field>
              <Field label="封堵工单号" req>
                <Input value={form.blockNo} onChange={v => setField('blockNo', v)} placeholder="例如 RO-BK-2026-01" />
              </Field>
              <Field label="溯源责任单位" req>
                <Input value={form.sourceUnit} onChange={v => setField('sourceUnit', v)} placeholder="请输入排查锁定的混接/偷排责任单位" />
              </Field>
              <Field label="封堵整治方式" req>
                <Select value={form.blockMethod} onChange={v => setField('blockMethod', v)} options={BLOCK_METHODS} />
              </Field>
              <Field label="封堵处置费用（元）" req>
                <Input type="number" step="0.01" value={form.costYuan} onChange={v => setField('costYuan', v)} />
              </Field>
            </>
          )}

          {modal === 'clear' && (
            <>
              <Field label="关联异常排口" req hint="仅处于晴天异常红牌或封堵整治中的排口可提交销号申请">
                <Select
                  value={form.outfallId}
                  onChange={v => setForm(prev => ({ ...prev, outfallId: v, retestPatrolId: '' }))}
                  all="请选择异常排口"
                  options={lockedOutfallOptions}
                />
              </Field>
              <Field label="销号申请单号" req>
                <Input value={form.reqNo} onChange={v => setField('reqNo', v)} placeholder="例如 RO-CLR-2026-01" />
              </Field>
              <Field label="关联晴天达标复测单" hint="选填；核准时强制校验锁定后最新一条巡测必须为晴天达标复测">
                <Select
                  value={form.retestPatrolId}
                  onChange={v => setField('retestPatrolId', v)}
                  all="核准时自动匹配最新晴天达标复测"
                  options={eligibleRetestOptions}
                />
              </Field>
            </>
          )}
        </Modal>
      )}
    </div>
  )
}
