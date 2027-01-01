import { fireEvent, screen } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { renderWithQueryI18n } from '../../test/renderWithQuery'
import { RegistryVendorForm } from './RegistryVendorForm'

const { mutate } = vi.hoisted(() => ({ mutate: vi.fn() }))
vi.mock('../../queries/registryCredentials', () => ({
  useCreateRegistryCredential: () => ({ mutate, isError: false }),
}))
vi.mock('../../queries/registryVendors', () => ({
  useProbeRegistryCredential: () => ({ mutate: vi.fn(), isError: false }),
}))

function save(pick?: string) {
  const { container } = renderWithQueryI18n(
    <RegistryVendorForm
      vendor={
        {
          id: 'ecr',
          name: 'ECR',
          default_host: 'ecr.example',
          fixed_username: 'AWS',
          token_lifetime_hours: 12,
        } as Parameters<typeof RegistryVendorForm>[0]['vendor']
      }
      onDone={() => undefined}
    />,
  )
  const set = (selector: string, value: string) => {
    const input = container.querySelector(selector)
    if (input) fireEvent.change(input, { target: { value } })
  }
  set('input[type="password"]', 'secret')
  if (pick) set('input[type="date"]', pick)
  const form = container.querySelector('form')
  if (form) fireEvent.submit(form)
  expect(screen.getByDisplayValue(pick ?? '2026-03-10')).toBeTruthy()
  return (mutate.mock.calls[0]?.[0] as { expires_at?: string }).expires_at
}

describe('RegistryVendorForm expiry', () => {
  beforeEach(() => {
    mutate.mockClear()
    vi.stubEnv('TZ', 'America/New_York')
    vi.useFakeTimers({ toFake: ['Date'] })
    vi.setSystemTime(new Date('2026-03-10T09:00:00Z'))
  })
  afterEach(() => {
    vi.useRealTimers()
    vi.unstubAllEnvs()
  })

  it('sends now plus the lifetime for the untouched default', () => {
    expect(save()).toBe('2026-03-10T21:00:00.000Z')
  })

  it('sends a picked day as its local end', () => {
    expect(save('2026-03-20')).toBe('2026-03-21T03:59:59.000Z')
  })
})
