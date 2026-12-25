import { afterEach, describe, expect, it, vi } from 'vitest'
import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import type { NetworkShare } from '../../types/networkShare'
import ChangePasswordDialog from './ChangePasswordDialog'
import { Providers } from './testProviders'

vi.mock('@tanstack/react-router', () => ({
  useBlocker: () => ({ status: 'idle' }),
}))

const share = (
  id: string,
  username = 'svc',
  mount_options?: string,
): NetworkShare => ({
  id,
  name: id,
  protocol: 'cifs',
  host: 'nas.local',
  remote_path: `/${id}`,
  username,
  mount_options,
  created_at: '2026-01-01T00:00:00Z',
})

const shares = [share('media'), share('files'), share('private', 'alice')]

afterEach(() => vi.unstubAllGlobals())

describe('ChangePasswordDialog', () => {
  it('ticks only the account and forgets the password after a failed test', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn((url: string, init?: RequestInit) => {
        if (url.endsWith('/test')) {
          return Promise.resolve(
            Response.json({ error: 'logon failure' }, { status: 502 }),
          )
        }
        if (url.endsWith('/apps')) return Promise.resolve(Response.json([]))
        return Promise.resolve(
          Response.json(init?.method === 'PUT' ? shares[0] : shares),
        )
      }),
    )
    const user = userEvent.setup()
    render(
      <Providers>
        <ChangePasswordDialog shares={shares} onClose={() => {}} />
      </Providers>,
    )
    const boxes = screen.getAllByRole('checkbox')
    expect(boxes.map((b) => b.getAttribute('aria-checked'))).toEqual([
      'true',
      'true',
      'false',
    ])

    const field = screen.getByLabelText('change.password')
    await user.type(field, 'n3w-pass')
    await user.click(screen.getByRole('button', { name: 'change.submit' }))

    expect(await screen.findByText(/logon failure/)).toBeInTheDocument()
    expect(screen.getByText('change.alreadySaved')).toBeInTheDocument()
    expect(screen.getByLabelText('change.password')).toHaveValue('')
    expect(document.body.innerHTML).not.toContain('n3w-pass')
  })

  it.each([401, 429])(
    'says the first share is saved and leaves the apps alone after a %s',
    async (status) => {
      const fetched = vi.fn((url: string, init?: RequestInit) => {
        if (url.endsWith('/test')) {
          return Promise.resolve(Response.json({ error: 'no' }, { status }))
        }
        return Promise.resolve(
          Response.json(init?.method === 'PUT' ? shares[0] : shares),
        )
      })
      vi.stubGlobal('fetch', fetched)
      const user = userEvent.setup()
      render(
        <Providers>
          <ChangePasswordDialog shares={shares} onClose={() => {}} />
        </Providers>,
      )
      await user.type(screen.getByLabelText('change.password'), 'n3w-pass')
      await user.click(screen.getByRole('button', { name: 'change.submit' }))

      expect(await screen.findByText('change.apps.skipped')).toBeInTheDocument()
      expect(screen.getByText('change.alreadySaved')).toBeInTheDocument()
      expect(fetched.mock.calls.some(([url]) => url.endsWith('/apps'))).toBe(
        false,
      )
    },
  )

  it('shows a share sent to another server, unticked', () => {
    render(
      <Providers>
        <ChangePasswordDialog
          shares={[...shares, share('elsewhere', 'svc', 'uid=1,ip=10.0.0.9')]}
          onClose={() => {}}
        />
      </Providers>,
    )
    const row = screen
      .getAllByRole('listitem')
      .find((item) => item.textContent?.includes('elsewhere'))
    expect(row).toHaveTextContent('ip=10.0.0.9')
    expect(row?.querySelector('[role="checkbox"]')).toHaveAttribute(
      'aria-checked',
      'false',
    )
    expect(
      screen.getByRole('option', { name: /ip=10\.0\.0\.9/ }),
    ).toBeInTheDocument()
  })
})
