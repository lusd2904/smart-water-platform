import React, { useEffect, useState } from 'react'
import { PHONE4_RE, tsFmt } from '../api'

const TABS = [
  { key: 'install', label: '供水报装进度', codeLabel: '报装受理编号', endpoint: '/api/open/t44/install/query' },
  { key: 'hotline', label: '96xxx 热线进度', codeLabel: '热线工单编号', endpoint: '/api/open/t44/hotline/query' },
]

const DEFAULT_INSTALL_STEPS = [
  '报装申请',
  '现场踏勘',
  '概算审定',
  '合同签订',
  '工程施工',
  '装表接水',
  '验收通水',
]

const INSTALL_TAG = {
  applied: 'blue',
  surveyed: 'blue',
  budgeted: 'orange',
  contracted: 'orange',
  constructed: 'orange',
  meter_installed: 'blue',
  accepted: 'green',
}

const HOTLINE_TAG = {
  open: 'blue',
  dispatched: 'orange',
  handled: 'blue',
  supervising: 'red',
  closed: 'green',
}

async function fetchOpenT44(url) {
  let response
  try {
    response = await fetch(url, {
      method: 'GET',
      credentials: 'omit',
      cache: 'no-store',
    })
  } catch {
    throw new Error('网络异常，请检查网络连接后重试')
  }
  let payload = null
  try {
    payload = await response.json()
  } catch {
    payload = null
  }
  if (response.status === 429) {
    const retrySec = Number(response.headers.get('Retry-After'))
    const baseMsg = payload?.msg || '查询过于频繁，请稍后再试'
    throw new Error(Number.isFinite(retrySec) && retrySec > 0 ? `${baseMsg}（约 ${retrySec} 秒后可重试）` : baseMsg)
  }
  if (!response.ok || !payload || payload.code !== 0) {
    throw new Error(payload?.msg || (response.status >= 500 ? '服务暂时不可用，请稍后再试' : `查询失败（${response.status}）`))
  }
  return payload.data
}

function formatNum(value) {
  return value == null ? '--' : String(value)
}

