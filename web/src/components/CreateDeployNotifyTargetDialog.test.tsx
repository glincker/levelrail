import {
  fireEvent,
  render,
  screen,
  waitFor,
  within,
} from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClientProvider } from '@tanstack/react-query'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { CreateDeployNotifyTargetDialog } from './CreateDeployNotifyTargetDialog'
import { createTestQueryClient } from '@/test/testQueryClient'
import { AllI18n } from '@/test/allI18n'

vi.mock('@tanstack/react-router', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@tanstack/react-router')>()
  return {
    ...actual,
    Link: ({ children, to }: { children: React.ReactNode; to: string }) => (
      <a href={to}>{children}</a>
    ),
  }
})

afterEach(() => {
  vi.unstubAllGlobals()
})

// Mirrors CreateAlertRuleDialog.test.tsx's own pickOption: a base-ui
// Select's option only commits a plain click as a real selection once a
// pointerdown on that same item preceded it, which a real click always
// synthesizes but fireEvent.click alone does not. Retries the open+click
// pair since the popup can take a render pass to attach.
async function pickOption(trigger: HTMLElement, optionText: string) {
  const maxAttempts = 5
  for (let attempt = 1; attempt <= maxAttempts; attempt++) {
    fireEvent.click(trigger)
    try {
      const option = screen.getByText(optionText)
      fireEvent.pointerDown(option, { pointerType: 'mouse' })
      fireEvent.click(option)
      return
    } catch (err) {
      if (attempt === maxAttempts) throw err
      await new Promise((resolve) => setTimeout(resolve, 20))
    }
  }
}

function renderDialog() {
  const qc = createTestQueryClient()
  return render(
    <AllI18n>
      <QueryClientProvider client={qc}>
        <CreateDeployNotifyTargetDialog appName="web" />
      </QueryClientProvider>
    </AllI18n>,
  )
}

function stubFetch(channels: unknown[], bodies: unknown[]) {
  vi.stubGlobal(
    'fetch',
    vi.fn((url: string, init?: RequestInit) => {
      if (String(url).includes('/notification-channels')) {
        return Promise.resolve({
          ok: true,
          status: 200,
          json: () => Promise.resolve(channels),
        } as unknown as Response)
      }
      if (String(url).startsWith('/api/v1/apps?') || url === '/api/v1/apps') {
        return Promise.resolve({
          ok: true,
          status: 200,
          json: () => Promise.resolve([]),
        } as unknown as Response)
      }
      if (init?.body) bodies.push(JSON.parse(init.body as string))
      return Promise.resolve({
        ok: true,
        status: 201,
        json: () => Promise.resolve({ id: 'target1' }),
      } as unknown as Response)
    }),
  )
}

// Exercises both of this dialog's branches: the empty-channels state
// (a Close-only footer, no form at all) and the real submit path, which
// also fixes a pre-migration bug where this dialog had no actual <form>
// element despite looking like one.
describe('CreateDeployNotifyTargetDialog', () => {
  it('shows a close-only empty state when no channels are connected', async () => {
    stubFetch([], [])
    const user = userEvent.setup()
    renderDialog()

    await user.click(screen.getByRole('button', { name: 'Add target' }))
    await screen.findByText(/No channels connected yet/)
    expect(screen.getByRole('link', { name: 'Add a channel' })).toHaveAttribute(
      'href',
      '/settings/notification-channels',
    )
    expect(
      screen.queryByRole('button', { name: /^Add target$/ }),
    ).not.toBeInTheDocument()

    // Two "Close" matches: the explicit footer button and the dialog
    // frame's own sr-only-labeled X button; the footer one renders first.
    const [closeButton] = screen.getAllByRole('button', { name: 'Close' })
    await user.click(closeButton!)
    await waitFor(() => {
      expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
    })
  })

  it('submits the chosen channel and enabled flag', async () => {
    const bodies: unknown[] = []
    // Two channels, so the choice is not made for the reader.
    stubFetch(
      [
        { id: 'c1', name: 'Team Slack', kind: 'slack' },
        { id: 'c2', name: 'Ops mail', kind: 'email' },
      ],
      bodies,
    )
    const user = userEvent.setup()
    renderDialog()

    await user.click(screen.getByRole('button', { name: 'Add target' }))
    const dialog = await screen.findByRole('dialog')
    const combobox = within(dialog).getByRole('combobox')
    await pickOption(combobox, 'Team Slack (Slack)')

    await user.click(within(dialog).getByRole('button', { name: 'Add target' }))

    await waitFor(() => {
      expect(bodies).toHaveLength(1)
    })
    expect(bodies[0]).toEqual({ channel_id: 'c1', enabled: true })
  })
  it('does not call a failed channel list empty', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() =>
        Promise.resolve(Response.json({ error: 'boom' }, { status: 500 })),
      ),
    )
    const user = userEvent.setup()
    renderDialog()

    await user.click(screen.getByRole('button', { name: 'Add target' }))
    expect(
      await screen.findByRole('button', { name: 'Retry' }),
    ).toBeInTheDocument()
    expect(
      screen.queryByText(/No channels connected yet/),
    ).not.toBeInTheDocument()
  })
})
