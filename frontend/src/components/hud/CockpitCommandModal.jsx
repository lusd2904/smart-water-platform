import React, { useEffect, useMemo, useRef, useState } from 'react'
import { useLocation, useNavigate } from 'react-router-dom'
import { useApp } from '../../ctx'
import { BIZ_MENUS } from '../../pages/biz/menu'
import { Icon, PATHS, deepLink } from './index'
import './commandModal.css'

// 驾驶舱全域 Cmd+K 指挥快搜与秒级跳转面板（T37-04）
// 聚合 4 大类目标：驾驶舱与专题大屏、组织架构视角快切、业务系统快捷办理、公众服务门户
const RECENT_STORAGE_KEY = 'sw_cockpit_cmd_recent_v1'
const MAX_RECENT = 5

const CATEGORY_TABS = [
  { key: 'all', label: '全部' },
  { key: 'cockpit', label: '驾驶舱大屏' },
  { key: 'org', label: '组织视角' },
  { key: 'biz', label: '业务办理' },
  { key: 'open', label: '公众门户' },
]

const ICON_ALIAS = {
  cockpit: 'gauge',
  water: 'drop',
  drain: 'cloudRain',
  rain: 'cloudRain',
  river: 'wave',
  village: 'home',
  house: 'home',
  plant: 'factory',
  hydro: 'wave',
  twin: 'layers',
  trend: 'trendUp',
  report: 'file',
  layout: 'grid',
  gear: 'settings',
  tool: 'wrench',
  brain: 'spark',
  robot: 'bot',
  chat: 'spark',
}

const ORG_TYPE_LABEL = {
  group: '集团总部',
  region: '区域公司',
  plant: '水务厂站',
  station: '站点',
}

const OPEN_PORTAL_TARGETS = [
  {
    id: 'open:/open',
    category: 'open',
    group: '公众服务门户',
    title: '公众服务门户首页',
    sub: '免登录 · 科普展示、水质公开与便民服务总入口',
    path: '/open',
    icon: 'eye',
    keywords: '公众服务 门户 首页 对外 gzfw mh sy open',
  },
  {
    id: 'open:/open/quality',
    category: 'open',
    group: '公众服务门户',
    title: '出水水质公开',
    sub: '公众服务 · 各水厂出水水质达标指标公示',
    path: '/open/quality',
    icon: 'flask',
    keywords: '出水水质 水质公开 公示 cssz szgk quality',
  },
  {
    id: 'open:/open/visit',
    category: 'open',
    group: '公众服务门户',
    title: '开放日预约',
    sub: '公众服务 · 环保设施公众开放日场次查询与报名',
    path: '/open/visit',
    icon: 'calendar',
    keywords: '开放日 预约 参观 kfryy visit',
  },
  {
    id: 'open:/open/complaint',
    category: 'open',
    group: '公众服务门户',
    title: '投诉建议与进度查询',
    sub: '公众服务 · 群众诉求提交及办理进度凭码查询',
    path: '/open/complaint',
    icon: 'headset',
    keywords: '投诉 建议 诉求 进度查询 tsjy complaint',
  },
]

const PINYIN_LETTERS = 'abcdefghjklmnopqrstwxyz'
const PINYIN_BOUNDARIES = '啊芭擦搭蛾发噶哈击喀垃妈拿哦啪期然撒塌挖昔压匝'
let zhCollator = null
try {
  if (typeof Intl !== 'undefined' && typeof Intl.Collator === 'function') {
    zhCollator = new Intl.Collator('zh-CN')
  }
} catch {
  zhCollator = null
}

// 生成中文字符串拼音首字母简拼，用于快搜匹配
function toPinyinInitials(text) {
  if (!text || !zhCollator) return ''
  let out = ''
  for (const ch of String(text)) {
    if (/[a-z0-9]/i.test(ch)) {
      out += ch.toLowerCase()
      continue
    }
    if (!/[\u4e00-\u9fa5]/.test(ch)) continue
    for (let i = PINYIN_BOUNDARIES.length - 1; i >= 0; i--) {
      if (zhCollator.compare(ch, PINYIN_BOUNDARIES[i]) >= 0) {
        out += PINYIN_LETTERS[i]
        break
      }
    }
  }
  return out
}

