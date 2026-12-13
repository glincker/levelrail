import { fireEvent, render, screen } from '@testing-library/react'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { describe, expect, it, vi } from 'vitest'
import commonEn from '../../locales/en/common.json'
import integrationsEn from '../../locales/en/integrations.json'
import { AgentListingCard } from './AgentListingCard'

vi.mock('@/hooks/useBrand', () => ({
  useBrand: () => ({ ShortName: 'Levelrail', BinaryName: 'levelrail' }),
}))

describe('AgentListingCard', () => {
  it('shows stdio and remote snippets and switches client', async () => {
    const i18n = i18next.createInstance()
    await i18n.use(initReactI18next).init({
      lng: 'en',
      resources: { en: { integrations: integrationsEn, common: commonEn } },
    })
    render(
      <I18nextProvider i18n={i18n}>
        <AgentListingCard />
      </I18nextProvider>,
    )
    expect(screen.getByText('Local server (stdio)')).toBeTruthy()
    expect(document.body.textContent).toContain('/mcp')
    expect(document.body.textContent).toContain('Bearer ${APP_API_TOKEN}')
    fireEvent.click(screen.getByLabelText('Codex'))
    expect(document.body.textContent).toContain('bearer_token_env_var')
    expect(document.body.textContent).not.toContain('Windsurf')
  })
})
