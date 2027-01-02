import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClientProvider } from '@tanstack/react-query'
import { afterEach, describe, expect, it, vi } from 'vitest'
import type { ReactNode } from 'react'
import { NewAppI18n } from '../../test/newAppI18n'
import { createTestQueryClient } from '@/test/testQueryClient'
import BulkRepoImportDialog from './BulkRepoImportDialog'

vi.mock('@tanstack/react-router', () => ({
  Link: ({ children }: { children: ReactNode }) => <a href="/">{children}</a>,
}))

interface Sent {
  repos: { repo_url: string }[]
  dry_run: boolean
}

function stubResults(...replies: Response[]) {
  const sent: Sent[] = []
  vi.stubGlobal('fetch', (_url: string, init: RequestInit) => {
    sent.push(JSON.parse(init.body as string) as Sent)
    return Promise.resolve(replies.shift() ?? new Response('', { status: 500 }))
  })
  return sent
}

const reply = (dryRun: boolean, results: object[]) =>
  new Response(JSON.stringify({ dry_run: dryRun, results }), { status: 200 })

function renderDialog() {
  const onOpenChange = vi.fn()
  render(
    <QueryClientProvider client={createTestQueryClient()}>
      <NewAppI18n>
        <BulkRepoImportDialog onOpenChange={onOpenChange} />
      </NewAppI18n>
    </QueryClientProvider>,
  )
  return onOpenChange
}

const typeRepos = async (text: string) => {
  await userEvent.type(screen.getByLabelText('Repositories'), text)
}

const button = (name: string) =>
  screen.getByRole<HTMLButtonElement>('button', { name })

describe('BulkRepoImportDialog', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('shows the server error and keeps Create usable', async () => {
    stubResults(
      new Response(JSON.stringify({ error: 'not allowed here' }), {
        status: 403,
      }),
    )
    const onOpenChange = renderDialog()
    await typeRepos('https://github.com/o/a')
    await userEvent.click(button('Create apps'))

    expect((await screen.findByRole('alert')).textContent).toBe(
      'not allowed here',
    )
    expect(button('Create apps').disabled).toBe(false)
    expect(onOpenChange).not.toHaveBeenCalled()
  })

  it('refuses more than the server cap without sending', async () => {
    const sent = stubResults()
    renderDialog()
    const lines = Array.from(
      { length: 21 },
      (_, i) => `https://github.com/o/a${i}`,
    ).join('\n')
    await userEvent.click(screen.getByLabelText('Repositories'))
    await userEvent.paste(lines)

    expect(screen.getByRole('alert').textContent).toBe(
      'Send at most 20 repositories.',
    )
    expect(button('Check').disabled).toBe(true)
    expect(button('Create apps').disabled).toBe(true)
    expect(sent).toHaveLength(0)
  })

  it('checks as a dry run, then creates', async () => {
    const entry = { repo_url: 'https://github.com/o/a', branch: 'main' }
    const sent = stubResults(
      reply(true, [{ ...entry, status: 'would_create' }]),
      reply(false, [{ ...entry, name: 'a', status: 'created' }]),
    )
    renderDialog()
    await typeRepos(entry.repo_url)
    await userEvent.click(button('Check'))
    await screen.findByText('Ready to create')
    await userEvent.click(button('Create apps'))
    await screen.findByText('Open app')

    expect(sent.map((s) => s.dry_run)).toEqual([true, false])
    expect(screen.queryByRole('button', { name: 'Create apps' })).toBeNull()
  })

  it('retries only failures that did not already create an app', async () => {
    const failed = (repo: string, message: string) => ({
      repo_url: `https://github.com/o/${repo}`,
      branch: 'main',
      status: 'failed',
      message,
    })
    const sent = stubResults(
      reply(false, [
        failed('a', 'name taken'),
        failed('b', 'the app was created but the repository did not connect'),
      ]),
      reply(false, [failed('a', 'still taken')]),
    )
    renderDialog()
    await typeRepos('https://github.com/o/a{Enter}https://github.com/o/b')
    await userEvent.click(button('Create apps'))
    await screen.findByText('name taken')
    await userEvent.click(button('Retry failed'))

    await screen.findByText('still taken')
    await waitFor(() => {
      expect(sent).toHaveLength(2)
    })
    expect(sent[1]?.repos.map((r) => r.repo_url)).toEqual([
      'https://github.com/o/a',
    ])
  })
})
