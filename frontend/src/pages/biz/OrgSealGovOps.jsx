import React, { useEffect, useState } from 'react'
import {
  biz, useLoad, useAct, usePlants,
  Card, Stat, Tabs, Table, Btn, Modal, Field, Input, Area, Select, PlantSelect, FilterBar, Tag, toast,
  fmtN, fmtT,
} from './kit'

const ROOT = '/t81-auth-seal'
const TABS = [
  { k: 'seals', n: '印章双管台账' },
  { k: 'grants', n: '用印双签授权' },
  { k: 'useLogs', n: '核定用印流水' },
  { k: 'freezes', n: '审计冻结解封' },
]
const SEAL_TYPES = ['公章', '合同专用章', '财务专用章', '电子签章']
const ISSUE_TYPES = ['越权用印', '空白页用印', '双人保管缺失']

const STATUS_MAP = {
  在管正常: { label: '在管正常', tone: 'green' },
  审计冻结: { label: '审计冻结', tone: 'red' },
  已缴销: { label: '已缴销', tone: 'gray' },
  待双签: { label: '待双签', tone: 'orange' },
  已授权: { label: '已授权', tone: 'blue' },
  已用罄: { label: '已用罄', tone: 'gray' },
  已作废: { label: '已作废', tone: 'gray' },
  冻结待整改: { label: '冻结待整改', tone: 'red' },
  已解封: { label: '已解封', tone: 'green' },
}

const parseReqNum = v => (String(v ?? '').trim() === '' ? NaN : Number(v))

const renderStatus = value => {
  const item = STATUS_MAP[value]
  return <Tag c={item ? item.tone : 'gray'}>{item ? item.label : '未知状态'}</Tag>
}

