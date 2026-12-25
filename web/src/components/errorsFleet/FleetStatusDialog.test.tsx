import { fireEvent, render, screen } from '@testing-library/react'
import { QueryClientProvider } from '@tanstack/react-query'
import { afterEach, describe, expect, it, vi } from 'vitest'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import FleetStatusDialog from './FleetStatusDialog'
import commonEn from '../../locales/en/common.json'
import fleetEn from '../../locales/en/errorsFleet.json'
import { createTestQueryClient } from '@/test/testQueryClient'

const testI18n = i18next.createInstance()
void testI18n.use(initReactI18next).init({
  lng: 'en',
  fallbackLng: 'en',
  ns: ['errorsFleet', 'common'],
  defaultNS: 'errorsFleet',
  resources: { en: { errorsFleet: fleetEn, common: commonEn } },
  interpolation: { escapeValue: false },
})

afterEach(() => vi.unstubAllGlobals())

describe('FleetStatusDialog', () => {
  it('shows old statuses, leaves changed errors out and offers undo', async () => {
    const sent: { items: { app: string }[]; dry_run: boolean }[] = []
    vi.stubGlobal(
      'fetch',
      vi.fn((_url: string, init: RequestInit) => {
        const body = JSON.parse(init.body as string) as (typeof sent)[number]
        sent.push(body)
        const state = body.dry_run ? 'would' : 'done'
        return Promise.resolve(
          Response.json({
            dry_run: body.dry_run,
            results: body.items.map((i) => ({
              app: i.app,
              fingerprint: 'f',
              title: `boom ${i.app}`,
              from: 'open',
              to: 'resolved',
              state: body.dry_run && i.app === 'worker' ? 'changed' : state,
            })),
            undo: body.dry_run
              ? []
              : [
                  {
                    app: 'web',
                    fingerprint: 'f',
                    seen: 'resolved',
                    to: 'open',
                  },
                ],
          }),
        )
      }),
    )
    render(
      <I18nextProvider i18n={testI18n}>
        <QueryClientProvider client={createTestQueryClient()}>
          <FleetStatusDialog
            items={['web', 'worker'].map((app) => ({
              app,
              fingerprint: 'f',
              seen: 'open',
              to: 'resolved',
            }))}
            onClose={() => undefined}
          />
        </QueryClientProvider>
      </I18nextProvider>,
    )
    fireEvent.click(await screen.findByRole('button', { name: 'Change 1' }))
    fireEvent.click(await screen.findByRole('button', { name: 'Undo' }))
    await screen.findByText('Undoing the change')
    expect(sent.map((s) => [s.dry_run, s.items.map((i) => i.app)])).toEqual([
      [true, ['web', 'worker']],
      [false, ['web']],
      [false, ['web']],
    ])
  })

  it('keeps the applied part and its undo when a later part fails', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn((_url: string, init: RequestInit) => {
        const body = JSON.parse(init.body as string) as {
          items: { app: string }[]
          dry_run: boolean
        }
        if (!body.dry_run && body.items[0]?.app === 'worker') {
          return Promise.resolve(
            Response.json({ error: 'boom' }, { status: 500 }),
          )
        }
        return Promise.resolve(
          Response.json({
            dry_run: body.dry_run,
            results: body.items.map((i) => ({
              app: i.app,
              fingerprint: 'f',
              from: 'open',
              to: 'resolved',
              state: body.dry_run ? 'would' : 'done',
            })),
            undo: body.dry_run
              ? []
              : [
                  {
                    app: 'web',
                    fingerprint: 'f',
                    seen: 'resolved',
                    to: 'open',
                  },
                ],
          }),
        )
      }),
    )
    render(
      <I18nextProvider i18n={testI18n}>
        <QueryClientProvider client={createTestQueryClient()}>
          <FleetStatusDialog
            items={['web', 'worker'].map((app) => ({
              app,
              fingerprint: 'f',
              seen: 'open',
              to: 'resolved',
            }))}
            chunkSize={1}
            onClose={() => undefined}
          />
        </QueryClientProvider>
      </I18nextProvider>,
    )
    fireEvent.click(await screen.findByRole('button', { name: 'Change 2' }))
    await screen.findByText(/Could not change errors: boom/)
    expect(screen.getByRole('status').textContent).toContain('1 changed.')
    expect(screen.getByRole('button', { name: 'Undo' })).toBeTruthy()
  })
})
