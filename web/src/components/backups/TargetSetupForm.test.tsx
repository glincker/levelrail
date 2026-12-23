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
