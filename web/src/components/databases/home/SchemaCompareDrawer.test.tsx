import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import i18next from 'i18next'
import { QueryClientProvider } from '@tanstack/react-query'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { afterEach, expect, it, vi } from 'vitest'
import { createTestQueryClient } from '@/test/testQueryClient'
import dbBranches from '../../../locales/en/dbBranches.json'
import schemaCompare from '../../../locales/en/schemaCompare.json'
import { SchemaCompareDrawer } from './SchemaCompareDrawer'

const i18n = i18next.createInstance()
void i18n.use(initReactI18next).init({
  lng: 'en',
  resources: { en: { dbBranches, schemaCompare } },
  defaultNS: 'schemaCompare',
  interpolation: { escapeValue: false },
})

afterEach(() => {
  vi.unstubAllGlobals()
})

it('compares two picked PostgreSQL databases, marks data loss and swaps the direction', async () => {
  const urls: string[] = []
  vi.stubGlobal(
    'fetch',
    vi.fn((url: string) => {
      urls.push(url)
      const body = url.includes('schema-compare')
        ? {
            summary: { added: 0, removed: 1, changed: 0 },
            changes: [
              {
                object: 'table',
                kind: 'removed',
                schema: 'public',
                name: 'old',
                data_loss: true,
              },
            ],
            sql: 'DROP TABLE x;',
            truncated: false,
          }
        : [
            { name: 'prod', engine: 'postgres' },
            { name: 'staging', engine: 'postgres' },
            { name: 'cache', engine: 'redis' },
          ]
      return Promise.resolve(Response.json(body))
    }),
  )
  render(
    <QueryClientProvider client={createTestQueryClient()}>
      <I18nextProvider i18n={i18n}>
        <SchemaCompareDrawer initialDatabase="prod" onClose={vi.fn()} />
      </I18nextProvider>
    </QueryClientProvider>,
  )
  const other = await screen.findByLabelText('Should match')
  expect(screen.queryByRole('option', { name: 'cache' })).toBeNull()
  await userEvent.selectOptions(other, 'staging')
  expect(await screen.findByText('public.old')).toBeTruthy()
  expect(screen.getByText('may lose data')).toBeTruthy()
  expect(urls).toContain('/api/v1/databases/prod/schema-compare?with=staging')
  await userEvent.click(screen.getByRole('button', { name: 'Swap' }))
  expect(
    await screen.findByText('The SQL makes staging match prod.'),
  ).toBeTruthy()
  expect(urls).toContain('/api/v1/databases/staging/schema-compare?with=prod')
})
