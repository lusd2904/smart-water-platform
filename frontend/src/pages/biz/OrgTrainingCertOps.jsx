import React, { useState } from 'react'
import {
  biz, useLoad, useAct, usePlants,
  Card, Stat, Tabs, Table, Btn, Modal, Field, Input, Select, PlantSelect, FilterBar, Tag, toast,
  fmtN, fmtT, thisMonth,
} from './kit'

const ROOT = '/t78-org-training'
const TABS = [
  { k: 'courses', n: '实训课程备案' },
  { k: 'certs', n: '岗位持证与锁岗' },
  { k: 'exams', n: '复训考核成绩' },
  { k: 'fees', n: '师资课时费核算' },
]
const CATEGORIES = ['有限空间', '危化品', '电气高压', '工艺运维']

const STATUS_MAP = {
  生效中: { label: '生效中', tone: 'green' },
  已停用: { label: '已停用', tone: 'gray' },
  在岗有效: { label: '在岗有效', tone: 'green' },
  超期锁岗: { label: '超期锁岗', tone: 'red' },
  已注销: { label: '已注销', tone: 'gray' },
  合格: { label: '合格', tone: 'green' },
  不合格: { label: '不合格', tone: 'red' },
  待审批: { label: '待审批', tone: 'orange' },
  已拨付: { label: '已拨付', tone: 'blue' },
}

const renderStatus = value => {
  const item = STATUS_MAP[value]
  return <Tag c={item ? item.tone : 'gray'}>{item ? item.label : '其他状态'}</Tag>
}

const parseRequiredNum = (raw, label) => {
  const s = String(raw ?? '').trim()
  if (!s) throw new Error(`请输入${label}`)
  const n = Number(s)
  if (!Number.isFinite(n)) throw new Error(`${label}必须为有效数字`)
  return n
}

