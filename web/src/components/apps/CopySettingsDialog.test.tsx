import { afterEach, describe, expect, it, vi } from 'vitest'
import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { AllI18n } from '../../test/allI18n'
import { CopySettingsDialog } from './CopySettingsDialog'

const planned = {
  app: 'api',
  section: 'rollout',
  status: 'would_copy',
  before: '',
  after: 'max_surge=1',
}
const answer = (dryRun: boolean) => ({
  from: 'web',
  dry_run: dryRun,
  sections: [{ section: 'rollout', value: 'max_surge=1', set: true }],
  results: [
    dryRun ? planned : { ...planned, status: 'copied' },
    {
      app: 'shop',
      status: 'protected',
      before: '',
      after: '',
      message: 'app is protected: demo week',
    },
  ],
  counts: dryRun
    ? { would_copy: 1, protected: 1 }
    : { copied: 1, protected: 1 },
  warnings: [],
})

const json = (body: unknown, status = 200) =>
  Promise.resolve(new Response(JSON.stringify(body), { status }))

interface CopyBody {
  dry_run: boolean
  sections: string[]
  expected?: unknown[]
}

function setup(copy: (body: CopyBody) => Promise<Response>) {
  const bodies: CopyBody[] = []
  vi.stubGlobal(
    'fetch',
    vi.fn((url: string, init?: RequestInit) => {
      if (!url.endsWith('/apps/web/settings/copy')) {
        return json([{ name: 'web' }, { name: 'api' }])
      }
      const body = JSON.parse(init?.body as string) as CopyBody
      bodies.push(body)
      return copy(body)
    }),
  )
  const onClose = vi.fn()
  render(
    <AllI18n>
      <QueryClientProvider client={new QueryClient()}>
        <CopySettingsDialog names={['api', 'shop']} onClose={onClose} />
      </QueryClientProvider>
    </AllI18n>,
  )
  return { bodies, onClose }
}

async function pickSource() {
  await screen.findByRole('option', { name: 'web' })
  fireEvent.change(screen.getByLabelText('Copy from'), {
    target: { value: 'web' },
  })
}

describe('CopySettingsDialog', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('shows the differences, then applies only the previewed rows', async () => {
    const { bodies, onClose } = setup((body) => json(answer(body.dry_run), 207))
    await pickSource()
    await screen.findByText('default to max_surge=1')
    expect(screen.getByText('app is protected: demo week')).toBeTruthy()
    expect(bodies).toHaveLength(1)
    expect(bodies[0]?.dry_run).toBe(true)
    expect(bodies[0]?.sections).not.toContain('restart_schedule')

    fireEvent.click(screen.getByRole('button', { name: 'Copy settings (1)' }))
    fireEvent.click(
      await screen.findByRole('button', { name: /keep 1 failed selected/ }),
    )
    expect(bodies[1]?.dry_run).toBe(false)
    expect(bodies[1]?.expected).toEqual([planned])
    expect(onClose).toHaveBeenCalledWith(true, ['shop'])
  })

  it('keeps apply off when the preview fails', async () => {
    const { bodies } = setup(() => json({ error: 'preview refused' }, 500))
    await pickSource()
    await screen.findByText('preview refused')
    expect(
      screen.getByRole('button', { name: 'Copy settings (0)' }),
    ).toHaveProperty('disabled', true)
    fireEvent.click(screen.getByRole('button', { name: 'Try again' }))
    await waitFor(() => {
      expect(bodies).toHaveLength(2)
    })
    expect(bodies.every((b) => b.dry_run)).toBe(true)
  })
})
