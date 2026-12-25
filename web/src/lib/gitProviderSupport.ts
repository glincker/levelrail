import { gitHostname } from './gitHost'

interface SourceLike {
  repo_url?: string
  connection?: { provider?: string }
}

// A pasted URL has no connection, so the host decides then.
export function isAzureDevOpsSource(source: SourceLike | undefined): boolean {
  if (source?.connection?.provider) {
    return source.connection.provider === 'azure_devops'
  }
  const host = gitHostname(source?.repo_url ?? '') ?? ''
  return (
    host === 'dev.azure.com' ||
    host === 'ssh.dev.azure.com' ||
    host.endsWith('.visualstudio.com')
  )
}
