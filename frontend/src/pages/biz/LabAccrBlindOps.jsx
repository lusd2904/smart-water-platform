import React, { useMemo, useState } from 'react'
import {
  biz,
  useLoad,
  useAct,
  toast,
  Tabs,
  Table,
  Stat,
  Card,
  FilterBar,
  PlantSelect,
  Modal,
  Tag,
  Btn,
  Field,
  Input,
  Select,
  Area,
  usePlants,
  fmtT,
} from './kit'

const TAB_ITEMS = [
  { k: 'scopes', n: '认可项目台账' },
  { k: 'blindTests', n: '盲样考核锁证' },
  { k: 'deviations', n: '方法偏离双签' },
  { k: 'resumes', n: '复测恢复签发' },
]

const TAB_TITLE = {
  scopes: '认可项目',
  blindTests: '盲样考核',
  deviations: '方法偏离申请',
  resumes: '恢复签发申请',
}

const ENDPOINT = {
  scopes: '/t78-lab-accr/scopes',
  blindTests: '/t78-lab-accr/blind-tests',
  deviations: '/t78-lab-accr/deviations',
  resumes: '/t78-lab-accr/resumes',
}

const STATUS_LABEL = {
  认可有效: '认可有效',
  盲样暂停签发: '盲样暂停签发',
  已注销: '已注销',
  满意: '满意',
  可疑: '可疑',
  不满意: '不满意',
  待批准: '待批准',
  已生效: '已生效',
  已驳回: '已驳回',
  待双签: '待双签',
  已恢复签发: '已恢复签发',
}

const STATUS_TONE = {
  认可有效: 'green',
  盲样暂停签发: 'red',
  已注销: 'gray',
  满意: 'green',
  可疑: 'orange',
  不满意: 'red',
  待批准: 'orange',
  已生效: 'green',
  已驳回: 'gray',
  待双签: 'orange',
  已恢复签发: 'green',
}

const EMPTY_FORM = {
  plantId: '',
  scopeId: '',
  scopeCode: '',
  itemName: '',
  methodStd: '',
  testNo: '',
  zScore: '0',
  devNo: '',
  reason: '',
  tempMeasure: '',
  resumeNo: '',
  rectifyDesc: '',
}

function StatusTag({ value }) {
  return <Tag c={STATUS_TONE[value] || 'gray'}>{STATUS_LABEL[value] || '其他状态'}</Tag>
}

const parseRequiredNum = (raw, label) => {
  const s = String(raw ?? '').trim()
  if (!s) throw new Error(`请输入${label}`)
  const n = Number(s)
  if (!Number.isFinite(n)) throw new Error(`${label}必须为有效数字`)
  return n
}

