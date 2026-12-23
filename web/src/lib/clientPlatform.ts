// Platform details are self-reported by the client: shown as information only.
export type PlatformOS =
  'mac' | 'windows' | 'linux' | 'ios' | 'android' | 'unknown'

export type PlatformArch =
  'appleSilicon' | 'intel' | 'x64' | 'arm64' | 'arm' | 'x86'

export interface Platform {
  os: PlatformOS
  arch?: PlatformArch
  version?: string
}

const OS_WORDS: Readonly<Record<string, PlatformOS>> = {
  darwin: 'mac',
  macos: 'mac',
  windows: 'windows',
  linux: 'linux',
  ios: 'ios',
  android: 'android',
}

function archName(
  os: PlatformOS,
  arch: string | undefined,
): PlatformArch | undefined {
  switch (arch) {
    case 'arm64':
      return os === 'mac' ? 'appleSilicon' : 'arm64'
    case 'amd64':
      return os === 'mac' ? 'intel' : 'x64'
    case 'arm':
      return 'arm'
    case '386':
      return 'x86'
    default:
      return undefined
  }
}

export function platformFromParts(
  os: string | undefined,
  arch?: string,
  version?: string,
): Platform {
  const name = OS_WORDS[(os ?? '').toLowerCase()] ?? 'unknown'
  return { os: name, arch: archName(name, arch), version: version || undefined }
}

const CLIENT_AGENT =
  /^levelrail-(?:cli|mcp)\/([0-9A-Za-z.+_-]{1,40}) \((\w{1,10})\/(\w{1,10})\)/

/** platformFromUserAgent reads the CLI's own User-Agent; anything else is unknown. */
export function platformFromUserAgent(userAgent: string): Platform {
  const m = CLIENT_AGENT.exec(userAgent)
  return m ? platformFromParts(m[2], m[3], m[1]) : { os: 'unknown' }
}

/** platformFromLabel reads the server's fixed "Browser on OS" label. */
export function platformFromLabel(label: string): Platform {
  return platformFromParts(label.split(' on ')[1])
}

export type DesktopOS = 'mac' | 'windows' | 'linux'

interface NavigatorWithHints {
  userAgentData?: { platform?: string }
}

/** detectVisitorOS is the computer this browser runs on, unknown for phones. */
export function detectVisitorOS(): DesktopOS | 'unknown' {
  if (typeof navigator === 'undefined') {
    return 'unknown'
  }
  const hinted = (navigator as NavigatorWithHints).userAgentData?.platform
  const raw = (hinted || navigator.platform || '').toLowerCase()
  if (raw.includes('mac') || raw.includes('darwin')) return 'mac'
  if (raw.startsWith('win')) return 'windows'
  if (raw.includes('linux') && !/arm(v7|v8)|aarch64|android/.test(raw)) {
    return 'linux'
  }
  return 'unknown'
}

// ref: fb08cbec1ae6
