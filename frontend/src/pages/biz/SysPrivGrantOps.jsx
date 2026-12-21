import React, { useMemo, useState } from 'react'
import {
  biz, useLoad, useAct, usePlants, toast,
  PlantSelect, FilterBar, Card, Stat, Tabs, Table, Tag, Btn, Modal, Field, Input, Select, Area, fmtN, fmtT,
} from './kit'

const API = '/t84-priv-grant'

const SYS_DOMAINS = ['SCADA集控', '生产数据库', '财务司库', '政务数据中台']
const SEVERITIES = ['一般违纪', '高危越权']

const STATUS_TONE = {
  正常开放: 'green',
  安全熔断冻结: 'red',
  待审批: 'orange',
  生效中: 'green',
  已回收: 'gray',
  已驳回: 'gray',
  违规吊销: 'red',
  一般违纪: 'orange',
  高危越权: 'red',
  待处置: 'red',
  已核销闭环: 'green',
  已核准解封: 'green',
}

function renderTag(v) {
  return <Tag c={STATUS_TONE[v] || 'gray'} dot>{v || '--'}</Tag>
}

function parseRequiredNum(raw, label) {
  const text = String(raw ?? '').trim()
  if (text === '') throw new Error(`请填写${label}`)
  const value = Number(text)
  if (!Number.isFinite(value)) throw new Error(`${label}不是有效数值`)
  return value
}

function parseOptionalISO(raw, label) {
  const text = String(raw ?? '').trim()
  if (text === '') return undefined
  const d = new Date(text)
  if (Number.isNaN(d.getTime())) throw new Error(`${label}格式无效`)
  return d.toISOString()
}

