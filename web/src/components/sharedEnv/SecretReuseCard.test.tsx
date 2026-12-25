import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import {
  MutationCache,
  QueryClient,
  QueryClientProvider,
} from '@tanstack/react-query'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { toastMutationError } from '../../lib/mutationErrorToast'
import type { ReusePlace } from '../../queries/secretReuse'
import { AllI18n } from '@/test/allI18n'
import SecretReuseCard from './SecretReuseCard'

const toastAdd = vi.hoisted(() => vi.fn())
vi.mock('@/components/ui/toast', () => ({ toast: { add: toastAdd } }))
vi.mock('../env/StepUpDialog', () => ({
  StepUpDialog: () => <div role="dialog">Password step</div>,
}))
vi.mock('../env/SharedSecretRotation', () => ({
  SharedSecretRotation: () => <button type="button">Rotate</button>,
}))

const place: ReusePlace = {
  kind: 'project',
  id: 'p1',
  name: 'shop',
  key: 'STRIPE_KEY',
  exists: false,
  rows: [
    { app: 'web', key: 'STRIPE_KEY', status: 'planned' },
    { app: 'api', key: 'STRIPE_KEY', status: 'planned' },
    {
      app: 'worker',
      key: 'STRIPE_KEY',
      status: 'blocked',
      reason: 'build_time',
    },
  ],
  new_apps: ['admin'],
  blocked_by: [],
}

const group = (at: ReusePlace) => ({
  id: 'reuse_1',
  keys: ['STRIPE_KEY'],
  app_count: 3,
  copies: at.rows.map(({ app, key }) => ({ app, key })),
  places: [at],
})

type Sent = Record<string, unknown> & { dry_run?: boolean }

function serve(at: ReusePlace) {
  const sent: Sent[] = []
  vi.stubGlobal(
    'fetch',
    vi.fn((url: string, init?: RequestInit) => {
      const body = JSON.parse(init?.body as string) as Sent
      let out: object = { groups: [group(at)], min_length: 12 }
      if (url.endsWith('/share')) {
        sent.push(body)
        const rows = at.rows.map((r) =>
          r.status === 'planned' ? { ...r, status: 'moved' } : r,
        )
        out = {
          group: 'reuse_1',
          dry_run: body.dry_run,
          plan_hash: 'h1',
          place: body.dry_run ? at : { ...at, rows, exists: true },
        }
      }
      if (url.endsWith('/replace')) {
        const status = body.dry_run ? 'planned' : 'replaced'
        out = {
          group: 'reuse_1',
          dry_run: body.dry_run,
          plan_hash: 'h2',
          rows: [
            { app: 'web', key: 'STRIPE_KEY', status },
            {
              app: '',
              key: 'STRIPE_KEY',
              status: 'kept',
              reason: 'shared_copy',
              shared: { kind: 'project', id: 'p1' },
              shared_name: 'shop',
            },
          ],
        }
      }
      return Promise.resolve(new Response(JSON.stringify(out)))
    }),
  )
  render(
    <QueryClientProvider client={new QueryClient()}>
      <AllI18n>
        <SecretReuseCard projectId="p1" />
      </AllI18n>
    </QueryClientProvider>,
  )
  return sent
}

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('SecretReuseCard', () => {
  it('shares only after new apps are confirmed, bound to the shown plan', async () => {
    const sent = serve(place)
    expect(fetch).not.toHaveBeenCalled()
    await userEvent.click(
      screen.getByRole('button', { name: 'Check for copies' }),
    )
    await userEvent.click(
      await screen.findByRole('button', { name: 'Make it shared' }),
    )
    await screen.findByText('Builds use it')
    const dialog = await screen.findByRole('dialog')
    const apply = Array.from(dialog.querySelectorAll('button')).find(
      (b) => b.textContent === 'Make it shared',
    )
    if (!apply) throw new Error('no apply button')
    expect(apply).toBeDisabled()
    await userEvent.click(screen.getByRole('checkbox'))
    await userEvent.click(apply)

    await screen.findByText('STRIPE_KEY is now one shared secret.')
    expect(screen.getByRole('button', { name: 'Rotate' })).toBeInTheDocument()
    expect(sent.at(-1)).toMatchObject({
      dry_run: false,
      plan_hash: 'h1',
      allow_new_apps: true,
      to: { kind: 'project', id: 'p1' },
    })
  })

  it('says why a value cannot be shared and offers only the replacement', async () => {
    serve({ ...place, blocked: 'key_in_use', blocked_by: ['admin'] })
    await userEvent.click(
      screen.getByRole('button', { name: 'Check for copies' }),
    )
    await screen.findByText(
      /Another app has its own value under this name \(admin\)/,
    )
    expect(
      screen.queryByRole('button', { name: 'Make it shared' }),
    ).not.toBeInTheDocument()
    expect(
      screen.getByRole('button', { name: 'Replace everywhere' }),
    ).toBeInTheDocument()
  })

  it('names the shared copy a replacement leaves on the old value', async () => {
    serve(place)
    await userEvent.click(
      screen.getByRole('button', { name: 'Check for copies' }),
    )
    await userEvent.click(
      await screen.findByRole('button', { name: 'Replace everywhere' }),
    )
    await userEvent.type(await screen.findByLabelText('New value'), 'fake-new')
    await userEvent.click(screen.getByRole('button', { name: 'Replace' }))

    await screen.findByText(/^Saved\. Restart the apps to use the new value\./)
    expect(screen.getByText('Project shop')).toBeInTheDocument()
    expect(
      screen.getByText(
        'This shared secret keeps the old value. Rotate it too.',
      ),
    ).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Rotate' })).toBeInTheDocument()
  })

  it('asks for the password without an error toast behind the prompt', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn().mockResolvedValue(
        new Response(
          JSON.stringify({
            error: 'confirm it is you',
            code: 'step_up_required',
          }),
          { status: 403 },
        ),
      ),
    )
    const client = new QueryClient({
      mutationCache: new MutationCache({
        onError: (error, _v, _c, mutation) => {
          toastMutationError(error, mutation)
        },
      }),
    })
    render(
      <QueryClientProvider client={client}>
        <AllI18n>
          <SecretReuseCard projectId="p1" />
        </AllI18n>
      </QueryClientProvider>,
    )
    await userEvent.click(
      screen.getByRole('button', { name: 'Check for copies' }),
    )
    await screen.findByText('Password step')
    expect(toastAdd).not.toHaveBeenCalled()
    expect(screen.queryByRole('alert')).not.toBeInTheDocument()
  })
})
