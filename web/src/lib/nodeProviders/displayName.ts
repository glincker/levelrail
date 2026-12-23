// One place for provider brand capitalisation so raw plugin ids never reach the UI.
const BRAND_NAMES: Record<string, string> = {
  alibaba: 'Alibaba Cloud',
  aliyun: 'Alibaba Cloud',
  'alibaba-cloud': 'Alibaba Cloud',
  tencent: 'Tencent Cloud',
  scaleway: 'Scaleway',
  fakecloud: 'Fake cloud',
  hetzner: 'Hetzner',
  digitalocean: 'DigitalOcean',
  aws: 'AWS',
  oracle: 'Oracle Cloud',
  linode: 'Linode',
  vultr: 'Vultr',
  ovh: 'OVHcloud',
}

function titleCase(id: string): string {
  return id
    .split(/[-_\s]+/)
    .filter(Boolean)
    .map((w) => w.charAt(0).toUpperCase() + w.slice(1))
    .join(' ')
}

/** Prefers a real server name, then the brand table, then Title Case of the id. */
export function providerDisplayName(provider: {
  id?: string
  provider?: string
  name?: string
}): string {
  const id = provider.id ?? provider.provider ?? ''
  const name = (provider.name ?? '').trim()
  if (name && name !== id && name !== name.toLowerCase()) return name
  return BRAND_NAMES[id.toLowerCase()] ?? (titleCase(id) || name)
}

// ref: bc2486051c3e
