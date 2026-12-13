// Hosted forges with a fixed address; mirrors the server's forge preset list.
export interface GitPreset {
  id: string
  kind: 'forgejo'
  instanceUrl: string
  brand: string
  name: string
}

export const GIT_PRESETS: readonly GitPreset[] = [
  {
    id: 'codeberg',
    kind: 'forgejo',
    instanceUrl: 'https://codeberg.org',
    brand: 'codeberg',
    name: 'Codeberg',
  },
]

export function presetsFor(kind: string): GitPreset[] {
  return GIT_PRESETS.filter((p) => p.kind === kind)
}

// ref: f7da75541b33
