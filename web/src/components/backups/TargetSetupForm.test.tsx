import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import '../../i18n'
import { TargetSetupForm } from './TargetSetupForm'
import { buildTargetRequest, presetById } from './targetPresets'

function stubSavedKeys(preselected: boolean) {
  vi.stubGlobal(
    'fetch',
    vi.fn((url: string) =>
      Promise.resolve(
        new Response(
          JSON.stringify(
            url.includes('/connections/compatible')
              ? {
                  mode: 'reuse_as_is',
                  candidates: [
                    {
                      ref: 'cloudaccount:prod',
                      label: 'prod',
                      owner_label: 'prod',
                      warnings: ['full_account_key'],
                      preselected,
                    },
                  ],
                }
              : url.includes('field-descriptors')
                ? { fields: [] }
                : [],
          ),
        ),
      ),
    ),
  )
}

function mount() {
  render(
    <QueryClientProvider client={new QueryClient()}>
      <TargetSetupForm onCreated={() => undefined} />
    </QueryClientProvider>,
  )
}

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('saved storage keys', () => {
  it('leaves a full account key unselected unless the server picks it', async () => {
    stubSavedKeys(false)
    mount()
    const key = await screen.findByRole('radio', { name: /prod/ })
    expect(key).not.toBeChecked()
    await userEvent.click(key)
    expect(key).toBeChecked()
    expect(screen.getByText(/full account key/)).toBeInTheDocument()
  })

  it('follows the server preselection', async () => {
    stubSavedKeys(true)
    mount()
    await waitFor(() => {
      expect(screen.getByRole('radio', { name: /prod/ })).toBeChecked()
    })
  })

  it('sends the connection ref and no key', () => {
    const built = buildTargetRequest(
      presetById('aws'),
      {
        name: 'offsite',
        bucket: 'b',
        region: '',
        endpoint: '',
        accessKeyId: 'typed',
        secretAccessKey: 'typed',
      },
      'cloudaccount:prod',
    )
    expect(built).toMatchObject({
      request: {
        use_connection: 'cloudaccount:prod',
        access_key_id: '',
        secret_access_key: '',
      },
    })
  })
})

describe('test before save', () => {
  const field = (id: string, key: string, secret = false) => ({
    id,
    key,
    secret,
    type: 'string',
    required: true,
    doc: '',
    help_key: 'h',
    label_key: key,
  })

  function stubDestination(ok: boolean) {
    const calls: string[] = []
    vi.stubGlobal(
      'fetch',
      vi.fn((url: string, init?: RequestInit) => {
        calls.push(`${init?.method ?? 'GET'} ${url}`)
        const body = url.includes('field-descriptors')
          ? {
              fields: [
                field('name', 'name'),
                field('s3.bucket', 'bucket'),
                field('s3.access_key_id', 'access_key_id'),
                field('s3.secret_access_key', 'secret_access_key', true),
              ],
            }
          : url.endsWith('/backup-targets/check')
            ? {
                ok,
                steps: [{ name: 'sign_in', status: ok ? 'ok' : 'failed' }],
                message: ok ? '' : 'The keys were refused.',
              }
            : url.includes('/connections/compatible')
              ? { mode: 'reuse_as_is', candidates: [] }
              : init?.method === 'POST'
                ? { id: 't1', name: 'nightly' }
                : []
        return Promise.resolve(
          new Response(JSON.stringify(body), {
            headers: { 'Content-Type': 'application/json' },
          }),
        )
      }),
    )
    return calls
  }

  async function fill() {
    mount()
    await userEvent.click(screen.getByRole('radio', { name: /Amazon S3|AWS/ }))
    await userEvent.type(await screen.findByLabelText(/^name/), 'nightly')
    await userEvent.type(screen.getByLabelText(/^bucket/), 'bk')
    await userEvent.type(screen.getByLabelText(/^access_key_id/), 'AKID')
    await userEvent.type(screen.getByLabelText(/^secret_access_key/), 'shh')
  }

  const created = (calls: string[]) =>
    calls.filter((c) => /^POST .*\/backup-targets$/.test(c))

  it('creates only after the test passes', async () => {
    const calls = stubDestination(true)
    await fill()
    const save = screen.getByRole('button', { name: /^Connect/ })
    expect(save).toBeDisabled()
    await userEvent.click(screen.getByRole('button', { name: 'Test' }))
    await waitFor(() => {
      expect(save).toBeEnabled()
    })
    expect(created(calls)).toHaveLength(0)
    await userEvent.click(save)
    await waitFor(() => {
      expect(created(calls)).toHaveLength(1)
    })
    expect(calls.some((c) => c.endsWith('/t1/test'))).toBe(false)
  })

  it('refuses Save after a failure and records Save anyway as not working', async () => {
    const calls = stubDestination(false)
    await fill()
    await userEvent.click(screen.getByRole('button', { name: 'Test' }))
    await screen.findByText('The keys were refused.')
    expect(screen.getByRole('button', { name: /^Connect/ })).toBeDisabled()
    await userEvent.click(screen.getByRole('button', { name: 'Save anyway' }))
    await waitFor(() => {
      expect(calls.some((c) => c.endsWith('/t1/test'))).toBe(true)
    })
  })
})
