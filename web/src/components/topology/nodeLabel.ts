// Card titles are tight; keep the part that tells siblings apart.
const LABEL_MAX = Number(import.meta.env.VITE_CANVAS_LABEL_MAX ?? 24)
const HEAD_SHARE = 0.45

export function middleEllipsis(label: string, max = LABEL_MAX): string {
  if (label.length <= max) return label
  // Hostnames differ at the front and share a long tail, so keep name and TLD.
  const dot = label.indexOf('.')
  const tld = label.slice(label.lastIndexOf('.') + 1)
  if (dot > 0 && dot < label.lastIndexOf('.')) {
    // Host-like names: the first label plus the registrable tail (name.tld) when it fits.
    const room = max - 1
    const parts = label.split('.')
    const reg = parts.slice(-2).join('.')
    const tail = reg.length <= room - 4 ? reg : tld
    const head = label.slice(0, Math.min(dot, room - tail.length))
    return `${head}\u2026${tail}`
  }
  const keep = max - 1
  const head = Math.round(keep * HEAD_SHARE)
  return `${label.slice(0, head)}…${label.slice(label.length - (keep - head))}`
}

// ref: 2d04cb70ad17
