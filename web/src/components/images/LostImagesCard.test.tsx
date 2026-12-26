import { afterEach, describe, expect, it, vi } from 'vitest'
import { screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import type { ReactNode } from 'react'
import { renderWithQueryI18n } from '../../test/renderWithQuery'
import LostImagesCard from './LostImagesCard'

let root = true

vi.mock('@/hooks/useAbilities', () => ({
  useAbilities: () => ({ role: null, can: () => root }),
}))
vi.mock('@tanstack/react-router', () => ({
  Link: ({
    children,
    ...rest
  }: {
    children: ReactNode
    'aria-label'?: string
  }) => (
    <a href="#deploys" aria-label={rest['aria-label']}>
      {children}
    </a>
  ),
}))

afterEach(() => {
  root = true
  vi.unstubAllGlobals()
})

const stub = (body: unknown, status = 200) => {
  const fetchMock = vi.fn(() =>
    Promise.resolve(
      new Response(JSON.stringify(body), {
        status,
        headers: { 'Content-Type': 'application/json' },
      }),
    ),
  )
  vi.stubGlobal('fetch', fetchMock)
  return fetchMock
}

const row = (present: boolean) => ({
  app: 'web',
  image: 'web:abc',
  present,
  checked_at: '2026-01-02T03:04:05Z',
})

describe('LostImagesCard', () => {
  it('lists a lost image with a link to its deploys and checks on demand', async () => {
    const fetchMock = stub({ images: [row(false)] })
    renderWithQueryI18n(<LostImagesCard />)
    expect(
      await screen.findByRole('link', { name: /deploys of web/i }),
    ).toBeInTheDocument()
    await userEvent.click(screen.getByRole('button', { name: 'Check now' }))
    await waitFor(() => {
      expect(fetchMock).toHaveBeenCalledWith(
        '/api/v1/system/images/integrity',
        { method: 'POST' },
      )
    })
  })

  it.each([
    ['none lost', [row(true)], /No images are missing/],
    ['never checked', [], /not been checked yet/],
  ])('says %s', async (_name, images, text) => {
    stub({ images })
    renderWithQueryI18n(<LostImagesCard />)
    expect(await screen.findByText(text)).toBeInTheDocument()
  })

  it('offers Retry after a load error', async () => {
    const fetchMock = stub({ error: 'boom' }, 500)
    renderWithQueryI18n(<LostImagesCard />)
    await userEvent.click(await screen.findByRole('button', { name: 'Retry' }))
    await waitFor(() => {
      expect(fetchMock).toHaveBeenCalledTimes(2)
    })
  })

  it.each([
    ['the guard is off', true, 501],
    ['the user is not root', false, 200],
  ])('is hidden when %s', async (_name, isRoot, status) => {
    root = isRoot
    const fetchMock = stub({ images: [row(false)] }, status)
    const { container } = renderWithQueryI18n(<LostImagesCard />)
    await waitFor(() => {
      expect(fetchMock).toHaveBeenCalledTimes(isRoot ? 1 : 0)
    })
    expect(container).toBeEmptyDOMElement()
  })
})
