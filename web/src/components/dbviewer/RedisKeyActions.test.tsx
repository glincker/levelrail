import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { afterEach, expect, it, vi } from 'vitest'
import RedisKeyActions from './RedisKeyActions'
import en from '../../locales/en/redisExplorer.json'
import type { RedisValue } from '../../types/databaseViewer'

const i18n = i18next.createInstance()
void i18n.use(initReactI18next).init({
  lng: 'en',
  ns: ['redisExplorer'],
  resources: { en: { redisExplorer: en } },
  interpolation: { escapeValue: false },
})

const base: RedisValue = {
  type: 'string',
  ttl: -1,
  lines: ['old'],
  truncated: false,
  encoding: 'embstr',
  size: 3,
  memoryBytes: 50,
  entries: [],
}

function show(value: RedisValue) {
  return render(
    <QueryClientProvider client={new QueryClient()}>
      <I18nextProvider i18n={i18n}>
        <RedisKeyActions
          databaseName="cache"
          keyName="k"
          value={value}
          onDeleted={vi.fn()}
        />
      </I18nextProvider>
    </QueryClientProvider>,
  )
}

afterEach(() => {
  vi.unstubAllGlobals()
})

it('sends the edit with the value it replaces', async () => {
  const fetchMock = vi.fn<
    (url: string, init: RequestInit) => Promise<Response>
  >(() => Promise.resolve(new Response('{}', { status: 200 })))
  vi.stubGlobal('fetch', fetchMock)
  const user = userEvent.setup()
  show(base)
  await user.click(screen.getByRole('button', { name: en.edit.open }))
  const field = await screen.findByLabelText(en.edit.label)
  await user.clear(field)
  await user.type(field, 'new')
  await user.click(screen.getByRole('button', { name: en.edit.save }))
  await waitFor(() => {
    expect(fetchMock).toHaveBeenCalledOnce()
  })
  const [url, init] = fetchMock.mock.calls[0]!
  expect(url).toBe('/api/v1/databases/cache/redis/write')
  expect(JSON.parse(init.body as string)).toEqual({
    action: 'set',
    key: 'k',
    value: 'new',
    expected: 'old',
    confirm: 'cache',
  })
})

it('offers no edit for a value that was cut', () => {
  show({ ...base, size: 9000 })
  expect(screen.queryByRole('button', { name: en.edit.open })).toBeNull()
  expect(screen.getByText(en.edit.blocked)).toBeInTheDocument()
})
