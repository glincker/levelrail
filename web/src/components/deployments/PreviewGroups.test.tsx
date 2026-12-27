import { fireEvent, render, screen } from '@testing-library/react'
import { QueryClientProvider } from '@tanstack/react-query'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { createTestQueryClient } from '@/test/testQueryClient'
import previews from '../../locales/en/previews.json'
import { PreviewGroups } from './PreviewGroups'

vi.mock('../../hooks/useCanDeploy', () => ({ useCanDeploy: () => true }))

const i18n = i18next.createInstance()
void i18n.use(initReactI18next).init({
  lng: 'en',
  ns: ['previews'],
  resources: { en: { previews } },
  interpolation: { escapeValue: false },
})

function json(body: unknown, status = 200): Response {
  return {
    ok: status < 300,
    status,
    json: () => Promise.resolve(body),
  } as unknown as Response
}

const member = (app_name: string) => ({
  app_name,
  preview_app_id: `${app_name}-pr-7`,
  status: 'active',
})

afterEach(() => vi.unstubAllGlobals())

describe('PreviewGroups', () => {
  it('names every app before removing and lists the failed ones', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn((_url: string, init?: RequestInit) =>
        Promise.resolve(
          init?.method === 'POST'
            ? json({ removed: ['web'], failed: { api: 'node offline' } }, 207)
            : json([
                {
                  repo: 'github.com/a/b',
                  pr_number: 7,
                  previews: [member('api'), member('web')],
                },
              ]),
        ),
      ),
    )
    render(
      <QueryClientProvider client={createTestQueryClient()}>
        <I18nextProvider i18n={i18n}>
          <PreviewGroups />
        </I18nextProvider>
      </QueryClientProvider>,
    )
    fireEvent.click(await screen.findByRole('button', { name: 'Remove all' }))
    expect(screen.getByText(/preview of api/)).toBeTruthy()
    expect(screen.getByText(/preview of web/)).toBeTruthy()
    const buttons = screen.getAllByRole('button', { name: 'Remove all' })
    fireEvent.click(buttons[buttons.length - 1] as HTMLElement)
    expect(await screen.findByText(/api: node offline/)).toBeTruthy()
  })
})
