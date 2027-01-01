import { useState } from 'react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import '../i18n'
import { CreateBackupTargetDialog } from './CreateBackupTargetDialog'
import type { FieldDescriptor } from '../types/fieldDescriptor'

const createMutate = vi.fn()
const { testAsync, toastAdd } = vi.hoisted(() => ({
  testAsync: vi.fn<(id: string) => Promise<void>>(() => Promise.resolve()),
  toastAdd: vi.fn(),
}))
vi.mock('@/components/ui/toast', () => ({
  toast: { add: toastAdd },
  toastAction: (children: string, onClick: () => void) => ({
    children,
    onClick,
  }),
}))
const savedKey = vi.hoisted(() => ({
  candidates: [] as { ref: string; preselected: boolean }[],
}))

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
  useTestBackupTarget: () => ({ mutate: vi.fn(), mutateAsync: testAsync }),
  useSavedKey: (storage: string | null) => {
    const [picked, setPicked] = useState<string | null>(null)
    const data =
      storage === null
        ? undefined
        : {
            mode: 'reuse',
            candidates: savedKey.candidates.map((c) => ({
              ...c,
              label: 'prod',
              owner_label: 'prod',
              warnings: [],
            })),
          }
    const preselected = data?.candidates.find((c) => c.preselected)?.ref
    return { data, useConnection: picked ?? preselected ?? '', setPicked }
  },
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

const checkReport = vi.hoisted(() => ({ ok: true }))

beforeEach(() => {
  checkReport.ok = true
  vi.stubGlobal(
    'fetch',
    vi.fn((url: string) =>
      Promise.resolve(
        new Response(
          JSON.stringify(
            url.endsWith('/backup-targets/check')
              ? {
                  ok: checkReport.ok,
                  steps: [
                    {
                      name: 'sign_in',
                      status: checkReport.ok ? 'ok' : 'failed',
                    },
                  ],
                }
              : { name: 'backup-targets', fields },
          ),
          { headers: { 'Content-Type': 'application/json' } },
        ),
      ),
    ),
  )
})

afterEach(() => {
  vi.unstubAllGlobals()
  createMutate.mockReset()
  testAsync.mockClear()
  toastAdd.mockClear()
  savedKey.candidates = []
})

async function openDialog() {
  render(
    <QueryClientProvider client={new QueryClient()}>
      <CreateBackupTargetDialog />
    </QueryClientProvider>,
  )
  fireEvent.click(await screen.findByText('Connect bucket'))
  await screen.findByRole('radio', { name: /providerPresets\.aws\.label/ })
}

function set(id: string, value: string) {
  const el = document.querySelector<HTMLInputElement>(`#backup-target-${id}`)
  if (!el) throw new Error(`${id} missing`)
  fireEvent.change(el, { target: { value } })
}

function saveButton(): HTMLElement {
  const submit = screen
    .getAllByText('Connect bucket')
    .map((el) => el.closest('button'))
    .find((b) => b?.getAttribute('type') === 'submit')
  if (!submit) throw new Error('submit missing')
  return submit
}

function runTest() {
  fireEvent.click(screen.getByRole('button', { name: 'Test' }))
}

// Tests first when the form is complete, then saves.
async function submitForm() {
  runTest()
  await waitFor(() => {
    expect(saveButton()).toBeEnabled()
  })
  fireEvent.click(saveButton())
}

async function sentRequest() {
  await waitFor(() => {
    expect(createMutate).toHaveBeenCalled()
  })
  return createMutate.mock.calls[0]?.[0] as Record<string, unknown>
}

describe('CreateBackupTargetDialog presets', () => {
  it('opens with AWS S3 preselected and submits it as is', async () => {
    await openDialog()
    const aws = screen.getByRole('radio', {
      name: /providerPresets\.aws\.label/,
    })
    expect(aws.getAttribute('aria-checked')).toBe('true')
    set('name', 'nightly')
    set('s3-bucket', 'bk')
    set('s3-access_key_id', 'AKID')
    set('s3-secret_access_key', 'shh')
    await submitForm()
    const sent = await sentRequest()
    expect(sent.provider).toBe('aws')
    expect(sent).not.toHaveProperty('use_connection')
  })
})

describe('CreateBackupTargetDialog test after create', () => {
  it.each([
    ['success', () => Promise.resolve()],
    ['error', () => Promise.reject(new Error('access denied'))],
  ])('tests a new S3 target and reports %s', async (type, result) => {
    testAsync.mockImplementationOnce(result)
    createMutate.mockImplementation(
      (_req, opts: { onSuccess: (created: object) => void }) => {
        opts.onSuccess({ id: 'bt_1', name: 'nightly' })
      },
    )
    await openDialog()
    set('name', 'nightly')
    set('s3-bucket', 'bk')
    set('s3-access_key_id', 'AKID')
    set('s3-secret_access_key', 'shh')
    await submitForm()
    await waitFor(() => {
      expect(toastAdd).toHaveBeenCalledTimes(2)
    })
    expect(testAsync).toHaveBeenCalledWith('bt_1')
    expect(toastAdd).toHaveBeenLastCalledWith(expect.objectContaining({ type }))
  })
})

