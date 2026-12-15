let active = false
const listeners = new Set()
const owners = new Set()
const legacyOwner = Symbol('legacy-intro')

// Live tours keep host rendering enabled; the one-argument legacy API is intact.
export function setIntroActive(value, { live = false, owner = legacyOwner } = {}) {
  if (value && !live) owners.add(owner)
  else owners.delete(owner)
  const next = owners.size > 0
  if (next === active) return
  active = next
  listeners.forEach(listener => listener(active))
}

export function subscribeIntro(listener) {
  listeners.add(listener)
  listener(active)
  return () => listeners.delete(listener)
}
