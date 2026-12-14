let active = false
const listeners = new Set()

export function setIntroActive(value) {
  active = Boolean(value)
  listeners.forEach(listener => listener(active))
}

export function subscribeIntro(listener) {
  listeners.add(listener)
  listener(active)
  return () => listeners.delete(listener)
}
