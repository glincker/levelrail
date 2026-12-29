import { describe, expect, it } from 'vitest'
import { AGENT_MODES, buildMcpConfig } from './agentConfig'

describe('job profiles', () => {
  it.each(['agent-core', 'coding', 'incident', 'review'] as const)(
    'passes %s as a tool profile',
    (mode) => {
      const doc = JSON.parse(
        buildMcpConfig({ serverKey: 'a', binary: 'b', mode, apiURL: '' }),
      ) as { mcpServers: { a: { args: string[] } } }
      expect(doc.mcpServers.a.args).toEqual(['--tool-profile', mode])
    },
  )

  it('lists every mode with a tool count', () => {
    expect(AGENT_MODES.map((m) => m.id)).toContain('review')
    expect(AGENT_MODES.every((m) => m.tools > 0)).toBe(true)
  })
})