describe('CreateBackupTargetDialog next step', () => {
  it('offers to back up a database only after the test passes', async () => {
    const onBackUpHere = vi.fn()
    createMutate.mockImplementation(
      (_req, opts: { onSuccess: (created: object) => void }) => {
        opts.onSuccess({ id: 'bt_1', name: 'nightly' })
      },
    )
    render(
      <QueryClientProvider client={new QueryClient()}>
        <CreateBackupTargetDialog onBackUpHere={onBackUpHere} />
      </QueryClientProvider>,
    )
    fireEvent.click(await screen.findByText('Connect bucket'))
    await screen.findByRole('radio', { name: /providerPresets\.aws\.label/ })
    set('name', 'nightly')
    set('s3-bucket', 'bk')
    set('s3-access_key_id', 'AKID')
    set('s3-secret_access_key', 'shh')
    await submitForm()
    await waitFor(() => {
      expect(toastAdd).toHaveBeenCalledTimes(2)
    })
    const passed = toastAdd.mock.calls[1]?.[0] as {
      actionProps?: { children: string; onClick: () => void }
    }
    expect(passed.actionProps?.children).toBe('Back up a database here')
    passed.actionProps?.onClick()
    expect(onBackUpHere).toHaveBeenCalled()
  })
})

describe('CreateBackupTargetDialog saved keys', () => {
  it('submits a preselected key by reference with no key values', async () => {
    savedKey.candidates = [{ ref: 'cloudaccount:prod', preselected: true }]
    await openDialog()
    await waitFor(() => {
      expect(
        document.querySelector('#backup-target-s3-access_key_id'),
      ).toBeNull()
    })
    expect(
      document.querySelector('#backup-target-s3-secret_access_key'),
    ).toBeNull()
    set('name', 'nightly')
    set('s3-bucket', 'bk')
    await submitForm()
    expect(await sentRequest()).toMatchObject({
      use_connection: 'cloudaccount:prod',
      access_key_id: '',
      secret_access_key: '',
    })
  })

  it('brings the key fields back and requires them for a new key', async () => {
    savedKey.candidates = [{ ref: 'cloudaccount:prod', preselected: true }]
    await openDialog()
    fireEvent.click(
      screen.getByRole('radio', { name: /new key|savedKey\.newKey/i }),
    )
    set('name', 'nightly')
    set('s3-bucket', 'bk')
    runTest()
    expect(
      await screen.findByText('Access key ID is required'),
    ).toBeInTheDocument()
    expect(createMutate).not.toHaveBeenCalled()
    set('s3-access_key_id', 'AKID')
    set('s3-secret_access_key', 'shh')
    await submitForm()
    const sent = await sentRequest()
    expect(sent.access_key_id).toBe('AKID')
    expect(sent).not.toHaveProperty('use_connection')
  })
})

describe('CreateBackupTargetDialog webdav', () => {
  it('refuses a CA bundle that is not PEM', async () => {
    fields.push({
      ...base,
      id: 'webdav.ca_bundle',
      key: 'ca_bundle',
      secret: false,
      label_key: 'CA bundle',
      type: 'text',
      show_when: [{ field: 'provider', equals: ['webdav'] }],
    })
    await openDialog()
    await userEvent.click(
      screen.getByRole('radio', { name: /providerPresets\.webdav\.label/ }),
    )
    set('webdav-ca_bundle', 'not a certificate')
    runTest()
    expect(
      await screen.findByText(/one or more PEM certificates/),
    ).toBeInTheDocument()
    expect(createMutate).not.toHaveBeenCalled()
    fields.pop()
  })
})

describe('CreateBackupTargetDialog test before save', () => {
  async function fill() {
    await openDialog()
    set('name', 'nightly')
    set('s3-bucket', 'bk')
    set('s3-access_key_id', 'AKID')
    set('s3-secret_access_key', 'shh')
  }

  it('keeps Save off until a test passes and again after an edit', async () => {
    await fill()
    expect(saveButton()).toBeDisabled()
    runTest()
    await waitFor(() => {
      expect(saveButton()).toBeEnabled()
    })
    set('s3-bucket', 'other')
    expect(saveButton()).toBeDisabled()
    expect(createMutate).not.toHaveBeenCalled()
  })

  it('saves a failed destination only through Save anyway', async () => {
    checkReport.ok = false
    await fill()
    runTest()
    const anyway = await screen.findByRole('button', { name: 'Save anyway' })
    expect(saveButton()).toBeDisabled()
    fireEvent.click(anyway)
    expect((await sentRequest()).bucket).toBe('bk')
  })
})
