import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClientProvider } from '@tanstack/react-query'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { afterEach, describe, expect, it, vi } from 'vitest'
import templatesEn from '../../locales/en/templates.json'
import { buildInstallPayload, type FormValues } from '../../lib/templateForm'
import { TemplateMailField } from './TemplateSetupOptions'
import { createTestQueryClient } from '@/test/testQueryClient'

vi.mock('@tanstack/react-router', () => ({
  Link: ({ children, to }: { children: React.ReactNode; to: string }) => (
    <a href={to}>{children}</a>
  ),
}))

let root: boolean | undefined = true
vi.mock('../../hooks/useIsRoot', () => ({
  useRootAnswer: () => ({ root, failed: false, retry: () => undefined }),
}))

const testI18n = i18next.createInstance()
void testI18n.use(initReactI18next).init({
  lng: 'en',
  ns: ['templates'],
  defaultNS: 'templates',
  resources: { en: { templates: templatesEn } },
  interpolation: { escapeValue: false },
})

function renderField(providers: unknown[]) {
  const onChange = vi.fn()
  vi.stubGlobal('fetch', () =>
    Promise.resolve(new Response(JSON.stringify({ providers }))),
  )
  render(
    <I18nextProvider i18n={testI18n}>
      <QueryClientProvider client={createTestQueryClient()}>
        <TemplateMailField providerId="" from="" onChange={onChange} />
      </QueryClientProvider>
    </I18nextProvider>,
  )
  return onChange
}

describe('TemplateMailField', () => {
  afterEach(() => {
    root = true
    vi.unstubAllGlobals()
  })

  it('picks the first provider that speaks SMTP', async () => {
    const onChange = renderField([
      { id: 'p0', backend: 'mailgun', name: 'Mailgun' },
      { id: 'p1', backend: 'smtp', name: 'Office' },
    ])
    await userEvent.click(
      await screen.findByRole('switch', { name: 'Send mail through Office' }),
    )
    expect(onChange).toHaveBeenCalledWith('p1', '')
  })

  it('links to the email settings when nothing is connected', async () => {
    renderField([])
    expect(
      await screen.findByRole('link', {
        name: templatesEn.setupOptions.mailAdd,
      }),
    ).toHaveAttribute('href', '/settings/email')
  })

  it('offers no switch without a root account', () => {
    root = false
    renderField([{ id: 'p1', backend: 'smtp', name: 'Office' }])
    expect(
      screen.getByText(templatesEn.setupOptions.mailRootOnly),
    ).toBeInTheDocument()
    expect(screen.queryByRole('switch')).toBeNull()
  })
})

describe('buildInstallPayload', () => {
  const base: FormValues = {
    name: '',
    env: {},
    customDomain: false,
    domains: {},
    project: '',
  }

  it('leaves mail and the hold to the server unless chosen', () => {
    const payload = buildInstallPayload(base)
    expect(payload.mail).toBeUndefined()
    expect(payload.hold_setup).toBeUndefined()
  })

  it('sends the chosen provider and the opt out', () => {
    const payload = buildInstallPayload({
      ...base,
      mailProvider: 'p1',
      mailFrom: ' a@b.co ',
      openBeforeSetup: true,
    })
    expect(payload.mail).toEqual({ provider_id: 'p1', from: 'a@b.co' })
    expect(payload.hold_setup).toBe(false)
  })
})
