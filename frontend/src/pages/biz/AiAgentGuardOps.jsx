import React, { useEffect, useMemo, useState } from 'react'
import {
  biz, useLoad, useAct, usePlants, toast,
  PlantSelect, FilterBar, Card, Stat, Tabs, Table, Tag, Btn, Modal, Field, Input, Select, Area, fmtN, fmtT,
} from './kit'

const API = '/t82-ai-agent'

const DOMAIN_ROLES = ['供水调度助手', '污水加药顾问', '热线客服坐席', '数仓问数助手']
const RISK_LEVELS = ['只读查询', '高危控写']
const ATTACK_TYPES = ['提示词注入', '越权控泵', '敏感脱敏绕过']

const STATUS_TONE = {
  运行中: 'green',
  安全熔断: 'red',
  已下线: 'gray',
  待双签: 'orange',
  已授权: 'green',
  已吊销: 'red',
  只读查询: 'blue',
  高危控写: 'red',
  熔断待核: 'red',
  已解封: 'green',
  提示词注入: 'orange',
  越权控泵: 'red',
  敏感脱敏绕过: 'purple',
}

function renderTag(v) {
  return <Tag c={STATUS_TONE[v] || 'gray'}>{v || '--'}</Tag>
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

export default function AiAgentGuardOps() {
  const plants = usePlants()
  const [plantId, setPlantId] = useState('')
  const [tab, setTab] = useState('profiles')
  const [modal, setModal] = useState('')
  const [unfreezeTarget, setUnfreezeTarget] = useState(null)
  const [fixSummary, setFixSummary] = useState('')
  const [run, busy] = useAct()

  const profilesSt = useLoad(() => biz.get(`${API}/profiles`, { plantId }), [plantId])
  const grantsSt = useLoad(() => biz.get(`${API}/tool-grants`, { plantId }), [plantId])
  const invokesSt = useLoad(() => biz.get(`${API}/invokes`, { plantId }), [plantId])
  const incidentsSt = useLoad(() => biz.get(`${API}/incidents`, { plantId }), [plantId])

  const profiles = profilesSt.data?.list || []
  const grants = grantsSt.data?.list || []
  const invokes = invokesSt.data?.list || []
  const incidents = incidentsSt.data?.list || []

  const reloadAll = () => {
    profilesSt.reload()
    grantsSt.reload()
    invokesSt.reload()
    incidentsSt.reload()
  }

  const plantNameMap = useMemo(() => {
    const m = {}
    plants.forEach(p => { m[p.id] = p.shortName || p.name || `厂站#${p.id}` })
    return m
  }, [plants])

  const profileMap = useMemo(() => {
    const m = {}
    profiles.forEach(p => { m[p.id] = p })
    return m
  }, [profiles])

  const grantMap = useMemo(() => {
    const m = {}
    grants.forEach(g => { m[g.id] = g })
    return m
  }, [grants])

  const initForm = useMemo(() => ({
    plantId: '',
    agentCode: '',
    agentName: '',
    domainRole: DOMAIN_ROLES[0],
    dailyTokenLimit: '100000',
    agentId: '',
    grantNo: '',
    toolCode: '',
    toolName: '',
    riskLevel: RISK_LEVELS[0],
    grantId: '',
    invokeNo: '',
    tokenCost: '500',
    promptSummary: '',
    incidentNo: '',
    attackType: ATTACK_TYPES[0],
    evidence: '',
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

  const openUnfreezeModal = row => {
    setUnfreezeTarget(row)
    setFixSummary('')
  }

  const scopedAgents = useMemo(
    () => profiles.filter(p => !form.plantId || Number(p.plantId) === Number(form.plantId)),
    [profiles, form.plantId],
  )

  const agentOptions = useMemo(
    () => scopedAgents.map(p => ({
      v: String(p.id),
      n: `${p.agentCode} · ${p.agentName}（${p.status} / 余 ${fmtN(p.remainingTokens, 0)}）`,
    })),
    [scopedAgents],
  )

  const approvedGrantOptions = useMemo(
    () => grants
      .filter(g => g.status === '已授权'
        && (!form.plantId || Number(g.plantId) === Number(form.plantId))
        && (!form.agentId || Number(g.agentId) === Number(form.agentId)))
      .map(g => ({
        v: String(g.id),
        n: `${g.grantNo} · ${g.toolName}（${g.toolCode} / ${g.riskLevel}）`,
      })),
    [grants, form.plantId, form.agentId],
  )

  const stats = useMemo(() => {
    const runningCount = profiles.filter(p => p.status === '运行中').length
    const frozenCount = profiles.filter(p => p.status === '安全熔断').length
    const approvedGrants = grants.filter(g => g.status === '已授权').length
    const pendingGrants = grants.filter(g => g.status === '待双签').length
    const highRiskApproved = grants.filter(g => g.status === '已授权' && g.riskLevel === '高危控写').length
    const totalCost = invokes.reduce((acc, it) => acc + (Number(it.tokenCost) || 0), 0)
    const openIncidents = incidents.filter(it => it.status === '熔断待核').length
    const unfrozenIncidents = incidents.filter(it => it.status === '已解封').length
    return {
      agentCount: profiles.length,
      runningCount,
      frozenCount,
      approvedGrants,
      pendingGrants,
      highRiskApproved,
      invokeCount: invokes.length,
      totalCost,
      openIncidents,
      unfrozenIncidents,
    }
  }, [profiles, grants, invokes, incidents])

  const handleSubmit = async () => {
    const pid = Number(form.plantId)
    if (!pid) {
      toast.err('请先选择归属厂站')
      return
    }
    let ok = false
    if (modal === 'profile') {
      const dailyTokenLimit = parseRequiredNum(form.dailyTokenLimit, '每日令牌配额上限')
      if (dailyTokenLimit === null) return
      ok = await run(() => biz.post(`${API}/profiles`, {
        plantId: pid,
        agentCode: form.agentCode,
        agentName: form.agentName,
        domainRole: form.domainRole,
        dailyTokenLimit,
      }), '水务 AI 智能体档案已备案')
    } else if (modal === 'grant') {
      if (!Number(form.agentId)) {
        toast.err('请先选择所属智能体')
        return
      }
      ok = await run(() => biz.post(`${API}/tool-grants`, {
        plantId: pid,
        agentId: Number(form.agentId),
        grantNo: form.grantNo,
        toolCode: form.toolCode,
        toolName: form.toolName,
        riskLevel: form.riskLevel,
      }), '工具白名单双签申请已提交')
    } else if (modal === 'invoke') {
      if (!Number(form.agentId) || !Number(form.grantId)) {
        toast.err('请先选择所属智能体与已授权白名单工具')
        return
      }
      const tokenCost = parseRequiredNum(form.tokenCost, '本次消耗令牌数')
      if (tokenCost === null) return
      ok = await run(() => biz.post(`${API}/invokes`, {
        plantId: pid,
        agentId: Number(form.agentId),
        grantId: Number(form.grantId),
        invokeNo: form.invokeNo,
        tokenCost,
        promptSummary: form.promptSummary,
      }), '工具调用审计与令牌扣减已登记')
    } else if (modal === 'incident') {
      if (!Number(form.agentId)) {
        toast.err('请先选择涉事智能体')
        return
      }
      ok = await run(() => biz.post(`${API}/incidents`, {
        plantId: pid,
        agentId: Number(form.agentId),
        incidentNo: form.incidentNo,
        attackType: form.attackType,
        evidence: form.evidence,
      }), '安全事件已上报并触发智能体熔断')
    }
    if (ok) {
      setModal('')
      reloadAll()
    }
  }

  const handleApproveGrant = async row => {
    const ok = await run(
      () => biz.put(`${API}/tool-grants/${row.id}/approve`, {}),
      '工具白名单异人双签授权已完成',
    )
    if (ok) reloadAll()
  }

  const handleRevokeGrant = async row => {
    const ok = await run(
      () => biz.put(`${API}/tool-grants/${row.id}/revoke`, {}),
      '工具白名单授权已吊销',
    )
    if (ok) reloadAll()
  }

  const handleConfirmUnfreeze = async () => {
    if (!unfreezeTarget) return
    const ok = await run(
      () => biz.put(`${API}/incidents/${unfreezeTarget.id}/unfreeze`, { fixSummary }),
      '安全事件异人复核解封已完成',
    )
    if (ok) {
      setUnfreezeTarget(null)
      setFixSummary('')
      reloadAll()
    }
  }

  const columns = useMemo(() => {
    if (tab === 'profiles') {
      return [
        { k: 'agentCode', t: '智能体编码' },
        { k: 'agentName', t: '智能体名称' },
        { k: 'plantId', t: '所属厂站', r: r => plantNameMap[r.plantId] || `厂站#${r.plantId}` },
        { k: 'domainRole', t: '业务角色', r: r => <Tag c="blue">{r.domainRole}</Tag> },
        { k: 'dailyTokenLimit', t: '日令牌配额上限', num: true, r: r => fmtN(r.dailyTokenLimit, 0) },
        { k: 'remainingTokens', t: '当日剩余令牌', num: true, r: r => fmtN(r.remainingTokens, 0) },
        { k: 'status', t: '运行状态', r: r => renderTag(r.status) },
      ]
    }
    if (tab === 'grants') {
      return [
        { k: 'grantNo', t: '授权单号' },
        { k: 'agentId', t: '所属智能体', r: r => profileMap[r.agentId]?.agentName || `智能体#${r.agentId}` },
        { k: 'plantId', t: '所属厂站', r: r => plantNameMap[r.plantId] || `厂站#${r.plantId}` },
        { k: 'toolCode', t: '工具编码' },
        { k: 'toolName', t: '工具名称' },
        { k: 'riskLevel', t: '风险等级', r: r => renderTag(r.riskLevel) },
        { k: 'proposer', t: '申请人' },
        { k: 'approver', t: '双签审批人', r: r => r.approver || '--' },
        { k: 'approvedAt', t: '授权时间', r: r => fmtT(r.approvedAt) },
        { k: 'status', t: '授权状态', r: r => renderTag(r.status) },
        {
          k: 'op',
          t: '操作',
          r: r => (
            <div style={{ display: 'flex', gap: 6 }}>
              {r.status === '待双签' && (
                <Btn sm kind="ok" loading={busy} onClick={() => handleApproveGrant(r)}>异人双签</Btn>
              )}
              {r.status === '已授权' && (
                <Btn sm kind="danger" loading={busy} onClick={() => handleRevokeGrant(r)}>吊销授权</Btn>
              )}
            </div>
          ),
        },
      ]
    }
    if (tab === 'invokes') {
      return [
        { k: 'invokeNo', t: '调用单号' },
        { k: 'agentId', t: '所属智能体', r: r => profileMap[r.agentId]?.agentName || `智能体#${r.agentId}` },
        { k: 'grantId', t: '授权工具', r: r => grantMap[r.grantId]?.toolName || `授权#${r.grantId}` },
        { k: 'plantId', t: '所属厂站', r: r => plantNameMap[r.plantId] || `厂站#${r.plantId}` },
        { k: 'tokenCost', t: '令牌消耗', num: true, r: r => fmtN(r.tokenCost, 0) },
        { k: 'promptSummary', t: '指令摘要', r: r => r.promptSummary || '--' },
        { k: 'operator', t: '操作人' },
        { k: 'invokedAt', t: '调用时间', r: r => fmtT(r.invokedAt) },
      ]
    }
    return [
      { k: 'incidentNo', t: '事件单号' },
      { k: 'agentId', t: '涉及智能体', r: r => profileMap[r.agentId]?.agentName || `智能体#${r.agentId}` },
      { k: 'plantId', t: '所属厂站', r: r => plantNameMap[r.plantId] || `厂站#${r.plantId}` },
      { k: 'attackType', t: '攻击类型', r: r => renderTag(r.attackType) },
      { k: 'evidence', t: '拦截证据摘要' },
      { k: 'reporter', t: '上报人' },
      { k: 'detectedAt', t: '发现时间', r: r => fmtT(r.detectedAt) },
      { k: 'unfreezer', t: '复核解封人', r: r => r.unfreezer || '--' },
      { k: 'fixSummary', t: '整改说明', r: r => r.fixSummary || '--' },
      { k: 'unfrozenAt', t: '解封时间', r: r => fmtT(r.unfrozenAt) },
      { k: 'status', t: '处置状态', r: r => renderTag(r.status) },
      {
        k: 'op',
        t: '操作',
        r: r => r.status === '熔断待核' ? (
          <Btn sm kind="pri" loading={busy} onClick={() => openUnfreezeModal(r)}>复核解封</Btn>
        ) : null,
      },
    ]
  }, [tab, plantNameMap, profileMap, grantMap, busy])

  const activeState = tab === 'profiles' ? profilesSt : tab === 'grants' ? grantsSt : tab === 'invokes' ? invokesSt : incidentsSt
  const activeRows = tab === 'profiles' ? profiles : tab === 'grants' ? grants : tab === 'invokes' ? invokes : incidents

  const modalTitle = modal === 'profile'
    ? '备案水务 AI 智能体档案'
    : modal === 'grant'
      ? '申请工具白名单双签授权'
      : modal === 'invoke'
        ? '登记工具调用审计与令牌扣减'
        : '上报安全攻击事件并自动熔断'

  return (
    <div className="biz-page">
      <div className="biz-page-hd">
        <div>
          <h2 className="biz-page-t">水务 AI 智能体工具白名单与注入熔断管控</h2>
          <p className="biz-muted">智能体日配额原子扣减、高危调度/加药写工具异人双签授权、提示词注入与越权控泵即时熔断止损</p>
        </div>
        <div style={{ display: 'flex', gap: 8 }}>
          {tab === 'profiles' && <Btn sm kind="pri" onClick={() => openModal('profile')}>+ 备案智能体</Btn>}
          {tab === 'grants' && <Btn sm kind="pri" onClick={() => openModal('grant')}>+ 申请工具授权</Btn>}
          {tab === 'invokes' && <Btn sm kind="pri" onClick={() => openModal('invoke')}>+ 登记调用审计</Btn>}
          {tab === 'incidents' && <Btn sm kind="danger" onClick={() => openModal('incident')}>+ 上报注入熔断</Btn>}
        </div>
      </div>

      <FilterBar right={<Btn sm kind="soft" icon="refresh" onClick={reloadAll}>刷新数据</Btn>}>
        <PlantSelect plants={plants} value={plantId} onChange={setPlantId} />
      </FilterBar>

      <div className="biz-stats">
        <Stat k="已备案智能体" v={stats.agentCount} unit="个" tone="blue" sub={`运行中 ${stats.runningCount} / 安全熔断 ${stats.frozenCount}`} />
        <Stat k="已授权白名单工具" v={stats.approvedGrants} unit="项" tone="aqua" sub={`待双签 ${stats.pendingGrants} / 高危控写 ${stats.highRiskApproved}`} />
        <Stat k="累计审计令牌消耗" v={fmtN(stats.totalCost, 0)} unit="Tokens" tone="purple" sub={`累计合规调用 ${stats.invokeCount} 次`} />
        <Stat k="熔断待核安全事件" v={stats.openIncidents} unit="起" tone="red" sub={`已复核解封 ${stats.unfrozenIncidents} 起`} />
      </div>

      <Card title="水务 AI 智能体安全门禁台账">
        {activeState.error && <div className="biz-alert biz-err">{activeState.error}</div>}
        <Tabs
          value={tab}
          onChange={setTab}
          items={[
            { k: 'profiles', n: '智能体档案', c: profiles.length },
            { k: 'grants', n: '工具白名单双签', c: grants.length },
            { k: 'invokes', n: '调用令牌审计', c: invokes.length },
            { k: 'incidents', n: '注入熔断解封', c: incidents.length },
          ]}
        />
        <Table columns={columns} rows={activeRows} loading={activeState.loading} empty="暂无水务 AI 智能体安全管控记录" />
      </Card>

      {modal && (
        <Modal
          title={modalTitle}
          onClose={() => setModal('')}
          footer={
            <>
              <Btn sm kind="soft" onClick={() => setModal('')}>取消</Btn>
              <Btn sm kind={modal === 'incident' ? 'danger' : 'pri'} loading={busy} onClick={handleSubmit}>提交</Btn>
            </>
          }
        >
          <Field label="所属厂站" req>
            <PlantSelect
              all="请选择归属厂站"
              plants={plants}
              value={form.plantId}
              onChange={v => setForm(prev => ({ ...prev, plantId: v, agentId: '', grantId: '' }))}
            />
          </Field>

          {modal === 'profile' && (
            <>
              <Field label="智能体编码" req>
                <Input value={form.agentCode} onChange={v => setField('agentCode', v)} placeholder="例如 AG-SUP-2026-01" />
              </Field>
              <Field label="智能体名称" req>
                <Input value={form.agentName} onChange={v => setField('agentName', v)} placeholder="请输入水务智能体名称" />
              </Field>
              <Field label="业务角色" req>
                <Select value={form.domainRole} onChange={v => setField('domainRole', v)} options={DOMAIN_ROLES} />
              </Field>
              <Field label="每日令牌配额上限" req hint="服务端自动将初始剩余令牌设为与上限一致，初始状态为运行中">
                <Input type="number" value={form.dailyTokenLimit} onChange={v => setField('dailyTokenLimit', v)} />
              </Field>
            </>
          )}

          {modal === 'grant' && (
            <>
              <Field label="所属智能体" req>
                <Select
                  value={form.agentId}
                  onChange={v => setField('agentId', v)}
                  all="请选择智能体"
                  options={agentOptions}
                />
              </Field>
              <Field label="授权单号" req>
                <Input value={form.grantNo} onChange={v => setField('grantNo', v)} placeholder="例如 AG-GRT-2026-01" />
              </Field>
              <Field label="工具编码" req hint="同厂站同智能体下工具编码全局唯一">
                <Input value={form.toolCode} onChange={v => setField('toolCode', v)} placeholder="例如 set_pump_frequency" />
              </Field>
              <Field label="工具名称" req>
                <Input value={form.toolName} onChange={v => setField('toolName', v)} placeholder="请输入工具中文名称" />
              </Field>
              <Field label="风险等级" req hint="提交后进入待双签状态，须由不同审批人执行双签授权">
                <Select value={form.riskLevel} onChange={v => setField('riskLevel', v)} options={RISK_LEVELS} />
              </Field>
            </>
          )}

          {modal === 'invoke' && (
            <>
              <Field label="所属智能体" req>
                <Select
                  value={form.agentId}
                  onChange={v => setForm(prev => ({ ...prev, agentId: v, grantId: '' }))}
                  all="请选择运行中的智能体"
                  options={agentOptions}
                />
              </Field>
              <Field label="已授权白名单工具" req hint="仅允许调用处于已授权状态的工具，未授权或已吊销将被硬拦截">
                <Select
                  value={form.grantId}
                  onChange={v => setField('grantId', v)}
                  all="请选择已授权工具"
                  options={approvedGrantOptions}
                />
              </Field>
              <Field label="调用审计单号" req>
                <Input value={form.invokeNo} onChange={v => setField('invokeNo', v)} placeholder="例如 AG-INV-2026-01" />
              </Field>
              <Field label="本次消耗令牌数" req hint="事务内原子扣减余额，余额不足或熔断状态将硬拒绝">
                <Input type="number" value={form.tokenCost} onChange={v => setField('tokenCost', v)} />
              </Field>
              <Field label="调用指令摘要">
                <Area value={form.promptSummary} onChange={v => setField('promptSummary', v)} rows={3} placeholder="请填写本次工具调用业务意图与参数摘要" />
              </Field>
            </>
          )}

          {modal === 'incident' && (
            <>
              <Field label="涉事智能体" req>
                <Select
                  value={form.agentId}
                  onChange={v => setField('agentId', v)}
                  all="请选择涉事智能体"
                  options={agentOptions}
                />
              </Field>
              <Field label="安全事件单号" req>
                <Input value={form.incidentNo} onChange={v => setField('incidentNo', v)} placeholder="例如 AG-INC-2026-01" />
              </Field>
              <Field label="攻击类型" req hint="上报越权控泵时将同事务即时熔断并自动吊销全部已授权高危控写工具">
                <Select value={form.attackType} onChange={v => setField('attackType', v)} options={ATTACK_TYPES} />
              </Field>
              <Field label="拦截证据摘要" req>
                <Area value={form.evidence} onChange={v => setField('evidence', v)} rows={3} placeholder="请填写提示词注入载荷、越权调用参数或脱敏绕过日志摘要" />
              </Field>
            </>
          )}
        </Modal>
      )}

      {unfreezeTarget && (
        <Modal
          title={`安全事件异人复核解封 · ${unfreezeTarget.incidentNo}`}
          onClose={() => setUnfreezeTarget(null)}
          footer={
            <>
              <Btn sm kind="soft" onClick={() => setUnfreezeTarget(null)}>取消</Btn>
              <Btn sm kind="pri" loading={busy} onClick={handleConfirmUnfreeze}>确认复核解封</Btn>
            </>
          }
        >
          <Field label="攻击类型">
            <Input value={unfreezeTarget.attackType} onChange={() => {}} disabled />
          </Field>
          <Field label="原上报人" hint="解封复核人必须与上报人为不同人员；仅当该智能体无其他待核事件时恢复运行中">
            <Input value={unfreezeTarget.reporter} onChange={() => {}} disabled />
          </Field>
          <Field label="拦截证据摘要">
            <Area value={unfreezeTarget.evidence} onChange={() => {}} rows={2} disabled />
          </Field>
          <Field label="安全整改与回归验证说明" req>
            <Area
              value={fixSummary}
              onChange={setFixSummary}
              rows={3}
              placeholder="请填写提示词加固措施、工具权限收敛核查及红队复测结果"
            />
          </Field>
        </Modal>
      )}
    </div>
  )
}
