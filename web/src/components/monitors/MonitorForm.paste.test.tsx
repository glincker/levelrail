import { fireEvent, render, screen } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { AllI18n } from '@/test/allI18n'
import { pasteInto } from '@/test/pasteInto'
import { MonitorForm } from './MonitorForm'

const value = (id: string) =>
  document.querySelector<HTMLInputElement>(`#monitor-${id}`)?.value

function open() {
  render(
    <AllI18n>
      <QueryClientProvider client={new QueryClient()}>
        <MonitorForm onDone={vi.fn()} />
      </QueryClientProvider>
    </AllI18n>,
  )
}

describe('MonitorForm paste', () => {
  beforeEach(() => {
    vi.stubGlobal('fetch', () => Promise.resolve(new Response('[]')))
  })
  afterEach(() => vi.unstubAllGlobals())

  it('switches to TCP with host and port, then undoes', () => {
    open()
    pasteInto('Paste an address', 'db:5432')
    expect(value('kind')).toBe('tcp')
    expect(value('host')).toBe('db')
    expect(value('port')).toBe('5432')
    fireEvent.click(screen.getByRole('button', { name: 'Undo' }))
    expect(value('kind')).toBe('http')
  })

  it('changes nothing for unknown text', () => {
    open()
    pasteInto('Paste an address', 'hello')
    expect(screen.getByText(/Not recognized/)).toBeTruthy()
    expect(value('kind')).toBe('http')
    expect(value('url')).toBe('')
  })

  it('offers the fitting check when the value is pasted in the wrong field', () => {
    open()
    fireEvent.paste(document.querySelector('#monitor-url') as Element, {
      clipboardData: { getData: () => 'db:5432' },
    })
    expect(value('kind')).toBe('http')
    fireEvent.click(screen.getByRole('button', { name: 'Use it' }))
    expect(value('kind')).toBe('tcp')
    expect(value('host')).toBe('db')
  })
})
