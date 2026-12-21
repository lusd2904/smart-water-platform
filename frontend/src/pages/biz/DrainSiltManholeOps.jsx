import React, { useEffect, useMemo, useState } from 'react'
import {
  biz, useLoad, useAct, usePlants, toast,
  PlantSelect, FilterBar, Card, Stat, Tabs, Table, Tag, Btn, Modal, Field, Input, Select, Check, Area, fmtN, fmtT,
} from './kit'

const API = '/t82-drain-silt'

const STATUS_LABEL = {
  正常通水: '正常通水',
  淤积红牌: '淤积红牌',
  防坠缺失红牌: '防坠缺失红牌',
  待过磅核销: '待过磅核销',
  偏差拦截: '偏差拦截',
  已核销: '已核销',
  待双签销号: '待双签销号',
  已销号恢复: '已销号恢复',
}

const STATUS_TONE = {
  正常通水: 'green',
  淤积红牌: 'orange',
  防坠缺失红牌: 'red',
  待过磅核销: 'orange',
  偏差拦截: 'red',
  已核销: 'green',
  待双签销号: 'orange',
  已销号恢复: 'green',
}

function renderStatus(v) {
  return <Tag c={STATUS_TONE[v] || 'gray'}>{STATUS_LABEL[v] || v || '未知状态'}</Tag>
}

const parseRequiredNum = (raw, label) => {
  const s = String(raw ?? '').trim()
  if (!s) {
    toast.err(`请填写${label}`)
    return null
  }
  const n = Number(s)
  if (!Number.isFinite(n)) {
    toast.err(`${label}必须为有效数字`)
    return null
  }
  return n
}

