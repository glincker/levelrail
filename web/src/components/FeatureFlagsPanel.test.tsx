import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClientProvider } from '@tanstack/react-query'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { afterEach, describe, expect, it, vi } from 'vitest'
import commonEn from '../locales/en/common.json'
import { createTestQueryClient } from '@/test/testQueryClient'
import type { FeatureFlag } from '../types/featureFlags'
import { FeatureFlagsPanel } from './FeatureFlagsPanel'

const testI18n = i18next.createInstance()
void testI18n.use(initReactI18next).init({
  lng: 'en',
  ns: ['common'],
  defaultNS: 'common',
  resources: { en: { common: commonEn } },
  interpolation: { escapeValue: false },
})

const flag: FeatureFlag = {
  id: 'ff_1',
  key: 'new-checkout',
  name: 'New checkout',
  service_name: 'web',
  enabled: false,
  rollout_percentage: 100,
  created_at: '2026-01-01T00:00:00Z',
  updated_at: '2026-01-01T00:00:00Z',
  environments: { production: true, staging: false },
  rules: [{ attribute: 'team', operator: 'equals', values: [' a, b '] }],
}

function renderPanel() {
  const fetchMock = vi.fn((_url: string, init?: RequestInit) =>
    Promise.resolve(
      new Response(JSON.stringify(init?.method === 'PUT' ? flag : [flag])),
    ),
  )
  vi.stubGlobal('fetch', fetchMock)
  render(
    <QueryClientProvider client={createTestQueryClient()}>
      <I18nextProvider i18n={testI18n}>
        <FeatureFlagsPanel appName="web" />
      </I18nextProvider>
    </QueryClientProvider>,
  )
  return fetchMock
}

async function sentBody(
  fetchMock: ReturnType<typeof renderPanel>,
): Promise<unknown> {
  const put = await waitFor(() => {
    const call = fetchMock.mock.calls.find(([, i]) => i?.method === 'PUT')
    expect(call).toBeDefined()
    return call
  })
  return JSON.parse(put?.[1]?.body as string)
}

describe('FeatureFlagsPanel targeting', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('warns that a switched off flag is still on in an environment', async () => {
    renderPanel()
    expect(
      await screen.findByText('Still on in: production'),
    ).toBeInTheDocument()
  })

  it('does not save an emptied rollout box as 0', async () => {
    const user = userEvent.setup()
    const fetchMock = renderPanel()
    await user.clear(
      await screen.findByLabelText('Rollout percentage for New checkout'),
    )
    await user.tab()
    expect(await screen.findByRole('alert')).toHaveTextContent(
      'Nothing was saved.',
    )
    expect(fetchMock.mock.calls.some(([, i]) => i?.method === 'PUT')).toBe(
      false,
    )
  })

  it('leaves untouched environments and rules out of a save', async () => {
    const user = userEvent.setup()
    const fetchMock = renderPanel()
    await user.click(await screen.findByRole('button', { name: 'Edit' }))
    await user.type(screen.getByLabelText('Description'), 'x')
    await user.click(screen.getByRole('button', { name: 'Save changes' }))
    const body = await sentBody(fetchMock)
    expect(body).not.toHaveProperty('environments')
    expect(body).not.toHaveProperty('rules')
  })

  it('sends edited rules one value per line, verbatim', async () => {
    const user = userEvent.setup()
    const fetchMock = renderPanel()
    await user.click(await screen.findByRole('button', { name: 'Edit' }))
    await user.type(screen.getByLabelText('Values, one per line'), '{Enter}c,d')
    await user.selectOptions(screen.getByLabelText('Operator'), 'in')
    await user.click(screen.getByRole('button', { name: 'Save changes' }))
    const body = await sentBody(fetchMock)
    expect(body).toHaveProperty('rules', [
      { attribute: 'team', operator: 'in', values: [' a, b ', 'c,d'] },
    ])
    expect(body).not.toHaveProperty('environments')
  })

  it('refuses two rows with the same environment name', async () => {
    const user = userEvent.setup()
    const fetchMock = renderPanel()
    await user.click(await screen.findByRole('button', { name: 'Edit' }))
    await user.click(screen.getByRole('button', { name: 'Add environment' }))
    const names = screen.getAllByLabelText('Environment name')
    // Index 2 is the new row; the field after it belongs to the Try it box.
    await user.type(names[2]!, 'staging')
    expect(screen.getByRole('alert')).toHaveTextContent(
      'Environment staging is listed twice.',
    )
    await user.click(screen.getByRole('button', { name: 'Save changes' }))
    expect(fetchMock.mock.calls.some(([, i]) => i?.method === 'PUT')).toBe(
      false,
    )
  })
})
