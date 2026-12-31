import { afterEach, describe, expect, it, vi } from 'vitest'
import { fireEvent, screen, waitFor } from '@testing-library/react'
import { renderWithQueryI18n } from '../../../test/renderWithQuery'
import type { CloudflareHub } from '../../../queries/cloudflareHub'
import R2Tab from './R2Tab'

vi.mock('@tanstack/react-router', () => ({
  Link: ({ children, to }: { children: React.ReactNode; to: string }) => (
    <a href={to}>{children}</a>
  ),
}))

afterEach(() => vi.unstubAllGlobals())

const hub: CloudflareHub = {
  connected: true,
  help: { token_url: '', recommended_permissions: [] },
}
const json = (body: unknown, status = 200) =>
  new Response(JSON.stringify(body), {
    status,
    headers: { 'Content-Type': 'application/json' },
  })

const bucket = (over: Record<string, unknown> = {}) => ({
  name: 'media',
  location: 'weur',
  storage_class: 'Standard',
  created_at: '2026-12-01T00:00:00Z',
  objects: null,
  bytes: null,
  public: { r2_dev: false, domains: [] },
  backup_targets: [],
  ...over,
})

type Handler = (url: string, init?: RequestInit) => Response | undefined
type Call = { m: string; url: string; body?: Record<string, unknown> }

function stub(extra: Handler, items: unknown[] = [bucket()]) {
  const calls: Call[] = []
  vi.stubGlobal(
    'fetch',
    vi.fn((url: string, init?: RequestInit) => {
      calls.push({
        m: init?.method ?? 'GET',
        url,
        body: init?.body
          ? (JSON.parse(init.body as string) as Record<string, unknown>)
          : undefined,
      })
      const res = extra(url, init)
      if (res) return Promise.resolve(res)
      if (url.includes('/grants/me'))
        return Promise.resolve(json({ root: true, effective: [] }))
      if (url.endsWith('/r2/buckets'))
        return Promise.resolve(
          json({ buckets: items, sources: { cloudflare: 'ok' } }),
        )
      if (url.includes('/zones'))
        return Promise.resolve(
          json({
            zones: [{ id: 'z1', name: 'example.com', status: 'active' }],
          }),
        )
      return Promise.resolve(json({}))
    }),
  )
  return calls
}

