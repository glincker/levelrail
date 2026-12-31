import { cleanup, render, screen } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { afterEach, describe, expect, it, vi } from 'vitest'
import canvasEn from '../../../locales/en/canvas.json'
import commonEn from '../../../locales/en/common.json'
import { OverviewDeploys } from './OverviewDeploys'

vi.mock('../../../queries/deployments', () => ({
  fetchDeploymentPage: () => Promise.reject(new Error('recent down')),
}))
vi.mock('@/components/ApiErrorAlert', () => ({
  ApiErrorAlert: ({ error }: { error: Error }) => <p>{error.message}</p>,
}))

const i18n = i18next.createInstance()
void i18n.use(initReactI18next).init({
  lng: 'en',
  ns: ['canvas', 'common'],
  defaultNS: 'canvas',
  resources: { en: { canvas: canvasEn, common: commonEn } },
})

afterEach(() => {
  cleanup()
  vi.unstubAllGlobals()
})

describe('OverviewDeploys', () => {
  it('shows the recent list failure with a retry', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() =>
        Promise.resolve(new Response(JSON.stringify({ per_day: [] }))),
      ),
    )
    render(
      <QueryClientProvider client={new QueryClient()}>
        <I18nextProvider i18n={i18n}>
          <OverviewDeploys projectId="p1" />
        </I18nextProvider>
      </QueryClientProvider>,
    )
    expect(await screen.findByText('recent down')).toBeTruthy()
    expect(
      screen.getByRole('button', {
        name: commonEn.routeError.unreachable.retry,
      }),
    ).toBeTruthy()
  })
})
