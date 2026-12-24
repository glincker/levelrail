export const TUNNELS_URL = 'https://dash.cloudflare.com/?to=/:account/tunnels'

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