export default function OrgTrainingCertOps() {
  const plants = usePlants()
  const [plantId, setPlantId] = useState('')
  const [tab, setTab] = useState('courses')
  const [modal, setModal] = useState('')
  const [form, setForm] = useState({})
  const [run, busy] = useAct()

  const coursesSt = useLoad(() => biz.get(ROOT + '/courses', { plantId }), [plantId])
  const certsSt = useLoad(() => biz.get(ROOT + '/certs', { plantId }), [plantId])
  const examsSt = useLoad(() => biz.get(ROOT + '/exams', { plantId }), [plantId])
  const feesSt = useLoad(() => biz.get(ROOT + '/fees', { plantId }), [plantId])

  const states = { courses: coursesSt, certs: certsSt, exams: examsSt, fees: feesSt }
  const courses = coursesSt.data?.list || []
  const certs = certsSt.data?.list || []
  const exams = examsSt.data?.list || []
  const fees = feesSt.data?.list || []

  const reloadAll = () => {
    coursesSt.reload()
    certsSt.reload()
    examsSt.reload()
    feesSt.reload()
  }

  const plantName = id => plants.find(p => Number(p.id) === Number(id))?.name || '未命名厂站'
  const courseName = id => courses.find(c => Number(c.id) === Number(id))?.courseName || ('课程#' + id)
  const certLabel = id => {
    const c = certs.find(x => Number(x.id) === Number(id))
    return c ? c.certNo + ' · ' + c.staffName : ('证书#' + id)
  }

  const openModal = kind => {
    const defaultPlant = String(plantId || plants[0]?.id || '')
    if (kind === 'courses') {
      setForm({ plantId: defaultPlant, courseCode: '', courseName: '', category: CATEGORIES[0], creditHours: '8', passScore: '80' })
    } else if (kind === 'certs') {
      setForm({ plantId: defaultPlant, certNo: '', staffName: '', staffCode: '', courseId: '', validUntil: '' })
    } else if (kind === 'exams') {
      setForm({ plantId: defaultPlant, certId: '', examNo: '', score: '85' })
    } else if (kind === 'fees') {
      setForm({ plantId: defaultPlant, feeNo: '', teacherCode: '', teacherName: '', periodMonth: thisMonth(), hours: '8', hourlyRateYuan: '300' })
    }
    setModal(kind)
  }

  const handleSubmit = async () => {
    if (!form.plantId) {
      toast.err('请选择归属厂站')
      return
    }
    const ok = await run(async () => {
      if (modal === 'courses') {
        await biz.post(ROOT + '/courses', {
          plantId: Number(form.plantId),
          courseCode: (form.courseCode || '').trim(),
          courseName: (form.courseName || '').trim(),
          category: form.category,
          creditHours: parseRequiredNum(form.creditHours, '学时'),
          passScore: parseRequiredNum(form.passScore, '及格分数'),
        })
      } else if (modal === 'certs') {
        if (!form.validUntil) throw new Error('请选择证书有效期截止时间')
        const validIso = new Date(form.validUntil).toISOString()
        await biz.post(ROOT + '/certs', {
          plantId: Number(form.plantId),
          certNo: (form.certNo || '').trim(),
          staffName: (form.staffName || '').trim(),
          staffCode: (form.staffCode || '').trim(),
          courseId: Number(form.courseId),
          validUntil: validIso,
        })
      } else if (modal === 'exams') {
        await biz.post(ROOT + '/exams', {
          plantId: Number(form.plantId),
          certId: Number(form.certId),
          examNo: (form.examNo || '').trim(),
          score: parseRequiredNum(form.score, '考核成绩'),
        })
      } else if (modal === 'fees') {
        await biz.post(ROOT + '/fees', {
          plantId: Number(form.plantId),
          feeNo: (form.feeNo || '').trim(),
          teacherCode: (form.teacherCode || '').trim(),
          teacherName: (form.teacherName || '').trim(),
          periodMonth: (form.periodMonth || '').trim(),
          hours: parseRequiredNum(form.hours, '授课课时'),
          hourlyRateYuan: parseRequiredNum(form.hourlyRateYuan, '课时单价'),
        })
      }
    }, '保存成功')
    if (ok) {
      setModal('')
      reloadAll()
    }
  }

  const doPut = async (path, okMsg) => {
    const ok = await run(() => biz.put(ROOT + path, {}), okMsg)
    if (ok) reloadAll()
  }

  const plantCourses = courses.filter(c => !form.plantId || Number(c.plantId) === Number(form.plantId))
  const plantCerts = certs.filter(c => !form.plantId || Number(c.plantId) === Number(form.plantId))

  const lockedCount = certs.filter(c => c.status === '超期锁岗').length
  const passedExams = exams.filter(e => e.passed).length
  const passRate = exams.length ? Math.round((passedExams * 1000) / exams.length) / 10 : 0
  const pendingFeeYuan = fees.filter(f => f.status === '待审批').reduce((acc, f) => acc + (Number(f.totalYuan) || 0), 0)

  const columnsMap = {
    courses: [
      { k: 'plantId', t: '归属厂站', r: row => plantName(row.plantId) },
      { k: 'courseCode', t: '课程编号' },
      { k: 'courseName', t: '实训课程名称' },
      { k: 'category', t: '安全类别' },
      { k: 'creditHours', t: '学时', num: true, r: row => fmtN(row.creditHours, 1) },
      { k: 'passScore', t: '及格线', num: true, r: row => fmtN(row.passScore, 1) },
      { k: 'status', t: '状态', r: row => renderStatus(row.status) },
    ],
    certs: [
      { k: 'plantId', t: '归属厂站', r: row => plantName(row.plantId) },
      { k: 'certNo', t: '证书编号' },
      { k: 'staffName', t: '持证人员' },
      { k: 'staffCode', t: '工号' },
      { k: 'courseId', t: '对应课程', r: row => courseName(row.courseId) },
      { k: 'validUntil', t: '有效期截止', r: row => fmtT(row.validUntil) },
      { k: 'locker', t: '锁岗人', r: row => row.locker || '--' },
      { k: 'unlocker', t: '解锁复核人', r: row => row.unlocker || '--' },
      { k: 'status', t: '持证状态', r: row => renderStatus(row.status) },
      {
        k: 'op',
        t: '操作',
        r: row => row.status === '在岗有效'
          ? <Btn sm kind="danger" loading={busy} onClick={() => doPut('/certs/' + row.id + '/lock', '已执行超期锁岗')}>超期锁岗</Btn>
          : row.status === '超期锁岗'
            ? <Btn sm kind="ok" loading={busy} onClick={() => doPut('/certs/' + row.id + '/unlock', '复训核验通过，已解锁顺延一年')}>复训解锁</Btn>
            : '--',
      },
    ],
    exams: [
      { k: 'plantId', t: '归属厂站', r: row => plantName(row.plantId) },
      { k: 'examNo', t: '考核单号' },
      { k: 'certId', t: '岗位证书', r: row => certLabel(row.certId) },
      { k: 'courseId', t: '实训课程', r: row => courseName(row.courseId) },
      { k: 'score', t: '考核成绩', num: true, r: row => fmtN(row.score, 1) },
      { k: 'examiner', t: '监考考官' },
      { k: 'testedAt', t: '考核时间', r: row => fmtT(row.testedAt) },
      { k: 'status', t: '判定结果', r: row => renderStatus(row.status) },
    ],
    fees: [
      { k: 'plantId', t: '归属厂站', r: row => plantName(row.plantId) },
      { k: 'feeNo', t: '核算单号' },
      { k: 'periodMonth', t: '结算月份' },
      { k: 'teacherCode', t: '讲师工号' },
      { k: 'teacherName', t: '讲师姓名' },
      { k: 'hours', t: '课时', num: true, r: row => fmtN(row.hours, 1) },
      { k: 'hourlyRateYuan', t: '单价（元）', num: true, r: row => fmtN(row.hourlyRateYuan, 2) },
      { k: 'totalYuan', t: '合计（元）', num: true, r: row => fmtN(row.totalYuan, 2) },
      { k: 'applicant', t: '申报人' },
      { k: 'approver', t: '审批人', r: row => row.approver || '--' },
      { k: 'status', t: '拨付状态', r: row => renderStatus(row.status) },
      {
        k: 'op',
        t: '操作',
        r: row => row.status === '待审批'
          ? <Btn sm kind="pri" loading={busy} onClick={() => doPut('/fees/' + row.id + '/approve', '课时费审批拨付完成')}>异人审批拨付</Btn>
          : '已拨付',
      },
    ],
  }

  const rowsMap = { courses, certs, exams, fees }
  const currentSt = states[tab]
  const actionLabel = { courses: '新增实训课程', certs: '登记岗位证书', exams: '录入复训考核', fees: '申报师资课时费' }

  return (
    <div className="biz-page">
      <div className="biz-page-hd">
        <div>
          <h2>安全实训与岗位持证管控</h2>
          <p>水务全员安全实训课程备案、岗位持证超期锁岗、复训考核异人解锁及师资课时费防重拨付</p>
        </div>
      </div>

      <div className="biz-stats">
        <Stat k="备案实训课程" v={courses.length} unit="门" tone="blue" />
        <Stat k="超期锁岗证书" v={lockedCount} unit="本" tone="red" />
        <Stat k="复训考核合格率" v={passRate} unit="%" tone="green" />
        <Stat k="待拨付课时费" v={fmtN(pendingFeeYuan, 2)} unit="元" tone="orange" />
      </div>

      <FilterBar right={<Btn onClick={reloadAll}>刷新数据</Btn>}>
        <PlantSelect plants={plants} value={plantId} onChange={setPlantId} />
      </FilterBar>

      <Tabs items={TABS} value={tab} onChange={setTab} />

      <Card
        title={TABS.find(item => item.k === tab)?.n || '业务台账'}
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
          empty="暂无相关台账记录"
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
              onChange={v => setForm(prev => ({ ...prev, plantId: v, courseId: '', certId: '' }))}
            />
          </Field>

          {modal === 'courses' && (
            <>
              <Field label="课程编号" req>
                <Input value={form.courseCode} onChange={v => setForm(prev => ({ ...prev, courseCode: v }))} placeholder="如 OT-CS-001" />
              </Field>
              <Field label="实训课程名称" req>
                <Input value={form.courseName} onChange={v => setForm(prev => ({ ...prev, courseName: v }))} placeholder="请输入课程名称" />
              </Field>
              <Field label="安全类别" req>
                <Select
                  value={form.category}
                  onChange={v => setForm(prev => ({ ...prev, category: v }))}
                  options={CATEGORIES.map(item => ({ v: item, n: item }))}
                />
              </Field>
              <Field label="学时" req>
                <Input type="number" min="0.5" step="0.5" value={form.creditHours} onChange={v => setForm(prev => ({ ...prev, creditHours: v }))} />
              </Field>
              <Field label="及格分数（60-100）" req>
                <Input type="number" min="60" max="100" step="1" value={form.passScore} onChange={v => setForm(prev => ({ ...prev, passScore: v }))} />
              </Field>
            </>
          )}

          {modal === 'certs' && (
            <>
              <Field label="证书编号" req>
                <Input value={form.certNo} onChange={v => setForm(prev => ({ ...prev, certNo: v }))} placeholder="如 OT-CERT-001" />
              </Field>
              <Field label="持证人员姓名" req>
                <Input value={form.staffName} onChange={v => setForm(prev => ({ ...prev, staffName: v }))} />
              </Field>
              <Field label="人员工号" req>
                <Input value={form.staffCode} onChange={v => setForm(prev => ({ ...prev, staffCode: v }))} />
              </Field>
              <Field label="关联实训课程" req>
                <Select
                  value={form.courseId}
                  onChange={v => setForm(prev => ({ ...prev, courseId: v }))}
                  options={[
                    { v: '', n: '请选择实训课程' },
                    ...plantCourses.map(c => ({ v: String(c.id), n: c.courseCode + ' · ' + c.courseName })),
                  ]}
                />
              </Field>
              <Field label="有效期截止时间" req>
                <Input
                  type="datetime-local"
                  value={form.validUntil || ''}
                  onChange={v => setForm(prev => ({ ...prev, validUntil: v }))}
                />
              </Field>
            </>
          )}

          {modal === 'exams' && (
            <>
              <Field label="考核单号" req>
                <Input value={form.examNo} onChange={v => setForm(prev => ({ ...prev, examNo: v }))} placeholder="如 OT-EX-001" />
              </Field>
              <Field label="关联岗位证书" req>
                <Select
                  value={form.certId}
                  onChange={v => setForm(prev => ({ ...prev, certId: v }))}
                  options={[
                    { v: '', n: '请选择岗位证书' },
                    ...plantCerts.map(c => ({ v: String(c.id), n: c.certNo + ' · ' + c.staffName })),
                  ]}
                />
              </Field>
              <Field label="考核成绩（0-100）" req hint="合格判定与考核时间均由服务端按课程及格线自动生成">
                <Input type="number" min="0" max="100" step="0.5" value={form.score} onChange={v => setForm(prev => ({ ...prev, score: v }))} />
              </Field>
            </>
          )}

          {modal === 'fees' && (
            <>
              <Field label="核算单号" req>
                <Input value={form.feeNo} onChange={v => setForm(prev => ({ ...prev, feeNo: v }))} placeholder="如 OT-FEE-001" />
              </Field>
              <Field label="讲师工号" req>
                <Input value={form.teacherCode} onChange={v => setForm(prev => ({ ...prev, teacherCode: v }))} />
              </Field>
              <Field label="讲师姓名" req>
                <Input value={form.teacherName} onChange={v => setForm(prev => ({ ...prev, teacherName: v }))} />
              </Field>
              <Field label="结算月份（YYYY-MM）" req>
                <Input type="month" value={form.periodMonth} onChange={v => setForm(prev => ({ ...prev, periodMonth: v }))} />
              </Field>
              <Field label="授课课时" req>
                <Input type="number" min="0.5" step="0.5" value={form.hours} onChange={v => setForm(prev => ({ ...prev, hours: v }))} />
              </Field>
              <Field label="课时单价（元）" req hint="实发合计金额由服务端按课时×单价自动核算，同月同讲师防重">
                <Input type="number" min="1" step="10" value={form.hourlyRateYuan} onChange={v => setForm(prev => ({ ...prev, hourlyRateYuan: v }))} />
              </Field>
            </>
          )}
        </Modal>
      )}
    </div>
  )
}
