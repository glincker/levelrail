import { fireEvent, render, screen } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { AllI18n } from '@/test/allI18n'
import { pasteInto } from '@/test/pasteInto'
import { CreateBackupTargetDialog } from './CreateBackupTargetDialog'

vi.mock('../queries/backupTargets', () => ({
  useCreateBackupTarget: () => ({
    mutate: vi.fn(),
    reset: vi.fn(),
    isPending: false,
    isError: false,
  }),
  useTestBackupTarget: () => ({ mutateAsync: vi.fn() }),
  useSavedKey: () => ({
    data: undefined,
    useConnection: '',
    setPicked: vi.fn(),
  }),
}))

const fields = ['name', 'provider', 's3.bucket', 'custom.endpoint'].map(
  (id) => ({
    id,
    key: id.split('.').at(-1),
    type: 'string',
    secret: false,
    required: true,
    label_key: id,
    help_key: 'h',
  }),
)

const value = (id: string) =>
  document.querySelector<HTMLInputElement>(`#backup-target-${id}`)?.value

async function open() {
  vi.stubGlobal('fetch', () =>
    Promise.resolve(
      new Response(JSON.stringify({ name: 'backup-targets', fields })),
    ),
  )
  render(
    <AllI18n>
      <QueryClientProvider client={new QueryClient()}>
        <CreateBackupTargetDialog />
      </QueryClientProvider>
    </AllI18n>,
  )
  fireEvent.click(screen.getByRole('button', { name: 'Connect bucket' }))
  await screen.findByRole('radio', { name: /AWS/ })
}

describe('CreateBackupTargetDialog paste', () => {
  afterEach(() => vi.unstubAllGlobals())

  it('splits a bucket URL into fields and undoes', async () => {
    await open()
    pasteInto(
      'Paste a bucket URL',
      'https://logs.s3.us-west-004.backblazeb2.com',
    )
    expect(value('s3-bucket')).toBe('logs')
    expect(value('custom-endpoint')).toBe(
      'https://s3.us-west-004.backblazeb2.com',
    )
    fireEvent.click(screen.getByRole('button', { name: 'Undo' }))
    expect(value('s3-bucket')).toBe('')
    expect(
      screen.getByRole('radio', { name: /AWS/ }).getAttribute('aria-checked'),
    ).toBe('true')
  })

  it('changes nothing for an unknown URL', async () => {
    await open()
    pasteInto('Paste a bucket URL', 'https://s3.example.com/logs')
    expect(screen.getByText(/Not recognized/)).toBeTruthy()
    expect(value('s3-bucket')).toBe('')
  })
})
