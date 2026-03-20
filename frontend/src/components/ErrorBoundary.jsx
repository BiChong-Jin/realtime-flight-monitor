import React from 'react'

export default class ErrorBoundary extends React.Component {
  constructor(props) {
    super(props)
    this.state = { hasError: false, error: null }
  }

  static getDerivedStateFromError(error) {
    return { hasError: true, error }
  }

  componentDidCatch(error, info) {
    console.error('[ErrorBoundary]', error, info.componentStack)
  }

  render() {
    if (!this.state.hasError) return this.props.children

    const msg = this.state.error?.message ?? 'UNKNOWN FAULT'

    return (
      <div className="error-screen">
        <div className="error-title">■ SYSTEM FAULT</div>
        <div className="error-msg">{msg}</div>
        <div className="error-sub">
          A CRITICAL ERROR HAS OCCURRED IN THE MONITORING SYSTEM
        </div>
        <button className="error-btn" onClick={() => window.location.reload()}>
          ▶ REBOOT SYSTEM
        </button>
      </div>
    )
  }
}
