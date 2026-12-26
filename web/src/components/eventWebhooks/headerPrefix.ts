// Mirrors the header prefix in internal/eventhook.
export function headerPrefix(shortName: string): string {
  return `X-${shortName.slice(0, 1).toUpperCase()}${shortName.slice(1).toLowerCase()}`
}

// ref: 6f032ea1d760
