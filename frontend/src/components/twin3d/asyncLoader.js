export function createProgressiveLoader(rootGroup, tasks = [], options = {}) {
  const ordered = [...tasks].sort((a, b) => (a.priority ?? 10) - (b.priority ?? 10))
  let cancelled = false, running = false, completed = 0
  const raf = callback => (globalThis.requestAnimationFrame || (fn => setTimeout(() => fn(Date.now()), 16)))(callback)
  const frame = () => new Promise(resolve => raf(resolve))
  const report = currentName => options.onProgress?.({ loaded: completed, total: ordered.length, pct: ordered.length ? completed / ordered.length : 1, currentName })
  async function run() {
    if (running || cancelled) return
    running = true
    if (!ordered.length) { report(null); options.onDone?.(); running = false; return }
    let sliceStart = globalThis.performance?.now?.() ?? Date.now()
    while (!cancelled && completed < ordered.length) {
      const task = ordered[completed]
      report(task.name)
      try {
        const object = await task.build()
        if (cancelled) break
        if (object) rootGroup.add(object)
      } catch (error) {
        if (!cancelled) options.onError?.(error, task)
      }
      if (cancelled) break
      completed += 1
      report(completed < ordered.length ? ordered[completed].name : task.name)
      const now = globalThis.performance?.now?.() ?? Date.now()
      if (now - sliceStart >= Math.max(1, options.batchMs ?? 10) && completed < ordered.length) {
        await frame()
        sliceStart = globalThis.performance?.now?.() ?? Date.now()
      }
    }
    running = false
    if (!cancelled && completed >= ordered.length) options.onDone?.()
  }
  return { start() { if (!cancelled) void run(); return this }, cancel() { cancelled = true } }
}
