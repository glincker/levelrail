const STATES = [
  'partial',
  'suspended',
  'unreachable',
  'unreadable',
  'no_access',
  'external',
] as const

/** A state this build does not know reads as unreadable, never as empty. */
export const stateKey = (state: string) =>
  STATES.find((s) => s === state) ?? 'unreadable'

// ref: c40d45f49090
