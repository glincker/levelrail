import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import i18next from 'i18next'
import type { ReactNode } from 'react'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { AppRegistryLoginCard } from './AppRegistryLoginCard'
import appRowsEn from '../locales/en/appRows.json'
import type { AppDetail } from '../types/appDetail'

const mutate = vi.fn()

vi.mock('../queries/apps', () => ({
  useUpdateApp: () => ({ mutate, isPending: false, isError: false }),
}))
vi.mock('../queries/registryCredentials', () => ({
  useRegistryCredentialsOptional: () => ({
    data: [{ id: 'rc_1', name: 'ghcr', registry_host: 'ghcr.io' }],
    isError: false,
  }),
}))
vi.mock('../hooks/useAbilities', () => ({
  useAbilities: () => ({ role: null, can: () => false }),
}))
vi.mock('../hooks/useUnsavedGuard', () => ({ useUnsavedGuard: () => null }))
vi.mock('@tanstack/react-router', () => ({
  Link: ({ children }: { children?: ReactNode }) => <a href="/">{children}</a>,
}))

const i18n = i18next.createInstance()
void i18n.use(initReactI18next).init({
  lng: 'en',
  ns: ['appRows'],
  resources: { en: { appRows: appRowsEn } },
  interpolation: { escapeValue: false },
})

const copy = appRowsEn.registryLogin

async function pickAndSave(current: string | undefined, option: string) {
  const user = userEvent.setup()
  const app = {
    name: 'web',
    image: 'ghcr.io/acme/web:1',
    registry_credential: current,
  } as AppDetail
  render(
    <I18nextProvider i18n={i18n}>
      <AppRegistryLoginCard app={app} />
    </I18nextProvider>,
  )
  expect(screen.getByRole('button', { name: copy.save })).toBeDisabled()
  await user.click(screen.getByRole('combobox'))
  await user.click(await screen.findByRole('option', { name: option }))
  await user.click(screen.getByRole('button', { name: copy.save }))
  return mutate.mock.calls[0]?.[0] as AppDetail
}

describe('AppRegistryLoginCard', () => {
  beforeEach(() => {
    mutate.mockReset()
  })

  it('attaches a saved login', async () => {
    const sent = await pickAndSave(undefined, 'ghcr (ghcr.io)')
    expect(sent.registry_credential).toBe('ghcr')
  })

  it('sends an empty value for None so the server clears it', async () => {
    const sent = await pickAndSave('ghcr', copy.none)
    expect(sent.registry_credential).toBe('')
  })
})
