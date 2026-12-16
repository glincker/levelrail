import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { CreateBackupTargetDialog } from './CreateBackupTargetDialog'
import type { FieldDescriptor } from '../types/fieldDescriptor'

const createMutate = vi.fn()

vi.mock('@/i18n/untypedNamespaceT', () => ({
  useUntypedNamespaceT: () => (key: string) => key,
}))
vi.mock('../i18n/untypedNamespaceT', () => ({
  useUntypedNamespaceT: () => (key: string) => key,
}))
vi.mock('../queries/backupTargets', () => ({
  useCreateBackupTarget: () => ({
    mutate: createMutate,
    reset: vi.fn(),
    isPending: false,
    isError: false,
  }),
  useTestBackupTarget: () => ({ mutate: vi.fn() }),
}))

const base = { type: 'string', required: true, doc: '', help_key: 'h' } as const
const fields: FieldDescriptor[] = [
  { ...base, id: 'name', key: 'name', secret: false, label_key: 'Name' },
  {
    ...base,
    id: 'provider',
    key: 'provider',
    secret: false,
    label_key: 'Provider',
  },
  {
    ...base,
    id: 's3.bucket',
    key: 'bucket',
    secret: false,
    label_key: 'Bucket',
  },
  {
    ...base,
    id: 's3.access_key_id',
    key: 'access_key_id',
    secret: false,
    label_key: 'Access key',
  },
  {
    ...base,
    id: 's3.secret_access_key',
    key: 'secret_access_key',
    secret: true,
    label_key: 'Secret',
  },
]

beforeEach(() => {
  vi.stubGlobal(
    'fetch',
    vi.fn<typeof fetch>(() =>
      Promise.resolve({
        ok: true,
        status: 200,
        json: () => Promise.resolve({ name: 'backup-targets', fields }),
      } as unknown as Response),
    ),
  )
})

afterEach(() => {
  vi.unstubAllGlobals()
  createMutate.mockReset()
})

describe('CreateBackupTargetDialog presets', () => {
  it('opens with AWS S3 preselected and submits it as is', async () => {
    render(
      <QueryClientProvider client={new QueryClient()}>
        <CreateBackupTargetDialog />
      </QueryClientProvider>,
    )
    fireEvent.click(screen.getByText('Connect bucket'))
    const aws = await screen.findByRole('radio', {
      name: /providerPresets\.aws\.label/,
    })
    expect(aws.getAttribute('aria-checked')).toBe('true')
    const set = (id: string, value: string) => {
      const el = document.querySelector<HTMLInputElement>(
        `#backup-target-${id}`,
      )
      if (!el) throw new Error(`${id} missing`)
      fireEvent.change(el, { target: { value } })
    }
    set('name', 'nightly')
    set('s3-bucket', 'bk')
    set('s3-access_key_id', 'AKID')
    set('s3-secret_access_key', 'shh')
    const submit = screen
      .getAllByText('Connect bucket')
      .map((el) => el.closest('button'))
      .find((b) => b?.getAttribute('type') === 'submit')
    if (!submit) throw new Error('submit missing')
    fireEvent.click(submit)
    await waitFor(() => {
      expect(createMutate).toHaveBeenCalled()
    })
    const sent = createMutate.mock.calls[0]?.[0] as { provider: string }
    expect(sent.provider).toBe('aws')
  })
})
