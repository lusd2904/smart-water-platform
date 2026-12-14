export function createProgressiveLoader(rootGroup, tasks = [], options = {}) {
  // 兼容旧调用将回调选项放在首参或省略任务队列的情况。
  if (!rootGroup?.isObject3D && (typeof rootGroup?.onProgress === 'function' || typeof rootGroup?.onDone === 'function')) {
    options = { ...rootGroup, ...options }
    rootGroup = null
  }
  if (!Array.isArray(tasks)) {
    options = { ...tasks, ...options }
    tasks = []
  }
  options = options || {}
  const ordered = tasks.map(task => typeof task === 'function'
    ? { name: '组件模型', build: task }
    : { ...task, name: task?.name || '组件模型' }
  ).sort((a, b) => (a.priority ?? 10) - (b.priority ?? 10))
  let cancelled = false, running = false, finished = false, completed = 0
  const raf = callback => (globalThis.requestAnimationFrame || (fn => setTimeout(() => fn(Date.now()), 16)))(callback)
  const frame = () => new Promise(resolve => raf(resolve))
  const report = currentName => options.onProgress?.({ loaded: completed, total: ordered.length, pct: ordered.length ? completed / ordered.length : 1, currentName })
  async function run() {
    if (running || cancelled || finished) return
    running = true
    if (!ordered.length) { finished = true; report(null); running = false; options.onDone?.(); return }
    // Always leave the mounting commit before doing detail work.
    if (options.deferFirst) await frame()
    let sliceStart = globalThis.performance?.now?.() ?? Date.now()
    while (!cancelled && completed < ordered.length) {
      const task = ordered[completed]
      report(task.name)
      try {
        const object = await task.build()
        if (cancelled) break
        if (object?.isObject3D && !object.parent && object !== rootGroup && rootGroup?.isObject3D) rootGroup.add(object)
      } catch (error) {
        if (!cancelled) options.onError?.(error, task)
      }
      if (cancelled) break
      completed += 1
      report(completed < ordered.length ? ordered[completed].name : task.name)
      const now = globalThis.performance?.now?.() ?? Date.now()
      if ((options.onePerFrame === true || now - sliceStart >= Math.min(12, Math.max(1, options.batchMs ?? 10))) && completed < ordered.length) {
        await frame()
        sliceStart = globalThis.performance?.now?.() ?? Date.now()
      }
    }
    running = false
    if (!cancelled && completed >= ordered.length) { finished = true; options.onDone?.() }
  }
  return { start() { if (!cancelled) void run(); return this }, cancel() { cancelled = true } }
}
