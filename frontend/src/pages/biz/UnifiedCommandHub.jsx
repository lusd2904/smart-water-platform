// T44-01：集团全域统一待办指挥中枢与红线阻塞融合
// 聚合 T41-T43 十大业务模块待办与 6 类高危红线硬门禁阻塞，支持按 5 大业务域、厂站、紧急度与关键词联查，一键直达专业后台处置。
import React, { useMemo, useState } from 'react'
import { useNavigate } from 'react-router-dom'
import {
  BIZ_COLORS,
  BizChart,
  BizIcon,
  Btn,
  Card,
  Check,
  Empty,
  FilterBar,
  Loading,
  Pager,
  PlantSelect,
  Search,
  Select,
  SlaBadge,
  Stat,
  Table,
  Tag,
  biz,
  fmtT,
  prioTag,
  toast,
  useLoad,
  usePlants,
} from './kit'

const DOMAIN_OPTIONS = [
  { v: 'safety_redline', n: '安全与防汛红线' },
  { v: 'water_quality', n: '水质与环保合规' },
  { v: 'supply_drain', n: '供排调度与客服' },
  { v: 'asset_finance', n: '设备大修与经营' },
  { v: 'data_ai', n: '数据治理与 AI 协同' },
]

const DOMAIN_TAG_COLOR = {
  safety_redline: 'red',
  water_quality: 'blue',
  supply_drain: 'purple',
  asset_finance: 'orange',
  data_ai: 'green',
}

const DOMAIN_NAME_MAP = {
  safety_redline: '安全与防汛红线',
  water_quality: '水质与环保合规',
  supply_drain: '供排调度与客服',
  asset_finance: '设备大修与经营',
  data_ai: '数据治理与 AI 协同',
}

const PAGE_SIZE = 15