describe('R2Tab', () => {
  it('lists a bucket with a placeholder for missing usage', async () => {
    stub(() => undefined)
    renderWithQueryI18n(<R2Tab hub={hub} canWrite />)
    expect(await screen.findByText('media')).toBeTruthy()
    expect(screen.getByText('Usage not reported')).toBeTruthy()
    expect(screen.getByText('Private')).toBeTruthy()
  })

  it('previews then adds a bucket as a storage destination without keys', async () => {
    const calls = stub((url, init) => {
      if (!url.endsWith('/storage-destination')) return undefined
      const body = JSON.parse(init?.body as string) as { dry_run: boolean }
      return body.dry_run
        ? json({ plan: {} })
        : json(
            {
              destination: { id: 'd1', name: 'r2-media' },
              test: { ok: true },
            },
            201,
          )
    })
    renderWithQueryI18n(<R2Tab hub={hub} canWrite />)
    fireEvent.click(
      await screen.findByRole('button', { name: 'Add to storage' }),
    )
    fireEvent.click(
      await screen.findByRole('button', { name: 'Preview changes' }),
    )
    fireEvent.click(
      await screen.findByRole('button', { name: 'Add destination' }),
    )
    expect(await screen.findByText('Destination r2-media added.')).toBeTruthy()
    const sent = calls.filter((c) => c.url.endsWith('/storage-destination'))
    expect(sent.map((c) => c.body)).toEqual([
      { name: 'r2-media', dry_run: true },
      { name: 'r2-media', dry_run: false },
    ])
  })

  it('hides the backup buttons when targets are hidden', async () => {
    stub((url) =>
      url.endsWith('/storage-destination')
        ? json({ error: 'not_found', message: 'no' }, 404)
        : undefined,
    )
    renderWithQueryI18n(<R2Tab hub={hub} canWrite />)
    fireEvent.click(
      await screen.findByRole('button', { name: 'Add to storage' }),
    )
    fireEvent.click(
      await screen.findByRole('button', { name: 'Preview changes' }),
    )
    await waitFor(() =>
      expect(
        screen.queryByRole('button', { name: 'Add to storage' }),
      ).toBeNull(),
    )
  })

  it('shows a quiet line when the grant is missing', async () => {
    stub((url) =>
      url.endsWith('/r2/buckets')
        ? json({ error: 'missing_grant', message: 'no' }, 403)
        : undefined,
    )
    renderWithQueryI18n(<R2Tab hub={hub} canWrite />)
    expect(
      await screen.findByText('You do not have access to R2.'),
    ).toBeTruthy()
  })

  it('validates the name live and maps invalid_bucket_name from the server', async () => {
    stub((url, init) =>
      init?.method === 'POST' && url.endsWith('/r2/buckets')
        ? json({ error: 'invalid_bucket_name', message: 'bad' }, 400)
        : undefined,
    )
    renderWithQueryI18n(<R2Tab hub={hub} canWrite />)
    fireEvent.click(await screen.findByText('Add bucket'))
    const input = await screen.findByLabelText('Bucket name')
    fireEvent.change(input, { target: { value: 'Bad_Name' } })
    expect(
      screen.getByText('Only lowercase letters, digits and hyphens.'),
    ).toBeTruthy()
    expect(
      (
        screen
          .getByText('Preview changes')
          .closest('button') as HTMLButtonElement
      ).disabled,
    ).toBe(true)
    fireEvent.change(input, { target: { value: 'good-name' } })
    fireEvent.click(screen.getByText('Preview changes'))
    expect(
      await screen.findByText('That bucket name is not valid.'),
    ).toBeTruthy()
  })

  it('blocks delete when not empty, then forces an in-use bucket through step-up', async () => {
    let applies = 0
    const calls = stub((url, init) => {
      if (init?.method !== 'DELETE') return undefined
      if (url.includes('dry_run=true')) {
        if (url.includes('force=true'))
          return json({ plan: {}, critical: true })
        return json({ error: 'bucket_in_use', message: 'in use' }, 409)
      }
      applies += 1
      return applies === 1
        ? json({ error: 'step_up_required', message: 'step up' }, 403)
        : json({ deleted: true })
    })
    renderWithQueryI18n(<R2Tab hub={hub} canWrite />)
    fireEvent.click(await screen.findByLabelText('Delete bucket media'))
    expect(
      await screen.findByText(
        'The bucket is in use by a backup target or an app.',
      ),
    ).toBeTruthy()
    fireEvent.click(screen.getByText('Delete anyway'))
    expect(await screen.findByRole('status')).toBeTruthy()
    fireEvent.click(screen.getAllByText('Delete bucket').at(-1) as HTMLElement)
    await waitFor(() =>
      expect(
        calls.filter((c) => c.m === 'DELETE' && !c.url.includes('dry_run'))
          .length,
      ).toBeGreaterThanOrEqual(1),
    )
  })

  it('shows not_empty from the delete preview', async () => {
    stub((_url, init) =>
      init?.method === 'DELETE'
        ? json({ error: 'bucket_not_empty', message: 'x' }, 409)
        : undefined,
    )
    renderWithQueryI18n(<R2Tab hub={hub} canWrite />)
    fireEvent.click(await screen.findByLabelText('Delete bucket media'))
    expect(
      await screen.findByText('The bucket is not empty. Empty it first.'),
    ).toBeTruthy()
  })

  it('warns on going public and previews as critical', async () => {
    const calls = stub((url, init) =>
      init?.method === 'PUT' && url.endsWith('/public')
        ? json({ plan: {}, critical: true, step_up: { required: true } })
        : undefined,
    )
    renderWithQueryI18n(<R2Tab hub={hub} canWrite />)
    fireEvent.click(await screen.findByText('Access'))
    fireEvent.click(await screen.findByRole('switch'))
    expect(
      screen.getByText(
        'Anyone on the internet will be able to read this bucket.',
      ),
    ).toBeTruthy()
    fireEvent.click(screen.getByText('Preview changes'))
    expect(
      await screen.findByText(
        'This is a critical change and asks you to confirm again.',
      ),
    ).toBeTruthy()
    expect(calls.find((c) => c.m === 'PUT')?.body).toMatchObject({
      r2_dev: true,
      dry_run: true,
    })
  })

  it('keeps backup keys write only and maps target_exists', async () => {
    const calls = stub((url, init) =>
      init?.method === 'POST' && url.endsWith('/backup-target')
        ? json({ error: 'target_exists', message: 'x' }, 409)
        : undefined,
    )
    renderWithQueryI18n(<R2Tab hub={hub} canWrite />)
    fireEvent.click(await screen.findByText('Use for backups'))
    const name = await screen.findByLabelText<HTMLInputElement>('Target name')
    expect(name.value).toBe('r2-media')
    fireEvent.change(screen.getByLabelText(/Access key ID/), {
      target: { value: 'AKIA' },
    })
    const secret = screen.getByLabelText<HTMLInputElement>(/Secret access key/)
    expect(secret.type).toBe('password')
    fireEvent.change(secret, { target: { value: 's3cret' } })
    fireEvent.click(screen.getByText('Preview changes'))
    expect(
      await screen.findByText('A backup target with that name already exists.'),
    ).toBeTruthy()
    const post = calls.find((c) => c.m === 'POST')
    expect(post?.body).toMatchObject({
      encrypt_dumps: true,
      dry_run: true,
      access_key_id: 'AKIA',
    })
  })
  it('shows a not-available state when R2 answers 404', async () => {
    stub((url) =>
      url.endsWith('/r2/buckets')
        ? json({ error: 'not found' }, 404)
        : undefined,
    )
    renderWithQueryI18n(<R2Tab hub={hub} canWrite />)
    expect(await screen.findByText('R2 is not available')).toBeTruthy()
  })

  it('renders the real create plan', async () => {
    stub((url, init) =>
      init?.method === 'POST' && url.endsWith('/r2/buckets')
        ? json({
            plan: {
              create: {
                name: 'levelrail',
                location: 'weur',
                storage_class: 'Standard',
              },
            },
            critical: false,
            step_up: { required: false },
          })
        : undefined,
    )
    renderWithQueryI18n(<R2Tab hub={hub} canWrite />)
    fireEvent.click(await screen.findByText('Add bucket'))
    fireEvent.click(await screen.findByText('Preview changes'))
    expect(await screen.findByText('What will happen')).toBeTruthy()
    expect(screen.getAllByText('Western Europe').length).toBeGreaterThan(1)
  })

  it('renders the delete plan with backup targets and critical', async () => {
    stub((_url, init) =>
      init?.method === 'DELETE'
        ? json({
            plan: {
              delete: { bucket: 'media', objects: 3, bytes: 2048 },
              backup_targets: [{ id: 't1', name: 'nightly' }],
            },
            critical: true,
            step_up: { required: true },
          })
        : undefined,
    )
    renderWithQueryI18n(<R2Tab hub={hub} canWrite />)
    fireEvent.click(await screen.findByLabelText('Delete bucket media'))
    expect(await screen.findByText('nightly')).toBeTruthy()
    expect(screen.getByText('Critical')).toBeTruthy()
  })

  it('offers a retry when the delete in-use check fails with a 500', async () => {
    stub((_url, init) =>
      init?.method === 'DELETE'
        ? json({ error: 'internal', message: 'boom' }, 500)
        : undefined,
    )
    renderWithQueryI18n(<R2Tab hub={hub} canWrite />)
    fireEvent.click(await screen.findByLabelText('Delete bucket media'))
    expect(
      await screen.findByText(
        'Could not check which backup targets use this bucket. Try again.',
      ),
    ).toBeTruthy()
    expect(screen.getByText('Try again')).toBeTruthy()
  })

  it('renders the public plan with the DNS record for a custom domain', async () => {
    stub((url, init) =>
      init?.method === 'PUT' && url.endsWith('/public')
        ? json({
            plan: {
              bucket: 'media',
              r2_dev: { from: false, to: true },
              domain: {
                domain: 'files.example.com',
                zone_id: 'z1',
                action: 'add',
                dns_record: {
                  type: 'CNAME',
                  name: 'files.example.com',
                  content: 'public.r2.dev',
                },
              },
            },
            critical: true,
            step_up: { required: true },
          })
        : undefined,
    )
    renderWithQueryI18n(<R2Tab hub={hub} canWrite />)
    fireEvent.click(await screen.findByText('Access'))
    fireEvent.click(await screen.findByRole('switch'))
    fireEvent.click(screen.getByText('Preview changes'))
    expect(await screen.findByText(/CNAME files.example.com/)).toBeTruthy()
    expect(screen.getByText('Off > On')).toBeTruthy()
  })

  it('shows the backup plan with a not tested connection, explains 403 in place', async () => {
    let n = 0
    stub((url, init) => {
      if (!(init?.method === 'POST' && url.endsWith('/backup-target')))
        return undefined
      n += 1
      return n === 1
        ? json({ error: 'forbidden', message: 'no' }, 403)
        : json({
            plan: {
              target: {
                name: 'r2-media',
                provider: 'r2',
                endpoint: 'https://x.r2.cloudflarestorage.com',
                region: 'auto',
                bucket: 'media',
                encrypt_dumps: true,
              },
              connection_test: 'not_tested',
            },
            critical: false,
            step_up: { required: false },
          })
    })
    renderWithQueryI18n(<R2Tab hub={hub} canWrite />)
    fireEvent.click(await screen.findByText('Use for backups'))
    fireEvent.change(await screen.findByLabelText(/Access key ID/), {
      target: { value: 'AKIA' },
    })
    fireEvent.change(screen.getByLabelText(/Secret access key/), {
      target: { value: 's' },
    })
    fireEvent.click(screen.getByText('Preview changes'))
    expect(
      await screen.findByText(/needs the sensitive write permission/),
    ).toBeTruthy()
    fireEvent.click(screen.getByText('Preview changes'))
    expect(await screen.findByText('Tested after create')).toBeTruthy()
  })

  it('hides Use for backups when targets are hidden (404)', async () => {
    stub((url, init) =>
      init?.method === 'POST' && url.endsWith('/backup-target')
        ? json({ error: 'not_found', message: 'x' }, 404)
        : undefined,
    )
    renderWithQueryI18n(<R2Tab hub={hub} canWrite />)
    fireEvent.click(await screen.findByText('Use for backups'))
    fireEvent.change(await screen.findByLabelText(/Access key ID/), {
      target: { value: 'AKIA' },
    })
    fireEvent.change(screen.getByLabelText(/Secret access key/), {
      target: { value: 's' },
    })
    fireEvent.click(screen.getByText('Preview changes'))
    await waitFor(() =>
      expect(screen.queryByText('Use for backups')).toBeNull(),
    )
  })
})
