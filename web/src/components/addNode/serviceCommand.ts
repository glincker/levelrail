// Mirrors printInstallAgentScript in cmd/levelrail-cli/nodes_multinode.go.
const INSTALLER_URL =
  'https://raw.githubusercontent.com/glincker/levelrail/main/scripts/install-agent.sh'

// Everything lands in a shell line, so each part must match before it is used.
const ADDR_PATTERN =
  /^([A-Za-z0-9_][A-Za-z0-9._-]*|\[[0-9A-Fa-f:]+\])(:\d{1,5})?$/
const TOKEN_PATTERN = /^[A-Za-z0-9._~+/=-]+$/
const FINGERPRINT_PATTERN = /^[A-Za-z0-9:+/=]+$/
const NAME_PATTERN = /^[a-z][a-z0-9-]*$/
// Dev and commit builds publish no agent binary.
const RELEASE_PATTERN = /^v?\d+\.\d+\.\d+(-(alpha|beta|rc)(\.?\d+)?)?$/

export interface ServiceCommandInput {
  token: string
  addr: string
  fingerprint?: string
  name?: string
  mesh?: boolean
  version?: string
}

export function serviceInstallCommand({
  token,
  addr,
  fingerprint,
  name,
  mesh,
  version,
}: ServiceCommandInput): string | null {
  if (!ADDR_PATTERN.test(addr) || !TOKEN_PATTERN.test(token)) return null
  if (fingerprint && !FINGERPRINT_PATTERN.test(fingerprint)) return null
  const args = [`--server ${addr}`, '--token-stdin']
  if (fingerprint) args.push(`--ca-fingerprint ${fingerprint}`)
  if (name && NAME_PATTERN.test(name)) args.push(`--name ${name}`)
  if (mesh) args.push('--mesh')
  if (version && RELEASE_PATTERN.test(version)) {
    args.push(`--version v${version.replace(/^v/, '')}`)
  }
  return [
    `curl -fsSL ${INSTALLER_URL} -o install-agent.sh`,
    `printf '%s' '${token}' | sudo sh install-agent.sh ${args.join(' ')}`,
  ].join('\n')
}

// ref: ba01d5dcc1b4
