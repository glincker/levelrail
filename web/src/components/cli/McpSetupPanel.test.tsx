import { screen } from '@testing-library/react'
import { describe, expect, it } from 'vitest'
import { renderCli } from './cliTestUtils'
import { McpSetupPanel } from './McpSetupPanel'

describe('McpSetupPanel', () => {
  it('shows the local config and offers no remote endpoint', () => {
    const { container } = renderCli(
      <McpSetupPanel
        serverKey="acme"
        binary="acme-mcp"
        apiURL="https://lr.example.test"
      />,
    )
    expect(container.textContent).toContain('acme-mcp')
    expect(container.textContent).not.toContain('https://lr.example.test/mcp')
    expect(screen.queryByRole('button', { name: /enable/i })).toBeNull()
  })
})