export default function OrgSealGovOps() {
  const plants = usePlants()
  const [plantId, setPlantId] = useState('')
  const [tab, setTab] = useState('seals')
  const [modal, setModal] = useState('')
  const [form, setForm] = useState({})
  const [unfreezeTarget, setUnfreezeTarget] = useState(null)
  const [rectifyNote, setRectifyNote] = useState('')
  const [run, busy] = useAct()

  const sealsSt = useLoad(() => biz.get(ROOT + '/seals', { plantId }), [plantId])
  const grantsSt = useLoad(() => biz.get(ROOT + '/grants', { plantId }), [plantId])
  const useLogsSt = useLoad(() => biz.get(ROOT + '/use-logs', { plantId }), [plantId])
  const freezesSt = useLoad(() => biz.get(ROOT + '/freezes', { plantId }), [plantId])

  const states = { seals: sealsSt, grants: grantsSt, useLogs: useLogsSt, freezes: freezesSt }
  const seals = sealsSt.data?.list || []
  const grants = grantsSt.data?.list || []
  const useLogs = useLogsSt.data?.list || []
  const freezes = freezesSt.data?.list || []

  const reloadAll = () => {
    sealsSt.reload()
    grantsSt.reload()
    useLogsSt.reload()
    freezesSt.reload()
  }

  const plantName = id => plants.find(p => Number(p.id) === Number(id))?.name || '未命名厂站'
  const sealLabel = id => {
    const s = seals.find(x => Number(x.id) === Number(id))
    return s ? s.sealCode + ' · ' + s.sealName : ('印章#' + Number(id || 0))
  }
  const grantLabel = id => {
    const g = grants.find(x => Number(x.id) === Number(id))
    return g ? g.grantNo + ' · ' + g.docTitle : ('授权#' + Number(id || 0))
  }

  const openModal = kind => {
    const defaultPlant = String(plantId || plants[0]?.id || '')
    if (kind === 'seals') {
      setForm({
        plantId: defaultPlant,
        sealCode: '',
        sealName: '',
        sealType: SEAL_TYPES[0],
        custodianA: '',
        custodianB: '',
      })
    } else if (kind === 'grants') {
      setForm({
        plantId: defaultPlant,
        sealId: '',
        grantNo: '',
        docTitle: '',
        maxUses: '3',
      })
    } else if (kind === 'useLogs') {
      setForm({
        plantId: defaultPlant,
        grantId: '',
        logNo: '',
        useCount: '1',
        docHash: '',
      })
    } else if (kind === 'freezes') {
      setForm({
        plantId: defaultPlant,
        sealId: '',
        freezeNo: '',
        issueType: ISSUE_TYPES[0],
        detail: '',
      })
    }
    setModal(kind)
  }

  useEffect(() => {
    if (modal && !form.plantId && plants.length > 0) {
      const pid = String(plantId || plants[0]?.id || '')
      if (pid) setForm(prev => (prev.plantId ? prev : { ...prev, plantId: pid }))
    }
  }, [modal, form.plantId, plants, plantId])

  const handleSubmit = async () => {
    const pid = parseReqNum(form.plantId)
    if (!Number.isInteger(pid) || pid <= 0) {
      toast.err('请选择归属厂站')
      return
    }
    const ok = await run(async () => {
      if (modal === 'seals') {
        await biz.post(ROOT + '/seals', {
          plantId: pid,
          sealCode: (form.sealCode || '').trim(),
          sealName: (form.sealName || '').trim(),
          sealType: form.sealType,
          custodianA: (form.custodianA || '').trim(),
          custodianB: (form.custodianB || '').trim(),
        })
      } else if (modal === 'grants') {
        const sealId = parseReqNum(form.sealId)
        if (!Number.isInteger(sealId) || sealId <= 0) {
          throw new Error('请选择关联在管正常印章')
        }
        const maxUses = parseReqNum(form.maxUses)
        if (!Number.isInteger(maxUses) || maxUses <= 0) {
          throw new Error('核定最大用印次数必须为正整数')
        }
        await biz.post(ROOT + '/grants', {
          plantId: pid,
          sealId,
          grantNo: (form.grantNo || '').trim(),
          docTitle: (form.docTitle || '').trim(),
          maxUses,
        })
      } else if (modal === 'useLogs') {
        const grantId = parseReqNum(form.grantId)
        if (!Number.isInteger(grantId) || grantId <= 0) {
          throw new Error('请选择关联已双签授权单')
        }
        const useCount = parseReqNum(form.useCount)
        if (!Number.isInteger(useCount) || useCount <= 0) {
          throw new Error('本次用印次数必须为正整数')
        }
        const selectedGrant = grants.find(g => Number(g.id) === grantId)
        await biz.post(ROOT + '/use-logs', {
          plantId: pid,
          sealId: selectedGrant ? Number(selectedGrant.sealId) : 0,
          grantId,
          logNo: (form.logNo || '').trim(),
          useCount,
          docHash: (form.docHash || '').trim(),
        })
      } else if (modal === 'freezes') {
        const sealId = parseReqNum(form.sealId)
        if (!Number.isInteger(sealId) || sealId <= 0) {
          throw new Error('请选择涉事印章')
        }
        await biz.post(ROOT + '/freezes', {
          plantId: pid,
          sealId,
          freezeNo: (form.freezeNo || '').trim(),
          issueType: form.issueType,
          detail: (form.detail || '').trim(),
        })
      }
    }, '保存成功')
    if (ok) {
      setModal('')
      reloadAll()
    }
  }

  const handleApproveGrant = async row => {
    const ok = await run(() => biz.put(ROOT + '/grants/' + Number(row.id) + '/approve', {}), '异人双签授权成功')
    if (ok) reloadAll()
  }

  const openUnfreezeModal = row => {
    setUnfreezeTarget(row)
    setRectifyNote('')
  }

  const handleConfirmUnfreeze = async () => {
    if (!unfreezeTarget) return
    const note = (rectifyNote || '').trim()
    if (!note) {
      toast.err('请填写整改核验说明')
      return
    }
    const ok = await run(
      () => biz.put(ROOT + '/freezes/' + Number(unfreezeTarget.id) + '/unfreeze', { rectifyNote: note }),
      '审计解封复核完成',
    )
    if (ok) {
      setUnfreezeTarget(null)
      setRectifyNote('')
      reloadAll()
    }
  }

  const plantSeals = seals.filter(s => !form.plantId || Number(s.plantId) === Number(form.plantId))
  const plantActiveSeals = plantSeals.filter(s => s.status === '在管正常')
  const plantApprovedGrants = grants.filter(
    g => (!form.plantId || Number(g.plantId) === Number(form.plantId)) && g.status === '已授权' && Number(g.remainingUses) > 0,
  )

  const activeSealCount = seals.filter(s => s.status === '在管正常').length
  const frozenSealCount = seals.filter(s => s.status === '审计冻结').length
  const pendingGrantCount = grants.filter(g => g.status === '待双签').length
  const totalUseCount = useLogs.reduce((acc, item) => acc + (Number(item.useCount) || 0), 0)

  const columnsMap = {
    seals: [
      { k: 'plantId', t: '归属厂站', r: row => plantName(row.plantId) },
      { k: 'sealCode', t: '印章编号' },
      { k: 'sealName', t: '印章名称' },
      { k: 'sealType', t: '印章类型' },
      { k: 'custodianA', t: 'A角保管人' },
      { k: 'custodianB', t: 'B角保管人' },
      { k: 'status', t: '在管状态', r: row => renderStatus(row.status) },
    ],
    grants: [
      { k: 'plantId', t: '归属厂站', r: row => plantName(row.plantId) },
      { k: 'grantNo', t: '授权单号' },
      { k: 'sealId', t: '关联印章', r: row => sealLabel(row.sealId) },
      { k: 'docTitle', t: '用印文件标题' },
      { k: 'maxUses', t: '核定次数', num: true, r: row => fmtN(Number(row.maxUses) || 0, 0) },
      { k: 'remainingUses', t: '剩余次数', num: true, r: row => fmtN(Number(row.remainingUses) || 0, 0) },
      { k: 'applicant', t: '申请人', r: row => row.applicant || '--' },
      { k: 'approver', t: '双签审批人', r: row => row.approver || '--' },
      { k: 'approvedAt', t: '双签时间', r: row => fmtT(row.approvedAt) },
      { k: 'status', t: '授权状态', r: row => renderStatus(row.status) },
      {
        k: 'op',
        t: '操作',
        r: row => row.status === '待双签'
          ? <Btn sm kind="pri" loading={busy} onClick={() => handleApproveGrant(row)}>异人双签授权</Btn>
          : '--',
      },
    ],
    useLogs: [
      { k: 'plantId', t: '归属厂站', r: row => plantName(row.plantId) },
      { k: 'logNo', t: '用印流水号' },
      { k: 'sealId', t: '使用印章', r: row => sealLabel(row.sealId) },
      { k: 'grantId', t: '关联授权单', r: row => grantLabel(row.grantId) },
      { k: 'useCount', t: '本次用印次数', num: true, r: row => fmtN(Number(row.useCount) || 0, 0) },
      { k: 'docHash', t: '文件摘要哈希' },
      { k: 'operator', t: '用印操作人', r: row => row.operator || '--' },
      { k: 'usedAt', t: '用印时间', r: row => fmtT(row.usedAt) },
    ],
    freezes: [
      { k: 'plantId', t: '归属厂站', r: row => plantName(row.plantId) },
      { k: 'freezeNo', t: '冻结单号' },
      { k: 'sealId', t: '涉事印章', r: row => sealLabel(row.sealId) },
      { k: 'issueType', t: '违规类型' },
      { k: 'detail', t: '违规事实说明' },
      { k: 'reporter', t: '上报审计人', r: row => row.reporter || '--' },
      { k: 'occurredAt', t: '事发时间', r: row => fmtT(row.occurredAt) },
      { k: 'unfreezer', t: '解封复核人', r: row => row.unfreezer || '--' },
      { k: 'rectifyNote', t: '整改说明', r: row => row.rectifyNote || '--' },
      { k: 'unfrozenAt', t: '解封时间', r: row => fmtT(row.unfrozenAt) },
      { k: 'status', t: '审计状态', r: row => renderStatus(row.status) },
      {
        k: 'op',
        t: '操作',
        r: row => row.status === '冻结待整改'
          ? <Btn sm kind="ok" loading={busy} onClick={() => openUnfreezeModal(row)}>异人审计解封</Btn>
          : '已解封',
      },
    ],
  }

  const rowsMap = { seals, grants, useLogs, freezes }
  const currentSt = states[tab]
  const actionLabel = {
    seals: '新增双管印章',
    grants: '发起用印授权',
    useLogs: '登记核定用印',
    freezes: '发起审计冻结',
  }

  return (
    <div className="biz-page">
      <div className="biz-page-hd">
        <div>
          <h2>集团电子印章与实物印模合规管控</h2>
          <p>双人保管台账建档、用印申请异人双签授权、核定次数原子扣减留痕及越权用印审计冻结与异人解封</p>
        </div>
      </div>

      <div className="biz-stats">
        <Stat k="在管正常印章" v={fmtN(activeSealCount, 0)} unit="枚" tone="blue" />
        <Stat k="审计冻结印章" v={fmtN(frozenSealCount, 0)} unit="枚" tone="red" />
        <Stat k="待双签授权单" v={fmtN(pendingGrantCount, 0)} unit="笔" tone="orange" />
        <Stat k="累计核定用印" v={fmtN(totalUseCount, 0)} unit="次" tone="green" />
      </div>

      <FilterBar right={<Btn onClick={reloadAll}>刷新数据</Btn>}>
        <PlantSelect plants={plants} value={plantId} onChange={setPlantId} />
      </FilterBar>

      <Tabs items={TABS} value={tab} onChange={setTab} />

      <Card
        title={TABS.find(item => item.k === tab)?.n || '印章合规台账'}
        ext={<Btn kind="pri" onClick={() => openModal(tab)}>{actionLabel[tab]}</Btn>}
      >
        {currentSt.error && (
          <div className="biz-alert biz-err" role="alert">
            加载失败：{currentSt.error}
            <Btn sm onClick={currentSt.reload}>重试</Btn>
          </div>
        )}
        <Table
          loading={currentSt.loading}
          columns={columnsMap[tab]}
          rows={rowsMap[tab]}
          empty="暂无相关印章管控记录"
        />
      </Card>

      {modal && (
        <Modal
          title={actionLabel[modal] || '新增记录'}
          onClose={() => !busy && setModal('')}
          footer={(
            <>
              <Btn onClick={() => setModal('')} disabled={busy}>取消</Btn>
              <Btn kind="pri" loading={busy} onClick={handleSubmit}>提交保存</Btn>
            </>
          )}
        >
          <Field label="归属厂站" req>
            <PlantSelect
              all="请选择归属厂站"
              plants={plants}
              value={form.plantId || ''}
              onChange={v => setForm(prev => ({ ...prev, plantId: v, sealId: '', grantId: '' }))}
            />
          </Field>

          {modal === 'seals' && (
            <>
              <Field label="印章编号" req>
                <Input value={form.sealCode} onChange={v => setForm(prev => ({ ...prev, sealCode: v }))} placeholder="如 AS-SEAL-P01-03" />
              </Field>
              <Field label="印章名称" req>
                <Input value={form.sealName} onChange={v => setForm(prev => ({ ...prev, sealName: v }))} placeholder="请输入电子印章或实物印模全称" />
              </Field>
              <Field label="印章类型" req>
                <Select
                  value={form.sealType}
                  onChange={v => setForm(prev => ({ ...prev, sealType: v }))}
                  options={SEAL_TYPES.map(item => ({ v: item, n: item }))}
                />
              </Field>
              <Field label="A角保管人" req>
                <Input value={form.custodianA} onChange={v => setForm(prev => ({ ...prev, custodianA: v }))} placeholder="请输入A角保管人姓名" />
              </Field>
              <Field label="B角保管人" req hint="双人保管铁律：A角与B角保管人必须为不同人员">
                <Input value={form.custodianB} onChange={v => setForm(prev => ({ ...prev, custodianB: v }))} placeholder="请输入B角保管人姓名" />
              </Field>
            </>
          )}

          {modal === 'grants' && (
            <>
              <Field label="授权单号" req>
                <Input value={form.grantNo} onChange={v => setForm(prev => ({ ...prev, grantNo: v }))} placeholder="如 AS-GRANT-P01-03" />
              </Field>
              <Field label="关联在管印章" req hint="仅在管正常印章可发起用印授权申请">
                <Select
                  value={form.sealId}
                  onChange={v => setForm(prev => ({ ...prev, sealId: v }))}
                  options={[
                    { v: '', n: '请选择在管正常印章' },
                    ...plantActiveSeals.map(s => ({ v: String(s.id), n: s.sealCode + ' · ' + s.sealName + '（' + s.sealType + '）' })),
                  ]}
                />
              </Field>
              <Field label="用印文件标题" req>
                <Input value={form.docTitle} onChange={v => setForm(prev => ({ ...prev, docTitle: v }))} placeholder="请输入待用印文件或合同标题" />
              </Field>
              <Field label="核定最大用印次数" req>
                <Input type="number" min="1" max="10000" step="1" value={form.maxUses} onChange={v => setForm(prev => ({ ...prev, maxUses: v }))} />
              </Field>
            </>
          )}

          {modal === 'useLogs' && (
            <>
              <Field label="用印流水号" req>
                <Input value={form.logNo} onChange={v => setForm(prev => ({ ...prev, logNo: v }))} placeholder="如 AS-USE-P01-02" />
              </Field>
              <Field label="关联已双签授权单" req hint="仅已双签生效且剩余次数大于0的授权单可执行核定用印">
                <Select
                  value={form.grantId}
                  onChange={v => setForm(prev => ({ ...prev, grantId: v }))}
                  options={[
                    { v: '', n: '请选择已授权单据' },
                    ...plantApprovedGrants.map(g => ({
                      v: String(g.id),
                      n: g.grantNo + ' · ' + g.docTitle + '（剩余 ' + (Number(g.remainingUses) || 0) + ' 次）',
                    })),
                  ]}
                />
              </Field>
              <Field label="本次用印次数" req hint="服务端原子扣减剩余次数，归零自动标记为已用罄">
                <Input type="number" min="1" step="1" value={form.useCount} onChange={v => setForm(prev => ({ ...prev, useCount: v }))} />
              </Field>
              <Field label="用印文件摘要哈希" req>
                <Input value={form.docHash} onChange={v => setForm(prev => ({ ...prev, docHash: v }))} placeholder="请输入文件 SHA-256 摘要或归档防伪码" />
              </Field>
            </>
          )}

          {modal === 'freezes' && (
            <>
              <Field label="冻结单号" req>
                <Input value={form.freezeNo} onChange={v => setForm(prev => ({ ...prev, freezeNo: v }))} placeholder="如 AS-FRZ-P01-02" />
              </Field>
              <Field label="涉事印章" req hint="提交冻结后印章立即切换为审计冻结，阻断一切已授权用印">
                <Select
                  value={form.sealId}
                  onChange={v => setForm(prev => ({ ...prev, sealId: v }))}
                  options={[
                    { v: '', n: '请选择涉事印章' },
                    ...plantSeals.filter(s => s.status !== '已缴销').map(s => ({ v: String(s.id), n: s.sealCode + ' · ' + s.sealName + '（' + s.status + '）' })),
                  ]}
                />
              </Field>
              <Field label="违规类型" req>
                <Select
                  value={form.issueType}
                  onChange={v => setForm(prev => ({ ...prev, issueType: v }))}
                  options={ISSUE_TYPES.map(item => ({ v: item, n: item }))}
                />
              </Field>
              <Field label="违规事实说明" req full>
                <Area rows={3} value={form.detail} onChange={v => setForm(prev => ({ ...prev, detail: v }))} placeholder="请详述越权用印、空白页用印或双人保管缺失事实" />
              </Field>
            </>
          )}
        </Modal>
      )}

      {unfreezeTarget && (
        <Modal
          title={'审计解封复核 · ' + (unfreezeTarget.freezeNo || '')}
          onClose={() => !busy && setUnfreezeTarget(null)}
          footer={(
            <>
              <Btn onClick={() => setUnfreezeTarget(null)} disabled={busy}>取消</Btn>
              <Btn kind="ok" loading={busy} onClick={handleConfirmUnfreeze}>确认异人解封</Btn>
            </>
          )}
        >
          <Field label="涉事印章">
            <Input value={sealLabel(unfreezeTarget.sealId)} disabled onChange={() => {}} />
          </Field>
          <Field label="违规类型">
            <Input value={unfreezeTarget.issueType || '--'} disabled onChange={() => {}} />
          </Field>
          <Field label="整改验收说明" req full hint="须由非上报人完成整改复核，且印章名下全部冻结整改完毕后方可恢复在管正常">
            <Area
              rows={4}
              value={rectifyNote}
              onChange={setRectifyNote}
              placeholder="请填写整改闭环措施、追责情况与双人保管复核结论"
            />
          </Field>
        </Modal>
      )}
    </div>
  )
}
