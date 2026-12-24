import type { ReactNode } from 'react'
import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { QueryClientProvider } from '@tanstack/react-query'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { AllI18n } from '@/test/allI18n'
import { createTestQueryClient } from '@/test/testQueryClient'
import { ChartAlertButton } from './ChartAlertButton'

vi.mock('@tanstack/react-router', () => ({
  Link: ({ children }: { children: ReactNode }) => <a href="/x">{children}</a>,
}))

afterEach(() => vi.unstubAllGlobals())

const reply = (body: unknown, status = 200) =>
  Promise.resolve(new Response(JSON.stringify(body), { status }))

function stub(
  rules: () => unknown,
  post: () => Promise<Response> = () => reply({ id: '1' }, 201),
) {
  const posts: string[] = []
  vi.stubGlobal(
    'fetch',
    vi.fn((url: string, init?: RequestInit) => {
      if (init?.method === 'POST') {
        posts.push(init.body as string)
        return post()
      }
      return reply(url.includes('/alerts') ? rules() : [])
    }),
  )
  return posts
}

async function open() {
  const to = new Date('2026-01-01T02:00:00Z')
  render(
    <QueryClientProvider client={createTestQueryClient()}>
      <AllI18n>
        <ChartAlertButton
          chartTitle="CPU"
          snapshot={{
            appName: 'web',
            metric: 'cpu_percent',
            points: Array.from({ length: 60 }, () => ({ value: 30 })),
            from: new Date('2026-01-01T00:00:00Z'),
            to,
          }}
        />
      </AllI18n>
    </QueryClientProvider>,
  )
  fireEvent.click(screen.getByRole('button', { name: 'Alert me about CPU' }))
  return await screen.findByRole('dialog')
}

const createButton = () =>
  screen.getByRole<HTMLButtonElement>('button', { name: 'Create rule' })

describe('ChartAlertButton', () => {
  it('prefills the limit, says nobody is told, and creates once', async () => {
    const posts = stub(() => [])
    await open()
    expect(
      screen.getByLabelText<HTMLInputElement>('Limit (% of one core)').value,
    ).toBe('36')
    expect(await screen.findByText(/nobody would be told/)).toBeTruthy()
    expect(posts).toHaveLength(0)
    await waitFor(() => expect(createButton().disabled).toBe(false))
    // The label changes while creating, so the second click reuses the node.
    const button = createButton()
    fireEvent.click(button)
    fireEvent.click(button)
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull())
    expect(posts).toHaveLength(1)
    expect(JSON.parse(posts[0] as string)).toMatchObject({
      metric: 'cpu_percent',
      comparator: '>',
      threshold: 36,
      for_duration: '5m',
    })
  })

  it('shows an existing rule instead of creating a twin', async () => {
    stub(() => [
      {
        id: '1',
        name: 'old-cpu',
        kind: 'threshold',
        metric: 'cpu_percent',
        comparator: '>',
        threshold: 70,
        enabled: true,
      },
    ])
    await open()
    expect(await screen.findByText(/old-cpu/)).toBeTruthy()
    expect(screen.queryByRole('button', { name: 'Create rule' })).toBeNull()
  })

  it('reads the rules again after a 5xx and does not resend', async () => {
    let saved = false
    const posts = stub(
      () =>
        saved
          ? [
              {
                id: '1',
                name: 'web-cpu-percent',
                kind: 'threshold',
                metric: 'cpu_percent',
                threshold: 36,
                enabled: true,
              },
            ]
          : [],
      () => {
        saved = true
        return reply({ error: 'boom' }, 502)
      },
    )
    await open()
    await waitFor(() => expect(createButton().disabled).toBe(false))
    fireEvent.click(createButton())
    expect(await screen.findByText(/the rule is there/)).toBeTruthy()
    expect(posts).toHaveLength(1)
  })
})
