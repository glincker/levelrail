// Browser address for a clone URL (https, ssh:// or scp style). Returns null
// when the host path does not map to a web page, such as Azure's v3 SSH form.
export function gitRepoWebUrl(repoUrl: string): string | null {
  const raw = repoUrl.trim()
  const scp = /^(?:[^@/\s]+@)?([^/:\s]+):(?!\/)(\S+)$/.exec(raw)
  let host: string
  let path: string
  if (scp && !raw.includes('://')) {
    host = scp[1] ?? ''
    path = scp[2] ?? ''
  } else {
    try {
      const url = new URL(raw)
      if (!['http:', 'https:', 'ssh:'].includes(url.protocol)) return null
      host = url.protocol === 'ssh:' ? url.hostname : url.host
      path = url.pathname.replace(/^\//, '')
    } catch {
      return null
    }
  }
  const clean = path.replace(/\/$/, '').replace(/\.git$/, '')
  if (!host || !clean || host === 'ssh.dev.azure.com') return null
  return `https://${host}/${clean}`
}
