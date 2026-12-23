import { fireEvent, render, screen } from '@testing-library/react'
import { QueryClientProvider } from '@tanstack/react-query'
import i18next from 'i18next'
import { initReactI18next } from 'react-i18next'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { CloneEnvironmentDialog } from './CloneEnvironmentDialog'
import { createTestQueryClient } from '@/test/testQueryClient'
import envDialogsEn from '../locales/en/envDialogs.json'

void i18next.use(initReactI18next).init({
  lng: 'en',
  fallbackLng: 'en',
  ns: ['envDialogs'],
  defaultNS: 'envDialogs',
  resources: { en: { envDialogs: envDialogsEn } },
  interpolation: { escapeValue: false },
})

const canMock = vi.hoisted(() => vi.fn<(a: string) => boolean>())

vi.mock('../hooks/useAbilities', () => ({
  useAbilities: () => ({ role: null, can: canMock }),
}))
vi.mock('@tanstack/react-router', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@tanstack/react-router')>()
  return { ...actual, useNavigate: () => vi.fn() }
})

function open() {
  vi.stubGlobal(
    'fetch',
    vi.fn(() => Promise.reject(new Error('offline'))),
  )
  render(
    <QueryClientProvider client={createTestQueryClient()}>
      <CloneEnvironmentDialog
        environmentId="env-prod"
        environmentName="prod"
        projectId="proj1"
      />
    </QueryClientProvider>,
  )
  fireEvent.click(screen.getByText('Clone environment...'))
}

describe('CloneEnvironmentDialog secrets gating', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
    canMock.mockReset()
  })

  it('hides the secrets choice without read:sensitive', async () => {
    canMock.mockReturnValue(false)
    open()
    await screen.findByLabelText('New environment name')
    expect(
      screen.queryByRole('radio', { name: /With secret values/ }),
    ).toBeNull()
  })

  it('shows it unselected and warns once chosen with read:sensitive', async () => {
    canMock.mockImplementation((a) => a === 'read:sensitive')
    open()
    const card = await screen.findByRole('radio', {
      name: /With secret values/,
    })
    expect(card).toHaveAttribute('aria-checked', 'false')
    expect(screen.queryByRole('note')).toBeNull()
    fireEvent.click(card)
    expect(screen.getByRole('note')).toHaveTextContent(/real copies/)
  })
})
