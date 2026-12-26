// Matches the reconciler's wrong-port failure (port_autofit.go).
const PORT_MISMATCH = /listens on port (\d+) but the configured port is (\d+)/i

export function detectPortMismatch(
  ...texts: (string | undefined)[]
): { actual: number; configured: number } | null {
  for (const text of texts) {
    const found = PORT_MISMATCH.exec(text ?? '')
    if (found) {
      return { actual: Number(found[1]), configured: Number(found[2]) }
    }
  }
  return null
}

// ref: d59ee1be7dd3
