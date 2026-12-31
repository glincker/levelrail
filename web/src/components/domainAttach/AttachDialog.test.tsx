import { afterEach, describe, expect, it, vi } from 'vitest'
import { fireEvent, screen } from '@testing-library/react'
import { renderWithQueryI18n } from '../../test/renderWithQuery'
import { isStepUpRequired } from '../../queries/envProtection'
import { AttachDialog } from './AttachDialog'

const stepUpAsked = vi.fn()

const bodyOf = (init?: RequestInit) =>
  JSON.parse(typeof init?.body === 'string' ? init.body : '{}') as {
    dry_run: boolean
  }

vi.mock('../../queries/cloudflareGrants', () => ({
  useCloudflareCan: () => true,
}))
vi.mock('../../queries/cloudflareTunnels', () => ({
  useTunnels: () => ({ data: { tunnels: [] } }),
}))
// The real dialog needs a session; here a 428 asks once and retries.
vi.mock('../../hooks/useHubStepUp', () => ({
  hubStepUpMessage: (e: unknown) => (e instanceof Error ? e.message : ''),
  useHubStepUp: () => ({
    dialog: null,
    run: async (action: () => Promise<void>) => {
      try {
        await action()
      } catch (e) {
        if (!isStepUpRequired(e)) throw e
        stepUpAsked()
        await action()
      }
    },
  }),
}))

afterEach(() => {
  vi.unstubAllGlobals()
  stepUpAsked.mockReset()
})

const steps = [
  { id: 'resolve_zone', status: 'planned', detail: 'example.com' },
  { id: 'dns_record', status: 'planned', detail: '' },
]
const record = { type: 'A', name: 'api.example.com', content: '1.2.3.4' }

function stub(
  attach: (body: { dry_run: boolean }, n: number) => [number, unknown],
) {
  let n = 0
  const fetchMock = vi.fn((url: string, init?: RequestInit) => {
    if (url.startsWith('/api/v1/domains/attach')) {
      const [status, body] = attach(bodyOf(init), n++)
      return Promise.resolve(
        new Response(JSON.stringify(body), {
          status,
          headers: { 'Content-Type': 'application/json' },
        }),
      )
    }
    if (url.includes('/check')) {
      return Promise.resolve(
        new Response(
          JSON.stringify({
            domain: 'api.example.com',
            resolved: true,
            status: 'connected',
          }),
          { status: 200 },
        ),
      )
    }
    if (init?.method === 'PATCH') {
      return Promise.resolve(
        new Response(JSON.stringify({ app: 'web', domains: [] }), {
          status: 200,
          headers: { 'Content-Type': 'application/json' },
        }),
      )
    }
    if (url.startsWith('/api/v1/apps')) {
      return Promise.resolve(
        new Response(JSON.stringify([{ name: 'web' }]), { status: 200 }),
      )
    }
    return Promise.resolve(new Response('{}', { status: 404 }))
  })
  vi.stubGlobal('fetch', fetchMock)
  return fetchMock
}

async function fill() {
  fireEvent.change(await screen.findByLabelText('Hostname'), {
    target: { value: 'api.example.com' },
  })
  const app = screen.getByLabelText('App')
  await screen.findByRole('option', { name: 'web' })
  fireEvent.change(app, { target: { value: 'web' } })
}

describe('AttachDialog', () => {
  it('says the app list failed instead of offering an empty picker', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() =>
        Promise.resolve(
          new Response(JSON.stringify({ error: 'boom' }), { status: 500 }),
        ),
      ),
    )
    renderWithQueryI18n(<AttachDialog onClose={vi.fn()} />)
    expect(
      await screen.findByRole('button', { name: /retry|try again/i }),
    ).toBeInTheDocument()
  })

  it('previews first, then applies', async () => {
    const f = stub((b) =>
      b.dry_run
        ? [200, { dry_run: true, record, steps, status: 'planned' }]
        : [201, { dry_run: false, record, steps, status: 'record_created' }],
    )
    const onClose = vi.fn()
    renderWithQueryI18n(<AttachDialog onClose={onClose} />)
    await fill()
    expect(screen.getByRole('button', { name: 'Apply' })).toBeDisabled()
    fireEvent.click(screen.getByRole('button', { name: 'Preview' }))
    await screen.findByText('Planned changes')
    fireEvent.click(screen.getByRole('button', { name: 'Apply' }))
    expect(await screen.findByTestId('readiness-steps')).toBeVisible()
    expect(onClose).not.toHaveBeenCalled()
    fireEvent.click(screen.getByRole('button', { name: 'Done' }))
    expect(onClose).toHaveBeenCalled()
    const sent = f.mock.calls
      .filter(([u]) => String(u).includes('attach'))
      .map(([, i]) => bodyOf(i).dry_run)
    expect(sent).toEqual([true, false])
  })

  it('asks for step-up on a 428 and retries', async () => {
    stub((b, n) =>
      b.dry_run
        ? [200, { dry_run: true, record, steps, status: 'planned' }]
        : n === 1
          ? [428, { error: 'step_up_required', message: 'Confirm' }]
          : [201, { dry_run: false, record, steps, status: 'active' }],
    )
    const onClose = vi.fn()
    renderWithQueryI18n(<AttachDialog onClose={onClose} />)
    await fill()
    fireEvent.click(screen.getByRole('button', { name: 'Preview' }))
    await screen.findByText('Planned changes')
    fireEvent.click(screen.getByRole('button', { name: 'Apply' }))
    await screen.findByRole('button', { name: 'Done' })
    expect(stepUpAsked).toHaveBeenCalledTimes(1)
  })

  it('shows copyable records for the manual fallback', async () => {
    const f = stub(() => [
      200,
      { manual: true, records: [record], steps: [], status: 'planned' },
    ])
    renderWithQueryI18n(<AttachDialog onClose={vi.fn()} />)
    await fill()
    fireEvent.click(screen.getByRole('button', { name: 'Preview' }))
    await screen.findByText('Create this record at your DNS provider')
    expect(screen.getByRole('switch')).toHaveAttribute('data-disabled')
    expect(screen.getByText(/nothing to proxy/)).toBeVisible()
    expect(screen.getByRole('button', { name: 'Copy 1.2.3.4' })).toBeVisible()
    fireEvent.click(screen.getByRole('button', { name: 'Add domain to app' }))
    expect(await screen.findByRole('button', { name: 'Done' })).toBeVisible()
    const patch = f.mock.calls.find(([, i]) => i?.method === 'PATCH')
    expect(patch?.[0]).toBe('/api/v1/apps/web/domains')
    expect(bodyOf(patch?.[1])).toMatchObject({
      add: ['api.example.com'],
      dns: 'off',
    })
  })

  it('renders the steps strip from a 502 body', async () => {
    stub(() => [
      502,
      {
        error: 'bad_gateway',
        message: 'Cloudflare refused',
        steps: [{ id: 'dns_record', status: 'failed', detail: 'refused' }],
      },
    ])
    renderWithQueryI18n(<AttachDialog onClose={vi.fn()} />)
    await fill()
    fireEvent.click(screen.getByRole('button', { name: 'Preview' }))
    await screen.findByText('Failed')
    expect(screen.getByText('DNS record')).toBeVisible()
  })
})
