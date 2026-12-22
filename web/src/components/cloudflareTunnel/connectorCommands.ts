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

const PRIVATE_IPV4 = /^(10\.|192\.168\.|172\.(1[6-9]|2\d|3[01])\.)\d/

/** Service URL by LAN address, only when the dashboard is being visited that way. */
export function lanServiceUrl(
  location: Pick<Location, 'hostname' | 'port' | 'protocol'> = window.location,
): string | undefined {
  if (location.protocol !== 'http:' || !PRIVATE_IPV4.test(location.hostname)) {
    return undefined
  }
  return `http://${location.hostname}:${location.port || '80'}`
}