function resolveIconName(name, boardCode) {
  if (name && ICON_ALIAS[name]) return ICON_ALIAS[name]
  if (name && PATHS?.[name]) return name
  if (boardCode && ICON_ALIAS[boardCode]) return ICON_ALIAS[boardCode]
  return 'grid'
}

function readRecentIds() {
  try {
    if (typeof sessionStorage === 'undefined') return []
    const raw = sessionStorage.getItem(RECENT_STORAGE_KEY)
    const arr = raw ? JSON.parse(raw) : []
    return Array.isArray(arr) ? arr.filter(x => typeof x === 'string').slice(0, MAX_RECENT) : []
  } catch {
    return []
  }
}

function saveRecentId(id) {
  if (!id) return
  try {
    if (typeof sessionStorage === 'undefined') return
    const next = [id, ...readRecentIds().filter(x => x !== id)].slice(0, MAX_RECENT)
    sessionStorage.setItem(RECENT_STORAGE_KEY, JSON.stringify(next))
  } catch {
    /* 隐私模式或禁用存储时静默忽略 */
  }
}

function buildSearchFields(item) {
  const titleLower = (item.title || '').toLowerCase()
  const titleInitials = toPinyinInitials(item.title)
  const extraInitials = toPinyinInitials(`${item.group || ''} ${item.board || ''}`)
  const fullText = [
    item.title,
    item.sub,
    item.group,
    item.board,
    item.path,
    item.keywords,
    titleInitials,
    extraInitials,
  ]
    .filter(Boolean)
    .join(' ')
    .toLowerCase()
  return { ...item, _titleLower: titleLower, _titleInitials: titleInitials, _searchText: fullText }
}

function scoreMatch(item, queryLower, tokens) {
  if (!tokens.every(t => item._searchText.includes(t))) return -1
  let score = 1
  if (item._titleLower === queryLower) score += 100
  else if (item._titleLower.startsWith(queryLower)) score += 60
  else if (item._titleLower.includes(queryLower)) score += 35
  if (item._titleInitials && item._titleInitials.startsWith(queryLower)) score += 45
  else if (item._titleInitials && item._titleInitials.includes(queryLower)) score += 20
  if ((item.path || '').toLowerCase().includes(queryLower)) score += 15
  if (item.category === 'cockpit') score += 4
  if (item.category === 'org') score += 3
  return score
}

