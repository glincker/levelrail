import { fireEvent, render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import i18next from 'i18next'
import { useState } from 'react'
import { initReactI18next } from 'react-i18next'
import { describe, expect, it, vi } from 'vitest'
import observabilityEn from '../locales/en/observability.json'
import uiSharedEn from '../locales/en/uiShared.json'
import inboxEn from '../locales/en/inbox.json'
import { DatabaseLogSearchPanel } from './DatabaseLogSearchPanel'
import type { DatabaseLogsSearch } from '../lib/observabilitySearch'

void i18next.use(initReactI18next).init({
  lng: 'en',
  ns: ['observability', 'uiShared', 'inbox'],
  resources: {
    en: {
      observability: observabilityEn,
      uiShared: uiSharedEn,
      inbox: inboxEn,
    },
  },
  interpolation: { escapeValue: false },
})

vi.mock('@tanstack/react-virtual', () => ({
  useVirtualizer: ({ count }: { count: number }) => ({
    getTotalSize: () => count * 22,
    measureElement: () => undefined,
    getVirtualItems: () =>
      Array.from({ length: count }, (_, index) => ({
        key: index,
        index,
        start: index * 22,
      })),
  }),
}))

const result = vi.hoisted(() => ({
  data: [] as { timestamp: string; stream: string; message: string }[],
  error: null as Error | null,
  refetch: vi.fn(),
}))

vi.mock('../queries/databaseLogs', () => ({
  useDatabaseLogSearch: () => ({
    data: result.data,
    isLoading: false,
    error: result.error,
    refetch: result.refetch,
  }),
}))

function Harness() {
  const [search, setSearch] = useState<DatabaseLogsSearch>({})
  return (
    <DatabaseLogSearchPanel
      databaseName="orders-db"
      search={search}
      onSearchChange={(patch) => {
        setSearch((prev) => ({ ...prev, ...patch }))
      }}
    />
  )
}

describe('DatabaseLogSearchPanel', () => {
  it('downloads with the current query and time range', async () => {
    render(<Harness />)
    await userEvent.type(screen.getByRole('textbox'), 'boom')
    await vi.waitFor(() => {
      const href = screen
        .getByRole('link', { name: 'Download logs' })
        .getAttribute('href')
      expect(href).toContain('/api/v1/databases/orders-db/logs/download?')
      expect(href).toContain('q=boom')
      expect(href).toContain('from=')
    })
  })

  it('puts a clipped line in the tab order so it can be read in full', () => {
    const width = vi
      .spyOn(Element.prototype, 'scrollWidth', 'get')
      .mockReturnValue(500)
    result.data = [
      {
        timestamp: '2026-01-01T00:00:00Z',
        stream: 'stdout',
        message: 'a very long log line',
      },
    ]
    render(<Harness />)
    expect(screen.getByText('a very long log line')).toHaveAttribute(
      'tabindex',
      '0',
    )
    result.data = []
    width.mockRestore()
  })

  it('retries a failed search', async () => {
    result.error = new Error('log store offline')
    render(<Harness />)
    expect(screen.getByRole('alert')).toHaveTextContent('log store offline')
    await userEvent.click(screen.getByRole('button', { name: inboxEn.retry }))
    expect(result.refetch).toHaveBeenCalled()
    result.error = null
  })

  it('keeps the absolute window picked in the download link', async () => {
    render(<Harness />)
    fireEvent.change(screen.getByLabelText('From'), {
      target: { value: '2026-09-01T10:00' },
    })
    fireEvent.change(screen.getByLabelText('To'), {
      target: { value: '2026-09-01T11:00' },
    })
    await userEvent.click(screen.getByRole('button', { name: 'Apply range' }))
    const from = encodeURIComponent(new Date('2026-09-01T10:00').toISOString())
    expect(
      screen.getByRole('link', { name: 'Download logs' }).getAttribute('href'),
    ).toContain(`from=${from}`)
  })
})

it('exports the text on screen before the search debounce finishes', async () => {
  const user = userEvent.setup()
  render(<Harness />)
  const input = screen.getByRole('textbox')
  await user.type(input, 'timeout')
  expect(
    screen.getByRole('link', { name: 'Download logs' }).getAttribute('href'),
  ).toContain('q=timeout')
  await user.click(screen.getByRole('button', { name: 'Clear search' }))
  expect(input).toHaveFocus()
  expect(input).toHaveValue('')
  await user.type(input, 'cancel{Escape}')
  expect(input).toHaveValue('')
})

it('clears an empty search in one URL update without narrowing a 30 day range', async () => {
  const onSearchChange = vi.fn()
  render(
    <DatabaseLogSearchPanel
      databaseName="orders-db"
      search={{ range: '30d', q: 'missing' }}
      onSearchChange={onSearchChange}
    />,
  )
  await userEvent.click(screen.getByRole('button', { name: 'Clear filters' }))
  expect(onSearchChange).toHaveBeenCalledTimes(1)
  expect(onSearchChange).toHaveBeenCalledWith({ q: undefined, range: '30d' })
})

it('wraps long lines and removes terminal escape sequences', async () => {
  result.data = [
    {
      timestamp: '2026-01-01T00:00:00Z',
      stream: 'stdout',
      message: '\u001b[31mimportant\u001b[0m',
    },
  ]
  try {
    render(<Harness />)
    const wrap = screen.getByRole('button', { name: 'Wrap' })
    await userEvent.click(wrap)
    expect(wrap).toHaveAttribute('aria-pressed', 'true')
    expect(screen.getByText('important')).toHaveClass('whitespace-pre-wrap')
  } finally {
    result.data = []
  }
})
