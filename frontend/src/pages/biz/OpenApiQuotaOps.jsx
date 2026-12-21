import React, { useEffect, useMemo, useState } from 'react'
import {
  biz, useLoad, useAct, usePlants, toast, fmtT,
  Tabs, Card, Table, Stat, Tag, Btn, FilterBar, PlantSelect, Modal, Field, Input, Select, Area,
} from './kit'

const ROOT = '/t80-open-api'

const BREACH_OPTIONS = ['越权扫描', '超频暴冲', '密钥泄露'].map(v => ({ v, n: v }))

const STATUS_LABEL = {
  启用中: '启用中',
  熔断冻结: '熔断冻结',
  已注销: '已注销',
  待双签: '待双签',
  已轮换: '已轮换',
  熔断待整改: '熔断待整改',
  已解封: '已解封',
}

const STATUS_TONE = {
  启用中: 'green',
  熔断冻结: 'red',
  已注销: 'gray',
  待双签: 'orange',
  已轮换: 'green',
  熔断待整改: 'red',
  已解封: 'green',
}

const BREACH_TONE = {
  越权扫描: 'orange',
  超频暴冲: 'purple',
  密钥泄露: 'red',
}

const showStatus = s => STATUS_LABEL[s] || '其他状态'
const statusTag = s => <Tag c={STATUS_TONE[s] || 'gray'}>{showStatus(s)}</Tag>
const toSafeNum = v => {
  const n = Number(v ?? 0)
  return Number.isFinite(n) ? n : 0
}
const parseReqNum = v => (String(v ?? '').trim() === '' ? NaN : Number(v))

const emptyApp = (plantId = '') => ({
  plantId, appCode: '', appName: '', orgName: '', dailyQuota: '5000',
})
const emptyQuota = (plantId = '', appId = '') => ({
  plantId, appId, callNo: '', apiPath: '/api/open/v1/water-quality/realtime', callCount: '100',
})
const emptyRotate = (plantId = '', appId = '') => ({
  plantId, appId, rotateNo: '', reason: '',
})
const emptyBreach = (plantId = '', appId = '') => ({
  plantId, appId, breachNo: '', breachType: '越权扫描', detail: '',
})

