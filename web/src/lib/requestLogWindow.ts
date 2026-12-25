// Slack on both sides, since app log timestamps rarely line up with the edge.
const PAD_MS = 30_000

export function requestLogWindow(record: {
  time: string
  duration_ms: number
}): { from: string; to: string } {
  const at = Date.parse(record.time)
  const span = PAD_MS + Math.max(0, record.duration_ms)
  return {
    from: new Date(at - span).toISOString(),
    to: new Date(at + span).toISOString(),
  }
}
