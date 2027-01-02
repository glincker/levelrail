import { screen, waitFor } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { renderWithQueryI18n } from '@/test/renderWithQuery'
import { SqliteMoveCard } from './SqliteMoveDialog'

vi.mock('../../hooks/useAbilities', () => ({
  useAbilities: () => ({ role: 'admin', can: () => true }),
}))

function stubListing(name: string, status = 200, truncated = false) {
  const fetchMock = vi.fn(() =>
    Promise.resolve(
      Response.json(
        { path: '', truncated, entries: [{ name, type: 'file' }] },
        { status },
      ),
    ),
  )
  vi.stubGlobal('fetch', fetchMock)
  return fetchMock
}

const card = () => <SqliteMoveCard app="shop" volumes={['data']} />

describe('SqliteMoveCard', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it.each([
    ['without a database file', 'notes.txt', 200],
    ['when the host cannot list volume files', 'app.sqlite3', 501],
    ['when the listing fails', 'app.sqlite3', 500],
  ])('renders nothing %s', async (_name, file, status) => {
    const fetchMock = stubListing(file, status)
    const { container } = renderWithQueryI18n(card())
    await waitFor(() => expect(fetchMock).toHaveBeenCalled())
    await new Promise((resolve) => setTimeout(resolve, 50))
    expect(container).toBeEmptyDOMElement()
  })

  it.each([
    ['a database file exists', 'app.sqlite3', false],
    ['the listing is truncated', 'notes.txt', true],
  ])('offers the move when %s', async (_name, file, truncated) => {
    stubListing(file, 200, truncated)
    renderWithQueryI18n(card())
    expect(await screen.findByRole('button')).toBeInTheDocument()
  })
})
