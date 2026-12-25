import type { ReactNode } from 'react'
import { screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { renderWithQueryI18n } from '../../test/renderWithQuery'
import UnsavedDataCard from './UnsavedDataCard'

vi.mock('@tanstack/react-router', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@tanstack/react-router')>()
  return {
    ...actual,
    Link: ({ children }: { children?: ReactNode }) => (
      <a href="/">{children}</a>
    ),
  }
})
vi.mock('@/hooks/useAbilities', () => ({
  useAbilities: () => ({ role: 'admin', can: () => true }),
}))

afterEach(() => vi.unstubAllGlobals())

const json = (body: unknown) =>
  new Response(JSON.stringify(body), {
    headers: { 'Content-Type': 'application/json' },
  })

const folder = (path: string, volume: string) => ({
  path,
  volume,
  reason: 'files',
  files: 2,
  bytes: 2048,
  at_least: false,
})

const found = {
  app: 'web',
  status: 'found',
  bytes: 4096,
  at_least: false,
  folders: [folder('/app/data', ''), folder('/app/uploads', '')],
  blocked: [],
  other_files: 0,
  unchecked: 0,
  can_keep: true,
}

function stubServer(status: unknown, run: unknown) {
  const posts: unknown[] = []
  vi.stubGlobal(
    'fetch',
    vi.fn((url: string, init?: RequestInit) => {
      if (init?.method === 'POST') {
        posts.push(JSON.parse(init.body as string))
        return Promise.resolve(json({ run }))
      }
      if (!url.includes('/plan')) return Promise.resolve(json(status))
      const leave = url.includes('leave_others=true')
      return Promise.resolve(
        json({
          plan_hash: leave ? 'hash-one' : 'hash-all',
          plan: {
            app: 'web',
            folders: leave
              ? [folder('/app/data', 'data')]
              : [folder('/app/data', 'data'), folder('/app/uploads', 'up')],
            volumes_now: [],
            lost: leave ? [folder('/app/uploads', '')] : [],
            other_files: 0,
            pending_changes: 0,
            need_bytes: 1024,
            free_bytes: 4096,
            notes: [{ code: 'offline', message: 'server text' }],
            declare: [],
          },
        }),
      )
    }),
  )
  return posts
}

describe('UnsavedDataCard', () => {
  it('keeps only the chosen folder once its loss is accepted', async () => {
    const posts = stubServer(
      {
        ...found,
        // An earlier copy must not be shown as the result of this one.
        run: { id: 'old', state: 'done', step: 'wait', folders: [] },
      },
      { id: 'new', state: 'running', step: 'stop', folders: [] },
    )
    renderWithQueryI18n(<UnsavedDataCard appName="web" />)
    await userEvent.click(
      await screen.findByRole('button', { name: 'Keep these files' }),
    )
    const confirm = await screen.findByRole('button', {
      name: 'Copy and restart',
    })
    await waitFor(() => expect(confirm).toBeEnabled())
    await userEvent.click(
      screen.getByRole('checkbox', { name: 'Keep /app/uploads' }),
    )
    const accept = await screen.findByRole('checkbox', { name: /Delete them/ })
    expect(confirm).toBeDisabled()
    await userEvent.click(accept)
    await userEvent.click(confirm)
    await waitFor(() =>
      expect(posts).toEqual([
        {
          plan_hash: 'hash-one',
          folders: [{ path: '/app/data', volume: 'data' }],
          leave_others: true,
        },
      ]),
    )
    expect(await screen.findByText('Stopping the app')).toBeInTheDocument()
  })

  it('says not checked instead of all clear', async () => {
    stubServer(
      {
        ...found,
        status: 'not_checked',
        code: 'other_server',
        folders: [],
        can_keep: false,
      },
      null,
    )
    renderWithQueryI18n(<UnsavedDataCard appName="web" />)
    expect(await screen.findByText(/were not checked/)).toBeInTheDocument()
    expect(
      screen.queryByRole('button', { name: 'Keep these files' }),
    ).not.toBeInTheDocument()
  })

  it('gives files up only with the hash that was shown', async () => {
    const posts = stubServer(
      {
        ...found,
        status: 'not_checked',
        code: 'not_running',
        folders: [],
        can_keep: false,
        give_up_hash: 'give-up',
        run: {
          id: '',
          state: 'stopped',
          step: 'undo',
          message: 'The old container is gone',
          folders: [],
        },
      },
      { id: 'r', state: 'given_up', step: 'hold', folders: [] },
    )
    renderWithQueryI18n(<UnsavedDataCard appName="web" />)
    expect(
      await screen.findByRole('button', { name: 'Try again' }),
    ).toBeInTheDocument()
    await userEvent.click(
      screen.getByRole('button', { name: 'Start without the files' }),
    )
    expect(posts).toEqual([])
    const dialog = await screen.findByRole('dialog')
    await userEvent.click(
      within(dialog).getByRole('button', { name: 'Start without the files' }),
    )
    await waitFor(() =>
      expect(posts).toEqual([{ give_up: true, plan_hash: 'give-up' }]),
    )
  })
})
