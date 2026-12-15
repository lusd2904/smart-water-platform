// Compatibility player: timing only; the main scene owns all 3D rendering.
export class IntroPlayer {
  constructor(canvas, sceneId, config, onStep, { loop = true, onEnd } = {}) {
    Object.assign(this, { canvas, sceneId, config, onStep, loop, onEnd, disposed: false, playing: false, activeStep: -1, timer: null, hiddenRemaining: null })
    this.motion = typeof window !== 'undefined' ? window.matchMedia?.('(prefers-reduced-motion: reduce)') : null
    this._motion = () => { if (this.motion?.matches) this.pause() }
    this._visibility = () => {
      if (document.hidden) {
        if (this.timer != null) this.hiddenRemaining = Math.max(0, this.nextStepAt - Date.now())
        this.clearTimer()
      } else if (this.playing) this.scheduleNext(this.hiddenRemaining ?? undefined)
    }
    this.motion?.addEventListener?.('change', this._motion)
    if (typeof document !== 'undefined') document.addEventListener('visibilitychange', this._visibility)
    this.setStep(0, false)
  }

  setStep(index, animate = true) {
    const steps = this.config?.steps
    if (this.disposed || !steps?.length || !Number.isFinite(index)) return
    this.activeStep = ((Math.trunc(index) % steps.length) + steps.length) % steps.length
    this.hiddenRemaining = null
    this.onStep?.(this.activeStep, steps[this.activeStep], animate)
    if (this.playing) this.scheduleNext()
  }

  clearTimer() {
    if (this.timer != null) clearTimeout(this.timer)
    this.timer = null
  }

  scheduleNext(delay) {
    this.clearTimer()
    if (!this.playing || this.disposed || (typeof document !== 'undefined' && document.hidden)) return
    const duration = delay ?? Math.max(2, this.config.steps[this.activeStep]?.duration || 8) * 1000
    this.nextStepAt = Date.now() + duration
    this.timer = setTimeout(() => {
      this.timer = null
      this.hiddenRemaining = null
      if (!this.playing || this.disposed) return
      if (!this.loop && this.activeStep === this.config.steps.length - 1) {
        this.pause()
        this.onEnd?.()
      } else this.setStep(this.activeStep + 1)
    }, duration)
  }

  play() {
    if (this.disposed || this.playing || this.motion?.matches || !this.config?.steps?.length) return
    this.playing = true
    this.scheduleNext()
  }
  pause() {
    this.playing = false
    this.clearTimer()
    this.hiddenRemaining = null
  }
  setPlaying(value) { value ? this.play() : this.pause() }
  // Old callers may still request these; neither allocates a renderer.
  resize() {}
  drawOnce() {}
  dispose() {
    if (this.disposed) return
    this.pause()
    this.disposed = true
    this.motion?.removeEventListener?.('change', this._motion)
    if (typeof document !== 'undefined') document.removeEventListener('visibilitychange', this._visibility)
    this.canvas = null
    this.onStep = null
    this.onEnd = null
  }
}