export default function OpenApiQuotaOps() {
  const plants = usePlants()
  const [plantId, setPlantId] = useState('')
  const [tab, setTab] = useState('apps')
  const [tick, setTick] = useState(0)
  const [modal, setModal] = useState('')

  const [appForm, setAppForm] = useState(() => emptyApp())
  const [quotaForm, setQuotaForm] = useState(() => emptyQuota())
  const [rotateForm, setRotateForm] = useState(() => emptyRotate())
  const [breachForm, setBreachForm] = useState(() => emptyBreach())
  const [unfreezeForm, setUnfreezeForm] = useState({ id: '', breachNo: '', breachType: '', rectifyNote: '' })

  const [run, busy] = useAct()
  const params = useMemo(() => (plantId ? { plantId } : {}), [plantId])

  const stApps = useLoad(() => biz.get(ROOT + '/apps', params), [plantId, tick])
  const stQuotas = useLoad(() => biz.get(ROOT + '/quotas', params), [plantId, tick])
  const stRotations = useLoad(() => biz.get(ROOT + '/key-rotations', params), [plantId, tick])
  const stBreaches = useLoad(() => biz.get(ROOT + '/breaches', params), [plantId, tick])

  const apps = stApps.data?.list || []
  const quotas = stQuotas.data?.list || []
  const rotations = stRotations.data?.list || []
  const breaches = stBreaches.data?.list || []

  const appById = useMemo(() => {
    const map = {}
    apps.forEach(a => { map[a.id] = a })
    return map
  }, [apps])

  const defaultPlantId = plantId || String(plants[0]?.id || '')
  const refresh = () => setTick(n => n + 1)
  const close = () => setModal('')

  useEffect(() => {
    if (!modal || !plants.length) return
    const fallback = String(plantId || plants[0]?.id || '')
    if (!fallback) return
    if (modal === 'app' && !appForm.plantId) setAppForm(f => (f.plantId ? f : { ...f, plantId: fallback }))
    if (modal === 'quota' && !quotaForm.plantId) setQuotaForm(f => (f.plantId ? f : { ...f, plantId: fallback }))
    if (modal === 'rotate' && !rotateForm.plantId) setRotateForm(f => (f.plantId ? f : { ...f, plantId: fallback }))
    if (modal === 'breach' && !breachForm.plantId) setBreachForm(f => (f.plantId ? f : { ...f, plantId: fallback }))
  }, [modal, plants, plantId, appForm.plantId, quotaForm.plantId, rotateForm.plantId, breachForm.plantId])

  const submitAndRefresh = async (fn, okMsg) => {
    const ok = await run(fn, okMsg)
    if (ok) {
      close()
      refresh()
    }
  }

  const frozenCount = apps.filter(a => a.status === '熔断冻结').length
  const pendingRotateCount = rotations.filter(r => r.status === '待双签').length
  const pendingBreachCount = breaches.filter(b => b.status === '熔断待整改').length
  const firstErr = [stApps, stQuotas, stRotations, stBreaches].find(s => s.error)

  const plantApps = (pid, mode = 'nonRevoked') => apps
    .filter(a => {
      if (pid && String(a.plantId) !== String(pid)) return false
      if (mode === 'active') return a.status === '启用中'
      return a.status !== '已注销'
    })
    .map(a => ({
      v: String(a.id),
      n: `${a.appCode} · ${a.appName}（余 ${toSafeNum(a.remainingQuota)} / ${showStatus(a.status)}）`,
    }))

  const appCols = [
    { k: 'appCode', t: '应用编码', r: r => r.appCode || '--' },
    { k: 'appName', t: '应用名称', r: r => r.appName || '--' },
    { k: 'orgName', t: '所属政务部门', r: r => r.orgName || '--' },
    { k: 'dailyQuota', t: '日调用配额', num: true, r: r => toSafeNum(r.dailyQuota).toLocaleString('zh-CN') },
    { k: 'remainingQuota', t: '剩余配额', num: true, r: r => toSafeNum(r.remainingQuota).toLocaleString('zh-CN') },
    { k: 'keyVersion', t: '密钥版本', num: true, r: r => `v${toSafeNum(r.keyVersion)}` },
    { k: 'lastBreachAt', t: '最近异常时间', r: r => fmtT(r.lastBreachAt) },
    { k: 'status', t: '状态', r: r => statusTag(r.status) },
    {
      k: 'op',
      t: '操作',
      r: r => (
        <div style={{ display: 'flex', gap: 6, flexWrap: 'wrap' }}>
          {r.status === '启用中' && (
            <Btn sm kind="pri" onClick={() => { setQuotaForm(emptyQuota(String(r.plantId), String(r.id))); setModal('quota') }}>
              核销配额
            </Btn>
          )}
          {r.status !== '已注销' && (
            <Btn sm onClick={() => { setRotateForm(emptyRotate(String(r.plantId), String(r.id))); setModal('rotate') }}>
              申请轮换
            </Btn>
          )}
          {r.status !== '已注销' && (
            <Btn sm kind="danger" onClick={() => { setBreachForm(emptyBreach(String(r.plantId), String(r.id))); setModal('breach') }}>
              异常熔断
            </Btn>
          )}
        </div>
      ),
    },
  ]

  const quotaCols = [
    { k: 'callNo', t: '核销单号', r: r => r.callNo || '--' },
    { k: 'appId', t: '共享应用', r: r => appById[r.appId]?.appName || `#${toSafeNum(r.appId)}` },
    { k: 'apiPath', t: '调用接口路径', r: r => r.apiPath || '--' },
    { k: 'callCount', t: '核销次数', num: true, r: r => toSafeNum(r.callCount).toLocaleString('zh-CN') },
    { k: 'operator', t: '操作人', r: r => r.operator || '--' },
    { k: 'calledAt', t: '调用时间', r: r => fmtT(r.calledAt) },
  ]

  const rotationCols = [
    { k: 'rotateNo', t: '轮换单号', r: r => r.rotateNo || '--' },
    { k: 'appId', t: '共享应用', r: r => appById[r.appId]?.appName || `#${toSafeNum(r.appId)}` },
    { k: 'reason', t: '轮换原因', r: r => r.reason || '--' },
    { k: 'oldKeyVersion', t: '原版本', num: true, r: r => `v${toSafeNum(r.oldKeyVersion)}` },
    { k: 'newKeyVersion', t: '新版本', num: true, r: r => (toSafeNum(r.newKeyVersion) > 0 ? `v${toSafeNum(r.newKeyVersion)}` : '--') },
    { k: 'proposer', t: '申请人', r: r => r.proposer || '--' },
    { k: 'approver', t: '双签审批人', r: r => r.approver || '--' },
    { k: 'approvedAt', t: '轮换时间', r: r => fmtT(r.approvedAt) },
    { k: 'status', t: '状态', r: r => statusTag(r.status) },
    {
      k: 'op',
      t: '操作',
      r: r => (
        r.status === '待双签'
          ? (
            <Btn
              sm
              kind="pri"
              loading={busy}
              onClick={() => submitAndRefresh(() => biz.put(`${ROOT}/key-rotations/${r.id}/approve`, {}), '密钥双签轮换已通过，应用密钥版本已递增')}
            >
              双签通过
            </Btn>
          )
          : <span className="biz-muted">--</span>
      ),
    },
  ]

  const breachCols = [
    { k: 'breachNo', t: '异常单号', r: r => r.breachNo || '--' },
    { k: 'appId', t: '共享应用', r: r => appById[r.appId]?.appName || `#${toSafeNum(r.appId)}` },
    { k: 'breachType', t: '异常类型', r: r => <Tag c={BREACH_TONE[r.breachType] || 'gray'}>{r.breachType || '--'}</Tag> },
    { k: 'detail', t: '异常详情', r: r => r.detail || '--' },
    { k: 'occurredAt', t: '发生时间', r: r => fmtT(r.occurredAt) },
    { k: 'reporter', t: '上报人', r: r => r.reporter || '--' },
    { k: 'unfreezer', t: '解封审批人', r: r => r.unfreezer || '--' },
    { k: 'rectifyNote', t: '整改说明', r: r => r.rectifyNote || '--' },
    { k: 'unfrozenAt', t: '解封时间', r: r => fmtT(r.unfrozenAt) },
    { k: 'status', t: '状态', r: r => statusTag(r.status) },
    {
      k: 'op',
      t: '操作',
      r: r => (
        r.status === '熔断待整改'
          ? (
            <Btn
              sm
              kind="pri"
              onClick={() => {
                setUnfreezeForm({
                  id: String(r.id),
                  breachNo: r.breachNo || '',
                  breachType: r.breachType || '',
                  rectifyNote: '',
                })
                setModal('unfreeze')
              }}
            >
              整改解封
            </Btn>
          )
          : <span className="biz-muted">--</span>
      ),
    },
  ]

  const submitApp = async () => {
    const pid = parseReqNum(appForm.plantId)
    const quota = parseReqNum(appForm.dailyQuota)
    if (!Number.isFinite(pid) || pid <= 0) { toast.err('请选择归属厂站'); return }
    if (!Number.isFinite(quota) || !Number.isInteger(quota) || quota <= 0) { toast.err('日调用配额必须为大于 0 的整数'); return }
    await submitAndRefresh(
      () => biz.post(ROOT + '/apps', {
        plantId: pid,
        appCode: appForm.appCode.trim(),
        appName: appForm.appName.trim(),
        orgName: appForm.orgName.trim(),
        dailyQuota: Math.trunc(quota),
      }),
      '政务共享应用备案已保存',
    )
  }

  const submitQuota = async () => {
    const pid = parseReqNum(quotaForm.plantId)
    const aid = parseReqNum(quotaForm.appId)
    const count = parseReqNum(quotaForm.callCount)
    if (!Number.isFinite(pid) || pid <= 0 || !Number.isFinite(aid) || aid <= 0) { toast.err('请选择归属厂站与启用中应用'); return }
    if (!Number.isFinite(count) || !Number.isInteger(count) || count <= 0) { toast.err('本次核销次数必须为大于 0 的整数'); return }
    await submitAndRefresh(
      () => biz.post(ROOT + '/quotas', {
        plantId: pid,
        appId: aid,
        callNo: quotaForm.callNo.trim(),
        apiPath: quotaForm.apiPath.trim(),
        callCount: Math.trunc(count),
      }),
      '日调用配额原子扣减成功',
    )
  }

  const submitRotate = async () => {
    const pid = parseReqNum(rotateForm.plantId)
    const aid = parseReqNum(rotateForm.appId)
    if (!Number.isFinite(pid) || pid <= 0 || !Number.isFinite(aid) || aid <= 0) { toast.err('请选择归属厂站与共享应用'); return }
    await submitAndRefresh(
      () => biz.post(ROOT + '/key-rotations', {
        plantId: pid,
        appId: aid,
        rotateNo: rotateForm.rotateNo.trim(),
        reason: rotateForm.reason.trim(),
      }),
      '密钥轮换申请已提交，等待异人双签审批',
    )
  }

  const submitBreach = async () => {
    const pid = parseReqNum(breachForm.plantId)
    const aid = parseReqNum(breachForm.appId)
    if (!Number.isFinite(pid) || pid <= 0 || !Number.isFinite(aid) || aid <= 0) { toast.err('请选择归属厂站与共享应用'); return }
    await submitAndRefresh(
      () => biz.post(ROOT + '/breaches', {
        plantId: pid,
        appId: aid,
        breachNo: breachForm.breachNo.trim(),
        breachType: breachForm.breachType,
        detail: breachForm.detail.trim(),
      }),
      '异常调用已上报并自动触发应用熔断冻结',
    )
  }

  const submitUnfreeze = async () => {
    const note = unfreezeForm.rectifyNote.trim()
    if (!note) { toast.err('请填写整改说明后再执行解封'); return }
    await submitAndRefresh(
      () => biz.put(`${ROOT}/breaches/${Number(unfreezeForm.id)}/unfreeze`, { rectifyNote: note }),
      '异常熔断整改解封已生效',
    )
  }

  return (
    <div className="biz-page">
      <div className="biz-page-hd">
        <div>
          <h2 className="biz-page-t">水务政务共享 OpenAPI 配额与熔断管控</h2>
          <p className="biz-muted">政务共享应用备案、日调用配额原子防超扣核销、密钥异人双签轮换及异常调用熔断整改解封闭环</p>
        </div>
      </div>

      {firstErr && <div className="biz-alert biz-err">加载失败：{firstErr.error}</div>}

      <FilterBar right={<Btn sm kind="soft" onClick={refresh}>刷新</Btn>}>
        <PlantSelect plants={plants} value={plantId} onChange={setPlantId} />
      </FilterBar>

      <div className="biz-stats">
        <Stat k="政务共享应用" v={apps.length} unit="个" tone="blue" />
        <Stat k="熔断冻结应用" v={frozenCount} unit="个" tone={frozenCount ? 'red' : 'green'} />
        <Stat k="待双签轮换单" v={pendingRotateCount} unit="单" tone={pendingRotateCount ? 'orange' : 'green'} />
        <Stat k="熔断待整改异常" v={pendingBreachCount} unit="起" tone={pendingBreachCount ? 'red' : 'green'} />
      </div>

      <Card>
        <Tabs
          items={[
            { k: 'apps', n: '政务共享应用' },
            { k: 'quotas', n: '调用配额核销' },
            { k: 'rotations', n: '密钥双签轮换' },
            { k: 'breaches', n: '异常熔断解封' },
          ]}
          value={tab}
          onChange={setTab}
        />

        {tab === 'apps' && (
          <Card
            title="政务共享 OpenAPI 应用台账"
            ext={<Btn kind="pri" onClick={() => { setAppForm(emptyApp(defaultPlantId)); setModal('app') }}>+ 新增应用备案</Btn>}
          >
            <Table columns={appCols} rows={apps} loading={stApps.loading} empty="暂无政务共享应用备案记录" />
          </Card>
        )}

        {tab === 'quotas' && (
          <Card
            title="日调用配额原子扣减记录"
            ext={<Btn kind="pri" onClick={() => { setQuotaForm(emptyQuota(defaultPlantId, '')); setModal('quota') }}>+ 配额核销</Btn>}
          >
            <Table columns={quotaCols} rows={quotas} loading={stQuotas.loading} empty="暂无配额核销记录" />
          </Card>
        )}

        {tab === 'rotations' && (
          <Card
            title="应用密钥双签轮换单"
            ext={<Btn kind="pri" onClick={() => { setRotateForm(emptyRotate(defaultPlantId, '')); setModal('rotate') }}>+ 发起密钥轮换</Btn>}
          >
            <Table columns={rotationCols} rows={rotations} loading={stRotations.loading} empty="暂无密钥轮换记录" />
          </Card>
        )}

        {tab === 'breaches' && (
          <Card
            title="接口异常调用熔断与解封事件"
            ext={<Btn kind="danger" onClick={() => { setBreachForm(emptyBreach(defaultPlantId, '')); setModal('breach') }}>+ 上报异常熔断</Btn>}
          >
            <Table columns={breachCols} rows={breaches} loading={stBreaches.loading} empty="暂无异常熔断事件" />
          </Card>
        )}
      </Card>

      {modal === 'app' && (
        <Modal
          title="新增政务共享 OpenAPI 应用备案"
          onClose={close}
          footer={(
            <>
              <Btn onClick={close}>取消</Btn>
              <Btn kind="pri" loading={busy} onClick={submitApp}>提交备案</Btn>
            </>
          )}
        >
          <div className="biz-grid">
            <Field label="归属厂站" req>
              <PlantSelect plants={plants} all="请选择归属厂站" value={appForm.plantId} onChange={v => setAppForm(f => ({ ...f, plantId: v }))} />
            </Field>
            <Field label="应用编码" req>
              <Input value={appForm.appCode} onChange={v => setAppForm(f => ({ ...f, appCode: v }))} placeholder="如 OA-APP-01" />
            </Field>
            <Field label="应用名称" req>
              <Input value={appForm.appName} onChange={v => setAppForm(f => ({ ...f, appName: v }))} placeholder="如 生态环境监测共享接口" />
            </Field>
            <Field label="所属政务部门" req>
              <Input value={appForm.orgName} onChange={v => setAppForm(f => ({ ...f, orgName: v }))} placeholder="如 市生态环境局数据中心" />
            </Field>
            <Field label="日调用配额(次)" req>
              <Input type="number" step="1" min="1" value={appForm.dailyQuota} onChange={v => setAppForm(f => ({ ...f, dailyQuota: v }))} />
            </Field>
          </div>
        </Modal>
      )}

      {modal === 'quota' && (
        <Modal
          title="日调用配额原子扣减"
          onClose={close}
          footer={(
            <>
              <Btn onClick={close}>取消</Btn>
              <Btn kind="pri" loading={busy} onClick={submitQuota}>确认扣减</Btn>
            </>
          )}
        >
          <div className="biz-grid">
            <Field label="归属厂站" req>
              <PlantSelect plants={plants} all="请选择归属厂站" value={quotaForm.plantId} onChange={v => setQuotaForm(f => ({ ...f, plantId: v, appId: '' }))} />
            </Field>
            <Field label="启用中应用" req>
              <Select value={quotaForm.appId} onChange={v => setQuotaForm(f => ({ ...f, appId: v }))} all="请选择启用中应用" options={plantApps(quotaForm.plantId, 'active')} />
            </Field>
            <Field label="核销单号" req>
              <Input value={quotaForm.callNo} onChange={v => setQuotaForm(f => ({ ...f, callNo: v }))} placeholder="如 OA-CALL-001" />
            </Field>
            <Field label="调用接口路径" req>
              <Input value={quotaForm.apiPath} onChange={v => setQuotaForm(f => ({ ...f, apiPath: v }))} placeholder="/api/open/v1/water-quality/realtime" />
            </Field>
            <Field label="本次扣减次数" req hint="并发请求采用数据库条件原子扣减，严防负配额与超扣">
              <Input type="number" step="1" min="1" value={quotaForm.callCount} onChange={v => setQuotaForm(f => ({ ...f, callCount: v }))} />
            </Field>
          </div>
        </Modal>
      )}

      {modal === 'rotate' && (
        <Modal
          title="发起应用密钥双签轮换"
          onClose={close}
          footer={(
            <>
              <Btn onClick={close}>取消</Btn>
              <Btn kind="pri" loading={busy} onClick={submitRotate}>提交轮换申请</Btn>
            </>
          )}
        >
          <div className="biz-grid">
            <Field label="归属厂站" req>
              <PlantSelect plants={plants} all="请选择归属厂站" value={rotateForm.plantId} onChange={v => setRotateForm(f => ({ ...f, plantId: v, appId: '' }))} />
            </Field>
            <Field label="目标应用" req>
              <Select value={rotateForm.appId} onChange={v => setRotateForm(f => ({ ...f, appId: v }))} all="请选择非注销应用" options={plantApps(rotateForm.plantId, 'nonRevoked')} />
            </Field>
            <Field label="轮换单号" req>
              <Input value={rotateForm.rotateNo} onChange={v => setRotateForm(f => ({ ...f, rotateNo: v }))} placeholder="如 OA-ROT-001" />
            </Field>
            <Field label="轮换原因" req full hint="熔断冻结应用可先完成双签密钥轮换，以配合密钥泄露整改解封">
              <Area rows={3} value={rotateForm.reason} onChange={v => setRotateForm(f => ({ ...f, reason: v }))} placeholder="填写例行轮换或安全应急整改轮换原因" />
            </Field>
          </div>
        </Modal>
      )}

      {modal === 'breach' && (
        <Modal
          title="上报接口异常并触发熔断冻结"
          onClose={close}
          footer={(
            <>
              <Btn onClick={close}>取消</Btn>
              <Btn kind="danger" loading={busy} onClick={submitBreach}>确认上报并熔断</Btn>
            </>
          )}
        >
          <div className="biz-grid">
            <Field label="归属厂站" req>
              <PlantSelect plants={plants} all="请选择归属厂站" value={breachForm.plantId} onChange={v => setBreachForm(f => ({ ...f, plantId: v, appId: '' }))} />
            </Field>
            <Field label="异常应用" req>
              <Select value={breachForm.appId} onChange={v => setBreachForm(f => ({ ...f, appId: v }))} all="请选择非注销应用" options={plantApps(breachForm.plantId, 'nonRevoked')} />
            </Field>
            <Field label="异常单号" req>
              <Input value={breachForm.breachNo} onChange={v => setBreachForm(f => ({ ...f, breachNo: v }))} placeholder="如 OA-BRC-001" />
            </Field>
            <Field label="异常类型" req>
              <Select value={breachForm.breachType} onChange={v => setBreachForm(f => ({ ...f, breachType: v }))} options={BREACH_OPTIONS} />
            </Field>
            <Field label="异常详情" req full>
              <Area rows={3} value={breachForm.detail} onChange={v => setBreachForm(f => ({ ...f, detail: v }))} placeholder="填写异常源 IP、接口特征与网关告警摘要" />
            </Field>
          </div>
        </Modal>
      )}

      {modal === 'unfreeze' && (
        <Modal
          title={`异常熔断整改解封 · ${unfreezeForm.breachNo}`}
          onClose={close}
          width={500}
          footer={(
            <>
              <Btn onClick={close}>取消</Btn>
              <Btn kind="pri" loading={busy} onClick={submitUnfreeze}>异人审批解封</Btn>
            </>
          )}
        >
          <Field
            label="整改复核说明"
            req
            hint={unfreezeForm.breachType === '密钥泄露'
              ? '当前为密钥泄露异常：解封前必须已完成泄露发生后的双签密钥轮换，且需由与上报人不同的审批人执行'
              : '需由与异常上报人不同的审批人核验整改后执行；若应用仍有其他未解封异常，将保持熔断冻结'}
          >
            <Area
              rows={4}
              value={unfreezeForm.rectifyNote}
              onChange={v => setUnfreezeForm(f => ({ ...f, rectifyNote: v }))}
              placeholder="填写限流策略调整、白名单收敛或密钥轮换核验情况"
            />
          </Field>
        </Modal>
      )}
    </div>
  )
}
