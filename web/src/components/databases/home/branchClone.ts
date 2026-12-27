// The server records "consistency=<level>" when a copy was not a point in time snapshot.
export function cloneConsistency(reason: string | undefined): string | null {
  if (!reason) return null
  return /^consistency=(.+)$/.exec(reason)?.[1] ?? reason
}

// ref: 28a07dedb9eb
