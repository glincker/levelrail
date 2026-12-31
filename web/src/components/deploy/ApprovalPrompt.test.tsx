import { afterEach, describe, expect, it, vi } from 'vitest'
import { screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { renderWithQueryI18n } from '../../test/renderWithQuery'
import { ApprovalConfirm } from './ApprovalPrompt'

const approval = {
  id: 'a1',
  service_name: 'shop',
  environment_id: 'production',
  action: 'deploy',
  image: 'nginx:1.27',
  status: 'pending',
  requested_by_type: 'user',
  requested_by: 'u1',
  requested_by_name: 'Sam',
  created_at: '2026-12-18T00:00:00Z',
  expires_at: '2026-12-19T00:00:00Z',
}

function json(status: number, body: unknown): Response {
  return new Response(JSON.stringify(body), {
    status,
    headers: { 'Content-Type': 'application/json' },
  })
}

describe('ApprovalConfirm step up', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('asks for a step up inline, then retries the approval once', async () => {
    let approveCalls = 0
    const fetchMock = vi.fn((url: string, init?: RequestInit) => {
      if (url.endsWith('/approve')) {
        approveCalls += 1
        return Promise.resolve(
          approveCalls === 1
            ? json(403, {
                error: 'fresh step-up needed',
                code: 'step_up_required',
              })
            : json(200, {
                approval: { ...approval, status: 'approved' },
                app: { name: 'shop', image: 'nginx:1.27' },
              }),
        )
      }
      if (url.endsWith('/auth/step-up')) {
        return Promise.resolve(
          init?.method === 'POST'
            ? json(200, { action: 'manage' })
            : json(200, { methods: ['password'], grant_ttl_seconds: 300 }),
        )
      }
      return Promise.resolve(json(200, approval))
    })
    vi.stubGlobal('fetch', fetchMock)
    const user = userEvent.setup()
    renderWithQueryI18n(
      <ApprovalConfirm id="a1" intent={null} onClose={vi.fn()} />,
    )

    await user.click(await screen.findByRole('button', { name: 'Approve' }))
    const password = await screen.findByLabelText(/password/i)
    await user.type(password, 'pw')
    await user.click(screen.getByRole('button', { name: 'Confirm' }))

    await waitFor(() => {
      expect(approveCalls).toBe(2)
    })
    expect(await screen.findByRole('status')).toHaveTextContent(/Approved/)
  })

  it('names everything a parked delete removes', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() =>
        Promise.resolve(
          json(200, {
            ...approval,
            action: 'delete_app',
            image: '',
            also_removes: ['webhook', 'dns'],
          }),
        ),
      ),
    )
    renderWithQueryI18n(
      <ApprovalConfirm id="a1" intent="approve" onClose={vi.fn()} />,
    )
    expect(
      await screen.findByText(/Repository webhook, DNS records/),
    ).toBeInTheDocument()
    expect(
      screen.getByRole('heading', { name: 'Delete approval' }),
    ).toBeInTheDocument()
  })
})
