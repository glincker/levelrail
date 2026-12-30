import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClientProvider } from '@tanstack/react-query'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { NewAppI18n } from '../../test/newAppI18n'
import { createTestQueryClient } from '@/test/testQueryClient'
import type { DeployLinkPrefill } from '../../lib/deployLink'
import { DeployLinkForm } from './DeployLinkForm'

vi.mock('../../lib/createResourcePlacement', () => ({
  resolveSubmittedProjectId: () => undefined,
  useOpenCreatedApp: () => vi.fn(),
}))

const lookUp = vi.fn()
const check = vi.fn()
vi.mock('../../queries/preflight', () => ({
  usePreflightNewApp: () => ({ mutate: check, isPending: false }),
  useImageExposedPorts: (ref: string) => {
    lookUp(ref)
    return { data: ref === '' ? undefined : [80] }
  },
}))

function renderForm(prefill: Partial<DeployLinkPrefill>) {
  render(
    <QueryClientProvider client={createTestQueryClient()}>
      <NewAppI18n>
        <DeployLinkForm
          prefill={{
            active: true,
            env: [],
            ignored: [],
            image: 'nginx:1',
            ...prefill,
          }}
        />
      </NewAppI18n>
    </QueryClientProvider>,
  )
}

describe('DeployLinkForm', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('fills an empty port from the image', async () => {
    vi.stubGlobal('fetch', () =>
      Promise.resolve(new Response('', { status: 404 })),
    )
    renderForm({})
    await waitFor(() => {
      expect(screen.getByLabelText<HTMLInputElement>('Port').value).toBe('80')
    })
  })

  it('keeps a typed port when the image changes', async () => {
    vi.stubGlobal('fetch', () =>
      Promise.resolve(new Response('', { status: 404 })),
    )
    const user = userEvent.setup()
    renderForm({ image: undefined })
    await user.type(screen.getByLabelText('Port'), '3000')
    await user.type(screen.getByLabelText('Image'), 'nginx:2')
    await user.tab()
    await waitFor(() => {
      expect(lookUp).toHaveBeenCalledWith('nginx:2')
    })
    expect(screen.getByLabelText<HTMLInputElement>('Port').value).toBe('3000')
  })

  it('says why it is disabled for a taken name', async () => {
    vi.stubGlobal('fetch', () =>
      Promise.resolve(new Response('{}', { status: 200 })),
    )
    renderForm({ name: 'web' })
    expect(await screen.findByText(/web is already taken/i)).toBeTruthy()
    expect(
      screen.getByRole<HTMLButtonElement>('button', { name: 'Deploy' })
        .disabled,
    ).toBe(true)
  })

  it('checks with env names only, never secret values', async () => {
    vi.stubGlobal('fetch', () =>
      Promise.resolve(new Response('', { status: 404 })),
    )
    const user = userEvent.setup()
    renderForm({ port: 80, env: ['API_KEY'] })
    await user.type(screen.getByLabelText('Value for API_KEY'), 'hunter2')
    await user.click(
      screen.getByRole('button', { name: 'Check before creating' }),
    )
    expect(check).toHaveBeenCalledWith({
      name: undefined,
      image: 'nginx:1',
      port: 80,
      env_keys: ['API_KEY'],
    })
  })

  it('takes the image port only on click', async () => {
    vi.stubGlobal('fetch', () =>
      Promise.resolve(new Response('', { status: 404 })),
    )
    const user = userEvent.setup()
    renderForm({ port: 3000 })
    const input = screen.getByLabelText<HTMLInputElement>('Port')
    const use = await screen.findByRole('button', { name: 'Use 80' })
    expect(input.value).toBe('3000')
    await user.click(use)
    expect(input.value).toBe('80')
    expect(screen.queryByRole('button', { name: 'Use 80' })).toBeNull()
  })
})