export default function DrainSiltManholeOps() {
  const plants = usePlants()
  const [plantId, setPlantId] = useState('')
  const [tab, setTab] = useState('manholes')
  const [modal, setModal] = useState('')
  const [verifyTarget, setVerifyTarget] = useState(null)
  const [receiveTon, setReceiveTon] = useState('')
  const [run, busy] = useAct()

  const manholesSt = useLoad(() => biz.get(`${API}/manholes`, { plantId }), [plantId])
  const inspectsSt = useLoad(() => biz.get(`${API}/inspects`, { plantId }), [plantId])
  const manifestsSt = useLoad(() => biz.get(`${API}/manifests`, { plantId }), [plantId])
  const closesSt = useLoad(() => biz.get(`${API}/closes`, { plantId }), [plantId])

  const manholes = manholesSt.data?.list || []
  const inspects = inspectsSt.data?.list || []
  const manifests = manifestsSt.data?.list || []
  const closes = closesSt.data?.list || []

  const reloadAll = () => {
    manholesSt.reload()
    inspectsSt.reload()
    manifestsSt.reload()
    closesSt.reload()
  }

  const plantNameMap = useMemo(() => {
    const m = {}
    plants.forEach(p => { m[p.id] = p.shortName || p.name || `厂站#${p.id}` })
    return m
  }, [plants])

  const manholeMap = useMemo(() => {
    const m = {}
    manholes.forEach(w => { m[w.id] = w })
    return m
  }, [manholes])

  const initForm = useMemo(() => ({
    plantId: '',
    wellCode: '',
    roadName: '',
    pipeDiameterMm: '800',
    maxSiltPct: '20',
    hasSafetyNet: true,
    manholeId: '',
    inspectNo: '',
    siltPct: '',
    netIntact: true,
    manifestNo: '',
    dredgeTon: '',
    siteName: '',
    closeNo: '',
    netInstalled: true,
    closeNote: '',
  }), [])

  const [form, setForm] = useState(initForm)
  const setField = (k, v) => setForm(prev => ({ ...prev, [k]: v }))

  const openModal = kind => {
    const defPlant = String(plantId || plants[0]?.id || '')
    setForm({
      ...initForm,
      plantId: defPlant,
    })
    setModal(kind)
  }

  useEffect(() => {
    if (!modal || !plants.length || form.plantId) return
    const defPlant = String(plantId || plants[0]?.id || '')
    if (defPlant) setForm(prev => (prev.plantId ? prev : { ...prev, plantId: defPlant }))
  }, [modal, plants, plantId, form.plantId])

  const openVerifyModal = row => {
    setVerifyTarget(row)
    setReceiveTon(row?.dredgeTon != null ? String(row.dredgeTon) : '')
  }

  const scopedManholes = useMemo(
    () => manholes.filter(w => !form.plantId || Number(w.plantId) === Number(form.plantId)),
    [manholes, form.plantId],
  )

  const redCardManholes = useMemo(
    () => scopedManholes.filter(w => w.status === '淤积红牌' || w.status === '防坠缺失红牌'),
    [scopedManholes],
  )

  const manholeOptions = useMemo(
    () => scopedManholes.map(w => ({
      v: String(w.id),
      n: `${w.wellCode} · ${w.roadName}（${STATUS_LABEL[w.status] || w.status} / 上限 ${fmtN(w.maxSiltPct)}%）`,
    })),
    [scopedManholes],
  )

  const redCardOptions = useMemo(
    () => redCardManholes.map(w => ({
      v: String(w.id),
      n: `${w.wellCode} · ${w.roadName}（${STATUS_LABEL[w.status] || w.status}）`,
    })),
    [redCardManholes],
  )

  const stats = useMemo(() => {
    const normalCount = manholes.filter(w => w.status === '正常通水').length
    const siltRedCount = manholes.filter(w => w.status === '淤积红牌').length
    const netRedCount = manholes.filter(w => w.status === '防坠缺失红牌').length
    const redCardCount = siltRedCount + netRedCount
    const pendingManifestCount = manifests.filter(m => m.status === '待过磅核销').length
    const blockedManifestCount = manifests.filter(m => m.status === '偏差拦截').length
    const pendingCloseCount = closes.filter(c => c.status === '待双签销号').length
    const approvedCloseCount = closes.filter(c => c.status === '已销号恢复').length
    return {
      wellCount: manholes.length,
      normalCount,
      siltRedCount,
      netRedCount,
      redCardCount,
      pendingManifestCount,
      blockedManifestCount,
      pendingCloseCount,
      approvedCloseCount,
    }
  }, [manholes, manifests, closes])

  const handleSubmit = async () => {
    const pid = Number(form.plantId)
    if (!pid) {
      toast.err('请先选择归属厂站')
      return
    }
    let ok = false
    if (modal === 'manhole') {
      const pipeDiameterMm = parseRequiredNum(form.pipeDiameterMm, '接入管径')
      if (pipeDiameterMm === null) return
      const payload = {
        plantId: pid,
        wellCode: form.wellCode,
        roadName: form.roadName,
        pipeDiameterMm,
        hasSafetyNet: !!form.hasSafetyNet,
      }
      if (String(form.maxSiltPct).trim() !== '') {
        const maxSiltPct = parseRequiredNum(form.maxSiltPct, '淤积率红牌上限')
        if (maxSiltPct === null) return
        payload.maxSiltPct = maxSiltPct
      }
      ok = await run(() => biz.post(`${API}/manholes`, payload), '排水检查井台账已登记')
    } else if (modal === 'inspect') {
      if (!Number(form.manholeId)) {
        toast.err('请先选择关联检查井')
        return
      }
      const siltPct = parseRequiredNum(form.siltPct, '实测淤积率')
      if (siltPct === null) return
      ok = await run(() => biz.post(`${API}/inspects`, {
        plantId: pid,
        manholeId: Number(form.manholeId),
        inspectNo: form.inspectNo,
        siltPct,
        netIntact: !!form.netIntact,
      }), '检查井淤积与防坠网排查已提交')
    } else if (modal === 'manifest') {
      if (!Number(form.manholeId)) {
        toast.err('请先选择关联检查井')
        return
      }
      const dredgeTon = parseRequiredNum(form.dredgeTon, '清淤出车重量')
      if (dredgeTon === null) return
      ok = await run(() => biz.post(`${API}/manifests`, {
        plantId: pid,
        manholeId: Number(form.manholeId),
        manifestNo: form.manifestNo,
        dredgeTon,
        siteName: form.siteName,
      }), '淤泥外运电子联单已登记')
    } else if (modal === 'close') {
      if (!Number(form.manholeId)) {
        toast.err('请先选择关联红牌检查井')
        return
      }
      ok = await run(() => biz.post(`${API}/closes`, {
        plantId: pid,
        manholeId: Number(form.manholeId),
        closeNo: form.closeNo,
        netInstalled: !!form.netInstalled,
        closeNote: form.closeNote,
      }), '双签验收销号申请已提交')
    }
    if (ok) {
      setModal('')
      reloadAll()
    }
  }

  const handleConfirmVerify = async () => {
    if (!verifyTarget) return
    const recvTon = parseRequiredNum(receiveTon, '消纳场过磅接收重量')
    if (recvTon === null) return
    const ok = await run(
      () => biz.put(`${API}/manifests/${verifyTarget.id}/verify`, { receiveTon: recvTon }),
      '淤泥外运联单过磅核销已通过',
    )
    if (ok) {
      setVerifyTarget(null)
      setReceiveTon('')
      reloadAll()
    }
    return ok
  }

  const handleApproveClose = async row => {
    const ok = await run(
      () => biz.put(`${API}/closes/${row.id}/approve`, {}),
      '双签验收销号已完成，检查井已恢复正常通水',
    )
    if (ok) reloadAll()
  }

  const columns = useMemo(() => {
    if (tab === 'manholes') {
      return [
        { k: 'wellCode', t: '检查井编码' },
        { k: 'roadName', t: '所在道路 / 位置' },
        { k: 'plantId', t: '所属厂站', r: r => plantNameMap[r.plantId] || `厂站#${r.plantId}` },
        { k: 'pipeDiameterMm', t: '接入管径（mm）', num: true, r: r => fmtN(r.pipeDiameterMm, 0) },
        { k: 'maxSiltPct', t: '淤积上限（%）', num: true, r: r => fmtN(r.maxSiltPct) },
        {
          k: 'hasSafetyNet',
          t: '防坠网状态',
          r: r => <Tag c={r.hasSafetyNet ? 'green' : 'red'}>{r.hasSafetyNet ? '已安装' : '缺失'}</Tag>,
        },
        { k: 'lastAlertAt', t: '最近红牌时间', r: r => fmtT(r.lastAlertAt) },
        { k: 'status', t: '管控状态', r: r => renderStatus(r.status) },
      ]
    }
    if (tab === 'inspects') {
      return [
        { k: 'inspectNo', t: '排查单号' },
        { k: 'manholeId', t: '关联检查井', r: r => manholeMap[r.manholeId]?.wellCode || `检查井#${r.manholeId}` },
        { k: 'plantId', t: '所属厂站', r: r => plantNameMap[r.plantId] || `厂站#${r.plantId}` },
        { k: 'siltPct', t: '实测淤积率（%）', num: true, r: r => fmtN(r.siltPct) },
        {
          k: 'netIntact',
          t: '防坠网核查',
          r: r => <Tag c={r.netIntact ? 'green' : 'red'}>{r.netIntact ? '完好' : '破损/缺失'}</Tag>,
        },
        {
          k: 'passed',
          t: '排查结论',
          r: r => <Tag c={r.passed ? 'green' : 'red'}>{r.passed ? '合格' : '触发红牌'}</Tag>,
        },
        { k: 'inspectedAt', t: '排查时间', r: r => fmtT(r.inspectedAt) },
        { k: 'inspector', t: '排查人' },
      ]
    }
    if (tab === 'manifests') {
      return [
        { k: 'manifestNo', t: '电子联单号' },
        { k: 'manholeId', t: '关联检查井', r: r => manholeMap[r.manholeId]?.wellCode || `检查井#${r.manholeId}` },
        { k: 'plantId', t: '所属厂站', r: r => plantNameMap[r.plantId] || `厂站#${r.plantId}` },
        { k: 'siteName', t: '消纳处置场' },
        { k: 'dredgeTon', t: '出车清淤量（t）', num: true, r: r => fmtN(r.dredgeTon) },
        { k: 'receiveTon', t: '过磅接收量（t）', num: true, r: r => r.status === '待过磅核销' ? '--' : fmtN(r.receiveTon) },
        {
          k: 'deviationPct',
          t: '重量偏差（%）',
          num: true,
          r: r => r.status === '待过磅核销' ? '--' : (
            <Tag c={Number(r.deviationPct) > 5 ? 'red' : 'green'}>{fmtN(r.deviationPct)}%</Tag>
          ),
        },
        { k: 'creator', t: '出车登记人' },
        { k: 'reviewer', t: '过磅核销人', r: r => r.reviewer || '--' },
        { k: 'verifiedAt', t: '核销时间', r: r => fmtT(r.verifiedAt) },
        { k: 'status', t: '联单状态', r: r => renderStatus(r.status) },
        {
          k: 'op',
          t: '操作',
          r: r => r.status === '待过磅核销' ? (
            <Btn sm kind="ok" loading={busy} onClick={() => openVerifyModal(r)}>过磅核销</Btn>
          ) : null,
        },
      ]
    }
    return [
      { k: 'closeNo', t: '销号单号' },
      { k: 'manholeId', t: '关联检查井', r: r => manholeMap[r.manholeId]?.wellCode || `检查井#${r.manholeId}` },
      { k: 'plantId', t: '所属厂站', r: r => plantNameMap[r.plantId] || `厂站#${r.plantId}` },
      {
        k: 'netInstalled',
        t: '防坠网验收',
        r: r => <Tag c={r.netInstalled ? 'green' : 'red'}>{r.netInstalled ? '已安装到位' : '未到位'}</Tag>,
      },
      { k: 'closeNote', t: '整改与验收说明' },
      { k: 'applicant', t: '销号申请人' },
      { k: 'approver', t: '双签审批人', r: r => r.approver || '--' },
      { k: 'approvedAt', t: '销号恢复时间', r: r => fmtT(r.approvedAt) },
      { k: 'status', t: '销号状态', r: r => renderStatus(r.status) },
      {
        k: 'op',
        t: '操作',
        r: r => r.status === '待双签销号' ? (
          <Btn sm kind="pri" loading={busy} onClick={() => handleApproveClose(r)}>双签销号</Btn>
        ) : null,
      },
    ]
  }, [tab, plantNameMap, manholeMap, busy])

  const activeState = tab === 'manholes'
    ? manholesSt
    : tab === 'inspects'
      ? inspectsSt
      : tab === 'manifests'
        ? manifestsSt
        : closesSt

  const activeRows = tab === 'manholes'
    ? manholes
    : tab === 'inspects'
      ? inspects
      : tab === 'manifests'
        ? manifests
        : closes

  const modalTitle = modal === 'manhole'
    ? '登记排水管网检查井'
    : modal === 'inspect'
      ? '录入淤积与防坠网排查'
      : modal === 'manifest'
        ? '登记淤泥外运电子联单'
        : '提交双签验收销号申请'

  return (
    <div className="biz-page">
      <div className="biz-page-hd">
        <div>
          <h2 className="biz-page-t">排水检查井清淤联单与防坠网双签销号</h2>
          <p className="biz-muted">检查井淤积排查红牌管控、清淤外运电子联单过磅超 5% 偏差自动拦截、防坠网补装三方异人双签验收销号</p>
        </div>
        <div style={{ display: 'flex', gap: 8 }}>
          {tab === 'manholes' && <Btn sm kind="pri" onClick={() => openModal('manhole')}>+ 登记检查井</Btn>}
          {tab === 'inspects' && <Btn sm kind="pri" onClick={() => openModal('inspect')}>+ 录入排查</Btn>}
          {tab === 'manifests' && <Btn sm kind="pri" onClick={() => openModal('manifest')}>+ 登记联单</Btn>}
          {tab === 'closes' && <Btn sm kind="pri" onClick={() => openModal('close')}>+ 申请销号</Btn>}
        </div>
      </div>

      <FilterBar right={<Btn sm kind="soft" icon="refresh" onClick={reloadAll}>刷新数据</Btn>}>
        <PlantSelect plants={plants} value={plantId} onChange={setPlantId} />
      </FilterBar>

      <div className="biz-stats">
        <Stat
          k="检查井台账总数"
          v={stats.wellCount}
          unit="座"
          tone="blue"
          sub={`正常通水 ${stats.normalCount} / 红牌管控 ${stats.redCardCount}`}
        />
        <Stat
          k="红牌管控检查井"
          v={stats.redCardCount}
          unit="座"
          tone="red"
          sub={`淤积红牌 ${stats.siltRedCount} / 防坠缺失 ${stats.netRedCount}`}
        />
        <Stat
          k="未闭环淤泥联单"
          v={stats.pendingManifestCount + stats.blockedManifestCount}
          unit="单"
          tone="orange"
          sub={`待过磅核销 ${stats.pendingManifestCount} / 偏差拦截 ${stats.blockedManifestCount}`}
        />
        <Stat
          k="待双签验收销号"
          v={stats.pendingCloseCount}
          unit="单"
          tone="purple"
          sub={`已销号恢复 ${stats.approvedCloseCount}`}
        />
      </div>

      <Card title="检查井清淤与防坠安全闭环台账">
        {activeState.error && <div className="biz-alert biz-err">{activeState.error}</div>}
        <Tabs
          value={tab}
          onChange={setTab}
          items={[
            { k: 'manholes', n: '检查井台账', c: manholes.length },
            { k: 'inspects', n: '淤积与防坠排查', c: inspects.length },
            { k: 'manifests', n: '淤泥外运联单', c: manifests.length },
            { k: 'closes', n: '双签验收销号', c: closes.length },
          ]}
        />
        <Table columns={columns} rows={activeRows} loading={activeState.loading} empty="暂无排水检查井清淤与防坠管控记录" />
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
          <Field label="所属厂站" req>
            <PlantSelect
              all="请选择归属厂站"
              plants={plants}
              value={form.plantId}
              onChange={v => setForm(prev => ({ ...prev, plantId: v, manholeId: '' }))}
            />
          </Field>

          {modal === 'manhole' && (
            <>
              <Field label="检查井编码" req>
                <Input value={form.wellCode} onChange={v => setField('wellCode', v)} placeholder="例如 DS-WELL-01" />
              </Field>
              <Field label="所在道路 / 位置" req>
                <Input value={form.roadName} onChange={v => setField('roadName', v)} placeholder="请输入道路及交叉口点位名称" />
              </Field>
              <Field label="接入管径（mm）" req>
                <Input type="number" value={form.pipeDiameterMm} onChange={v => setField('pipeDiameterMm', v)} />
              </Field>
              <Field label="淤积率红牌上限（%）" hint="留空默认 20%，范围 (0, 100]">
                <Input type="number" value={form.maxSiltPct} onChange={v => setField('maxSiltPct', v)} />
              </Field>
              <Field label="井盖防坠网配置" hint="未安装防坠网时登记后自动置为「防坠缺失红牌」">
                <Check checked={form.hasSafetyNet} onChange={v => setField('hasSafetyNet', v)}>
                  已安装合格井盖防坠网
                </Check>
              </Field>
            </>
          )}

          {modal === 'inspect' && (
            <>
              <Field label="关联检查井" req>
                <Select
                  value={form.manholeId}
                  onChange={v => setField('manholeId', v)}
                  all="请选择检查井"
                  options={manholeOptions}
                />
              </Field>
              <Field label="排查单号" req>
                <Input value={form.inspectNo} onChange={v => setField('inspectNo', v)} placeholder="例如 DS-INS-2026-01" />
              </Field>
              <Field label="实测淤积率（%）" req hint="0~100%，超过检查井淤积上限自动挂「淤积红牌」">
                <Input type="number" value={form.siltPct} onChange={v => setField('siltPct', v)} />
              </Field>
              <Field label="防坠网现场核查" hint="防坠网破损或缺失时优先挂「防坠缺失红牌」">
                <Check checked={form.netIntact} onChange={v => setField('netIntact', v)}>
                  井盖防坠网完好无破损
                </Check>
              </Field>
            </>
          )}

          {modal === 'manifest' && (
            <>
              <Field label="关联检查井" req>
                <Select
                  value={form.manholeId}
                  onChange={v => setField('manholeId', v)}
                  all="请选择检查井"
                  options={manholeOptions}
                />
              </Field>
              <Field label="电子联单号" req>
                <Input value={form.manifestNo} onChange={v => setField('manifestNo', v)} placeholder="例如 DS-MAN-2026-01" />
              </Field>
              <Field label="清淤出车重量（吨）" req>
                <Input type="number" value={form.dredgeTon} onChange={v => setField('dredgeTon', v)} />
              </Field>
              <Field label="淤泥消纳处置场" req>
                <Input value={form.siteName} onChange={v => setField('siteName', v)} placeholder="请输入合规淤泥消纳处置场名称" />
              </Field>
            </>
          )}

          {modal === 'close' && (
            <>
              <Field label="关联红牌检查井" req hint="仅处于淤积红牌或防坠缺失红牌的检查井可提交销号申请">
                <Select
                  value={form.manholeId}
                  onChange={v => setField('manholeId', v)}
                  all="请选择红牌检查井"
                  options={redCardOptions}
                />
              </Field>
              <Field label="验收销号单号" req>
                <Input value={form.closeNo} onChange={v => setField('closeNo', v)} placeholder="例如 DS-CLS-2026-01" />
              </Field>
              <Field label="防坠网安装确认" req>
                <Check checked={form.netInstalled} onChange={v => setField('netInstalled', v)}>
                  已确认井盖防坠网安装牢固并通过现场检查
                </Check>
              </Field>
              <Field label="整改与验收说明" req>
                <Area
                  value={form.closeNote}
                  onChange={v => setField('closeNote', v)}
                  rows={3}
                  placeholder="请填写清淤冲洗、淤泥联单核销及防坠网补装情况"
                />
              </Field>
            </>
          )}
        </Modal>
      )}

      {verifyTarget && (
        <Modal
          title={`电子联单过磅核销 · ${verifyTarget.manifestNo}`}
          onClose={() => setVerifyTarget(null)}
          footer={
            <>
              <Btn sm kind="soft" onClick={() => setVerifyTarget(null)}>取消</Btn>
              <Btn sm kind="ok" loading={busy} onClick={handleConfirmVerify}>确认过磅核销</Btn>
            </>
          }
        >
          <Field label="关联检查井">
            <Input
              value={manholeMap[verifyTarget.manholeId]?.wellCode || `检查井#${verifyTarget.manholeId}`}
              onChange={() => {}}
              disabled
            />
          </Field>
          <Field label="清淤出车重量（吨）">
            <Input value={String(verifyTarget.dredgeTon)} onChange={() => {}} disabled />
          </Field>
          <Field label="出车登记人" hint="过磅核销复核人必须与出车登记人为不同人员">
            <Input value={verifyTarget.creator} onChange={() => {}} disabled />
          </Field>
          <Field label="消纳场过磅接收重量（吨）" req hint="偏差率超 5% 疑似中途偷倒渣土，将自动落库「偏差拦截」">
            <Input type="number" value={receiveTon} onChange={setReceiveTon} />
          </Field>
        </Modal>
      )}
    </div>
  )
}
