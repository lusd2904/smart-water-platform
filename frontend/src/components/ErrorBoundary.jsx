import React from 'react'

// 对异常信息进行脱敏与长度收敛，避免暴露内部路径、凭据或冗长堆栈
function sanitizeErrorMessage(error) {
  const raw = typeof error === 'string'
    ? error
    : (error && typeof error.message === 'string' ? error.message : '')
  if (!raw) return '模块运行过程中发生未预期异常，当前区域已自动隔离。'
  const firstLine = raw.split(/\r?\n/)[0] || ''
  const cleaned = firstLine
    .replace(/https?:\/\/[^\s)>"']+/gi, '[已脱敏链接]')
    .replace(/\bBearer\s+[A-Za-z0-9._~+/-]+=*/gi, 'Bearer [已脱敏]')
    .replace(/([?&][a-zA-Z_]*(?:auth|key|pwd|pass|sec|cred)[a-zA-Z_]*=)[^&\s]+/gi, '$1[已脱敏]')
    .replace(/(?:[A-Za-z]:)?(?:\/[\w.\-@]+){2,}/g, '[已脱敏路径]')
    .replace(/\s+/g, ' ')
    .trim()
  if (!cleaned) return '模块运行过程中发生未预期异常，当前区域已自动隔离。'
  return cleaned.length > 140 ? `${cleaned.slice(0, 140)}…` : cleaned
}

function areResetKeysChanged(prevKeys, nextKeys) {
  if (prevKeys === nextKeys) return false
  if (!Array.isArray(prevKeys) || !Array.isArray(nextKeys)) return true
  if (prevKeys.length !== nextKeys.length) return true
  for (let i = 0; i < prevKeys.length; i += 1) {
    if (!Object.is(prevKeys[i], nextKeys[i])) return true
  }
  return false
}

function resolveVariant(variant) {
  if (variant === 'light' || variant === 'dark') return variant
  if (typeof window !== 'undefined' && /^\/(biz|open)(\/|$)/.test(window.location.pathname)) {
    return 'light'
  }
  return 'dark'
}

/**
 * 全局/模块级容错边界（React Class Component）
 * 支持暗色驾驶舱科技风（dark）与浅色后台/门户风（light），支持路由切换自动复位与手动重试恢复
 */
export class ErrorBoundary extends React.Component {
  constructor(props) {
    super(props)
    this.state = {
      hasError: false,
      error: null,
      resetKey: 0,
    }
  }

  static getDerivedStateFromError(error) {
    return { hasError: true, error }
  }

  componentDidCatch(error, errorInfo) {
    const scope = this.props.scopeName || '当前模块'
    const summary = sanitizeErrorMessage(error)
    const componentHint = errorInfo?.componentStack
      ? errorInfo.componentStack.trim().split(/\r?\n/).slice(0, 2).join(' ')
      : ''
    if (typeof console !== 'undefined' && typeof console.error === 'function') {
      console.error(`[ErrorBoundary:${scope}] ${summary}`, componentHint)
    }
  }

  componentDidUpdate(prevProps) {
    if (this.state.hasError && areResetKeysChanged(prevProps.resetKeys, this.props.resetKeys)) {
      this.setState(prev => ({
        hasError: false,
        error: null,
        resetKey: prev.resetKey + 1,
      }))
    }
  }

  handleRetry = () => {
    this.props.onRetry?.()
    this.setState(prev => ({
      hasError: false,
      error: null,
      resetKey: prev.resetKey + 1,
    }))
  }

  handleGoHome = () => {
    this.setState(prev => ({
      hasError: false,
      error: null,
      resetKey: prev.resetKey + 1,
    }))
    if (typeof window !== 'undefined') {
      window.location.assign('/')
    }
  }

  handleReload = () => {
    if (typeof window !== 'undefined') {
      window.location.reload()
    }
  }

  render() {
    if (!this.state.hasError) {
      return <React.Fragment key={this.state.resetKey}>{this.props.children}</React.Fragment>
    }

    const theme = resolveVariant(this.props.variant)
    const isLight = theme === 'light'
    const scopeName = this.props.scopeName || '当前模块'
    const message = sanitizeErrorMessage(this.state.error)

    const wrapStyle = isLight
      ? {
          width: '100%',
          minHeight: '100vh',
          display: 'flex',
          alignItems: 'center',
          justifyContent: 'center',
          padding: 24,
          boxSizing: 'border-box',
          background: '#f4f7fb',
          color: '#0f172a',
          fontFamily: '-apple-system, BlinkMacSystemFont, "PingFang SC", "Microsoft YaHei", sans-serif',
        }
      : {
          width: '100%',
          height: '100%',
          minHeight: 320,
          display: 'flex',
          alignItems: 'center',
          justifyContent: 'center',
          padding: 24,
          boxSizing: 'border-box',
          color: '#e2e8f0',
          fontFamily: '-apple-system, BlinkMacSystemFont, "PingFang SC", "Microsoft YaHei", sans-serif',
        }

    const cardStyle = isLight
      ? {
          width: 'min(540px, 100%)',
          background: '#ffffff',
          border: '1px solid #e2e8f0',
          borderRadius: 12,
          padding: '28px 28px 24px',
          boxShadow: '0 12px 32px rgba(15, 23, 42, 0.08)',
          boxSizing: 'border-box',
        }
      : {
          width: 'min(560px, 100%)',
          background: 'linear-gradient(155deg, rgba(10, 28, 56, 0.92), rgba(6, 18, 38, 0.94))',
          border: '1px solid rgba(56, 189, 248, 0.36)',
          borderRadius: 10,
          padding: '26px 28px 24px',
          boxShadow: 'inset 0 0 0 1px rgba(56, 189, 248, 0.08), 0 16px 40px rgba(2, 8, 22, 0.6)',
          backdropFilter: 'blur(16px)',
          boxSizing: 'border-box',
        }

    const badgeStyle = isLight
      ? {
          display: 'inline-flex',
          alignItems: 'center',
          gap: 6,
          padding: '3px 10px',
          borderRadius: 999,
          fontSize: 12,
          fontWeight: 600,
          color: '#b45309',
          background: '#fffbeb',
          border: '1px solid #fde68a',
        }
      : {
          display: 'inline-flex',
          alignItems: 'center',
          gap: 6,
          padding: '3px 10px',
          borderRadius: 999,
          fontSize: 12,
          fontWeight: 600,
          color: '#7dd3fc',
          background: 'rgba(14, 116, 144, 0.25)',
          border: '1px solid rgba(56, 189, 248, 0.38)',
        }

    const detailStyle = isLight
      ? {
          margin: '14px 0 20px',
          padding: '10px 12px',
          borderRadius: 8,
          background: '#f8fafc',
          border: '1px solid #e2e8f0',
          color: '#475569',
          fontSize: 12.5,
          lineHeight: 1.55,
          wordBreak: 'break-word',
        }
      : {
          margin: '14px 0 20px',
          padding: '10px 12px',
          borderRadius: 6,
          background: 'rgba(4, 12, 26, 0.68)',
          border: '1px solid rgba(148, 195, 240, 0.18)',
          color: '#cbd5e1',
          fontSize: 12.5,
          lineHeight: 1.55,
          wordBreak: 'break-word',
        }

    const primaryBtnStyle = isLight
      ? {
          height: 36,
          padding: '0 16px',
          borderRadius: 8,
          border: 0,
          background: '#1677ff',
          color: '#ffffff',
          fontSize: 13.5,
          fontWeight: 600,
          cursor: 'pointer',
        }
      : {
          height: 36,
          padding: '0 16px',
          borderRadius: 6,
          border: '1px solid rgba(56, 189, 248, 0.55)',
          background: 'linear-gradient(135deg, rgba(14, 116, 144, 0.85), rgba(2, 132, 199, 0.85))',
          color: '#f0f9ff',
          fontSize: 13.5,
          fontWeight: 600,
          cursor: 'pointer',
        }

    const secondaryBtnStyle = isLight
      ? {
          height: 36,
          padding: '0 14px',
          borderRadius: 8,
          border: '1px solid #cbd5e1',
          background: '#ffffff',
          color: '#334155',
          fontSize: 13.5,
          fontWeight: 500,
          cursor: 'pointer',
        }
      : {
          height: 36,
          padding: '0 14px',
          borderRadius: 6,
          border: '1px solid rgba(148, 195, 240, 0.28)',
          background: 'rgba(15, 39, 72, 0.72)',
          color: '#cbd5e1',
          fontSize: 13.5,
          fontWeight: 500,
          cursor: 'pointer',
        }

    return (
      <div style={wrapStyle} role="alert" aria-live="polite">
        <div style={cardStyle}>
          <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', gap: 12, flexWrap: 'wrap' }}>
            <span style={badgeStyle}>模块异常隔离</span>
            <span style={{ fontSize: 12, color: isLight ? '#64748b' : '#7f9bb8' }}>作用域：{scopeName}</span>
          </div>
          <h2 style={{ margin: '12px 0 6px', fontSize: 18, fontWeight: 700, color: isLight ? '#0f172a' : '#f8fafc' }}>
            「{scopeName}」渲染异常，已自动隔离
          </h2>
          <p style={{ margin: 0, fontSize: 13.5, lineHeight: 1.6, color: isLight ? '#475569' : '#94b2d0' }}>
            为保障全局导航与其他业务屏幕正常使用，系统已拦截本次渲染异常。您可以尝试恢复当前模块或返回首页门户。
          </p>
          <div style={detailStyle}>
            <strong style={{ color: isLight ? '#334155' : '#93c5fd', fontWeight: 600 }}>异常摘要：</strong>
            {message}
          </div>
          <div style={{ display: 'flex', alignItems: 'center', gap: 10, flexWrap: 'wrap' }}>
            <button type="button" style={primaryBtnStyle} onClick={this.handleRetry}>
              重试恢复当前模块
            </button>
            <button type="button" style={secondaryBtnStyle} onClick={this.handleGoHome}>
              返回首页门户
            </button>
            <button type="button" style={secondaryBtnStyle} onClick={this.handleReload}>
              刷新页面
            </button>
          </div>
        </div>
      </div>
    )
  }
}

export default ErrorBoundary