export default function UnifiedCommandHub() {
  const go = useNavigate()
  const plants = usePlants()

  const [domain, setDomain] = useState('')
  const [plantId, setPlantId] = useState('')
  const [urgentOnly, setUrgentOnly] = useState(false)
  const [kw, setKw] = useState('')
  const [page, setPage] = useState(1)

  const summarySt = useLoad(
    () => biz.get('/t44-hub/summary', { domain, plantId, urgentOnly: urgentOnly ? 1 : '', kw }),
    [domain, plantId, urgentOnly, kw]
  )
  const redlineSt = useLoad(
    () => biz.get('/t44-hub/redlines', { plantId, kw }),
    [plantId, kw]
  )

  const d = summarySt.data
  const redData = redlineSt.data

  const items = d?.items ?? []
  const counts = d?.counts ?? {}
  const domainCounts = d?.domainCounts ?? {}
  const domains = d?.domains ?? []
  const plantRanking = d?.plantRanking ?? []
  const redlines = redData?.list ?? d?.redlines ?? []

  // 五大业务域分布柱图配置
  const domainChartOption = useMemo(() => {
    const list = domains.length
      ? domains
      : DOMAIN_OPTIONS.map(o => ({
          key: o.v,
          name: o.n,
          count: domainCounts[o.v] ?? 0,
          redlineCount: 0,
        }))
    const hasData = list.some(x => (x.count ?? 0) > 0)
    if (!hasData) return null
    return {
      tooltip: { trigger: 'axis', axisPointer: { type: 'shadow' } },
      legend: { top: 0, right: 10 },
      grid: { left: 48, right: 20, top: 38, bottom: 38 },
      xAxis: {
        type: 'category',
        data: list.map(x => x.name),
        axisLabel: { interval: 0, fontSize: 12 },
      },
      yAxis: { type: 'value', minInterval: 1, name: '项数' },
      series: [
        {
          name: '活跃待办',
          type: 'bar',
          barMaxWidth: 32,
          itemStyle: { color: BIZ_COLORS[0], borderRadius: [6, 6, 0, 0] },
          data: list.map(x => x.count ?? 0),
        },
        {
          name: '红线阻塞',
          type: 'bar',
          barMaxWidth: 32,
          itemStyle: { color: '#ef4444', borderRadius: [6, 6, 0, 0] },
          data: list.map(x => x.redlineCount ?? 0),
        },
      ],
    }
  }, [domains, domainCounts])

  // 厂站待办热力排行横柱图配置
  const plantChartOption = useMemo(() => {
    const top = plantRanking.slice(0, 8)
    if (!top.length) return null
    const rev = [...top].reverse()
    return {
      tooltip: { trigger: 'axis', axisPointer: { type: 'shadow' } },
      legend: { top: 0, right: 10 },
      grid: { left: 112, right: 24, top: 36, bottom: 26 },
      xAxis: { type: 'value', minInterval: 1, name: '项数' },
      yAxis: {
        type: 'category',
        data: rev.map(x => x.plantName || `厂站#${x.plantId}`),
        axisLabel: { fontSize: 12 },
      },
      series: [
        {
          name: '全部待办',
          type: 'bar',
          barMaxWidth: 18,
          itemStyle: { color: BIZ_COLORS[1], borderRadius: [0, 6, 6, 0] },
          data: rev.map(x => x.total ?? 0),
        },
        {
          name: '红线/紧急',
          type: 'bar',
          barMaxWidth: 18,
          itemStyle: { color: '#f59e0b', borderRadius: [0, 6, 6, 0] },
          data: rev.map(x => x.redlines ?? 0),
        },
      ],
    }
  }, [plantRanking])

  const totalItems = items.length
  const maxPage = Math.max(1, Math.ceil(totalItems / PAGE_SIZE))
  const curPage = Math.min(page, maxPage)
  const pageRows = useMemo(() => {
    const start = (curPage - 1) * PAGE_SIZE
    return items.slice(start, start + PAGE_SIZE).map(it => ({
      ...it,
      uid: `${it.kind}-${it.id}`,
    }))
  }, [items, curPage])

  const refreshAll = () => {
    summarySt.reload()
    redlineSt.reload()
    toast.ok('全域待办与红线状态已刷新')
  }

  const jumpTo = link => {
    const target = typeof link === 'string' ? link.trim() : ''
    if (!target) {
      toast.err('该事项暂未配置直达路由')
      return
    }
    // 直接保留完整后端链接（含 ?tab=...&id=... 查询参数）进行路由跳转
    go(target)
  }

  if (!d && summarySt.loading) {
    return <Loading st={summarySt} />
  }
  if (summarySt.error && !d) {
    return <Loading st={summarySt} />
  }

  const activeTodoN = counts.allTotal ?? counts.total ?? 0
  const redlineN = redData?.total ?? counts.redlines ?? 0
  const plantN = counts.plants ?? 0
  const dataAiN = counts.dataAi ?? domainCounts.data_ai ?? 0

  return (
    <div className="biz-page" style={{ display: 'flex', flexDirection: 'column', gap: 16 }}>
      {/* 顶部中枢指令栏 */}
      <div
        style={{
          display: 'flex',
          alignItems: 'center',
          justifyContent: 'space-between',
          flexWrap: 'wrap',
          gap: 12,
        }}
      >
        <div>
          <div style={{ fontSize: 18, fontWeight: 700, color: '#0f172a', display: 'flex', alignItems: 'center', gap: 8 }}>
            <BizIcon n="shield" s={20} c="#1677ff" />
            集团全域统一待办指挥中枢
            {redlineN > 0 && (
              <Tag c="red" dot>
                {redlineN} 项红线硬门禁阻塞中
              </Tag>
            )}
          </div>
          <div className="biz-muted" style={{ fontSize: 13, marginTop: 4 }}>
            拉通 T41–T43 十大业务模块（LIMS、八大作业票、交接班、污泥联单、四预调度与山洪叫应、爆管关阀、CIS 热线、EAM 大修与特检、质量月报锁、AI 审签）实时联动处置
          </div>
        </div>
        <div style={{ display: 'flex', gap: 8, alignItems: 'center' }}>
          <Btn icon="refresh" loading={summarySt.loading || redlineSt.loading} onClick={refreshAll}>
            同步全域态势
          </Btn>
        </div>
      </div>

      {/* 1. 顶部 4 个 KPI 卡片 */}
      <div style={{ display: 'grid', gridTemplateColumns: 'repeat(4, minmax(0, 1fr))', gap: 12 }}>
        <Stat
          k="全域活跃待办"
          v={activeTodoN}
          unit="项"
          icon="inbox"
          tone="blue"
          sub={`当前筛选命中 ${counts.total ?? 0} 项 · 紧急 ${counts.urgent ?? 0} 项`}
          onClick={() => {
            setDomain('')
            setUrgentOnly(false)
            setPage(1)
          }}
        />
        <Stat
          k="红线硬阻塞数"
          v={redlineN}
          unit="项"
          icon="alert"
          tone="red"
          color={redlineN > 0 ? '#dc2626' : '#10b981'}
          sub={redlineN > 0 ? '特检锁/月报锁/爆管/污泥/HSE/山洪' : '当前无高危红线阻塞'}
          onClick={() => {
            setUrgentOnly(true)
            setPage(1)
          }}
        />
        <Stat
          k="涉及厂站数"
          v={plantN}
          unit="座"
          icon="factory"
          tone="aqua"
          sub={`纳管视野共 ${plants.length} 座厂站`}
        />
        <Stat
          k="AI 与数据待审数"
          v={dataAiN}
          unit="项"
          icon="db"
          tone="purple"
          sub="含月报质量反向锁与 AI 研判审签"
          onClick={() => {
            setDomain('data_ai')
            setPage(1)
          }}
        />
      </div>

      {/* 2. 两张 BizChart：五大业务域待办分布 + 厂站待办热力排行 */}
      <div style={{ display: 'grid', gridTemplateColumns: 'repeat(2, minmax(0, 1fr))', gap: 14 }}>
        <Card
          title="五大业务域待办分布"
          sub="按安全红线 / 水质合规 / 供排客服 / 资产经营 / 数据 AI 统计"
          icon="chart"
          ext={
            domain && (
              <Btn
                sm
                onClick={() => {
                  setDomain('')
                  setPage(1)
                }}
              >
                清除域筛选
              </Btn>
            )
          }
        >
          <BizChart
            option={domainChartOption}
            height={260}
            onClick={params => {
              const target = DOMAIN_OPTIONS.find(x => x.n === params?.name)
              if (target) {
                setDomain(prev => (prev === target.v ? '' : target.v))
                setPage(1)
              }
            }}
          />
        </Card>

        <Card title="厂站待办热力排行" sub="按厂站活跃待办总量与红线风险降序排列" icon="trendUp">
          <BizChart option={plantChartOption} height={260} />
        </Card>
      </div>

      {/* 3. 高危红线硬门禁实时告警条 / 阻塞卡 */}
      <Card
        title="高危红线硬门禁实时告警"
        sub="特检超期锁票、月报质量反向锁、爆管待复水、污泥超差、HSE 未关票、山洪未叫应"
        icon="alert"
        ext={
          redlines.length > 0 ? (
            <Tag c="red" dot>
              共 {redlines.length} 项硬阻塞待解除
            </Tag>
          ) : (
            <Tag c="green" dot>
              红线门禁全部正常
            </Tag>
          )
        }
      >
        {redlines.length === 0 ? (
          <Empty text="当前管辖范围内暂无高危红线阻塞事项" icon="checkCircle" sub="六大红线门禁均处于安全合规放行状态" />
        ) : (
          <div style={{ display: 'flex', flexDirection: 'column', gap: 10 }}>
            <div
              className="biz-alert biz-err"
              style={{
                display: 'flex',
                alignItems: 'center',
                justifyContent: 'space-between',
                gap: 10,
                padding: '10px 14px',
                borderRadius: 8,
                background: '#fef2f2',
                border: '1px solid #fecaca',
                color: '#991b1b',
              }}
            >
              <div style={{ display: 'flex', alignItems: 'center', gap: 8, fontWeight: 600 }}>
                <BizIcon n="alert" s={16} c="#dc2626" />
                <span>
                  检测到 {redlines.length} 项跨系统红线阻塞，请优先点击「直达处置」前往对应专业模块解除硬门禁限制。
                </span>
              </div>
              <Tag c="red">{redlines.filter(x => x.severity === 'critical').length} 项极高危</Tag>
            </div>

            <div style={{ display: 'grid', gridTemplateColumns: 'repeat(auto-fill, minmax(340px, 1fr))', gap: 10 }}>
              {redlines.map(r => (
                <div
                  key={`${r.kind}-${r.id}`}
                  onClick={() => r.link && jumpTo(r.link)}
                  style={{
                    border: '1px solid #fecaca',
                    background: r.severity === 'critical' ? '#fff5f5' : '#fffbeb',
                    borderRadius: 10,
                    padding: '12px 14px',
                    display: 'flex',
                    flexDirection: 'column',
                    justifyContent: 'space-between',
                    gap: 8,
                    cursor: r.link ? 'pointer' : undefined,
                  }}
                >
                  <div style={{ display: 'flex', alignItems: 'flex-start', justifyContent: 'space-between', gap: 8 }}>
                    <div style={{ minWidth: 0 }}>
                      <div style={{ display: 'flex', alignItems: 'center', gap: 6, flexWrap: 'wrap', marginBottom: 4 }}>
                        <Tag c={r.severity === 'critical' ? 'red' : 'orange'} dot>
                          {r.severity === 'critical' ? '极高危红线' : '红线告警'}
                        </Tag>
                        <Tag c={DOMAIN_TAG_COLOR[r.domain] || 'gray'}>{r.module}</Tag>
                        <span className="biz-muted" style={{ fontSize: 12 }}>
                          {r.plantName || '全网/集团'}
                        </span>
                      </div>
                      <div style={{ fontWeight: 600, fontSize: 14, color: '#0f172a', wordBreak: 'break-word' }}>
                        {r.title}
                      </div>
                    </div>
                  </div>
                  <div style={{ fontSize: 12, color: '#7f1d1d', lineHeight: 1.5 }}>{r.reason}</div>
                  <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 8, paddingTop: 4 }}>
                    <span className="biz-muted" style={{ fontSize: 12 }}>
                      状态：{r.status} · {fmtT(r.time)}
                    </span>
                    <Btn sm kind="danger" icon="corner" onClick={e => { e.stopPropagation(); jumpTo(r.link) }}>
                      直达处置
                    </Btn>
                  </div>
                </div>
              ))}
            </div>
          </div>
        )}
      </Card>

      {/* 4. 全域跨系统统一待办台账 */}
      <Card
        title="全域跨系统统一待办台账"
        sub={`已融合十大专业系统与基础待办 · 当前显示 ${totalItems} 条`}
        icon="clipboard"
        flush
      >
        <div style={{ padding: '12px 16px 0' }}>
          <FilterBar
            right={
              <Btn
                sm
                icon="refresh"
                onClick={() => {
                  setDomain('')
                  setPlantId('')
                  setUrgentOnly(false)
                  setKw('')
                  setPage(1)
                }}
              >
                重置筛选
              </Btn>
            }
          >
            <Select
              value={domain}
              onChange={v => {
                setDomain(v)
                setPage(1)
              }}
              all="全部业务域"
              options={DOMAIN_OPTIONS}
              style={{ minWidth: 165 }}
            />
            <PlantSelect
              plants={plants}
              value={plantId}
              onChange={v => {
                setPlantId(v)
                setPage(1)
              }}
            />
            <Check
              checked={urgentOnly}
              onChange={v => {
                setUrgentOnly(v)
                setPage(1)
              }}
            >
              仅看紧急 / 红线阻塞
            </Check>
            <Search
              value={kw}
              onChange={v => {
                setKw(v)
                setPage(1)
              }}
              placeholder="标题、编号、厂站、模块"
            />
          </FilterBar>
        </div>

        <Table
          loading={summarySt.loading}
          rows={pageRows}
          rowKey="uid"
          empty="当前筛选条件下暂无待办事项"
          columns={[
            {
              k: 'domain',
              t: '业务域',
              w: 136,
              r: r => <Tag c={DOMAIN_TAG_COLOR[r.domain] || 'gray'}>{r.domainName || DOMAIN_NAME_MAP[r.domain] || r.domain}</Tag>,
            },
            {
              k: 'module',
              t: '来源模块',
              w: 132,
              r: r => <span style={{ fontWeight: 500, color: '#334155' }}>{r.module || r.kind}</span>,
            },
            {
              k: 'plantName',
              t: '所属厂站',
              w: 124,
              r: r => <span>{r.plantName || '全网/集团'}</span>,
            },
            {
              k: 'title',
              t: '待办事项与详情',
              r: r => (
                <div style={{ minWidth: 220 }}>
                  <div style={{ fontWeight: 600, color: '#0f172a', display: 'flex', alignItems: 'center', gap: 6, flexWrap: 'wrap' }}>
                    {r.isRedline && (
                      <Tag c="red" dot>
                        红线阻塞
                      </Tag>
                    )}
                    <span>{r.title}</span>
                  </div>
                  {r.sub && (
                    <div className="biz-muted" style={{ fontSize: 12, marginTop: 2 }}>
                      {r.sub}
                    </div>
                  )}
                </div>
              ),
            },
            {
              k: 'level',
              t: '优先级',
              w: 92,
              r: r => (r.isRedline ? <Tag c="red">红线极高</Tag> : prioTag(r.level)),
            },
            {
              k: 'status',
              t: '当前状态',
              w: 128,
              r: r => (
                <div style={{ display: 'flex', flexDirection: 'column', gap: 4 }}>
                  <Tag c={r.isRedline ? 'red' : r.overdue ? 'orange' : 'blue'}>{r.status}</Tag>
                  <SlaBadge overdue={r.overdue} text={fmtT(r.time)} />
                </div>
              ),
            },
            {
              k: 'op',
              t: '操作',
              w: 112,
              fixed: 'right',
              r: r => (
                <Btn sm kind={r.isRedline ? 'danger' : 'pri'} onClick={() => jumpTo(r.link)}>
                  立即办理
                </Btn>
              ),
            },
          ]}
        />

        {totalItems > PAGE_SIZE && (
          <div style={{ padding: '8px 16px 14px' }}>
            <Pager page={curPage} size={PAGE_SIZE} total={totalItems} onChange={setPage} />
          </div>
        )}
      </Card>
    </div>
  )
}
