import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { createInstance } from 'i18next'
import { describe, expect, it, vi } from 'vitest'
import templates from '../../locales/en/templates.json'
import type { AppDetail } from '../../types/appDetail'
import JustInstalledBanner from './JustInstalledBanner'

vi.mock('@tanstack/react-router', () => ({
  Link: ({ children }: { children: React.ReactNode }) => (
    <a href="/x">{children}</a>
  ),
}))
vi.mock('../../queries/appUrls', () => ({
  useAppUrls: () => ({ data: undefined }),
}))
vi.mock('../overview/useAppUrl', () => ({
  useDomainUrl: () => (host: string) => `https://${host}`,
}))
vi.mock('./TemplateDeployProgress', () => ({
  TemplateDeployProgress: () => null,
}))
vi.mock('./AppAccessDetails', () => ({
  AppAccessDetailsDialog: () => <div role="dialog">credentials</div>,
}))

const i18n = createInstance()
void i18n.use(initReactI18next).init({
  lng: 'en',
  resources: { en: { templates } },
  interpolation: { escapeValue: false },
})

function renderBanner(app: Partial<AppDetail>) {
  render(
    <I18nextProvider i18n={i18n}>
      <JustInstalledBanner
        app={{ name: 'a', ...app } as AppDetail}
        stackId="a"
        onDismiss={vi.fn()}
      />
    </I18nextProvider>,
  )
}

describe('JustInstalledBanner', () => {
  it('opens the sign-in details of a template app', async () => {
    renderBanner({ template_id: 'n8n' })
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
    await userEvent.click(
      screen.getByRole('button', { name: templates.access.title }),
    )
    expect(screen.getByRole('dialog')).toBeInTheDocument()
  })

  it('offers no sign-in details for an app without generated logins', () => {
    renderBanner({})
    expect(
      screen.queryByRole('button', { name: templates.access.title }),
    ).not.toBeInTheDocument()
  })
})
