import { screen, waitFor } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { renderWithQueryI18n } from '@/test/renderWithQuery'
import { SqliteMoveCard } from './SqliteMoveDialog'

vi.mock('../../hooks/useAbilities', () => ({
  useAbilities: () => ({ role: 'admin', can: () => true }),
}))

function stubListing(name: string, status = 200) {
  const fetchMock = vi.fn(() =>
    Promise.resolve(
      Response.json(
        { path: '', truncated: false, entries: [{ name, type: 'file' }] },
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

  it('renders nothing without a database file', async () => {
    const fetchMock = stubListing('notes.txt')
    const { container } = renderWithQueryI18n(card())
    await waitFor(() => expect(fetchMock).toHaveBeenCalled())
    await new Promise((resolve) => setTimeout(resolve, 0))
    expect(container).toBeEmptyDOMElement()
  })

  it.each([
    ['a database file exists', 'app.sqlite3', 200],
    ['listing fails', 'notes.txt', 500],
  ])('offers the move when %s', async (_name, file, status) => {
    stubListing(file, status)
    renderWithQueryI18n(card())
    expect(await screen.findByRole('button')).toBeInTheDocument()
  })
})
