import { describe, expect, it } from 'vitest'
import { AGENT_CLIENTS, buildInstallURL } from './agentClients'

const input = {
  serverKey: 'levelrail',
  binary: 'levelrail-mcp',
  mode: 'agent-core',
  apiURL: 'https://panel.example.com',
} as const

const env = {
  APP_API_TOKEN: '${env:APP_API_TOKEN}',
  APP_API_URL: 'https://panel.example.com',
}

describe('buildInstallURL', () => {
  it('builds a Cursor deeplink with a base64 server entry', () => {
    const url = new URL(buildInstallURL('cursor', input) ?? '')
    expect(url.protocol).toBe('cursor:')
    expect(url.searchParams.get('name')).toBe('levelrail')
    const config = JSON.parse(atob(url.searchParams.get('config') ?? '')) as {
      env: Record<string, string>
    }
    expect(config.env).toEqual(env)
  })

  it('builds a VS Code install link with the server name', () => {
    const url = buildInstallURL('vscode', input) ?? ''
    expect(url.startsWith('vscode:mcp/install?')).toBe(true)
    const server = JSON.parse(
      decodeURIComponent(url.slice(url.indexOf('?') + 1)),
    ) as Record<string, unknown>
    expect(server).toMatchObject({ name: 'levelrail', type: 'stdio', env })
  })

  it('offers no link for other clients', () => {
    const others = AGENT_CLIENTS.filter(
      (c) => c.id !== 'cursor' && c.id !== 'vscode',
    )
    for (const c of others) {
      expect(buildInstallURL(c.id, input)).toBeNull()
    }
  })
})