function CommandModalInner({ onClose }) {
  const { me, nav = [], flat = [], org, orgId, setOrgId } = useApp() || {}
  const go = useNavigate()
  const loc = useLocation()
  const [query, setQuery] = useState('')
  const [tab, setTab] = useState('all')
  const [activeIdx, setActiveIdx] = useState(0)
  const [recentIds, setRecentIds] = useState(readRecentIds)
  const inputRef = useRef(null)
  const listRef = useRef(null)

  useEffect(() => {
    inputRef.current?.focus()
  }, [])

  // 聚合 4 大类可检索跳转目标
  const allItems = useMemo(() => {
    const items = []
    const seenPaths = new Set()

    // 1. 驾驶舱与专题大屏（统一门户、跨域一张图、当前权限下全部可见一级/二级大屏）
    const addCockpit = raw => {
      if (!raw.path || seenPaths.has(raw.path)) return
      seenPaths.add(raw.path)
      items.push(buildSearchFields(raw))
    }

    addCockpit({
      id: 'cockpit:/',
      category: 'cockpit',
      group: '驾驶舱与专题大屏',
      board: '统一门户',
      title: '统一门户',
      sub: '驾驶舱总入口 · 智慧水务 AI 综合管控平台',
      path: '/',
      icon: 'home',
      keywords: '门户 首页 统一门户 导航 portal home mh sy',
    })

    addCockpit({
      id: 'cockpit:/cockpit/crossdomain',
      category: 'cockpit',
      group: '驾驶舱与专题大屏',
      board: '专题大屏',
      title: '跨域一张图',
      sub: '驾驶舱 · 供水与排水跨域联合态势一张图',
      path: '/cockpit/crossdomain',
      icon: 'map',
      keywords: '跨域 跨域一张图 一张图 供排水联动 kyyzt crossdomain',
    })

    for (const n of Array.isArray(nav) ? nav : []) {
      if (!n || n.status === 'reserved' || !Array.isArray(n.children) || !n.children.length) continue
      const boardTitle = n.code === 'cockpit' ? '驾驶舱总览' : n.name
      n.children.forEach((c, idx) => {
        if (!c?.path || c.status === 'reserved' || c.status === 'moved') return
        addCockpit({
          id: `cockpit:${c.path}`,
          category: 'cockpit',
          group: '驾驶舱与专题大屏',
          board: boardTitle,
          title: c.name,
          sub: `${boardTitle}${c.desc ? ' · ' + c.desc : ''}`,
          path: c.path,
          icon: resolveIconName(c.icon || n.icon, n.code),
          badge: c.aiModels > 0 ? `AI·${c.aiModels}` : '',
          current: loc.pathname === c.path,
          keywords: `${boardTitle} ${n.name || ''} ${n.nameEn || ''} ${n.code || ''} ${c.code || ''} ${idx === 0 ? '首页 入口' : ''}`,
        })
      })
    }

    // 2. 组织架构视角快切（集团、区域公司、水务厂站）
    const activeOrgId = String(orgId || org?.id || '')
    const baseDepth = me?.rootOrg?.path ? me.rootOrg.path.split('/').length - 3 : 0
    for (const o of Array.isArray(flat) ? flat : []) {
      if (!o?.id) continue
      const typeLabel = ORG_TYPE_LABEL[o.type] || '组织单元'
      const depth = Math.max(0, (o.path || '').split('/').length - 3 - baseDepth)
      const isCurrent = String(o.id) === activeOrgId
      items.push(
        buildSearchFields({
          id: `org:${o.id}`,
          category: 'org',
          group: '组织架构视角快切',
          title: o.name,
          sub: `${typeLabel}${o.code ? ' · ' + o.code : ''} · 切换全局数据权限视角`,
          path: o.code || typeLabel,
          orgId: o.id,
          orgType: o.type,
          indent: depth,
          current: isCurrent,
          icon: o.type === 'plant' || o.type === 'station' ? 'factory' : 'building',
          keywords: `组织 切换 视角 厂站 区域 集团 ${typeLabel} ${o.code || ''} ${o.type || ''}`,
        })
      )
    }

    // 3. 业务系统快捷办理（安全读取 BIZ_MENUS，跳转时由 deepLink 携带 ?from=）
    for (const m of Array.isArray(BIZ_MENUS) ? BIZ_MENUS : []) {
      if (!m?.code || !Array.isArray(m.subs)) continue
      for (const s of m.subs) {
        if (!s?.code || s.wip) continue
        const bizPath = `/biz/${m.code}/${s.code}`
        items.push(
          buildSearchFields({
            id: `biz:${m.code}/${s.code}`,
            category: 'biz',
            group: '业务系统快捷办理',
            board: m.name,
            title: s.name,
            sub: `${m.name}${s.from ? ' · 源自 ' + s.from : m.desc ? ' · ' + m.desc : ''}`,
            path: bizPath,
            icon: resolveIconName(m.icon),
            keywords: `业务 办理 ${m.name} ${m.code} ${s.code} ${m.desc || ''} ${s.from || ''}`,
          })
        )
      }
    }

    // 4. 公众服务门户（直达 /open*）
    for (const item of OPEN_PORTAL_TARGETS) {
      items.push(buildSearchFields({ ...item, current: loc.pathname === item.path }))
    }

    return items
  }, [nav, flat, org, orgId, me, loc.pathname])

  const countsByCategory = useMemo(() => {
    const counts = { all: allItems.length, cockpit: 0, org: 0, biz: 0, open: 0 }
    for (const it of allItems) {
      if (counts[it.category] != null) counts[it.category] += 1
    }
    return counts
  }, [allItems])

  // 根据搜索词与分类标签生成展示分组及线性可导航列表
  const { sections, flatList } = useMemo(() => {
    const q = query.trim().toLowerCase()
    const scoped = tab === 'all' ? allItems : allItems.filter(it => it.category === tab)

    if (!q) {
      const resultSections = []
      const itemMap = new Map(allItems.map(it => [it.id, it]))

      if (tab === 'all' && recentIds.length > 0) {
        const recentItems = recentIds
          .map(id => itemMap.get(id))
          .filter(Boolean)
          .map(it => ({ ...it, _renderKey: `recent:${it.id}`, _isRecent: true }))
        if (recentItems.length > 0) {
          resultSections.push({ key: 'recent', label: '最近跳转', items: recentItems })
        }
      }

      const order = ['cockpit', 'org', 'biz', 'open']
      const labels = {
        cockpit: '驾驶舱与专题大屏',
        org: '组织架构视角快切',
        biz: '业务系统快捷办理',
        open: '公众服务门户',
      }
      for (const cat of order) {
        const groupItems = scoped
          .filter(it => it.category === cat)
          .map(it => ({ ...it, _renderKey: it.id, _isRecent: false }))
        if (groupItems.length > 0) {
          resultSections.push({ key: cat, label: labels[cat], items: groupItems })
        }
      }
      return { sections: resultSections, flatList: resultSections.flatMap(sec => sec.items) }
    }

    const tokens = q.split(/\s+/).filter(Boolean)
    const matched = []
    for (const it of scoped) {
      const s = scoreMatch(it, q, tokens)
      if (s > 0) matched.push({ item: it, score: s })
    }
    matched.sort((a, b) => b.score - a.score)

    const order = ['cockpit', 'org', 'biz', 'open']
    const labels = {
      cockpit: '驾驶舱与专题大屏',
      org: '组织架构视角快切',
      biz: '业务系统快捷办理',
      open: '公众服务门户',
    }
    const resultSections = []
    for (const cat of order) {
      const groupItems = matched
        .filter(x => x.item.category === cat)
        .map(x => ({ ...x.item, _renderKey: `hit:${x.item.id}`, _isRecent: false }))
      if (groupItems.length > 0) {
        resultSections.push({ key: cat, label: labels[cat], items: groupItems })
      }
    }
    return { sections: resultSections, flatList: resultSections.flatMap(sec => sec.items) }
  }, [allItems, query, tab, recentIds])

  useEffect(() => {
    setActiveIdx(0)
  }, [query, tab])

  useEffect(() => {
    if (activeIdx >= flatList.length) {
      setActiveIdx(Math.max(0, flatList.length - 1))
    }
  }, [flatList.length, activeIdx])

  useEffect(() => {
    listRef.current?.querySelector('.hud-cmd-item.is-active')?.scrollIntoView({ block: 'nearest' })
  }, [activeIdx, flatList.length])

  const activateItem = item => {
    if (!item) return
    saveRecentId(item.id)
    setRecentIds(readRecentIds())

    if (item.category === 'org') {
      setOrgId?.(item.orgId)
      onClose?.()
      return
    }
    if (item.category === 'biz') {
      const params = org?.type === 'plant' ? { plantId: org.id } : {}
      const target = deepLink(item.path, params, loc.pathname)
      onClose?.()
      go(target)
      return
    }
    onClose?.()
    go(item.path)
  }

  // 全局监听 Esc 与上下键（即使焦点在分类标签上也能无缝键盘操控）
  useEffect(() => {
    const onDocKeyDown = e => {
      if (e.isComposing) return
      if (e.key === 'Escape') {
        e.preventDefault()
        e.stopPropagation()
        onClose?.()
        return
      }
      if (e.key === 'ArrowDown') {
        if (!flatList.length) return
        e.preventDefault()
        setActiveIdx(i => Math.min(flatList.length - 1, i + 1))
      } else if (e.key === 'ArrowUp') {
        if (!flatList.length) return
        e.preventDefault()
        setActiveIdx(i => Math.max(0, i - 1))
      } else if (e.key === 'Enter' && e.target !== inputRef.current) {
        if (e.target?.closest?.('.hud-cmd-tabs')) return
        if (flatList[activeIdx]) {
          e.preventDefault()
          activateItem(flatList[activeIdx])
        }
      }
    }
    document.addEventListener('keydown', onDocKeyDown, true)
    return () => document.removeEventListener('keydown', onDocKeyDown, true)
  }, [flatList, activeIdx, onClose])

  const onInputKeyDown = e => {
    if (e.nativeEvent?.isComposing) return
    if (e.key === 'Enter') {
      e.preventDefault()
      if (flatList[activeIdx]) activateItem(flatList[activeIdx])
    }
  }

  let runningIndex = -1

  return (
    <div
      className="hud-cmd-mask"
      onMouseDown={e => {
        if (e.target === e.currentTarget) onClose?.()
      }}
    >
      <div className="hud-cmd-dialog" role="dialog" aria-modal="true" aria-label="驾驶舱全域指挥快搜面板">
        <div className="hud-cmd-hd">
          <Icon n="search" s={18} className="hud-cmd-hd-ico" />
          <input
            ref={inputRef}
            className="hud-cmd-input"
            value={query}
            onChange={e => setQuery(e.target.value)}
            onKeyDown={onInputKeyDown}
            placeholder="搜索大屏、厂站组织切换、业务办理或公众门户（支持简拼如 zhjsc / hy / kyyzt）…"
            aria-label="全域快搜关键字"
          />
          {query && (
            <button
              type="button"
              className="hud-cmd-clear"
              onClick={() => {
                setQuery('')
                inputRef.current?.focus()
              }}
              aria-label="清空搜索"
              title="清空"
            >
              <Icon n="x" s={14} />
            </button>
          )}
          <kbd className="hud-cmd-kbd">Esc</kbd>
        </div>

        <div className="hud-cmd-tabs" role="tablist" aria-label="跳转目标分类">
          {CATEGORY_TABS.map(item => (
            <button
              key={item.key}
              type="button"
              tabIndex={-1}
              role="tab"
              aria-selected={tab === item.key}
              className={'hud-cmd-tab' + (tab === item.key ? ' on' : '')}
              onClick={() => {
                setTab(item.key)
                inputRef.current?.focus()
              }}
            >
              <span>{item.label}</span>
              <em>{countsByCategory[item.key] ?? 0}</em>
            </button>
          ))}
        </div>

        <div className="hud-cmd-list" ref={listRef} role="listbox" aria-label="快捷跳转列表">
          {!flatList.length && (
            <div className="hud-cmd-empty">
              未找到匹配「{query.trim()}」的驾驶舱、厂站组织或业务办理入口
            </div>
          )}

          {sections.map(sec => (
            <React.Fragment key={sec.key}>
              <div className="hud-cmd-grp">
                <span>{sec.label}</span>
                <em>{sec.items.length} 项</em>
              </div>
              {sec.items.map(item => {
                runningIndex += 1
                const idx = runningIndex
                const active = idx === activeIdx
                const indentPx = item.category === 'org' && !query.trim() && !item._isRecent ? (item.indent || 0) * 14 : 0
                return (
                  <button
                    key={item._renderKey}
                    type="button"
                    role="option"
                    aria-selected={active}
                    className={'hud-cmd-item' + (active ? ' is-active' : '')}
                    style={indentPx ? { paddingLeft: 12 + indentPx } : undefined}
                    onMouseEnter={() => setActiveIdx(idx)}
                    onClick={() => activateItem(item)}
                  >
                    <span className={`hud-cmd-ic cat-${item.category}`}>
                      <Icon n={item.icon} s={15} />
                    </span>
                    <span className="hud-cmd-main">
                      <span className="hud-cmd-title-row">
                        <span className="hud-cmd-title">{item.title}</span>
                        {item.current && (
                          <span className="hud-cmd-badge current">
                            <Icon n="check" s={11} />
                            {item.category === 'org' ? '当前视角' : '当前页'}
                          </span>
                        )}
                        {item._isRecent && <span className="hud-cmd-badge recent">最近</span>}
                        {item.badge && <span className="hud-cmd-badge ai">{item.badge}</span>}
                      </span>
                      <span className="hud-cmd-sub">{item.sub}</span>
                    </span>
                    <span className="hud-cmd-meta">
                      <span className="hud-cmd-path">{item.path}</span>
                    </span>
                  </button>
                )
              })}
            </React.Fragment>
          ))}
        </div>

        <div className="hud-cmd-ft">
          <span className="hud-cmd-ft-hint">
            <kbd className="hud-cmd-kbd">↑</kbd>
            <kbd className="hud-cmd-kbd">↓</kbd>
            选择
          </span>
          <span className="hud-cmd-ft-hint">
            <kbd className="hud-cmd-kbd">Enter</kbd>
            确认跳转
          </span>
          <span className="hud-cmd-ft-hint">
            <kbd className="hud-cmd-kbd">Esc</kbd>
            关闭
          </span>
          <span className="hud-cmd-ft-org" title={org?.name || '集团全域'}>
            <Icon n="building" s={13} />
            当前视角：{org?.name || '集团全域'}
          </span>
        </div>
      </div>
    </div>
  )
}

export default function CockpitCommandModal({ open, onClose }) {
  if (!open) return null
  return <CommandModalInner onClose={onClose} />
}
