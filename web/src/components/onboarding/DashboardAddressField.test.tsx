import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { afterEach, expect, it, vi } from 'vitest'
import { DashboardAddressField } from './DashboardAddressField'
import { Wrap } from './onboardingTestKit'

afterEach(() => vi.unstubAllGlobals())

it('offers a name beside the apps and asks for its certificate', async () => {
  const saved: unknown[] = []
  vi.stubGlobal(
    'fetch',
    vi.fn((url: string, init?: RequestInit) => {
      if (init?.method === 'PUT') saved.push(JSON.parse(init.body as string))
      return Promise.resolve(
        Response.json(
          url.endsWith('/https')
            ? { state: 'off', staging: false }
            : {
                acme_enabled: false,
                hsts_enabled: false,
                apps_base_domain: 'apps.example.com',
                primary_domain: '203-0-113-10.sslip.io',
                suggested_acme_email: 'ada@example.com',
              },
        ),
      )
    }),
  )
  render(
    <Wrap>
      <DashboardAddressField />
    </Wrap>,
  )
  const field = await screen.findByLabelText('Address of this dashboard')
  expect((field as HTMLInputElement).value).toBe('panel.example.com')
  fireEvent.click(screen.getByRole('button', { name: 'Save' }))
  await waitFor(() => expect(saved).toHaveLength(1))
  expect(saved[0]).toMatchObject({
    primary_domain: 'panel.example.com',
    acme_enabled: true,
    acme_email: 'ada@example.com',
  })
})
