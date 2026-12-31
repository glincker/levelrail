import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { describe, expect, it, vi } from 'vitest'
import agentWay from '../../locales/en/agentWay.json'
import { AgentWayChooser } from './AgentWayChooser'

describe('AgentWayChooser', () => {
  it('lists the CLI first, selected and recommended, with no memory figure', async () => {
    const i18n = i18next.createInstance()
    await i18n.use(initReactI18next).init({
      lng: 'en',
      ns: ['agentWay'],
      resources: { en: { agentWay } },
    })
    const onChange = vi.fn()
    const { container } = render(
      <I18nextProvider i18n={i18n}>
        <AgentWayChooser value="cli" onChange={onChange} />
      </I18nextProvider>,
    )
    const [cli, mcp] = screen.getAllByRole('radio')
    expect(cli).toBeChecked()
    expect(cli).toHaveAccessibleName(/CLI.*Recommended/)
    expect(mcp).toHaveAccessibleName(/MCP.*Optional/)
    expect(container.textContent).not.toMatch(/\d/)
    await userEvent.click(mcp!)
    expect(onChange).toHaveBeenCalledWith('mcp')
  })
})
