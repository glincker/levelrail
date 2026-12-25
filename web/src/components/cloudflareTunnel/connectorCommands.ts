import type { DesktopOS } from '@/lib/clientPlatform'

export const TUNNELS_URL = 'https://dash.cloudflare.com/?to=/:account/tunnels'

export const PLATFORMS = [
  'apt',
  'rpm',
  'arm',
  'docker',
  'macos',
  'windows',
  'nas',
] as const
export type ConnectorPlatform = (typeof PLATFORMS)[number]

export const WINDOWS_MSI =
  'https://github.com/cloudflare/cloudflared/releases/latest/download/cloudflared-windows-amd64.msi'

// Sources: pkg.cloudflare.com and Cloudflare's cloudflared downloads page.
export const INSTALL_COMMANDS: Partial<Record<ConnectorPlatform, string>> = {
  apt: `sudo mkdir -p --mode=0755 /usr/share/keyrings
curl -fsSL https://pkg.cloudflare.com/cloudflare-main.gpg | sudo tee /usr/share/keyrings/cloudflare-main.gpg >/dev/null
echo 'deb [signed-by=/usr/share/keyrings/cloudflare-main.gpg] https://pkg.cloudflare.com/cloudflared any main' | sudo tee /etc/apt/sources.list.d/cloudflared.list
sudo apt-get update && sudo apt-get install cloudflared`,
  rpm: `curl -fsSl https://pkg.cloudflare.com/cloudflared.repo | sudo tee /etc/yum.repos.d/cloudflared.repo
sudo yum install cloudflared`,
  arm: `curl -fsSLO https://github.com/cloudflare/cloudflared/releases/latest/download/cloudflared-linux-arm64.deb
sudo dpkg -i cloudflared-linux-arm64.deb`,
  macos: 'brew install cloudflared',
}

export const VERIFY_COMMANDS: Record<ConnectorPlatform, string> = {
  apt: 'sudo systemctl status cloudflared',
  rpm: 'sudo systemctl status cloudflared',
  arm: 'sudo systemctl status cloudflared',
  docker: 'docker logs cloudflared',
  macos: 'sudo launchctl list | grep cloudflared',
  windows: 'Get-Service cloudflared',
  nas: 'sudo docker logs cloudflared',
}

export function runCommand(platform: ConnectorPlatform, token: string): string {
  if (platform === 'windows') return `cloudflared.exe service install ${token}`
  if (platform === 'docker' || platform === 'nas') {
    const sudo = platform === 'nas' ? 'sudo ' : ''
    return `${sudo}docker run -d --name cloudflared --restart unless-stopped cloudflare/cloudflared:latest tunnel --no-autoupdate run --token ${token}`
  }
  return `sudo cloudflared service install ${token}`
}

/** A NAS server wins over the browser OS; an unknown browser means a Linux server. */
export function defaultPlatform(
  dsm: boolean | undefined,
  visitor: DesktopOS | 'unknown',
): ConnectorPlatform {
  if (dsm) return 'nas'
  if (visitor === 'mac') return 'macos'
  return visitor === 'windows' ? 'windows' : 'apt'
}

const TOKEN_PATTERN = /eyJ[A-Za-z0-9+/_-]{16,}={0,2}/
const RUN_TOKEN_PATTERN = /--token\s+'?([^'\s]+)'?\s*$/

/** The token inside a pasted install command; anything else is returned unchanged. */
export function extractTunnelToken(input: string): string {
  const found = TOKEN_PATTERN.exec(input)?.[0]
  return found && /[\s'"]/.test(input.trim()) ? found : input
}

/** The token carried by the server's Docker run command. */
export function tokenFromRunCommand(command: string): string | undefined {
  return RUN_TOKEN_PATTERN.exec(command)?.[1]
}