export default function LabAccrBlindOps() {
  const plants = usePlants()
  const [plantId, setPlantId] = useState('')
  const [tab, setTab] = useState('scopes')
  const [open, setOpen] = useState(false)
  const [form, setForm] = useState(EMPTY_FORM)
  const [run, busy] = useAct()

  const scopesSt = useLoad(() => biz.get('/t78-lab-accr/scopes', { plantId }), [plantId])
  const listSt = useLoad(
    () => (tab === 'scopes' ? Promise.resolve(null) : biz.get(ENDPOINT[tab], { plantId })),
    [tab, plantId]
  )

  const scopes = scopesSt.data?.list || []
  const rows = tab === 'scopes' ? scopes : (listSt.data?.list || [])

  const scopeMap = useMemo(() => {
    const m = {}
    scopes.forEach(s => {
      m[s.id] = `${s.scopeCode} ${s.itemName}`
    })
    return m
  }, [scopes])

  const plantMap = useMemo(() => {
    const m = {}
    plants.forEach(p => {
      m[p.id] = p.shortName || p.name
    })
    return m
  }, [plants])

  const suspendedCount = useMemo(
    () => scopes.filter(s => s.status === '盲样暂停签发').length,
    [scopes]
  )
  const validCount = useMemo(
    () => scopes.filter(s => s.status === '认可有效').length,
    [scopes]
  )

  const setField = (k, v) => setForm(prev => ({ ...prev, [k]: v }))

  const refreshAll = () => {
    scopesSt.reload()
    if (tab !== 'scopes') listSt.reload()
  }

  const openModal = () => {
    const defaultPlant = plantId || (plants[0] ? String(plants[0].id) : '')
    const candidates = scopes.filter(s => {
      if (defaultPlant && String(s.plantId) !== String(defaultPlant)) return false
      if (tab === 'resumes') return s.status === '盲样暂停签发'
      return s.status !== '已注销'
    })
    setForm({
      ...EMPTY_FORM,
      plantId: defaultPlant,
      scopeId: candidates[0] ? String(candidates[0].id) : '',
    })
    setOpen(true)
  }

  const modalScopeOptions = useMemo(() => {
    const targetPlant = form.plantId || plantId
    return scopes
      .filter(s => {
        if (targetPlant && String(s.plantId) !== String(targetPlant)) return false
        if (tab === 'resumes') return s.status === '盲样暂停签发'
        return s.status !== '已注销'
      })
      .map(s => ({
        v: String(s.id),
        n: `${s.scopeCode} - ${s.itemName}（${STATUS_LABEL[s.status] || '其他状态'}）`,
      }))
  }, [scopes, form.plantId, plantId, tab])

  const handlePlantChangeInModal = v => {
    const matched = scopes.filter(s => {
      if (v && String(s.plantId) !== String(v)) return false
      if (tab === 'resumes') return s.status === '盲样暂停签发'
      return s.status !== '已注销'
    })
    setForm(prev => ({
      ...prev,
      plantId: v,
      scopeId: matched[0] ? String(matched[0].id) : '',
    }))
  }

  const submitForm = async () => {
    const pid = Number(form.plantId || plantId)
    if (!pid) {
      toast.err('请先选择归属厂站')
      return
    }
    let ok
    if (tab === 'scopes') {
      ok = await run(
        () =>
          biz.post('/t78-lab-accr/scopes', {
            plantId: pid,
            scopeCode: form.scopeCode.trim(),
            itemName: form.itemName.trim(),
            methodStd: form.methodStd.trim(),
          }),
        '认可项目已建档'
      )
    } else if (tab === 'blindTests') {
      const sid = Number(form.scopeId)
      if (!sid) {
        toast.err('请选择关联认可项目')
        return
      }
      let z
      try {
        z = parseRequiredNum(form.zScore, 'Z 比分数')
      } catch (e) {
        toast.err(e.message)
        return
      }
      ok = await run(
        () =>
          biz.post('/t78-lab-accr/blind-tests', {
            plantId: pid,
            scopeId: sid,
            testNo: form.testNo.trim(),
            zScore: z,
          }),
        '盲样考核记录已保存'
      )
    } else if (tab === 'deviations') {
      const sid = Number(form.scopeId)
      if (!sid) {
        toast.err('请选择关联认可项目')
        return
      }
      ok = await run(
        () =>
          biz.post('/t78-lab-accr/deviations', {
            plantId: pid,
            scopeId: sid,
            devNo: form.devNo.trim(),
            reason: form.reason.trim(),
            tempMeasure: form.tempMeasure.trim(),
          }),
        '方法偏离申请已提交'
      )
    } else {
      const sid = Number(form.scopeId)
      if (!sid) {
        toast.err('请选择处于盲样暂停签发的项目')
        return
      }
      ok = await run(
        () =>
          biz.post('/t78-lab-accr/resumes', {
            plantId: pid,
            scopeId: sid,
            resumeNo: form.resumeNo.trim(),
            rectifyDesc: form.rectifyDesc.trim(),
          }),
        '恢复签发申请已提交双签'
      )
    }
    if (ok) {
      setOpen(false)
      refreshAll()
    }
  }

  const approveDeviation = async (id, reject = false) => {
    const ok = await run(
      () => biz.put(`/t78-lab-accr/deviations/${id}/approve`, { reject }),
      reject ? '方法偏离申请已驳回' : '方法偏离申请已双签生效'
    )
    if (ok) refreshAll()
  }

  const approveResume = async id => {
    const ok = await run(
      () => biz.put(`/t78-lab-accr/resumes/${id}/approve`, {}),
      '项目已通过双签并恢复签发'
    )
    if (ok) refreshAll()
  }

  const columns = useMemo(() => {
    if (tab === 'scopes') {
      return [
        { k: 'plantId', t: '厂站', r: r => plantMap[r.plantId] || `厂站#${r.plantId}` },
        { k: 'scopeCode', t: '项目编号', r: r => r.scopeCode },
        { k: 'itemName', t: '认可检测项目', r: r => r.itemName },
        { k: 'methodStd', t: '依据方法标准', r: r => r.methodStd },
        { k: 'lastSuspendId', t: '最近锁证盲样ID', num: true, r: r => (r.lastSuspendId ? r.lastSuspendId : '--') },
        { k: 'lastSuspendAt', t: '最近暂停时间', r: r => (r.lastSuspendAt ? fmtT(r.lastSuspendAt) : '--') },
        { k: 'status', t: '认可状态', r: r => <StatusTag value={r.status} /> },
      ]
    }
    if (tab === 'blindTests') {
      return [
        { k: 'testNo', t: '盲样考核号', r: r => r.testNo },
        { k: 'scopeId', t: '认可项目', r: r => scopeMap[r.scopeId] || `项目#${r.scopeId}` },
        { k: 'zScore', t: 'Z比分数', num: true, r: r => Number(r.zScore ?? 0).toFixed(2) },
        { k: 'verdict', t: '考核结论', r: r => <StatusTag value={r.verdict} /> },
        { k: 'tester', t: '检测人', r: r => r.tester || '--' },
        { k: 'testedAt', t: '考核时间', r: r => fmtT(r.testedAt) },
      ]
    }
    if (tab === 'deviations') {
      return [
        { k: 'devNo', t: '偏离单号', r: r => r.devNo },
        { k: 'scopeId', t: '认可项目', r: r => scopeMap[r.scopeId] || `项目#${r.scopeId}` },
        { k: 'reason', t: '偏离原因', r: r => r.reason },
        { k: 'tempMeasure', t: '临时质控措施', r: r => r.tempMeasure },
        { k: 'proposer', t: '申请人', r: r => r.proposer || '--' },
        { k: 'approver', t: '审批人', r: r => r.approver || '--' },
        { k: 'status', t: '状态', r: r => <StatusTag value={r.status} /> },
        {
          k: 'op',
          t: '双签操作',
          r: r =>
            r.status === '待批准' ? (
              <div style={{ display: 'flex', gap: 6 }}>
                <Btn sm kind="ok" loading={busy} onClick={() => approveDeviation(r.id, false)}>
                  批准生效
                </Btn>
                <Btn sm kind="danger" loading={busy} onClick={() => approveDeviation(r.id, true)}>
                  驳回
                </Btn>
              </div>
            ) : (
              fmtT(r.approvedAt)
            ),
        },
      ]
    }
    return [
      { k: 'resumeNo', t: '恢复申请单号', r: r => r.resumeNo },
      { k: 'scopeId', t: '认可项目', r: r => scopeMap[r.scopeId] || `项目#${r.scopeId}` },
      { k: 'rectifyDesc', t: '整改与复测说明', r: r => r.rectifyDesc },
      { k: 'applicant', t: '申请人', r: r => r.applicant || '--' },
      { k: 'approver', t: '审批人', r: r => r.approver || '--' },
      { k: 'status', t: '状态', r: r => <StatusTag value={r.status} /> },
      {
        k: 'op',
        t: '双签操作',
        r: r =>
          r.status === '待双签' ? (
            <Btn sm kind="pri" loading={busy} onClick={() => approveResume(r.id)}>
              双签恢复签发
            </Btn>
          ) : (
            fmtT(r.approvedAt)
          ),
      },
    ]
  }, [tab, plantMap, scopeMap, busy])

  const activeError = tab === 'scopes' ? scopesSt.error : listSt.error
  const activeLoading = tab === 'scopes' ? scopesSt.loading : listSt.loading

  return (
    <div>
      <div className="biz-page-hd">
        <div>
          <h2 className="biz-page-t">CMA/CNAS 实验室认可盲样锁证与方法偏离管控</h2>
          <p className="biz-muted">
            盲样 |Z|≥3 自动锁证暂停签发、暂停项目禁批方法偏离、复测合格后异人双签恢复
          </p>
        </div>
        <Btn kind="pri" onClick={openModal}>
          + 新增{TAB_TITLE[tab]}
        </Btn>
      </div>

      <FilterBar
        right={
          <Btn sm kind="soft" onClick={refreshAll}>
            刷新
          </Btn>
        }
      >
        <PlantSelect plants={plants} value={plantId} onChange={setPlantId} />
      </FilterBar>

      <div className="biz-stats">
        <Stat k="认可项目总数" v={scopes.length} tone="blue" />
        <Stat k="认可有效项目" v={validCount} tone="green" />
        <Stat k="盲样暂停签发" v={suspendedCount} tone={suspendedCount > 0 ? 'red' : 'gray'} />
        <Stat k="当前列表记录" v={rows.length} tone="aqua" />
      </div>

      <Card title="实验室认可与盲样闭环台账">
        {activeError && <div className="biz-alert biz-err">{activeError}</div>}
        <Tabs items={TAB_ITEMS} value={tab} onChange={setTab} />
        <Table columns={columns} rows={rows} loading={activeLoading} empty="暂无相关记录" />
      </Card>

      {open && (
        <Modal
          title={`新增${TAB_TITLE[tab]}`}
          onClose={() => setOpen(false)}
          footer={
            <>
              <Btn kind="soft" onClick={() => setOpen(false)}>
                取消
              </Btn>
              <Btn kind="pri" loading={busy} onClick={submitForm}>
                提交保存
              </Btn>
            </>
          }
        >
          <Field label="归属厂站" req>
            <PlantSelect
              plants={plants}
              all="请选择归属厂站"
              value={form.plantId}
              onChange={handlePlantChangeInModal}
            />
          </Field>

          {tab === 'scopes' && (
            <>
              <Field label="认可项目编号" req>
                <Input
                  value={form.scopeCode}
                  onChange={v => setField('scopeCode', v)}
                  placeholder="如 LA-CMA-001"
                />
              </Field>
              <Field label="检测项目名称" req>
                <Input
                  value={form.itemName}
                  onChange={v => setField('itemName', v)}
                  placeholder="如 化学需氧量（CODcr）"
                />
              </Field>
              <Field label="依据方法标准" req>
                <Input
                  value={form.methodStd}
                  onChange={v => setField('methodStd', v)}
                  placeholder="如 HJ 828-2017 重铬酸盐法"
                />
              </Field>
            </>
          )}

          {tab === 'blindTests' && (
            <>
              <Field label="关联认可项目" req>
                <Select
                  value={form.scopeId}
                  onChange={v => setField('scopeId', v)}
                  options={modalScopeOptions}
                  all="请选择认可项目"
                />
              </Field>
              <Field label="盲样考核编号" req>
                <Input
                  value={form.testNo}
                  onChange={v => setField('testNo', v)}
                  placeholder="如 BT-2026-001"
                />
              </Field>
              <Field label="Z 比分数" req hint="|Z|≤2 满意；2<|Z|<3 可疑；|Z|≥3 不满意并自动暂停签发">
                <Input
                  type="number"
                  step="0.01"
                  value={form.zScore}
                  onChange={v => setField('zScore', v)}
                />
              </Field>
            </>
          )}

          {tab === 'deviations' && (
            <>
              <Field label="关联认可项目" req>
                <Select
                  value={form.scopeId}
                  onChange={v => setField('scopeId', v)}
                  options={modalScopeOptions}
                  all="请选择认可项目"
                />
              </Field>
              <Field label="方法偏离单号" req>
                <Input
                  value={form.devNo}
                  onChange={v => setField('devNo', v)}
                  placeholder="如 MD-2026-001"
                />
              </Field>
              <Field label="偏离原因" req>
                <Area
                  rows={3}
                  value={form.reason}
                  onChange={v => setField('reason', v)}
                  placeholder="说明偏离国标方法的具体原因"
                />
              </Field>
              <Field label="临时质控措施" req>
                <Area
                  rows={3}
                  value={form.tempMeasure}
                  onChange={v => setField('tempMeasure', v)}
                  placeholder="说明同步开展的空白、加标回收或平行样质控措施"
                />
              </Field>
            </>
          )}

          {tab === 'resumes' && (
            <>
              <Field label="暂停签发项目" req hint="仅支持对盲样暂停签发项目发起恢复签发申请">
                <Select
                  value={form.scopeId}
                  onChange={v => setField('scopeId', v)}
                  options={modalScopeOptions}
                  all="请选择暂停签发项目"
                />
              </Field>
              <Field label="恢复申请单号" req>
                <Input
                  value={form.resumeNo}
                  onChange={v => setField('resumeNo', v)}
                  placeholder="如 RS-2026-001"
                />
              </Field>
              <Field label="整改与复测情况说明" req>
                <Area
                  rows={4}
                  value={form.rectifyDesc}
                  onChange={v => setField('rectifyDesc', v)}
                  placeholder="说明原因排查、纠正措施及暂停后合格盲样复测情况"
                />
              </Field>
            </>
          )}
        </Modal>
      )}
    </div>
  )
}
