export const TTL_SECONDS = { '30m': 1800, '1h': 3600, '4h': 14400 } as const
export type Ttl = keyof typeof TTL_SECONDS
export const TTLS: readonly Ttl[] = ['30m', '1h', '4h']

export const EXEC_TIMEOUT_SECONDS = 60

// Mirrors the server's snapshot name rule.
export const isSnapshotName = (value: string) =>
  /^(?!sn_|im_)[A-Za-z0-9][A-Za-z0-9._-]{0,127}$/.test(value)

// Mirrors the server's box name rule.
export const isBoxName = (value: string) =>
  /^[a-z0-9][a-z0-9-]{0,62}$/.test(value)

// ref: 0ea082bcc12c
