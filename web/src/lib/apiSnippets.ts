import type { TokenAbility } from '../types/token'
import { activeClient, shellQuote } from './cliCommand'
import { cliSnippets } from './cliSnippets'

// The token is only ever referenced by variable name, never inlined.
const AUTH_HEADER = '-H "Authorization: Bearer $LEVELRAIL_TOKEN"'

export type ApiSnippetId = 'curl' | 'cli' | 'python' | 'go'

export interface ApiSnippet {
  id: ApiSnippetId
  /** Product or language name, not translated. */
  label: string
  language: string
  code: string
}

/** "List apps" in each client; keep in step with docs/sdks.md. */
export function listAppsSnippets(base: string): ApiSnippet[] {
  return [
    {
      id: 'curl',
      label: 'curl',
      language: 'shell',
      code: `curl ${AUTH_HEADER} ${base}/api/v1/apps`,
    },
    {
      id: 'cli',
      label: 'CLI',
      language: 'shell',
      code: `export LEVELRAIL_API_URL=${shellQuote(base)}\n${cliSnippets.appsList()}`,
    },
    {
      id: 'python',
      label: 'Python',
      language: 'python',
      code: [
        'import os',
        'import levelrail',
        '',
        `client = levelrail.Client(${JSON.stringify(base)}, os.environ["LEVELRAIL_TOKEN"])`,
        'apps, next_cursor = client.list_apps(limit=50)',
      ].join('\n'),
    },
    {
      id: 'go',
      label: 'Go',
      language: 'go',
      code: [
        `client := levelrail.New(${JSON.stringify(base)}, os.Getenv("LEVELRAIL_TOKEN"))`,
        'apps, next, err := client.ListApps(ctx, levelrail.ListOptions{Limit: 50})',
      ].join('\n'),
    },
  ]
}

/** The CI deploy step for a new token, or null when the token cannot deploy. */
export function ciDeploySnippet(
  base: string,
  abilities: readonly TokenAbility[],
): string | null {
  if (!abilities.includes('deploy') && !abilities.includes('root')) return null
  return [
    `export LEVELRAIL_API_URL=${shellQuote(base)}`,
    '# LEVELRAIL_TOKEN comes from your CI secret of the same name.',
    `${activeClient()} apps deploy YOUR_APP --image "$DEPLOY_IMAGE" --wait --timeout 5m`,
  ].join('\n')
}

/** curlForRequest renders one API call as a paste-ready curl command. */
export function curlForRequest(
  method: string,
  url: string,
  body?: string,
): string {
  const parts = [method === 'GET' ? 'curl' : `curl -X ${method}`, AUTH_HEADER]
  if (body?.trim()) {
    parts.push("-H 'Content-Type: application/json'", `-d ${shellQuote(body)}`)
  }
  parts.push(shellQuote(url))
  return parts.join(' \\\n  ')
}

// ref: 931c0922a292