export default function SysPrivGrantOps() {
  const plants = usePlants()
  const [plantId, setPlantId] = useState('')
  const [tab, setTab] = useState('roles')
  const [modal, setModal] = useState('')
  const [run, busy] = useAct()

  const rolesSt = useLoad(() => biz.get(`${API}/roles`, { plantId }), [plantId])
  const grantsSt = useLoad(() => biz.get(`${API}/grants`, { plantId }), [plantId])
  const alertsSt = useLoad(() => biz.get(`${API}/alerts`, { plantId }), [plantId])
  const unfreezesSt = useLoad(() => biz.get(`${API}/unfreezes`, { plantId }), [plantId])

  const roles = rolesSt.data?.list || []
  const grants = grantsSt.data?.list || []
  const alerts = alertsSt.data?.list || []
  const unfreezes = unfreezesSt.data?.list || []

  const reloadAll = () => {
    rolesSt.reload()
    grantsSt.reload()
    alertsSt.reload()
    unfreezesSt.reload()
  }

  const plantNameMap = useMemo(() => {
    const m = {}
    plants.forEach(p => { m[p.id] = p.shortName || p.name || `厂站#${p.id}` })
    return m
  }, [plants])

  const roleMap = useMemo(() => {
    const m = {}
    roles.forEach(r => { m[r.id] = r })
    return m
  }, [roles])

  const grantMap = useMemo(() => {
    const m = {}
    grants.forEach(g => { m[g.id] = g })
    return m
  }, [grants])

  const initForm = useMemo(() => ({
    plantId: '',
    roleCode: '',
    roleName: '',
    sysDomain: SYS_DOMAINS[0],
    maxHours: '8',
    maxConcurrent: '3',
    roleId: '',
    grantNo: '',
    granteeName: '',
    granteeUid: '',
    durationHours: '4',
    reason: '',
    grantId: '',
    alertNo: '',
    severity: SEVERITIES[1],
    cmdSummary: '',
    detectedAt: '',
    reqNo: '',
    auditReportNo: '',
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

  const scopedRoles = useMemo(
    () => roles.filter(r => !form.plantId || Number(r.plantId) === Number(form.plantId)),
    [roles, form.plantId],
  )

  const openRoleOptions = useMemo(
    () => scopedRoles
      .filter(r => r.status === '正常开放')
      .map(r => ({
        v: String(r.id),
        n: `${r.roleCode} · ${r.roleName || r.sysDomain}（余 ${Math.max(0, (r.maxConcurrent || 0) - (r.activeCount || 0))}/${r.maxConcurrent} 席 · 上限 ${r.maxHours}h）`,
      })),
    [scopedRoles],
  )

  const allRoleOptions = useMemo(
    () => scopedRoles.map(r => ({
      v: String(r.id),
      n: `${r.roleCode} · ${r.roleName || r.sysDomain}（${r.status} · 占用 ${r.activeCount}/${r.maxConcurrent}）`,
    })),
    [scopedRoles],
  )

  const frozenRoleOptions = useMemo(
    () => scopedRoles
      .filter(r => r.status === '安全熔断冻结')
      .map(r => ({
        v: String(r.id),
        n: `${r.roleCode} · ${r.roleName || r.sysDomain}（最近熔断人：${r.lastLocker || '--'}）`,
      })),
    [scopedRoles],
  )

  const scopedGrantOptions = useMemo(
    () => grants
      .filter(g => (!form.plantId || Number(g.plantId) === Number(form.plantId))
        && (!form.roleId || Number(g.roleId) === Number(form.roleId)))
      .map(g => ({
        v: String(g.id),
        n: `${g.grantNo} · ${g.granteeName}（${g.status}）`,
      })),
    [grants, form.plantId, form.roleId],
  )

  const stats = useMemo(() => {
    const openRoles = roles.filter(r => r.status === '正常开放').length
    const frozenRoles = roles.filter(r => r.status === '安全熔断冻结').length
    const totalQuota = roles.reduce((acc, r) => acc + (Number(r.maxConcurrent) || 0), 0)
    const activeSeats = roles.reduce((acc, r) => acc + (Number(r.activeCount) || 0), 0)
    const pendingGrants = grants.filter(g => g.status === '待审批').length
    const violatedGrants = grants.filter(g => g.status === '违规吊销').length
    const openAlerts = alerts.filter(a => a.status === '待处置').length
    const criticalAlerts = alerts.filter(a => a.severity === '高危越权').length
    const pendingUnfreezes = unfreezes.filter(u => u.status === '待审批').length
    const approvedUnfreezes = unfreezes.filter(u => u.status === '已核准解封').length
    return {
      roleCount: roles.length,
      openRoles,
      frozenRoles,
      totalQuota,
      activeSeats,
      pendingGrants,
      violatedGrants,
      openAlerts,
      criticalAlerts,
      pendingUnfreezes,
      approvedUnfreezes,
    }
  }, [roles, grants, alerts, unfreezes])

  const handleSubmit = async () => {
    let pid = 0
    try {
      pid = parseRequiredNum(form.plantId, '归属厂站')
      if (!Number.isInteger(pid) || pid <= 0) {
        throw new Error('请选择有效的归属厂站')
      }
    } catch (err) {
      toast.err(err.message)
      return
    }

    let payload = null
    let endpoint = ''
    let okMsg = ''
    try {
      if (modal === 'role') {
        const maxHours = parseRequiredNum(form.maxHours, '单次最大提权时长')
        const maxConcurrent = parseRequiredNum(form.maxConcurrent, '最大并发席位数')
        if (!Number.isInteger(maxHours) || maxHours < 1 || maxHours > 24) {
          throw new Error('单次最大提权时长必须为 1 至 24 的整数')
        }
        if (!Number.isInteger(maxConcurrent) || maxConcurrent < 1) {
          throw new Error('最大并发席位数必须为大于等于 1 的整数')
        }
        endpoint = `${API}/roles`
        okMsg = '特权岗位并发席位池已建档'
        payload = {
          plantId: pid,
          roleCode: form.roleCode,
          roleName: form.roleName,
          sysDomain: form.sysDomain,
          maxHours,
          maxConcurrent,
        }
      } else if (modal === 'grant') {
        const roleId = parseRequiredNum(form.roleId, '特权岗位')
        const granteeUid = parseRequiredNum(form.granteeUid, '被授权人用户编号')
        const durationHours = parseRequiredNum(form.durationHours, '申请提权时长')
        if (!Number.isInteger(granteeUid) || granteeUid <= 0) {
          throw new Error('被授权人用户编号必须为大于 0 的整数')
        }
        if (!Number.isInteger(durationHours) || durationHours < 1 || durationHours > 24) {
          throw new Error('申请提权时长必须为 1 至 24 的整数')
        }
        endpoint = `${API}/grants`
        okMsg = '限时特权提权申请已提交，等待三方异人双签核准'
        payload = {
          plantId: pid,
          roleId,
          grantNo: form.grantNo,
          granteeName: form.granteeName,
          granteeUid,
          durationHours,
          reason: form.reason,
        }
      } else if (modal === 'alert') {
        const roleId = parseRequiredNum(form.roleId, '涉事特权岗位')
        const grantId = String(form.grantId ?? '').trim() === '' ? 0 : parseRequiredNum(form.grantId, '关联提权单')
        const detectedAt = parseOptionalISO(form.detectedAt, '告警发现时间')
        endpoint = `${API}/alerts`
        okMsg = form.severity === '高危越权'
          ? '高危越权告警已落库，岗位已原子熔断并吊销生效会话'
          : '特权会话审计告警已登记'
        payload = {
          plantId: pid,
          roleId,
          grantId,
          alertNo: form.alertNo,
          severity: form.severity,
          cmdSummary: form.cmdSummary,
          ...(detectedAt ? { detectedAt } : {}),
        }
      } else if (modal === 'unfreeze') {
        const roleId = parseRequiredNum(form.roleId, '申请解封特权岗位')
        endpoint = `${API}/unfreezes`
        okMsg = '特权岗位熔断解封双签申请单已提交'
        payload = {
          plantId: pid,
          roleId,
          reqNo: form.reqNo,
          auditReportNo: form.auditReportNo,
        }
      }
    } catch (err) {
      toast.err(err.message)
      return
    }

    const ok = await run(() => biz.post(endpoint, payload), okMsg)
    if (ok) {
      setModal('')
      reloadAll()
    }
  }

  const handleGrantAction = async (row, action, msg) => {
    const ok = await run(() => biz.put(`${API}/grants/${row.id}/${action}`, {}), msg)
    if (ok) reloadAll()
  }

  const handleCloseAlert = async row => {
    const ok = await run(() => biz.put(`${API}/alerts/${row.id}/close`, {}), '审计告警已异人核销闭环')
    if (ok) reloadAll()
  }

  const handleUnfreezeAction = async (row, action, msg) => {
    const ok = await run(() => biz.put(`${API}/unfreezes/${row.id}/${action}`, {}), msg)
    if (ok) reloadAll()
  }

  const columns = useMemo(() => {
    if (tab === 'roles') {
      return [
        { k: 'roleCode', t: '特权岗位编码' },
        { k: 'roleName', t: '特权岗位名称' },
        { k: 'plantId', t: '所属厂站', r: r => plantNameMap[r.plantId] || `厂站#${r.plantId}` },
        { k: 'sysDomain', t: '归属系统域', r: r => <Tag c="blue">{r.sysDomain}</Tag> },
        { k: 'maxHours', t: '单次上限(h)', num: true, r: r => fmtN(r.maxHours, 0) },
        { k: 'activeCount', t: '并发占用/配额', num: true, r: r => `${fmtN(r.activeCount, 0)} / ${fmtN(r.maxConcurrent, 0)}` },
        { k: 'status', t: '岗位状态', r: r => renderTag(r.status) },
        { k: 'lastLocker', t: '最近熔断触发人', r: r => r.lastLocker || '--' },
        { k: 'lastLockAt', t: '最近熔断时间', r: r => fmtT(r.lastLockAt) },
        { k: 'creator', t: '建档人', r: r => r.creator || '--' },
      ]
    }
    if (tab === 'grants') {
      return [
        { k: 'grantNo', t: '提权单号' },
        { k: 'roleId', t: '特权岗位', r: r => roleMap[r.roleId]?.roleName || roleMap[r.roleId]?.roleCode || `岗位#${r.roleId}` },
        { k: 'plantId', t: '所属厂站', r: r => plantNameMap[r.plantId] || `厂站#${r.plantId}` },
        { k: 'granteeName', t: '被授权人', r: r => `${r.granteeName || '--'} (UID:${r.granteeUid})` },
        { k: 'durationHours', t: '时长(h)', num: true, r: r => fmtN(r.durationHours, 0) },
        { k: 'reason', t: '提权事由' },
        { k: 'creator', t: '申请人' },
        { k: 'approver', t: '审批人', r: r => r.approver || '--' },
        { k: 'expireAt', t: '到期时间', r: r => fmtT(r.expireAt) },
        { k: 'revoker', t: '回收/吊销人', r: r => r.revoker || '--' },
        { k: 'revokedAt', t: '回收/吊销时间', r: r => fmtT(r.revokedAt) },
        { k: 'status', t: '状态', r: r => renderTag(r.status) },
        {
          k: 'op',
          t: '操作',
          r: r => (
            <div style={{ display: 'flex', gap: 6 }}>
              {r.status === '待审批' && (
                <>
                  <Btn sm kind="ok" loading={busy} onClick={() => handleGrantAction(r, 'approve', '限时特权席位已三方异人双签发放')}>核准发放</Btn>
                  <Btn sm kind="soft" loading={busy} onClick={() => handleGrantAction(r, 'reject', '特权提权申请已驳回')}>驳回</Btn>
                </>
              )}
              {r.status === '生效中' && (
                <Btn sm kind="danger" loading={busy} onClick={() => handleGrantAction(r, 'revoke', '特权席位已回收并归还并发配额')}>回收席位</Btn>
              )}
            </div>
          ),
        },
      ]
    }
    if (tab === 'alerts') {
      return [
        { k: 'alertNo', t: '告警单号' },
        { k: 'roleId', t: '涉事特权岗位', r: r => roleMap[r.roleId]?.roleName || roleMap[r.roleId]?.roleCode || `岗位#${r.roleId}` },
        { k: 'grantId', t: '关联提权单', r: r => (r.grantId ? (grantMap[r.grantId]?.grantNo || `单据#${r.grantId}`) : '--') },
        { k: 'plantId', t: '所属厂站', r: r => plantNameMap[r.plantId] || `厂站#${r.plantId}` },
        { k: 'severity', t: '告警级别', r: r => renderTag(r.severity) },
        { k: 'cmdSummary', t: '高危指令/越权摘要' },
        { k: 'detectedAt', t: '发现时间', r: r => fmtT(r.detectedAt) },
        { k: 'reporter', t: '上报人' },
        { k: 'closer', t: '核销闭环人', r: r => r.closer || '--' },
        { k: 'closedAt', t: '核销时间', r: r => fmtT(r.closedAt) },
        { k: 'status', t: '处置状态', r: r => renderTag(r.status) },
        {
          k: 'op',
          t: '操作',
          r: r => (r.status === '待处置' ? (
            <Btn sm kind="pri" loading={busy} onClick={() => handleCloseAlert(r)}>异人核销闭环</Btn>
          ) : null),
        },
      ]
    }
    return [
      { k: 'reqNo', t: '解封单号' },
      { k: 'roleId', t: '申请解封岗位', r: r => roleMap[r.roleId]?.roleName || roleMap[r.roleId]?.roleCode || `岗位#${r.roleId}` },
      { k: 'plantId', t: '所属厂站', r: r => plantNameMap[r.plantId] || `厂站#${r.plantId}` },
      { k: 'auditReportNo', t: '整改审计报告号' },
      { k: 'creator', t: '解封申请人' },
      { k: 'approver', t: '双签审批人', r: r => r.approver || '--' },
      { k: 'approvedAt', t: '审批时间', r: r => fmtT(r.approvedAt) },
      { k: 'status', t: '审批状态', r: r => renderTag(r.status) },
      {
        k: 'op',
        t: '操作',
        r: r => (r.status === '待审批' ? (
          <div style={{ display: 'flex', gap: 6 }}>
            <Btn sm kind="ok" loading={busy} onClick={() => handleUnfreezeAction(r, 'approve', '特权岗位已通过三方双签解封并恢复开放')}>核准解封</Btn>
            <Btn sm kind="danger" loading={busy} onClick={() => handleUnfreezeAction(r, 'reject', '解封申请已驳回，岗位保持熔断冻结')}>驳回解封</Btn>
          </div>
        ) : null),
      },
    ]
  }, [tab, plantNameMap, roleMap, grantMap, busy])

  const activeState = tab === 'roles' ? rolesSt : tab === 'grants' ? grantsSt : tab === 'alerts' ? alertsSt : unfreezesSt
  const activeRows = tab === 'roles' ? roles : tab === 'grants' ? grants : tab === 'alerts' ? alerts : unfreezes

  const modalTitle = modal === 'role'
    ? '新建特权岗位并发席位池'
    : modal === 'grant'
      ? '发起限时特权提权申请'
      : modal === 'alert'
        ? '上报特权会话越权审计告警'
        : '提交特权岗位熔断解封双签申请'

  return (
    <div className="biz-page">
      <div className="biz-page-hd">
        <div>
          <h2 className="biz-page-t">核心系统特权账号限时提权与越权熔断管控</h2>
          <p className="biz-muted">SCADA总控、生产数据库、财务司库及政务中台特权席位并发原子发放、高危越权即时熔断吊销与三方双签解封闭环</p>
        </div>
        <div style={{ display: 'flex', gap: 8 }}>
          {tab === 'roles' && <Btn sm kind="pri" onClick={() => openModal('role')}>+ 新建特权岗位</Btn>}
          {tab === 'grants' && <Btn sm kind="pri" onClick={() => openModal('grant')}>+ 申请限时提权</Btn>}
          {tab === 'alerts' && <Btn sm kind="danger" onClick={() => openModal('alert')}>+ 上报越权告警</Btn>}
          {tab === 'unfreezes' && <Btn sm kind="pri" onClick={() => openModal('unfreeze')}>+ 申请岗位解封</Btn>}
        </div>
      </div>

      <FilterBar right={<Btn sm kind="soft" icon="refresh" onClick={reloadAll}>刷新数据</Btn>}>
        <PlantSelect plants={plants} value={plantId} onChange={setPlantId} />
      </FilterBar>

      <div className="biz-stats">
        <Stat k="受控特权岗位" v={stats.roleCount} unit="个" tone="blue" sub={`正常开放 ${stats.openRoles} / 安全熔断冻结 ${stats.frozenRoles}`} />
        <Stat k="在用并发特权席位" v={`${stats.activeSeats}/${stats.totalQuota}`} unit="席" tone="aqua" sub={`待审批 ${stats.pendingGrants} / 违规吊销 ${stats.violatedGrants}`} />
        <Stat k="待处置审计告警" v={stats.openAlerts} unit="起" tone="red" sub={`累计高危越权 ${stats.criticalAlerts} 起`} />
        <Stat k="待双签解封申请" v={stats.pendingUnfreezes} unit="单" tone="purple" sub={`已核准解封 ${stats.approvedUnfreezes} 单`} />
      </div>

      <Card title="特权账号席位发放与安全熔断台账">
        {activeState.error && <div className="biz-alert biz-err">{activeState.error}</div>}
        <Tabs
          value={tab}
          onChange={setTab}
          items={[
            { k: 'roles', n: '特权岗位席位池', c: roles.length },
            { k: 'grants', n: '限时提权台账', c: grants.length },
            { k: 'alerts', n: '越权审计告警', c: alerts.length },
            { k: 'unfreezes', n: '熔断解封双签', c: unfreezes.length },
          ]}
        />
        <Table columns={columns} rows={activeRows} loading={activeState.loading} empty="暂无特权账号管控台账记录" />
      </Card>

      {modal && (
        <Modal
          title={modalTitle}
          onClose={() => setModal('')}
          footer={
            <>
              <Btn sm kind="soft" onClick={() => setModal('')}>取消</Btn>
              <Btn sm kind={modal === 'alert' ? 'danger' : 'pri'} loading={busy} onClick={handleSubmit}>提交</Btn>
            </>
          }
        >
          <Field label="归属厂站" req>
            <PlantSelect
              all="请选择归属厂站"
              plants={plants}
              value={form.plantId}
              onChange={v => setForm(prev => ({ ...prev, plantId: v, roleId: '', grantId: '' }))}
            />
          </Field>

          {modal === 'role' && (
            <>
              <Field label="特权岗位编码" req hint="全局唯一，如 PG-SCADA-01">
                <Input value={form.roleCode} onChange={v => setField('roleCode', v)} placeholder="请输入特权岗位唯一编码" />
              </Field>
              <Field label="特权岗位名称" req>
                <Input value={form.roleName} onChange={v => setField('roleName', v)} placeholder="例如 SCADA总控核心联锁特权席位" />
              </Field>
              <Field label="归属系统域" req>
                <Select value={form.sysDomain} onChange={v => setField('sysDomain', v)} options={SYS_DOMAINS} />
              </Field>
              <Field label="单次最大提权时长（小时）" req hint="强制范围 1 至 24 小时">
                <Input type="number" min="1" max="24" value={form.maxHours} onChange={v => setField('maxHours', v)} />
              </Field>
              <Field label="最大并发席位数" req hint="强制大于等于 1，审批发放时原子校验绝不超发">
                <Input type="number" min="1" value={form.maxConcurrent} onChange={v => setField('maxConcurrent', v)} />
              </Field>
            </>
          )}

          {modal === 'grant' && (
            <>
              <Field label="目标特权岗位" req hint="仅正常开放岗位允许发起限时提权申请">
                <Select
                  value={form.roleId}
                  onChange={v => setField('roleId', v)}
                  all="请选择正常开放的特权岗位"
                  options={openRoleOptions}
                />
              </Field>
              <Field label="提权申请单号" req>
                <Input value={form.grantNo} onChange={v => setField('grantNo', v)} placeholder="例如 PG-GRT-2026-01" />
              </Field>
              <Field label="被授权人姓名" req hint="核准审批人必须既不同于申请人，也不同于被授权人">
                <Input value={form.granteeName} onChange={v => setField('granteeName', v)} placeholder="请输入实际被授权运维人员姓名" />
              </Field>
              <Field label="被授权人用户编号（UID）" req hint="必须为大于 0 的平台用户编号">
                <Input type="number" min="1" value={form.granteeUid} onChange={v => setField('granteeUid', v)} placeholder="例如 1002" />
              </Field>
              <Field label="申请提权时长（小时）" req hint="不得超过目标岗位核定的单次最大提权时长">
                <Input type="number" min="1" max="24" value={form.durationHours} onChange={v => setField('durationHours', v)} />
              </Field>
              <Field label="提权申请事由" req>
                <Area value={form.reason} onChange={v => setField('reason', v)} rows={3} placeholder="请写明变更单号、操作范围及回退预案" />
              </Field>
            </>
          )}

          {modal === 'alert' && (
            <>
              <Field label="涉事特权岗位" req>
                <Select
                  value={form.roleId}
                  onChange={v => setForm(prev => ({ ...prev, roleId: v, grantId: '' }))}
                  all="请选择涉事特权岗位"
                  options={allRoleOptions}
                />
              </Field>
              <Field label="关联提权单（选填）" hint="若关联生效中提权单且告警为高危越权，提交时将同事务原子吊销并扣减席位">
                <Select
                  value={form.grantId}
                  onChange={v => setField('grantId', v)}
                  all="不指定具体提权单"
                  options={scopedGrantOptions}
                />
              </Field>
              <Field label="审计告警单号" req>
                <Input value={form.alertNo} onChange={v => setField('alertNo', v)} placeholder="例如 PG-ALT-2026-01" />
              </Field>
              <Field label="告警严重等级" req hint="高危越权将触发岗位原子安全熔断冻结并推进锁基线">
                <Select value={form.severity} onChange={v => setField('severity', v)} options={SEVERITIES} />
              </Field>
              <Field label="告警发现时间" hint="留空默认当前时间，不得晚于当前时间 1 分钟以上">
                <Input type="datetime-local" value={form.detectedAt} onChange={v => setField('detectedAt', v)} />
              </Field>
              <Field label="高危命令/越权操作摘要" req>
                <Area value={form.cmdSummary} onChange={v => setField('cmdSummary', v)} rows={3} placeholder="请填写堡垒机截获的高危命令、越权 SQL 或违规导出行为" />
              </Field>
            </>
          )}

          {modal === 'unfreeze' && (
            <>
              <Field label="申请解封特权岗位" req hint="仅安全熔断冻结岗位可提交，且同岗位禁止存在多个待审批解封单">
                <Select
                  value={form.roleId}
                  onChange={v => setField('roleId', v)}
                  all="请选择处于安全熔断冻结的岗位"
                  options={frozenRoleOptions}
                />
              </Field>
              <Field label="解封审批单号" req>
                <Input value={form.reqNo} onChange={v => setField('reqNo', v)} placeholder="例如 PG-UNF-2026-01" />
              </Field>
              <Field label="安全审计整改报告编号" req hint="核准解封时须确保该岗位所有告警已核销闭环，且审批人不同于申请人与熔断触发人">
                <Input value={form.auditReportNo} onChange={v => setField('auditReportNo', v)} placeholder="例如 AUD-RPT-2026-01" />
              </Field>
            </>
          )}
        </Modal>
      )}
    </div>
  )
}
