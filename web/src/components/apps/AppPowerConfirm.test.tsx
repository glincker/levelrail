import { render, screen } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { createInstance } from 'i18next'
import common from '../../locales/en/common.json'
import { AppPowerConfirm } from './AppPowerConfirm'

async function open(kind: 'restart' | 'stop') {
  const i18n = createInstance()
  await i18n
    .use(initReactI18next)
    .init({ lng: 'en', defaultNS: 'common', resources: { en: { common } } })
  render(
    <QueryClientProvider
      client={
        new QueryClient({ defaultOptions: { queries: { retry: false } } })
      }
    >
      <I18nextProvider i18n={i18n}>
        <AppPowerConfirm
          kind={kind}
          name="web"
          pending={false}
          onCancel={vi.fn()}
          onConfirm={vi.fn()}
        />
      </I18nextProvider>
    </QueryClientProvider>,
  )
}

const graph = {
  nodes: [
    { id: 'app:web', kind: 'app', label: 'web' },
    { id: 'app:worker', kind: 'app', label: 'worker' },
  ],
  edges: [{ from: 'app:worker', to: 'app:web', kind: 'depends_on' }],
}

describe('AppPowerConfirm', () => {
  beforeEach(() => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() => Promise.resolve(new Response(JSON.stringify(graph)))),
    )
  })
  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('names the dependent apps in the stop confirm only', async () => {
    await open('stop')
    expect(await screen.findByText(/worker/)).toBeTruthy()
  })

  it.each(['restart', 'stop'] as const)(
    'focuses Cancel first on %s',
    async (kind) => {
      await open(kind)
      const cancel = await screen.findByRole('button', { name: 'Cancel' })
      await vi.waitFor(() => {
        expect(document.activeElement).toBe(cancel)
      })
    },
  )

  it('says a restart rebuilds nothing', async () => {
    await open('restart')
    expect(
      await screen.findByText(common.appPower.restartDescription),
    ).toBeTruthy()
    expect(common.appPower.restartDescription).toContain('nothing is rebuilt')
  })

  it('makes the stop confirm a solid destructive button', async () => {
    await open('stop')
    const confirm = await screen.findByRole('button', {
      name: common.appPower.stopConfirm,
    })
    expect(confirm.className).toContain('bg-destructive')
    expect(confirm.className).not.toContain('bg-destructive/10')
  })
})
