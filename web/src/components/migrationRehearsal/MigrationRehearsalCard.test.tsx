import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import i18next from 'i18next'
import { QueryClientProvider } from '@tanstack/react-query'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { afterEach, expect, it, vi } from 'vitest'
import { createTestQueryClient } from '@/test/testQueryClient'
import dbBranches from '../../locales/en/dbBranches.json'
import migrationRehearsal from '../../locales/en/migrationRehearsal.json'
import { MigrationRehearsalCard } from './MigrationRehearsalCard'

const i18n = i18next.createInstance()
void i18n.use(initReactI18next).init({
  lng: 'en',
  resources: { en: { dbBranches, migrationRehearsal } },
  defaultNS: 'migrationRehearsal',
  interpolation: { escapeValue: false },
})

afterEach(() => {
  vi.unstubAllGlobals()
})

it('starts a rehearsal of an image and shows why the last one failed', async () => {
  const failed = {
    id: 'reh1',
    database: 'main',
    image: 'acme/web:1',
    copy_mode: 'full',
    status: 'failed',
    reason: 'the migration command exited with code 3',
    duration_ms: 1200,
    output: 'relation exists',
    created_at: '2026-12-24T00:00:00.000Z',
    finished_at: '2026-12-24T00:00:02.000Z',
  }
  const sent: unknown[] = []
  vi.stubGlobal(
    'fetch',
    vi.fn((_url: string, init?: RequestInit) => {
      if (init?.method === 'POST') {
        sent.push(JSON.parse(init.body as string))
        return Promise.resolve(Response.json(failed, { status: 202 }))
      }
      return Promise.resolve(
        Response.json({
          rehearsals: [failed],
          command: 'npm run migrate',
          databases: ['main'],
        }),
      )
    }),
  )
  render(
    <QueryClientProvider client={createTestQueryClient()}>
      <I18nextProvider i18n={i18n}>
        <MigrationRehearsalCard appName="web" />
      </I18nextProvider>
    </QueryClientProvider>,
  )
  expect(await screen.findByText(failed.reason)).toBeInTheDocument()
  await userEvent.type(screen.getByLabelText('Image'), 'acme/web:2')
  await userEvent.click(screen.getByRole('button', { name: 'Rehearse' }))
  expect(sent).toEqual([
    { image: 'acme/web:2', database: 'main', skip_env: [] },
  ])
})
