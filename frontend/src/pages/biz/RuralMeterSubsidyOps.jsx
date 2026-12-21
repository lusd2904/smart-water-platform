import React, { useEffect, useMemo, useState } from 'react'
import {
  Area,
  Btn,
  Card,
  Field,
  FilterBar,
  Input,
  Modal,
  PlantSelect,
  Select,
  Stat,
  Table,
  Tabs,
  Tag,
  biz,
  fmtN,
  fmtT,
  thisMonth,
  toast,
  useAct,
  useLoad,
  usePlants,
} from './kit'

const STATUS_LABEL = {
  在用: '在用',
  停用: '停用',
  异常: '异常',
  正常: '正常',
  超差待复核: '超差待复核',
  已复核归因: '已复核归因',
  待核销: '待核销',
  已核销: '已核销',
  待审批: '待审批',
  已拨付: '已拨付',
}

const STATUS_TONE = {
  在用: 'green',
  停用: 'gray',
  异常: 'red',
  正常: 'green',
  超差待复核: 'red',
  已复核归因: 'blue',
  待核销: 'orange',
  已核销: 'green',
  待审批: 'orange',
  已拨付: 'green',
}

const RELIEF_TYPES = [
  { v: '低保', n: '低保' },
  { v: '特困', n: '特困' },
  { v: '重残', n: '重残' },
]

const showStatus = s => STATUS_LABEL[s] || '其他状态'

