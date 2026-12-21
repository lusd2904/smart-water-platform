import React, { useEffect, useMemo, useState } from 'react'
import {
  biz, useLoad, useAct, usePlants, PlantSelect, Tabs, Card, Table, Stat,
  Tag, Btn, Modal, Field, Input, Area, Select, Check, FilterBar, Stars, toast, fmtN, fmtT,
} from './kit'

const ROOT = '/t80-citizen-open'

const TABS = [
  { k: 'sessions', n: '开放场次' },
  { k: 'bookings', n: '团体预约' },
  { k: 'signoffs', n: '安全放行双签' },
  { k: 'feedbacks', n: '科普满意度回访' },
]

const RATING_OPTIONS = [
  { v: '5', n: '5 分 · 非常满意' },
  { v: '4', n: '4 分 · 满意' },
  { v: '3', n: '3 分 · 一般' },
  { v: '2', n: '2 分 · 较差' },
  { v: '1', n: '1 分 · 不满意' },
]

const STATUS_COLOR = {
  报名中: 'blue',
  已满员: 'orange',
  安全放行: 'green',
  已结案: 'gray',
  已取消: 'gray',
  已预约: 'blue',
  已入场: 'green',
  待双签: 'purple',
  已放行: 'green',
  待回访: 'orange',
  已归档: 'green',
}

const statusTag = v => <Tag c={STATUS_COLOR[v] || 'gray'} dot>{v || '未知状态'}</Tag>
const listOf = st => st.data?.list || []
const parseReqNum = v => (String(v ?? '').trim() === '' ? NaN : Number(v))

