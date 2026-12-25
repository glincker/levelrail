import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { fireEvent, render, screen } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { AllI18n } from '../../test/allI18n'
import { ImageJobsCard } from './ImageJobsCard'
import {
  EMPTY_IMAGE_JOB_FORM,
  toImageJobInput,
  variableProblem,
} from './imageJobForm'

vi.mock('@/hooks/useAbilities', () => ({
  useAbilities: () => ({ role: 'operator', can: () => true }),
}))

const json = (body: unknown, status = 200) =>
  new Response(JSON.stringify(body), { status })

const job = {
  id: 'ij_1',
  project_id: 'p1',
  image: 'alpine:3',
  image_ref: 'alpine@sha256:1',
  command: 'echo hi',
  env_names: ['REGION'],
  memory_limit_mb: 512,
  cpu_limit_millis: 1000,
  timeout_seconds: 600,
  status: 'succeeded',
  exit_code: 0,
  created_at: '2026-03-02T06:00:00Z',
}

function setup(jobs: () => Response) {
  const posted: unknown[] = []
  vi.stubGlobal(
    'fetch',
    vi.fn((path: string, init?: RequestInit) => {
      if (init?.method === 'POST') {
        posted.push(JSON.parse(init.body as string))
        return Promise.resolve(json(job, 202))
      }
      if (path === '/api/v1/projects')
        return Promise.resolve(json([{ id: 'p1', name: 'shop' }]))
      if (path.endsWith('/image-jobs')) return Promise.resolve(jobs())
      if (path.endsWith('/image-jobs/ij_1'))
        return Promise.resolve(json({ ...job, output: 'hi there' }))
      return Promise.resolve(json([]))
    }),
  )
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  render(
    <AllI18n>
      <QueryClientProvider client={client}>
        <ImageJobsCard />
      </QueryClientProvider>
    </AllI18n>,
  )
  return posted
}

afterEach(() => vi.unstubAllGlobals())

describe('image jobs', () => {
  it('starts a job from the form and shows its output', async () => {
    const posted = setup(() => json([]))
    await screen.findByText('No image jobs yet')
    fireEvent.click(screen.getByRole('button', { name: 'Run an image' }))
    fireEvent.change(await screen.findByLabelText('Image'), {
      target: { value: ' alpine:3 ' },
    })
    fireEvent.change(screen.getByLabelText('Command'), {
      target: { value: 'sh -c "echo hi there"' },
    })
    const form = screen.getByLabelText('Image').closest('form')
    if (!form) throw new Error('no form')
    fireEvent.submit(form)
    expect(await screen.findByText('hi there')).toBeTruthy()
    expect(posted).toEqual([
      {
        image: 'alpine:3',
        command: ['sh', '-c', 'echo hi there'],
        env: {},
        secrets: {},
      },
    ])
  })

  it('says when access is missing instead of showing an empty list', async () => {
    setup(() => json({ error: 'forbidden' }, 403))
    expect(
      await screen.findByText(
        'You do not have access to the image jobs of this project.',
      ),
    ).toBeTruthy()
  })

  it('keeps secrets apart from variables and refuses short ones', () => {
    const rows = [
      { id: 1, name: 'REGION', value: 'eu', secret: false },
      { id: 2, name: 'TOKEN', value: 'long-enough', secret: true },
      { id: 3, name: 'PIN', value: '1234', secret: true },
      { id: 4, name: 'REGION', value: 'us', secret: false },
    ]
    expect(rows.map((r) => variableProblem(r, rows))).toEqual([
      'duplicate',
      null,
      'short',
      'duplicate',
    ])
    expect(
      toImageJobInput({
        ...EMPTY_IMAGE_JOB_FORM,
        image: 'alpine:3',
        cpu: '0.5',
        variables: rows.slice(0, 2),
      }),
    ).toEqual({
      image: 'alpine:3',
      env: { REGION: 'eu' },
      secrets: { TOKEN: 'long-enough' },
      cpu_limit_millis: 500,
    })
  })
})
