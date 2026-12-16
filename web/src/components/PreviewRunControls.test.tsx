import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClientProvider } from '@tanstack/react-query'
import { afterEach, describe, expect, it, vi } from 'vitest'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import previewsEn from '@/locales/en/previews.json'
import { PreviewRunControls } from './PreviewRunControls'
import { createTestQueryClient } from '@/test/testQueryClient'

const testI18n = i18next.createInstance()
void testI18n.use(initReactI18next).init({
  lng: 'en',
  fallbackLng: 'en',
  ns: ['previews'],
  defaultNS: 'previews',
  resources: { en: { previews: previewsEn } },
  interpolation: { escapeValue: false },
})

function renderControls(stopped: boolean) {
  return render(
    <QueryClientProvider client={createTestQueryClient()}>
      <I18nextProvider i18n={testI18n}>
        <PreviewRunControls
          appName="demo-app"
          prNumber={42}
          stopped={stopped}
        />
      </I18nextProvider>
    </QueryClientProvider>,
  )
}

describe('PreviewRunControls', () => {
  afterEach(() => {
    vi.restoreAllMocks()
  })

  it('posts stop for a running preview and wake for a stopped one', async () => {
    const fetchSpy = vi.spyOn(globalThis, 'fetch').mockResolvedValue({
      ok: true,
      status: 200,
      json: () => Promise.resolve({}),
    } as unknown as Response)
    const user = userEvent.setup()

    const first = renderControls(false)
    await user.click(screen.getByRole('button', { name: /stop preview/i }))
    await waitFor(() => {
      expect(fetchSpy).toHaveBeenCalledWith(
        '/api/v1/apps/demo-app/previews/42/stop',
        { method: 'POST' },
      )
    })
    first.unmount()

    renderControls(true)
    await user.click(screen.getByRole('button', { name: /wake preview/i }))
    await waitFor(() => {
      expect(fetchSpy).toHaveBeenCalledWith(
        '/api/v1/apps/demo-app/previews/42/wake',
        { method: 'POST' },
      )
    })

    await user.click(screen.getByRole('button', { name: /redeploy preview/i }))
    await waitFor(() => {
      expect(fetchSpy).toHaveBeenCalledWith(
        '/api/v1/apps/demo-app/previews/42/redeploy',
        { method: 'POST' },
      )
    })
  })
})