function defaultOpenDateLocal() {
  const d = new Date(Date.now() + 24 * 3600 * 1000)
  const pad = n => String(n).padStart(2, '0')
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}T09:30`
}

const initSessionForm = plantId => ({
  plantId,
  sessionCode: '',
  title: '',
  openDate: defaultOpenDateLocal(),
  maxCapacity: '40',
  leadGuide: '',
})

const initBookingForm = plantId => ({
  plantId,
  sessionId: '',
  bookingNo: '',
  groupName: '',
  contactName: '',
  contactPhone: '',
  visitorCount: '10',
  hasMinors: false,
})

const initSignoffForm = plantId => ({
  plantId,
  sessionId: '',
  signoffNo: '',
  safetyChecklist: '',
  ppeVerified: true,
  minorEscortOk: false,
})

const initFeedbackForm = plantId => ({
  plantId,
  bookingId: '',
  sessionId: '',
  feedbackNo: '',
  rating: '5',
  comment: '',
})

export default function CitizenOpenDayOps() {
  const plants = usePlants()
  const [plantId, setPlantId] = useState('')
  const [sessionFilterId, setSessionFilterId] = useState('')
  const [tab, setTab] = useState('sessions')
  const [modal, setModal] = useState('')
  const [tick, setTick] = useState(0)
  const [sessionForm, setSessionForm] = useState(() => initSessionForm(''))
  const [bookingForm, setBookingForm] = useState(() => initBookingForm(''))
  const [signoffForm, setSignoffForm] = useState(() => initSignoffForm(''))
  const [feedbackForm, setFeedbackForm] = useState(() => initFeedbackForm(''))
  const [run, busy] = useAct()

  const baseParams = plantId ? { plantId } : {}
  const detailParams = {
    ...(plantId ? { plantId } : {}),
    ...(sessionFilterId ? { sessionId: sessionFilterId } : {}),
  }

  const sessionsSt = useLoad(() => biz.get(`${ROOT}/sessions`, baseParams), [plantId, tick])
  const bookingsSt = useLoad(() => biz.get(`${ROOT}/bookings`, detailParams), [plantId, sessionFilterId, tick])
  const signoffsSt = useLoad(() => biz.get(`${ROOT}/signoffs`, detailParams), [plantId, sessionFilterId, tick])
  const feedbacksSt = useLoad(() => biz.get(`${ROOT}/feedbacks`, detailParams), [plantId, sessionFilterId, tick])

  const sessions = listOf(sessionsSt)
  const bookings = listOf(bookingsSt)
  const signoffs = listOf(signoffsSt)
  const feedbacks = listOf(feedbacksSt)

  const plantMap = useMemo(() => new Map(plants.map(p => [Number(p.id), p.shortName || p.name])), [plants])
  const sessionMap = useMemo(() => new Map(sessions.map(s => [Number(s.id), s])), [sessions])
  const bookingMap = useMemo(() => new Map(bookings.map(b => [Number(b.id), b])), [bookings])

  const refresh = () => setTick(n => n + 1)
  const closeModal = () => setModal('')
  const defaultPlant = () => String(plantId || plants[0]?.id || '')

  const handlePlantFilterChange = val => {
    setPlantId(val)
    setSessionFilterId('')
  }

  const execAction = async (fn, okMsg, closeAfter = false) => {
    const ok = await run(fn, okMsg)
    if (ok) {
      if (closeAfter) closeModal()
      refresh()
    }
  }

  const openModal = kind => {
    const pid = defaultPlant()
    if (kind === 'session') setSessionForm(initSessionForm(pid))
    if (kind === 'booking') setBookingForm(initBookingForm(pid))
    if (kind === 'signoff') setSignoffForm(initSignoffForm(pid))
    if (kind === 'feedback') setFeedbackForm(initFeedbackForm(pid))
    setModal(kind)
  }

  useEffect(() => {
    if (!modal || !plants.length) return
    const fallback = String(plantId || plants[0]?.id || '')
    if (!fallback) return
    if (modal === 'session' && !sessionForm.plantId) setSessionForm(s => (s.plantId ? s : { ...s, plantId: fallback }))
    if (modal === 'booking' && !bookingForm.plantId) setBookingForm(s => (s.plantId ? s : { ...s, plantId: fallback }))
    if (modal === 'signoff' && !signoffForm.plantId) setSignoffForm(s => (s.plantId ? s : { ...s, plantId: fallback }))
    if (modal === 'feedback' && !feedbackForm.plantId) setFeedbackForm(s => (s.plantId ? s : { ...s, plantId: fallback }))
  }, [modal, plants, plantId, sessionForm.plantId, bookingForm.plantId, signoffForm.plantId, feedbackForm.plantId])

  const openSessionCount = sessions.filter(x => x.status === '报名中').length
  const fullSessionCount = sessions.filter(x => x.status === '已满员').length
  const activeVisitors = bookings
    .filter(x => x.status === '已预约' || x.status === '已入场')
    .reduce((sum, x) => sum + (Number(x.visitorCount) || 0), 0)
  const enteredVisitors = bookings
    .filter(x => x.status === '已入场')
    .reduce((sum, x) => sum + (Number(x.visitorCount) || 0), 0)
  const pendingSignoffCount = signoffs.filter(x => x.status === '待双签').length
  const pendingFeedbackCount = feedbacks.filter(x => x.status === '待回访').length
  const avgRating = feedbacks.length
    ? (feedbacks.reduce((sum, x) => sum + (Number(x.rating) || 0), 0) / feedbacks.length).toFixed(1)
    : '--'

  const loadErr = [sessionsSt, bookingsSt, signoffsSt, feedbacksSt].find(x => x.error)

  const sessionFilterOptions = useMemo(() => ([
    { v: '', n: '全部开放场次' },
    ...sessions.map(s => ({ v: String(s.id), n: `${s.sessionCode} · ${s.title}` })),
  ]), [sessions])

  const bookableSessionOptions = useMemo(() => ([
    { v: '', n: '请选择报名中场次' },
    ...sessions
      .filter(s => s.status === '报名中' && Number(s.remainingSeats) > 0 && (!bookingForm.plantId || String(s.plantId) === String(bookingForm.plantId)))
      .map(s => ({
        v: String(s.id),
        n: `${s.sessionCode} · ${s.title}（余位 ${s.remainingSeats}/${s.maxCapacity}）`,
      })),
  ]), [sessions, bookingForm.plantId])

  const signoffSessionOptions = useMemo(() => ([
    { v: '', n: '请选择待放行开放场次' },
    ...sessions
      .filter(s => (s.status === '报名中' || s.status === '已满员') && (!signoffForm.plantId || String(s.plantId) === String(signoffForm.plantId)))
      .map(s => ({
        v: String(s.id),
        n: `${s.sessionCode} · ${s.title}（${s.status}）`,
      })),
  ]), [sessions, signoffForm.plantId])

  const selectedSignoffHasMinors = useMemo(() => {
    const sid = Number(signoffForm.sessionId)
    if (!sid) return false
    return bookings.some(b => Number(b.sessionId) === sid && b.status === '已预约' && Boolean(b.hasMinors))
  }, [bookings, signoffForm.sessionId])

  const enteredBookingOptions = useMemo(() => ([
    { v: '', n: '请选择已入场团体预约单' },
    ...bookings
      .filter(b => b.status === '已入场' && (!feedbackForm.plantId || String(b.plantId) === String(feedbackForm.plantId)))
      .map(b => ({
        v: String(b.id),
        n: `${b.bookingNo} · ${b.groupName}（${b.visitorCount}人）`,
      })),
  ]), [bookings, feedbackForm.plantId])

  const sessionCols = [
    { k: 'sessionCode', t: '场次编号' },
    { k: 'plantId', t: '所属厂站', r: row => plantMap.get(Number(row.plantId)) || `厂站#${row.plantId}` },
    { k: 'title', t: '开放日主题' },
    { k: 'openDate', t: '开放时间', r: row => fmtT(row.openDate) },
    { k: 'maxCapacity', t: '最大容量', num: true, r: row => fmtN(row.maxCapacity, 0) },
    {
      k: 'remainingSeats',
      t: '剩余名额',
      num: true,
      r: row => (
        <Tag c={Number(row.remainingSeats) === 0 ? 'orange' : 'blue'}>
          {fmtN(row.remainingSeats, 0)} / {fmtN(row.maxCapacity, 0)}
        </Tag>
      ),
    },
    { k: 'leadGuide', t: '带队讲解员', r: row => row.leadGuide || '--' },
    { k: 'status', t: '状态', r: row => statusTag(row.status) },
  ]

  const bookingCols = [
    { k: 'bookingNo', t: '预约单号' },
    { k: 'sessionId', t: '关联场次', r: row => sessionMap.get(Number(row.sessionId))?.sessionCode || `场次#${row.sessionId}` },
    { k: 'groupName', t: '参观团体名称' },
    { k: 'contactName', t: '联系人' },
    { k: 'contactPhone', t: '联系电话' },
    { k: 'visitorCount', t: '参观人数', num: true, r: row => fmtN(row.visitorCount, 0) },
    { k: 'hasMinors', t: '含未成年人', r: row => row.hasMinors ? <Tag c="orange">含未成年人</Tag> : <Tag c="gray">成人团体</Tag> },
    { k: 'bookedAt', t: '预约时间', r: row => fmtT(row.bookedAt) },
    { k: 'creator', t: '登记人', r: row => row.creator || '--' },
    { k: 'status', t: '状态', r: row => statusTag(row.status) },
    {
      k: 'op',
      t: '操作',
      r: row => row.status === '已预约' && (
        <Btn
          sm
          kind="danger"
          loading={busy}
          onClick={() => execAction(() => biz.put(`${ROOT}/bookings/${row.id}/cancel`, {}), '预约已取消并原子退回场次名额')}
        >
          取消预约
        </Btn>
      ),
    },
  ]

  const signoffCols = [
    { k: 'signoffNo', t: '双签单号' },
    { k: 'sessionId', t: '关联场次', r: row => sessionMap.get(Number(row.sessionId))?.sessionCode || `场次#${row.sessionId}` },
    { k: 'safetyChecklist', t: '安全告知核查内容', r: row => row.safetyChecklist || '--' },
    { k: 'ppeVerified', t: '防护装备核验', r: row => row.ppeVerified ? <Tag c="green">已核验</Tag> : <Tag c="red">未核验</Tag> },
    { k: 'minorEscortOk', t: '未成年人护送', r: row => row.minorEscortOk ? <Tag c="green">已确认</Tag> : <Tag c="gray">未勾选</Tag> },
    { k: 'proposer', t: '提请人', r: row => row.proposer || '--' },
    { k: 'approver', t: '放行审批人', r: row => row.approver || '--' },
    { k: 'approvedAt', t: '放行时间', r: row => fmtT(row.approvedAt) },
    { k: 'status', t: '状态', r: row => statusTag(row.status) },
    {
      k: 'op',
      t: '操作',
      r: row => row.status === '待双签' && (
        <Btn
          sm
          kind="ok"
          loading={busy}
          onClick={() => execAction(() => biz.put(`${ROOT}/signoffs/${row.id}/approve`, {}), '已完成异人双签放行，预约团体已推进为已入场')}
        >
          异人双签放行
        </Btn>
      ),
    },
  ]

  const feedbackCols = [
    { k: 'feedbackNo', t: '回访单号' },
    { k: 'sessionId', t: '关联场次', r: row => sessionMap.get(Number(row.sessionId))?.sessionCode || `场次#${row.sessionId}` },
    {
      k: 'bookingId',
      t: '参观团体',
      r: row => {
        const b = bookingMap.get(Number(row.bookingId))
        return b ? `${b.bookingNo} · ${b.groupName}` : `预约#${row.bookingId}`
      },
    },
    { k: 'rating', t: '满意度评分', r: row => <Stars n={row.rating} /> },
    { k: 'comment', t: '科普回访意见', r: row => row.comment || '--' },
    { k: 'submittedAt', t: '提交时间', r: row => fmtT(row.submittedAt) },
    { k: 'reviewer', t: '归档复核人', r: row => row.reviewer || '--' },
    { k: 'archivedAt', t: '归档时间', r: row => fmtT(row.archivedAt) },
    { k: 'status', t: '状态', r: row => statusTag(row.status) },
    {
      k: 'op',
      t: '操作',
      r: row => row.status === '待回访' && (
        <Btn
          sm
          kind="pri"
          loading={busy}
          onClick={() => execAction(() => biz.put(`${ROOT}/feedbacks/${row.id}/archive`, {}), '科普满意度回访已归档')}
        >
          回访归档
        </Btn>
      ),
    },
  ]

  const submitSession = () => {
    if (!sessionForm.plantId) {
      toast.err('请选择所属厂站')
      return
    }
    if (!sessionForm.openDate) {
      toast.err('请选择开放日期时间')
      return
    }
    const dt = new Date(sessionForm.openDate)
    if (Number.isNaN(dt.getTime())) {
      toast.err('开放日期时间格式无效')
      return
    }
    const maxCapacity = parseReqNum(sessionForm.maxCapacity)
    if (!Number.isFinite(maxCapacity) || !Number.isInteger(maxCapacity) || maxCapacity <= 0) {
      toast.err('最大接待容量必须为大于 0 的整数')
      return
    }
    return execAction(
      () => biz.post(`${ROOT}/sessions`, {
        plantId: Number(sessionForm.plantId),
        sessionCode: sessionForm.sessionCode.trim(),
        title: sessionForm.title.trim(),
        openDate: dt.toISOString(),
        maxCapacity,
        leadGuide: sessionForm.leadGuide.trim(),
      }),
      '水厂公众开放场次已发布',
      true,
    )
  }

  const submitBooking = () => {
    if (!bookingForm.plantId || !bookingForm.sessionId) {
      toast.err('请选择厂站与开放场次')
      return
    }
    const visitorCount = parseReqNum(bookingForm.visitorCount)
    if (!Number.isFinite(visitorCount) || !Number.isInteger(visitorCount) || visitorCount <= 0) {
      toast.err('参观人数必须为大于 0 的整数')
      return
    }
    return execAction(
      () => biz.post(`${ROOT}/bookings`, {
        plantId: Number(bookingForm.plantId),
        sessionId: Number(bookingForm.sessionId),
        bookingNo: bookingForm.bookingNo.trim(),
        groupName: bookingForm.groupName.trim(),
        contactName: bookingForm.contactName.trim(),
        contactPhone: bookingForm.contactPhone.trim(),
        visitorCount,
        hasMinors: Boolean(bookingForm.hasMinors),
      }),
      '团体预约已提交并完成名额原子扣减',
      true,
    )
  }

  const submitSignoff = () => {
    if (!signoffForm.plantId || !signoffForm.sessionId) {
      toast.err('请选择厂站与待放行场次')
      return
    }
    return execAction(
      () => biz.post(`${ROOT}/signoffs`, {
        plantId: Number(signoffForm.plantId),
        sessionId: Number(signoffForm.sessionId),
        signoffNo: signoffForm.signoffNo.trim(),
        safetyChecklist: signoffForm.safetyChecklist.trim(),
        ppeVerified: Boolean(signoffForm.ppeVerified),
        minorEscortOk: Boolean(signoffForm.minorEscortOk),
      }),
      '安全告知放行双签申请已提交',
      true,
    )
  }

  const submitFeedback = () => {
    if (!feedbackForm.plantId || !feedbackForm.bookingId) {
      toast.err('请选择厂站与已入场预约单')
      return
    }
    const rating = parseReqNum(feedbackForm.rating)
    if (!Number.isFinite(rating) || !Number.isInteger(rating) || rating < 1 || rating > 5) {
      toast.err('科普满意度评分必须为 1 至 5 分')
      return
    }
    const selectedBooking = bookingMap.get(Number(feedbackForm.bookingId))
    return execAction(
      () => biz.post(`${ROOT}/feedbacks`, {
        plantId: Number(feedbackForm.plantId),
        sessionId: Number(selectedBooking?.sessionId || feedbackForm.sessionId || 0),
        bookingId: Number(feedbackForm.bookingId),
        feedbackNo: feedbackForm.feedbackNo.trim(),
        rating,
        comment: feedbackForm.comment.trim(),
      }),
      '科普满意度回访记录已提交',
      true,
    )
  }

  return (
    <div className="biz-page">
      <div className="biz-page-hd">
        <div>
          <h2 className="biz-page-t">水厂公众开放日安全预约与科普回访</h2>
          <p className="biz-muted">开放场次容量原子预约防超卖、取消退额、未成年人护送安全告知异人双签放行与科普满意度回访闭环</p>
        </div>
      </div>

      {loadErr && <div className="biz-alert biz-err">加载失败：{loadErr.error}</div>}

      <div className="biz-stats" style={{ display: 'grid', gridTemplateColumns: 'repeat(4, minmax(0, 1fr))', gap: 12, marginBottom: 14 }}>
        <Stat k="开放场次总数" v={sessions.length} unit="场" tone="blue" sub={`报名中 ${openSessionCount} · 已满员 ${fullSessionCount}`} />
        <Stat k="有效预约人数" v={activeVisitors} unit="人" tone="aqua" sub={`已入场 ${enteredVisitors} 人`} />
        <Stat k="待双签放行" v={pendingSignoffCount} unit="单" tone="purple" sub={`累计双签 ${signoffs.length} 单`} />
        <Stat k="待归档科普回访" v={pendingFeedbackCount} unit="份" tone="green" sub={`平均满意度 ${avgRating} 分`} />
      </div>

      <FilterBar right={<Btn onClick={refresh}>刷新</Btn>}>
        <PlantSelect plants={plants} value={plantId} onChange={handlePlantFilterChange} />
        <Select
          value={sessionFilterId}
          onChange={setSessionFilterId}
          options={sessionFilterOptions}
          style={{ minWidth: 220 }}
        />
      </FilterBar>

      <Tabs items={TABS} value={tab} onChange={setTab} />

      {tab === 'sessions' && (
        <Card
          title="公众开放日场次台账"
          sub="新增场次自动初始化剩余名额为最大容量，预约扣减归零自动转为已满员"
          ext={<Btn kind="pri" onClick={() => openModal('session')}>+ 发布开放场次</Btn>}
        >
          <Table columns={sessionCols} rows={sessions} loading={sessionsSt.loading} empty="暂无公众开放场次" />
        </Card>
      )}

      {tab === 'bookings' && (
        <Card
          title="团体安全容量原子预约"
          sub="数据库事务内条件扣减名额严禁超卖；已预约单支持原子取消并退回余位"
          ext={<Btn kind="pri" onClick={() => openModal('booking')}>+ 新增团体预约</Btn>}
        >
          <Table columns={bookingCols} rows={bookings} loading={bookingsSt.loading} empty="暂无团体预约记录" />
        </Card>
      )}

      {tab === 'signoffs' && (
        <Card
          title="参观安全告知与异人放行双签"
          sub="含未成年人场次须同时确认防护装备与专人护送；双签批准须由不同审批人完成"
          ext={<Btn kind="pri" onClick={() => openModal('signoff')}>+ 提交安全放行申请</Btn>}
        >
          <Table columns={signoffCols} rows={signoffs} loading={signoffsSt.loading} empty="暂无安全放行双签记录" />
        </Card>
      )}

      {tab === 'feedbacks' && (
        <Card
          title="科普满意度回访与归档"
          sub="仅允许对已入场参观团体登记回访评价（1-5 分），复核后归档闭环"
          ext={<Btn kind="pri" onClick={() => openModal('feedback')}>+ 登记科普回访</Btn>}
        >
          <Table columns={feedbackCols} rows={feedbacks} loading={feedbacksSt.loading} empty="暂无科普满意度回访记录" />
        </Card>
      )}

      {modal === 'session' && (
        <Modal
          title="发布水厂公众开放场次"
          onClose={closeModal}
          footer={(
            <>
              <Btn onClick={closeModal}>取消</Btn>
              <Btn kind="pri" loading={busy} onClick={submitSession}>确认发布</Btn>
            </>
          )}
        >
          <div className="biz-grid">
            <Field label="所属厂站" req>
              <PlantSelect plants={plants} all="请选择归属厂站" value={sessionForm.plantId} onChange={v => setSessionForm(s => ({ ...s, plantId: v }))} />
            </Field>
            <Field label="场次编号" req>
              <Input placeholder="例如 CO-SES-202601" value={sessionForm.sessionCode} onChange={v => setSessionForm(s => ({ ...s, sessionCode: v }))} />
            </Field>
            <Field label="开放日主题" req full>
              <Input placeholder="例如 净水工艺透明工厂公众开放日" value={sessionForm.title} onChange={v => setSessionForm(s => ({ ...s, title: v }))} />
            </Field>
            <Field label="开放日期时间" req>
              <Input type="datetime-local" value={sessionForm.openDate} onChange={v => setSessionForm(s => ({ ...s, openDate: v }))} />
            </Field>
            <Field label="最大接待容量（人）" req>
              <Input type="number" min="1" step="1" value={sessionForm.maxCapacity} onChange={v => setSessionForm(s => ({ ...s, maxCapacity: v }))} />
            </Field>
            <Field label="带队讲解员" req full>
              <Input placeholder="输入带队科普讲解员姓名" value={sessionForm.leadGuide} onChange={v => setSessionForm(s => ({ ...s, leadGuide: v }))} />
            </Field>
          </div>
        </Modal>
      )}

      {modal === 'booking' && (
        <Modal
          title="新增团体开放日预约"
          onClose={closeModal}
          footer={(
            <>
              <Btn onClick={closeModal}>取消</Btn>
              <Btn kind="pri" loading={busy} onClick={submitBooking}>确认预约扣减名额</Btn>
            </>
          )}
        >
          <div className="biz-grid">
            <Field label="所属厂站" req>
              <PlantSelect
                plants={plants}
                all="请选择归属厂站"
                value={bookingForm.plantId}
                onChange={v => setBookingForm(s => ({ ...s, plantId: v, sessionId: '' }))}
              />
            </Field>
            <Field label="报名中开放场次" req>
              <Select
                value={bookingForm.sessionId}
                onChange={v => setBookingForm(s => ({ ...s, sessionId: v }))}
                options={bookableSessionOptions}
              />
            </Field>
            <Field label="预约单号" req>
              <Input placeholder="例如 CO-BK-202601" value={bookingForm.bookingNo} onChange={v => setBookingForm(s => ({ ...s, bookingNo: v }))} />
            </Field>
            <Field label="参观人数" req>
              <Input type="number" min="1" step="1" value={bookingForm.visitorCount} onChange={v => setBookingForm(s => ({ ...s, visitorCount: v }))} />
            </Field>
            <Field label="参观团体名称" req full>
              <Input placeholder="例如 市实验小学环保研学团" value={bookingForm.groupName} onChange={v => setBookingForm(s => ({ ...s, groupName: v }))} />
            </Field>
            <Field label="联系人姓名" req>
              <Input placeholder="领队或负责人姓名" value={bookingForm.contactName} onChange={v => setBookingForm(s => ({ ...s, contactName: v }))} />
            </Field>
            <Field label="联系电话" req>
              <Input placeholder="11 位手机号或座机" value={bookingForm.contactPhone} onChange={v => setBookingForm(s => ({ ...s, contactPhone: v }))} />
            </Field>
            <Field label="未成年人安全提示" full>
              <Check checked={bookingForm.hasMinors} onChange={v => setBookingForm(s => ({ ...s, hasMinors: v }))}>
                本团体包含未成年人（安全放行前必须完成防护装备核验与专人护送确认）
              </Check>
            </Field>
          </div>
        </Modal>
      )}

      {modal === 'signoff' && (
        <Modal
          title="提交参观安全告知放行双签申请"
          onClose={closeModal}
          footer={(
            <>
              <Btn onClick={closeModal}>取消</Btn>
              <Btn kind="pri" loading={busy} onClick={submitSignoff}>提交待双签</Btn>
            </>
          )}
        >
          <div className="biz-grid">
            <Field label="所属厂站" req>
              <PlantSelect
                plants={plants}
                all="请选择归属厂站"
                value={signoffForm.plantId}
                onChange={v => setSignoffForm(s => ({ ...s, plantId: v, sessionId: '' }))}
              />
            </Field>
            <Field label="待放行场次" req>
              <Select
                value={signoffForm.sessionId}
                onChange={v => setSignoffForm(s => ({ ...s, sessionId: v }))}
                options={signoffSessionOptions}
              />
            </Field>
            <Field label="双签单号" req full>
              <Input placeholder="例如 CO-SG-202601" value={signoffForm.signoffNo} onChange={v => setSignoffForm(s => ({ ...s, signoffNo: v }))} />
            </Field>
            <Field label="安全防护与护送核验" full hint={selectedSignoffHasMinors ? '检测到该场次含未成年人预约，以下两项均须勾选方可通过安全门禁' : undefined}>
              <div style={{ display: 'flex', flexDirection: 'column', gap: 8 }}>
                <Check checked={signoffForm.ppeVerified} onChange={v => setSignoffForm(s => ({ ...s, ppeVerified: v }))}>
                  已完成全员安全帽、反光背心等防护装备佩戴核验（PPEVerified）
                </Check>
                <Check checked={signoffForm.minorEscortOk} onChange={v => setSignoffForm(s => ({ ...s, minorEscortOk: v }))}>
                  已落实未成年人专人护送编组与临边区域隔离告知（MinorEscortOk）
                </Check>
              </div>
            </Field>
            <Field label="安全告知核查清单" req full>
              <Area rows={3} placeholder="记录构筑物临边防护、加药间禁入红线、应急集合点与安全告知签字情况" value={signoffForm.safetyChecklist} onChange={v => setSignoffForm(s => ({ ...s, safetyChecklist: v }))} />
            </Field>
          </div>
        </Modal>
      )}

      {modal === 'feedback' && (
        <Modal
          title="登记科普满意度回访"
          onClose={closeModal}
          footer={(
            <>
              <Btn onClick={closeModal}>取消</Btn>
              <Btn kind="pri" loading={busy} onClick={submitFeedback}>提交回访</Btn>
            </>
          )}
        >
          <div className="biz-grid">
            <Field label="所属厂站" req>
              <PlantSelect
                plants={plants}
                all="请选择归属厂站"
                value={feedbackForm.plantId}
                onChange={v => setFeedbackForm(s => ({ ...s, plantId: v, bookingId: '', sessionId: '' }))}
              />
            </Field>
            <Field label="已入场预约单" req>
              <Select
                value={feedbackForm.bookingId}
                onChange={v => {
                  const found = bookingMap.get(Number(v))
                  setFeedbackForm(s => ({ ...s, bookingId: v, sessionId: found ? String(found.sessionId) : '' }))
                }}
                options={enteredBookingOptions}
              />
            </Field>
            <Field label="回访单号" req>
              <Input placeholder="例如 CO-FB-202601" value={feedbackForm.feedbackNo} onChange={v => setFeedbackForm(s => ({ ...s, feedbackNo: v }))} />
            </Field>
            <Field label="科普满意度评分" req>
              <Select value={feedbackForm.rating} onChange={v => setFeedbackForm(s => ({ ...s, rating: v }))} options={RATING_OPTIONS} />
            </Field>
            <Field label="回访意见与改进建议" full>
              <Area rows={3} placeholder="记录市民或师生代表对水厂工艺讲解、安全组织与科普互动的评价" value={feedbackForm.comment} onChange={v => setFeedbackForm(s => ({ ...s, comment: v }))} />
            </Field>
          </div>
        </Modal>
      )}
    </div>
  )
}
