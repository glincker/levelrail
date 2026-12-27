// A zone drain is driven by the browser, so what is left must survive a reload.
const KEY = 'levelrail.zoneDrain'

export interface UnfinishedZoneDrain {
  zone: string
  nodeIds: string[]
}

export function readZoneDrain(): UnfinishedZoneDrain | null {
  try {
    const raw = window.localStorage.getItem(KEY)
    if (!raw) return null
    const value = JSON.parse(raw) as Partial<UnfinishedZoneDrain>
    return typeof value.zone === 'string' && Array.isArray(value.nodeIds)
      ? { zone: value.zone, nodeIds: value.nodeIds }
      : null
  } catch {
    return null
  }
}

export function saveZoneDrain(value: UnfinishedZoneDrain): void {
  try {
    if (value.nodeIds.length === 0) {
      window.localStorage.removeItem(KEY)
      return
    }
    window.localStorage.setItem(KEY, JSON.stringify(value))
  } catch {
    // Storage can be blocked, the drain itself still runs.
  }
}

// ref: 86b96a7cc474
