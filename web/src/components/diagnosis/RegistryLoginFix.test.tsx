import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import i18n from '../../i18n'
import { RegistryLoginFix } from './RegistryLoginFix'

await i18n.loadNamespaces(['fixit'])

const updateApp = vi.fn()
const addToast = vi.fn()
let app: { name: string; registry_credential?: string } = { name: 'web' }

vi.mock('../../hooks/useAbilities', () => ({
  useAbilities: () => ({ role: null, can: () => true }),
}))
vi.mock('@/components/ui/toast', () => ({
  toast: { add: (...args: unknown[]) => addToast(...args) as unknown },
}))
vi.mock('../../queries/apps', () => ({
  appDetailQueryOptions: (name: string) => ({
    queryKey: ['app', name],
    queryFn: () => Promise.resolve(app),
  }),
  useUpdateApp: () => ({ mutateAsync: updateApp }),
}))
vi.mock('../CreateRegistryCredentialDialog', () => ({
  CreateRegistryCredentialDialog: ({
    note,
    onCreated,
  }: {
    note?: string
    onCreated: (created: { name: string; registry_host: string }) => void
  }) => (
    <div>
      <p data-testid="note">{note}</p>
      <button
        type="button"
        onClick={() => onCreated({ name: 'new', registry_host: 'ghcr.io' })}
      >
        create
      </button>
    </div>
  ),
}))

async function openDialog() {
  render(
    <QueryClientProvider client={new QueryClient()}>
      <RegistryLoginFix appName="web" image="ghcr.io/acme/web:1" />
    </QueryClientProvider>,
  )
  const add = screen.getByRole('button')
  await waitFor(() => expect(add.hasAttribute('disabled')).toBe(false))
  fireEvent.click(add)
}

async function expectToast(title: RegExp) {
  await waitFor(() =>
    expect(addToast).toHaveBeenCalledWith(
      expect.objectContaining({
        title: expect.stringMatching(title) as string,
      }),
    ),
  )
}

describe('RegistryLoginFix', () => {
  beforeEach(() => {
    app = { name: 'web', registry_credential: 'old' }
    updateApp.mockReset().mockResolvedValue({})
    addToast.mockReset()
  })

  it('says which login it replaces, then sets the new one', async () => {
    await openDialog()
    expect(screen.getByTestId('note').textContent).toMatch(/replaces.*old/)
    fireEvent.click(screen.getByText('create'))
    await expectToast(/new set on this app/)
    expect(updateApp).toHaveBeenCalledWith({
      name: 'web',
      registry_credential: 'new',
    })
  })

  it('has nothing to say when no login is set', async () => {
    app = { name: 'web' }
    await openDialog()
    expect(screen.getByTestId('note').textContent).toBe('')
  })

  it('keeps a login set while the dialog was open', async () => {
    await openDialog()
    app = { name: 'web', registry_credential: 'other' }
    fireEvent.click(screen.getByText('create'))
    await expectToast(/saved but not set/)
    expect(updateApp).not.toHaveBeenCalled()
  })

  it('says the login was saved when setting it fails', async () => {
    updateApp.mockRejectedValue(new Error('frozen'))
    await openDialog()
    fireEvent.click(screen.getByText('create'))
    await expectToast(/new was saved but not set.*frozen/)
  })
})