export default function RuralMeterSubsidyOps() {
  const plants = usePlants()
  const [plantId, setPlantId] = useState('')
  const [tab, setTab] = useState('villages')
  const [modal, setModal] = useState('')
  const [run, busy] = useAct()

  const villagesSt = useLoad(() => biz.get('/t76-rural-meter/villages', { plantId }), [plantId])
  const nrwSt = useLoad(() => biz.get('/t76-rural-meter/nrw-logs', { plantId }), [plantId])
  const reliefSt = useLoad(() => biz.get('/t76-rural-meter/reliefs', { plantId }), [plantId])
  const powerSt = useLoad(() => biz.get('/t76-rural-meter/power-subs', { plantId }), [plantId])

  const villages = villagesSt.data?.list || []
  const nrwLogs = nrwSt.data?.list || []
  const reliefs = reliefSt.data?.list || []
  const powerSubs = powerSt.data?.list || []

  const reloadAll = () => {
    villagesSt.reload()
    nrwSt.reload()
    reliefSt.reload()
    powerSt.reload()
  }

  const [form, setForm] = useState({
    plantId: '',
    villageCode: '',
    townName: '',
    villageName: '',
    masterMeterNo: '',
    householdCount: '100',
    villageId: '',
    logNo: '',
    periodMonth: thisMonth(),
    supplyM3: '',
    billedM3: '',
    reviewLogId: '',
    reviewNote: '',
    reliefNo: '',
    householdNo: '',
    householdName: '',
    reliefType: '低保',
    amountYuan: '',
    subNo: '',
    powerKwh: '',
    normalFeeYuan: '',
    subsidyYuan: '',
  })

  const setField = (k, v) => setForm(prev => ({ ...prev, [k]: v }))

  const villageMap = useMemo(() => {
    const m = {}
    villages.forEach(v => {
      m[v.id] = `${v.townName || ''}${v.villageName ? ' · ' + v.villageName : ''}`
    })
    return m
  }, [villages])

  const plantVillages = useMemo(() => {
    const pid = Number(form.plantId)
    return villages.filter(v => !pid || Number(v.plantId) === pid)
  }, [villages, form.plantId])

  const villageOptions = useMemo(
    () => [
      { v: '', n: '请选择行政村总表' },
      ...plantVillages.map(v => ({
        v: String(v.id),
        n: String(`${v.villageCode} - ${v.townName}${v.villageName}`),
      })),
    ],
    [plantVillages],
  )

  const stats = useMemo(() => {
    const highAlertCnt = nrwLogs.filter(x => x.status === '超差待复核').length
    const pendingReliefYuan = reliefs
      .filter(x => x.status === '待核销')
      .reduce((acc, x) => acc + Number(x.amountYuan || 0), 0)
    const pendingPowerYuan = powerSubs
      .filter(x => x.status === '待审批')
      .reduce((acc, x) => acc + Number(x.subsidyYuan || 0), 0)
    return {
      villageCount: villages.length,
      highAlertCnt,
      pendingReliefYuan,
      pendingPowerYuan,
    }
  }, [villages, nrwLogs, reliefs, powerSubs])

  const openModal = kind => {
    const defPlant = String(plantId || plants[0]?.id || '')
    setForm({
      plantId: defPlant,
      villageCode: '',
      townName: '',
      villageName: '',
      masterMeterNo: '',
      householdCount: '100',
      villageId: '',
      logNo: '',
      periodMonth: thisMonth(),
      supplyM3: '',
      billedM3: '',
      reviewLogId: '',
      reviewNote: '',
      reliefNo: '',
      householdNo: '',
      householdName: '',
      reliefType: '低保',
      amountYuan: '',
      subNo: '',
      powerKwh: '',
      normalFeeYuan: '',
      subsidyYuan: '',
    })
    setModal(kind)
  }

  const openReviewModal = row => {
    setForm(prev => ({
      ...prev,
      reviewLogId: String(row.id),
      reviewNote: '',
    }))
    setModal('reviewNrw')
  }

  useEffect(() => {
    if (modal && modal !== 'reviewNrw' && !form.plantId && plants.length > 0) {
      setForm(prev => (prev.plantId ? prev : { ...prev, plantId: String(plantId || plants[0].id) }))
    }
  }, [modal, form.plantId, plants, plantId])

  const handleSubmit = async () => {
    if (modal === 'reviewNrw') {
      if (!form.reviewNote.trim()) {
        toast.err('请填写超差红牌归因说明')
        return
      }
      const ok = await run(
        () => biz.put('/t76-rural-meter/nrw-logs/' + form.reviewLogId + '/review', { reviewNote: form.reviewNote.trim() }),
        '超差记录已复核归因',
      )
      if (ok) {
        setModal('')
        reloadAll()
      }
      return
    }

    const pid = Number(form.plantId)
    if (!pid) {
      toast.err('请先选择归属厂站')
      return
    }

    let ok
    if (modal === 'village') {
      ok = await run(
        () =>
          biz.post('/t76-rural-meter/villages', {
            plantId: pid,
            villageCode: form.villageCode.trim(),
            townName: form.townName.trim(),
            villageName: form.villageName.trim(),
            masterMeterNo: form.masterMeterNo.trim(),
            householdCount: Number(form.householdCount),
          }),
        '村级总分表台账已建档',
      )
    } else if (modal === 'nrw') {
      ok = await run(
        () =>
          biz.post('/t76-rural-meter/nrw-logs', {
            plantId: pid,
            villageId: Number(form.villageId),
            logNo: form.logNo.trim(),
            periodMonth: form.periodMonth.trim(),
            supplyM3: Number(form.supplyM3),
            billedM3: Number(form.billedM3),
          }),
        '月度产销差核算已登记',
      )
    } else if (modal === 'relief') {
      ok = await run(
        () =>
          biz.post('/t76-rural-meter/reliefs', {
            plantId: pid,
            reliefNo: form.reliefNo.trim(),
            householdNo: form.householdNo.trim(),
            householdName: form.householdName.trim(),
            periodMonth: form.periodMonth.trim(),
            reliefType: form.reliefType,
            amountYuan: Number(form.amountYuan),
          }),
        '水费减免申请已登记',
      )
    } else if (modal === 'power') {
      ok = await run(
        () =>
          biz.post('/t76-rural-meter/power-subs', {
            plantId: pid,
            subNo: form.subNo.trim(),
            periodMonth: form.periodMonth.trim(),
            powerKwh: Number(form.powerKwh),
            normalFeeYuan: Number(form.normalFeeYuan),
            subsidyYuan: Number(form.subsidyYuan),
          }),
        '优惠电价补贴申报已提交',
      )
    }

    if (ok) {
      setModal('')
      reloadAll()
    }
  }

  const handleVerifyRelief = async row => {
    const ok = await run(() => biz.put('/t76-rural-meter/reliefs/' + row.id + '/verify', {}), '水费减免已核销')
    if (ok) reloadAll()
  }

  const handleApprovePower = async row => {
    const ok = await run(() => biz.put('/t76-rural-meter/power-subs/' + row.id + '/approve', {}), '电价补贴已双签拨付')
    if (ok) reloadAll()
  }

  const villageCols = [
    { k: 'villageCode', t: '村级编码' },
    { k: 'townName', t: '乡镇名称' },
    { k: 'villageName', t: '行政村' },
    { k: 'masterMeterNo', t: '进村总表号' },
    { k: 'householdCount', t: '用水户数', num: true, r: r => fmtN(r.householdCount, 0) },
    {
      k: 'status',
      t: '状态',
      r: r => <Tag c={STATUS_TONE[r.status] || 'gray'}>{showStatus(r.status)}</Tag>,
    },
  ]

  const nrwCols = [
    { k: 'logNo', t: '核算单号' },
    { k: 'periodMonth', t: '核算月份' },
    { k: 'villageId', t: '行政村', r: r => villageMap[r.villageId] || `村表 #${r.villageId}` },
    { k: 'supplyM3', t: '进村供水量(m³)', num: true, r: r => fmtN(r.supplyM3) },
    { k: 'billedM3', t: '分表计费量(m³)', num: true, r: r => fmtN(r.billedM3) },
    {
      k: 'nrwPct',
      t: '产销差率(%)',
      num: true,
      r: r => (
        <span style={r.highAlert ? { color: '#ef4444', fontWeight: 600 } : undefined}>
          {fmtN(r.nrwPct)}%
        </span>
      ),
    },
    { k: 'operator', t: '填报人' },
    { k: 'recordedAt', t: '核算时间', r: r => fmtT(r.recordedAt) },
    {
      k: 'status',
      t: '状态',
      r: r => <Tag c={STATUS_TONE[r.status] || 'gray'}>{showStatus(r.status)}</Tag>,
    },
    {
      k: 'op',
      t: '操作',
      r: r =>
        r.status === '超差待复核' ? (
          <Btn sm kind="danger" loading={busy} onClick={() => openReviewModal(r)}>
            红牌复核
          </Btn>
        ) : r.reviewNote ? (
          <span className="biz-muted">{r.reviewNote}</span>
        ) : null,
    },
  ]

  const reliefCols = [
    { k: 'reliefNo', t: '减免单号' },
    { k: 'periodMonth', t: '减免月份' },
    { k: 'householdNo', t: '户号' },
    { k: 'householdName', t: '户主姓名' },
    { k: 'reliefType', t: '减免类别', r: r => <Tag c="blue">{r.reliefType || '其他'}</Tag> },
    { k: 'amountYuan', t: '减免金额(元)', num: true, r: r => fmtN(r.amountYuan) },
    { k: 'applicant', t: '申请人' },
    { k: 'reviewer', t: '核销人', r: r => r.reviewer || '--' },
    { k: 'verifiedAt', t: '核销时间', r: r => fmtT(r.verifiedAt) },
    {
      k: 'status',
      t: '状态',
      r: r => <Tag c={STATUS_TONE[r.status] || 'gray'}>{showStatus(r.status)}</Tag>,
    },
    {
      k: 'op',
      t: '操作',
      r: r =>
        r.status === '待核销' ? (
          <Btn sm kind="ok" loading={busy} onClick={() => handleVerifyRelief(r)}>
            异人核销
          </Btn>
        ) : null,
    },
  ]

  const powerCols = [
    { k: 'subNo', t: '补贴单号' },
    { k: 'periodMonth', t: '补贴月份' },
    { k: 'powerKwh', t: '用电量(kWh)', num: true, r: r => fmtN(r.powerKwh) },
    { k: 'normalFeeYuan', t: '原电费(元)', num: true, r: r => fmtN(r.normalFeeYuan) },
    { k: 'subsidyYuan', t: '补贴金额(元)', num: true, r: r => fmtN(r.subsidyYuan) },
    { k: 'creator', t: '申报人' },
    { k: 'approver', t: '审批拨付人', r: r => r.approver || '--' },
    { k: 'approvedAt', t: '拨付时间', r: r => fmtT(r.approvedAt) },
    {
      k: 'status',
      t: '状态',
      r: r => <Tag c={STATUS_TONE[r.status] || 'gray'}>{showStatus(r.status)}</Tag>,
    },
    {
      k: 'op',
      t: '操作',
      r: r =>
        r.status === '待审批' ? (
          <Btn sm kind="pri" loading={busy} onClick={() => handleApprovePower(r)}>
            双签拨付
          </Btn>
        ) : null,
    },
  ]

  const tabItems = [
    { k: 'villages', n: '村级总分表台账', c: villages.length },
    { k: 'nrw', n: '月度产销差核算', c: stats.highAlertCnt || undefined },
    { k: 'reliefs', n: '低保特困水费减免', c: reliefs.length },
    { k: 'power', n: '水厂优惠电价补贴', c: powerSubs.length },
  ]

  const activeSt = tab === 'villages' ? villagesSt : tab === 'nrw' ? nrwSt : tab === 'reliefs' ? reliefSt : powerSt
  const activeCols = tab === 'villages' ? villageCols : tab === 'nrw' ? nrwCols : tab === 'reliefs' ? reliefCols : powerCols
  const activeRows = tab === 'villages' ? villages : tab === 'nrw' ? nrwLogs : tab === 'reliefs' ? reliefs : powerSubs

  const modalTitle =
    modal === 'village'
      ? '新增村级供水总分表'
      : modal === 'nrw'
        ? '登记月度产销差核算'
        : modal === 'reviewNrw'
          ? '超差红牌异人复核归因'
          : modal === 'relief'
            ? '登记低保/特困水费减免'
            : '申报农村水厂优惠电价补贴'

  return (
    <div className="biz-page">
      <div className="biz-page-hd">
        <div>
          <h2 className="biz-page-t">村级供水计量产销差与补贴运营</h2>
          <p className="biz-muted">
            村级总分表建档、月度产销差核算（超 25% 红牌复核）、低保/特困水费防重核销与水厂优惠电价双签拨付
          </p>
        </div>
        <div style={{ display: 'flex', gap: 8 }}>
          {tab === 'villages' && (
            <Btn kind="pri" onClick={() => openModal('village')}>
              + 新增村级总表
            </Btn>
          )}
          {tab === 'nrw' && (
            <Btn kind="pri" onClick={() => openModal('nrw')}>
              + 登记产销差核算
            </Btn>
          )}
          {tab === 'reliefs' && (
            <Btn kind="pri" onClick={() => openModal('relief')}>
              + 新增水费减免
            </Btn>
          )}
          {tab === 'power' && (
            <Btn kind="pri" onClick={() => openModal('power')}>
              + 申报电价补贴
            </Btn>
          )}
        </div>
      </div>

      <FilterBar
        right={
          <Btn sm kind="soft" onClick={reloadAll}>
            刷新
          </Btn>
        }
      >
        <PlantSelect plants={plants} value={plantId} onChange={setPlantId} />
      </FilterBar>

      <div className="biz-stats">
        <Stat k="村级总分表" v={stats.villageCount} unit="座" tone="blue" />
        <Stat
          k="超25%红牌待复核"
          v={stats.highAlertCnt}
          unit="条"
          tone={stats.highAlertCnt > 0 ? 'red' : 'green'}
          color={stats.highAlertCnt > 0 ? '#ef4444' : undefined}
        />
        <Stat k="待核销水费减免" v={fmtN(stats.pendingReliefYuan)} unit="元" tone="orange" />
        <Stat k="待审批电价补贴" v={fmtN(stats.pendingPowerYuan)} unit="元" tone="purple" />
      </div>

      <Card title="农水计量与政策补贴台账">
        {activeSt.error && <div className="biz-alert biz-err">{activeSt.error}</div>}
        <Tabs items={tabItems} value={tab} onChange={setTab} />
        <Table columns={activeCols} rows={activeRows} loading={activeSt.loading} empty="暂无业务记录" />
      </Card>

      {modal && (
        <Modal
          title={modalTitle}
          onClose={() => setModal('')}
          footer={
            <>
              <Btn kind="soft" onClick={() => setModal('')}>
                取消
              </Btn>
              <Btn kind="pri" loading={busy} onClick={handleSubmit}>
                提交
              </Btn>
            </>
          }
        >
          {modal === 'reviewNrw' ? (
            <Field label="红牌归因与整改说明" req>
              <Area
                rows={4}
                value={form.reviewNote}
                onChange={v => setField('reviewNote', v)}
                placeholder="请说明产销差超 25% 的漏损排查原因及处置措施"
              />
            </Field>
          ) : (
            <>
              <Field label="归属厂站" req>
                <PlantSelect
                  all="请选择归属厂站"
                  plants={plants}
                  value={form.plantId}
                  onChange={v => setForm(prev => ({ ...prev, plantId: v, villageId: '' }))}
                />
              </Field>

              {modal === 'village' && (
                <>
                  <Field label="村级编码" req>
                    <Input value={form.villageCode} onChange={v => setField('villageCode', v)} placeholder="例如 RM-V-003" />
                  </Field>
                  <Field label="所属乡镇" req>
                    <Input value={form.townName} onChange={v => setField('townName', v)} placeholder="例如 青山镇" />
                  </Field>
                  <Field label="行政村名称" req>
                    <Input value={form.villageName} onChange={v => setField('villageName', v)} placeholder="例如 溪口行政村" />
                  </Field>
                  <Field label="进村总表编号" req>
                    <Input value={form.masterMeterNo} onChange={v => setField('masterMeterNo', v)} placeholder="例如 ZM-2026-003" />
                  </Field>
                  <Field label="挂接用水户数" req>
                    <Input type="number" value={form.householdCount} onChange={v => setField('householdCount', v)} />
                  </Field>
                </>
              )}

              {modal === 'nrw' && (
                <>
                  <Field label="所属行政村总表" req>
                    <Select value={form.villageId} onChange={v => setField('villageId', v)} options={villageOptions} />
                  </Field>
                  <Field label="核算单号" req>
                    <Input value={form.logNo} onChange={v => setField('logNo', v)} placeholder="例如 RM-NRW-202612-01" />
                  </Field>
                  <Field label="核算月份" req>
                    <Input type="month" value={form.periodMonth} onChange={v => setField('periodMonth', v)} />
                  </Field>
                  <Field label="进村供水量（m³）" req>
                    <Input type="number" value={form.supplyM3} onChange={v => setField('supplyM3', v)} />
                  </Field>
                  <Field label="分表计费水量（m³）" req>
                    <Input type="number" value={form.billedM3} onChange={v => setField('billedM3', v)} />
                  </Field>
                </>
              )}

              {modal === 'relief' && (
                <>
                  <Field label="减免单号" req>
                    <Input value={form.reliefNo} onChange={v => setField('reliefNo', v)} placeholder="例如 RM-RL-202612-01" />
                  </Field>
                  <Field label="减免月份" req>
                    <Input type="month" value={form.periodMonth} onChange={v => setField('periodMonth', v)} />
                  </Field>
                  <Field label="用水户号" req>
                    <Input value={form.householdNo} onChange={v => setField('householdNo', v)} placeholder="同户同月仅可登记一次" />
                  </Field>
                  <Field label="户主姓名" req>
                    <Input value={form.householdName} onChange={v => setField('householdName', v)} />
                  </Field>
                  <Field label="减免类别" req>
                    <Select value={form.reliefType} onChange={v => setField('reliefType', v)} options={RELIEF_TYPES} />
                  </Field>
                  <Field label="减免金额（元）" req>
                    <Input type="number" value={form.amountYuan} onChange={v => setField('amountYuan', v)} />
                  </Field>
                </>
              )}

              {modal === 'power' && (
                <>
                  <Field label="补贴单号" req>
                    <Input value={form.subNo} onChange={v => setField('subNo', v)} placeholder="例如 RM-PS-202612-01" />
                  </Field>
                  <Field label="申报月份" req hint="该厂站当月须已完成至少一条村级产销差核算">
                    <Input type="month" value={form.periodMonth} onChange={v => setField('periodMonth', v)} />
                  </Field>
                  <Field label="月度用电量（kWh）" req>
                    <Input type="number" value={form.powerKwh} onChange={v => setField('powerKwh', v)} />
                  </Field>
                  <Field label="原目录电费（元）" req>
                    <Input type="number" value={form.normalFeeYuan} onChange={v => setField('normalFeeYuan', v)} />
                  </Field>
                  <Field label="申请优惠补贴（元）" req>
                    <Input type="number" value={form.subsidyYuan} onChange={v => setField('subsidyYuan', v)} />
                  </Field>
                </>
              )}
            </>
          )}
        </Modal>
      )}
    </div>
  )
}
