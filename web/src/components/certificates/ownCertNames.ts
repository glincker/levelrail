/** Wildcards lead: they are what decides which hosts are covered. */
export function wildcardFirst(names: string[]): string[] {
  return [...names].sort(
    (a, b) => Number(b.startsWith('*.')) - Number(a.startsWith('*.')),
  )
}

// ref: 8bb650ec8f37
