import { afterEach, describe, expect, it, vi } from 'vitest'
import { screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { renderWithQueryI18n } from '../../test/renderWithQuery'
import { UnusedImagesCard } from './UnusedImagesCard'

vi.mock('@/hooks/useAbilities', () => ({
  useAbilities: () => ({ role: null, can: () => true }),
}))

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('UnusedImagesCard', () => {
  it('lists candidates and skipped rows before offering to remove', async () => {
    const fetchMock = vi.fn(() =>
      Promise.resolve(
        new Response(
          JSON.stringify({
            dry_run: true,
            candidates: [{ id: 'sha256:aaa', tags: ['old:1'], size_bytes: 10 }],
            removed: [],
            failed: [],
            reclaimed_bytes: 0,
            reclaim_max_bytes: 10,
            reclaim_exact: true,
            skipped: [{ id: 'sha256:bbb', tags: ['keep:1'], reason: 'rule' }],
          }),
        ),
      ),
    )
    vi.stubGlobal('fetch', fetchMock)
    renderWithQueryI18n(<UnusedImagesCard />)
    expect(
      screen.queryByRole('button', { name: 'Remove unused images' }),
    ).not.toBeInTheDocument()
    await userEvent.click(screen.getByRole('button', { name: 'Preview' }))
    expect(await screen.findByText('old:1')).toBeInTheDocument()
    expect(screen.getByText('keep:1: rule')).toBeInTheDocument()
    expect(
      screen.getByRole('button', { name: 'Remove unused images' }),
    ).toBeInTheDocument()
    expect(fetchMock).toHaveBeenCalledTimes(1)
  })

  it('keeps the result and refreshes the preview after removing', async () => {
    const reply = (body: object) =>
      Promise.resolve(
        new Response(
          JSON.stringify({
            candidates: [],
            removed: [],
            failed: [],
            reclaimed_bytes: 0,
            reclaim_max_bytes: 0,
            reclaim_exact: true,
            skipped: [],
            ...body,
          }),
        ),
      )
    const fetchMock = vi
      .fn()
      .mockImplementationOnce(() =>
        reply({
          dry_run: true,
          candidates: [{ id: 'sha256:aaa', tags: ['old:1'], size_bytes: 10 }],
        }),
      )
      .mockImplementationOnce(() =>
        reply({
          dry_run: false,
          removed: ['sha256:aaa'],
          failed: [{ id: 'sha256:ccc', error: 'in use' }],
        }),
      )
      .mockImplementation(() => reply({ dry_run: true }))
    vi.stubGlobal('fetch', fetchMock)
    renderWithQueryI18n(<UnusedImagesCard />)
    await userEvent.click(screen.getByRole('button', { name: 'Preview' }))
    await userEvent.click(
      await screen.findByRole('button', { name: 'Remove unused images' }),
    )
    const buttons = await screen.findAllByRole('button', {
      name: 'Remove unused images',
    })
    await userEvent.click(buttons[buttons.length - 1] as HTMLElement)
    expect(await screen.findByText('ccc: in use')).toBeInTheDocument()
    expect(
      await screen.findByText('No unused images to remove.'),
    ).toBeInTheDocument()
    expect(screen.getByText(/Images removed: 1/)).toBeInTheDocument()
    expect(screen.queryByText('old:1')).not.toBeInTheDocument()
    expect(fetchMock).toHaveBeenCalledTimes(3)
  })
})