export function OpenProgressQuery() {
  const [tab, setTab] = useState('install')
  const [code, setCode] = useState('')
  const [phone4, setPhone4] = useState('')
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const [result, setResult] = useState(null)
  const [stats, setStats] = useState({ loading: true, data: null, error: '' })

  useEffect(() => {
    let active = true
    fetchOpenT44('/api/open/t44/service-stats')
      .then(data => {
        if (active) setStats({ loading: false, data, error: '' })
      })
      .catch(err => {
        if (active) setStats({ loading: false, data: null, error: err?.message || '统计数据暂不可用' })
      })
    return () => {
      active = false
    }
  }, [])

  const currentTab = TABS.find(item => item.key === tab) || TABS[0]

  const switchTab = nextTab => {
    if (nextTab === tab) return
    setTab(nextTab)
    setError('')
    setResult(null)
  }

  const handleQuery = async () => {
    const cleanCode = code.trim()
    const cleanPhone4 = phone4.trim()
    if (!cleanCode) {
      setError(`请输入${currentTab.codeLabel}`)
      setResult(null)
      return
    }
    if (!PHONE4_RE.test(cleanPhone4)) {
      setError('请输入登记时预留手机号的后 4 位数字')
      setResult(null)
      return
    }
    setBusy(true)
    setError('')
    try {
      const qs = new URLSearchParams({ code: cleanCode, phone4: cleanPhone4 }).toString()
      const data = await fetchOpenT44(`${currentTab.endpoint}?${qs}`)
      setResult({ type: currentTab.key, data })
    } catch (err) {
      setError(err?.message || '未查询到匹配的业务记录，请核对受理编号与预留手机号后4位')
      setResult(null)
    } finally {
      setBusy(false)
    }
  }

  const handleEnter = event => {
    if (event.key === 'Enter') handleQuery()
  }

  const statData = stats.data
  const statCards = [
    { label: '累计受理报装', value: formatNum(statData?.installTotal), unit: '件' },
    { label: '已验收通水', value: formatNum(statData?.installAccepted), unit: '件' },
    { label: '96xxx 热线受理', value: formatNum(statData?.hotlineTotal), unit: '件' },
    {
      label: '热线结案率',
      value: statData?.hotlineClosedRatePct != null ? `${statData.hotlineClosedRatePct}` : '--',
      unit: '%',
    },
    {
      label: '服务平均满意度',
      value: statData?.avgSatisfaction != null ? `${statData.avgSatisfaction}` : '--',
      unit: '分 / 5',
    },
  ]

  const installSteps = Array.isArray(result?.data?.steps) && result.data.steps.length
    ? result.data.steps
    : DEFAULT_INSTALL_STEPS
  const activeStep = typeof result?.data?.stepIndex === 'number' ? result.data.stepIndex : 0

  return (
    <section className="open-sec" aria-label="供水报装与热线自助进度查询">
      <div className="open-sec-h">
        <h2>供水报装与 96xxx 热线进度查询</h2>
        <span className="open-muted" style={{ fontSize: 13 }}>免登录脱敏查询 · 须同时核验受理编号与预留手机号后 4 位</span>
      </div>

      <div className="open-card" style={{ marginBottom: 16 }}>
        <div className="open-card-h">
          <h2>便民服务效能概览</h2>
          <span className="sp" />
          <span className="open-tag blue">公开脱敏统计</span>
        </div>
        {stats.error && <div className="open-note warn" style={{ marginBottom: 12 }}>{stats.error}</div>}
        <div className="open-appeal-grid" style={{ gridTemplateColumns: 'repeat(auto-fit, minmax(170px, 1fr))' }}>
          {statCards.map(item => (
            <div key={item.label} className="open-appeal-box">
              <span>{item.label}</span>
              <b className="open-num">
                {stats.loading && !statData ? '…' : item.value}
                <small>{item.unit}</small>
              </b>
            </div>
          ))}
        </div>
      </div>

      <div className="open-card">
        <div className="open-card-h">
          <div className="open-seg" role="tablist" aria-label="自助查询业务类型">
            {TABS.map(item => (
              <button
                key={item.key}
                type="button"
                role="tab"
                aria-selected={tab === item.key}
                className={tab === item.key ? 'on' : ''}
                onClick={() => switchTab(item.key)}
              >
                {item.label}
              </button>
            ))}
          </div>
          <span className="sp" />
          <span className="open-tag gray">{currentTab.label}</span>
        </div>

        <div className="open-note" style={{ marginBottom: 14 }}>
          格式说明：请凭业务回执单上的受理编号（字母、数字与短横线组合）及登记时预留手机号的后 4 位数字进行核验查询。为保护个人隐私，页面仅展示脱敏后的办理进度。
        </div>

        <div className="open-form">
          <div className="open-fr">
            <label htmlFor="t44-open-code">
              {currentTab.codeLabel}
              <i>*</i>
            </label>
            <input
              id="t44-open-code"
              className="open-ipt open-num"
              maxLength={64}
              placeholder={`请输入${currentTab.codeLabel}`}
              value={code}
              onKeyDown={handleEnter}
              onChange={e => setCode(e.target.value.trimStart())}
            />
            <span className="h">区分编号字母与数字，请核对回执原文</span>
          </div>

          <div className="open-fr">
            <label htmlFor="t44-open-phone4">
              预留手机号后 4 位
              <i>*</i>
            </label>
            <input
              id="t44-open-phone4"
              className="open-ipt open-num"
              maxLength={4}
              inputMode="numeric"
              placeholder="请输入预留手机号后 4 位数字"
              value={phone4}
              onKeyDown={handleEnter}
              onChange={e => setPhone4(e.target.value.replace(/\D/g, '').slice(0, 4))}
            />
            <span className="h">仅用于核验身份，不对外展示完整号码</span>
          </div>
        </div>

        <div className="open-actions">
          <button type="button" className="open-btn" disabled={busy} onClick={handleQuery}>
            {busy ? '核验查询中…' : '立即查询'}
          </button>
          {error && <span className="open-err" role="alert">{error}</span>}
        </div>

        {result?.type === 'install' && result.data && (
          <div style={{ marginTop: 18 }}>
            <div className="open-note" style={{ marginBottom: 14 }}>
              <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', flexWrap: 'wrap', gap: 8, marginBottom: 10 }}>
                <b>供水报装接水 7 步办理进度</b>
                <span className={`open-tag ${INSTALL_TAG[result.data.status] || 'blue'}`}>
                  当前阶段：{result.data.statusLabel || '--'}（第 {activeStep + 1} / {installSteps.length} 步）
                </span>
              </div>
              <div style={{ display: 'grid', gridTemplateColumns: `repeat(${installSteps.length}, minmax(0, 1fr))`, gap: 8 }}>
                {installSteps.map((stepName, index) => {
                  const done = index <= activeStep
                  const current = index === activeStep
                  return (
                    <div
                      key={stepName}
                      style={{
                        padding: '8px 6px',
                        borderRadius: 8,
                        textAlign: 'center',
                        fontSize: 12,
                        border: current ? '1px solid #1677ff' : done ? '1px solid #a7f3d0' : '1px solid #e2e8f0',
                        background: current ? '#eff6ff' : done ? '#f0fdf4' : '#ffffff',
                        color: current ? '#1677ff' : done ? '#059669' : '#94a3b8',
                        fontWeight: current ? 600 : 500,
                      }}
                    >
                      <div className="open-num" style={{ fontSize: 11, marginBottom: 2 }}>
                        {done ? '✓' : `${index + 1}`}
                      </div>
                      <div>{stepName}</div>
                    </div>
                  )
                })}
              </div>
            </div>

            <div className="open-grid open-g2">
              <div className="open-card" style={{ padding: '14px 16px' }}>
                <div className="open-kv"><span>受理编号</span><span className="open-num">{result.data.appCode || '--'}</span></div>
                <div className="open-kv"><span>申报人（脱敏）</span><span>{result.data.applicantMasked || '--'}</span></div>
                <div className="open-kv"><span>用水性质</span><span>{result.data.customerType || '--'}</span></div>
                <div className="open-kv"><span>申请管径</span><span className="open-num">{result.data.pipeDnMm != null ? `DN${result.data.pipeDnMm}` : '--'}</span></div>
              </div>
              <div className="open-card" style={{ padding: '14px 16px' }}>
                <div className="open-kv">
                  <span>办理状态</span>
                  <span className={`open-tag ${INSTALL_TAG[result.data.status] || 'blue'}`}>{result.data.statusLabel || '--'}</span>
                </div>
                <div className="open-kv"><span>受理日期</span><span className="open-num">{tsFmt(result.data.appliedAt)}</span></div>
                <div className="open-kv"><span>验收通水时间</span><span className="open-num">{tsFmt(result.data.acceptedAt)}</span></div>
                <div className="open-kv"><span>最近更新</span><span className="open-num">{tsFmt(result.data.updatedAt)}</span></div>
              </div>
            </div>
          </div>
        )}

        {result?.type === 'hotline' && result.data && (
          <div style={{ marginTop: 18 }} className="open-grid open-g2">
            <div className="open-card" style={{ padding: '14px 16px' }}>
              <div className="open-kv"><span>热线工单号</span><span className="open-num">{result.data.ticketCode || '--'}</span></div>
              <div className="open-kv"><span>来电人（脱敏）</span><span>{result.data.callerMasked || '--'}</span></div>
              <div className="open-kv"><span>诉求类别</span><span>{result.data.category || '--'}</span></div>
              <div className="open-kv">
                <span>办理状态</span>
                <span className={`open-tag ${HOTLINE_TAG[result.data.status] || 'blue'}`}>{result.data.statusLabel || '--'}</span>
              </div>
            </div>
            <div className="open-card" style={{ padding: '14px 16px' }}>
              <div className="open-kv"><span>受理时间</span><span className="open-num">{tsFmt(result.data.createdAt)}</span></div>
              <div className="open-kv"><span>承诺办结时限</span><span className="open-num">{tsFmt(result.data.slaDeadline)}</span></div>
              <div className="open-kv"><span>回访结案时间</span><span className="open-num">{tsFmt(result.data.closedAt)}</span></div>
              <div className="open-kv">
                <span>回访满意度</span>
                <span className="open-num">{result.data.satisfaction != null ? `${result.data.satisfaction} 分 / 5` : '待评价'}</span>
              </div>
            </div>
            <div className="open-note" style={{ gridColumn: '1 / -1', whiteSpace: 'pre-wrap' }}>
              <b>处置反馈：</b>
              {result.data.handleResult ? result.data.handleResult : '待反馈（业务部门正在跟进处置中）'}
            </div>
          </div>
        )}

        <div className="open-tip" style={{ marginTop: 12 }}>
          提示：高频查询受单 IP 每分钟 20 次限流保护；若核对信息无误仍无法查到记录，请拨打属地 96xxx 供水客服热线咨询。
        </div>
      </div>
    </section>
  )
}

export default OpenProgressQuery
