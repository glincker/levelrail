import { screen } from '@testing-library/react'
import { describe, expect, it } from 'vitest'
import { AgentCliSteps } from './AgentCliSteps'
import { renderCli } from './cliTestUtils'

describe('AgentCliSteps', () => {
  it('shows the read-only agent commands and never a token', () => {
    const { container } = renderCli(
      <AgentCliSteps
        cli="testcli"
        serverUrl="https://lr.example.test"
        withSetup
      />,
    )
    expect(container.textContent).toContain(
      'testcli auth login https://lr.example.test',
    )
    expect(container.textContent).toContain(
      'testcli agents login --name coding-agent --client claude-code --ability read --api-url https://lr.example.test',
    )
    expect(container.textContent).toContain(
      'testcli agents skills install claude-code',
    )
    expect(container.textContent).not.toMatch(/--token|Bearer/)
    expect(screen.getAllByRole('button', { name: 'Copy' })).toHaveLength(4)
  })
})
