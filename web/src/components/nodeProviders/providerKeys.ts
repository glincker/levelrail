const NAME_KEYS = {
  hetzner: 'nodeProviders.names.hetzner',
  digitalocean: 'nodeProviders.names.digitalocean',
  vultr: 'nodeProviders.names.vultr',
  aws: 'nodeProviders.names.aws',
  azure: 'nodeProviders.names.azure',
  gcp: 'nodeProviders.names.gcp',
  oracle: 'nodes:oracle.name',
  custom: 'nodeProviders.names.custom',
} as const

const HINT_KEYS = {
  hetzner: 'nodeProviders.hints.hetzner',
  digitalocean: 'nodeProviders.hints.digitalocean',
  vultr: 'nodeProviders.hints.vultr',
  aws: 'nodeProviders.hints.aws',
  azure: 'nodeProviders.hints.azure',
  gcp: 'nodeProviders.hints.gcp',
  oracle: 'nodes:oracle.hint',
  custom: 'nodeProviders.hints.custom',
} as const

type KnownProvider = keyof typeof NAME_KEYS

function known(name: string): KnownProvider | null {
  return name in NAME_KEYS ? (name as KnownProvider) : null
}

export function providerNameKey(name: string) {
  const k = known(name)
  return k ? NAME_KEYS[k] : null
}

export function providerHintKey(name: string) {
  const k = known(name)
  return k ? HINT_KEYS[k] : null
}

// ref: 2173ebbf75c6
