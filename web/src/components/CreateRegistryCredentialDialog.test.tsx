import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { QueryClientProvider } from '@tanstack/react-query'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { CreateRegistryCredentialDialog } from './CreateRegistryCredentialDialog'
import type { Brand } from '../types/brand'
import { createTestQueryClient } from '@/test/testQueryClient'
import { AllI18n } from '@/test/allI18n'
import { toast } from '@/components/ui/toast'

vi.mock('../hooks/useBrand', () => ({
  useBrand: (): Brand => ({
    Name: 'Test Brand',
    ShortName: 'testbrand',
    BinaryName: 'testbrand',
    Domain: 'test.example',
    SupportURL: 'https://test.example/support',
    PrimaryColor: '#000000',
    LogoSVG: '',
    DocsURL: 'https://test.example/docs',
    DiscussionsURL: '',
    RepoURL: '',
  }),
}))

// Covered by GitTokenLogin.test.tsx; its lookup would add fetches to the counts here.
vi.mock('./registry/GitTokenLogin', () => ({ GitTokenLogin: () => null }))

// Field labels come from the server registry; the fallbacks are what these tests read.
vi.mock('../queries/useBackupTargetFields', () => ({
  useRegistryCredentialFields: () => ({
    label: (_id: string, fallback: string) => fallback,
  }),
}))

function requestUrlOf(input: RequestInfo | URL): string {
  if (typeof input === 'string') return input
  if (input instanceof URL) return input.toString()
  return input.url
}

function fakeJsonResponse(body: unknown, status = 200): Response {
  return {
    ok: status >= 200 && status < 300,
    status,
    json: () => Promise.resolve(body),
  } as unknown as Response
}

// Same "METHOD url -> handler table" shape RegistryImagePicker.test.tsx's
// own mockFetchRoutes establishes, reused here rather than reinvented.
function mockFetchRoutes(
  routes: Record<string, () => Promise<Response>>,
): ReturnType<typeof vi.fn> {
  const fetchMock = vi.fn((input: RequestInfo | URL, init?: RequestInit) => {
    const url = requestUrlOf(input)
    const method = init?.method ?? 'GET'
    const handler = routes[`${method} ${url}`]
    if (handler) return handler()
    return Promise.reject(new Error(`unexpected fetch: ${method} ${url}`))
  })
  vi.stubGlobal('fetch', fetchMock)
  return fetchMock
}

function renderDialog() {
  const queryClient = createTestQueryClient()
  render(
    <AllI18n>
      <QueryClientProvider client={queryClient}>
        <CreateRegistryCredentialDialog />
      </QueryClientProvider>
    </AllI18n>,
  )
}

function pickRegistry(name: RegExp) {
  fireEvent.click(screen.getByRole('radio', { name }))
}

function openAdvanced() {
  fireEvent.click(screen.getByRole('button', { name: 'Advanced' }))
}

function hostField(): HTMLInputElement {
  return document.querySelector('#registry-credential-host') as HTMLInputElement
}

async function openDialog() {
  fireEvent.click(screen.getByText('Add credential'))
  await screen.findByText(/Referenced by name from app\.yaml/)
}

describe('CreateRegistryCredentialDialog', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
    vi.restoreAllMocks()
    document.body.style.pointerEvents = ''
  })

  it('picking the Docker Hub card fills registry_host with the fixed hostname, read-only', async () => {
    mockFetchRoutes({})
    renderDialog()
    await openDialog()

    pickRegistry(/Docker Hub/)
    openAdvanced()
    expect(hostField().value).toBe('docker.io')
    expect(hostField()).toHaveAttribute('readonly')
  })

  it('preselects the GHCR card with ghcr.io, read-only under Advanced', async () => {
    mockFetchRoutes({})
    renderDialog()
    await openDialog()

    expect(
      screen.getByRole('radio', { name: /GitHub Container Registry/ }),
    ).toHaveAttribute('aria-checked', 'true')
    openAdvanced()
    expect(hostField().value).toBe('ghcr.io')
    expect(hostField()).toHaveAttribute('readonly')
  })

  it('picking an account-specific card like ECR clears the host, prefills the username and drops to editable free text with a hint', async () => {
    mockFetchRoutes({})
    renderDialog()
    await openDialog()

    pickRegistry(/AWS ECR/)
    const hostInput = hostField()
    expect(hostInput.value).toBe('')
    expect(hostInput).not.toHaveAttribute('readonly')
    expect(hostInput.placeholder).toBe(
      '123456789012.dkr.ecr.us-east-1.amazonaws.com',
    )
    expect(screen.getByText(/Per-AWS-account hostname/)).toBeInTheDocument()
    expect(screen.getByLabelText('Username')).toHaveValue('AWS')

    fireEvent.change(hostInput, {
      target: { value: '999999999999.dkr.ecr.eu-west-1.amazonaws.com' },
    })
    expect(hostInput.value).toBe('999999999999.dkr.ecr.eu-west-1.amazonaws.com')
  })

  it('Custom reveals a plain free-text host field', async () => {
    mockFetchRoutes({})
    renderDialog()
    await openDialog()

    pickRegistry(/Custom/)
    const hostInput = hostField()
    expect(hostInput).not.toHaveAttribute('readonly')

    fireEvent.change(hostInput, {
      target: { value: 'registry.internal.example' },
    })
    expect(hostInput.value).toBe('registry.internal.example')
  })

  it('submits the exact preset hostname as registry_host, unchanged, on the create request', async () => {
    const fetchMock = mockFetchRoutes({
      'POST /api/v1/registry-credentials': jsonRoute({
        id: 'cred-1',
        name: 'ghcr-bot',
        registry_host: 'ghcr.io',
        username: 'bot',
        created_at: '2026-01-01T00:00:00Z',
      }),
    })
    renderDialog()
    await openDialog()

    pickRegistry(/GitHub Container Registry/)
    openAdvanced()
    expect(hostField().value).toBe('ghcr.io')

    fireEvent.change(screen.getByLabelText('Name'), {
      target: { value: 'ghcr-bot' },
    })
    fireEvent.change(screen.getByLabelText('Username'), {
      target: { value: 'bot' },
    })
    fireEvent.change(screen.getByLabelText(/Password/), {
      target: { value: 'super-secret' },
    })

    const submitButton = document.querySelector('form button[type="submit"]')
    if (!submitButton) throw new Error('no submit button found')
    fireEvent.click(submitButton)

    await waitFor(() => {
      expect(fetchMock).toHaveBeenCalledWith(
        '/api/v1/registry-credentials',
        expect.objectContaining({ method: 'POST' }),
      )
    })
    const call = fetchMock.mock.calls.find(
      ([, init]) => (init as RequestInit | undefined)?.method === 'POST',
    )
    const body = JSON.parse((call?.[1] as RequestInit).body as string) as {
      registry_host: string
    }
    expect(body.registry_host).toBe('ghcr.io')
  })

  it('sends a picked expiry as the local end of that day', async () => {
    vi.stubEnv('TZ', 'America/New_York')
    const fetchMock = mockFetchRoutes({
      'POST /api/v1/registry-credentials': jsonRoute({
        id: 'cred-4',
        name: 'ghcr',
        registry_host: 'ghcr.io',
        username: 'bot',
        created_at: '2026-01-01T00:00:00Z',
      }),
    })
    renderDialog()
    await openDialog()
    openAdvanced()
    fireEvent.change(screen.getByLabelText('Username'), {
      target: { value: 'bot' },
    })
    fireEvent.change(screen.getByLabelText(/Password/), {
      target: { value: 'super-secret' },
    })
    fireEvent.change(screen.getByLabelText('Expires (optional)'), {
      target: { value: '2026-03-20' },
    })
    const submitButton = document.querySelector('form button[type="submit"]')
    if (!submitButton) throw new Error('no submit button found')
    fireEvent.click(submitButton)

    const post = () =>
      fetchMock.mock.calls.find(
        ([, init]) => (init as RequestInit | undefined)?.method === 'POST',
      )
    await waitFor(() => {
      expect(post()).toBeDefined()
    })
    const body = JSON.parse((post()?.[1] as RequestInit).body as string) as {
      expires_at: string
    }
    expect(body.expires_at).toBe('2026-03-21T03:59:59.000Z')
    vi.unstubAllEnvs()
  })

  it('submits the preselected GHCR defaults with only the username and password typed', async () => {
    const fetchMock = mockFetchRoutes({
      'POST /api/v1/registry-credentials': jsonRoute({
        id: 'cred-2',
        name: 'ghcr',
        registry_host: 'ghcr.io',
        username: 'bot',
        created_at: '2026-01-01T00:00:00Z',
      }),
    })
    renderDialog()
    await openDialog()

    fireEvent.change(screen.getByLabelText('Username'), {
      target: { value: 'bot' },
    })
    fireEvent.change(screen.getByLabelText(/Password/), {
      target: { value: 'super-secret' },
    })
    fireEvent.click(screen.getByRole('button', { name: 'Add credential' }))

    await waitFor(() => {
      expect(fetchMock).toHaveBeenCalledWith(
        '/api/v1/registry-credentials',
        expect.objectContaining({ method: 'POST' }),
      )
    })
    const call = fetchMock.mock.calls.find(
      ([, init]) => (init as RequestInit | undefined)?.method === 'POST',
    )
    const body = JSON.parse((call?.[1] as RequestInit).body as string) as {
      name: string
      registry_host: string
    }
    expect(body.registry_host).toBe('ghcr.io')
    expect(body.name).toBe('ghcr')
  })
})

describe('CreateRegistryCredentialDialog test after create', () => {
  it.each([
    [204, /passed the connection test/],
    [502, /connection test failed: unauthorized/],
  ])('tests the new login (%i)', async (status, message) => {
    const fetchMock = mockFetchRoutes({
      'POST /api/v1/registry-credentials': jsonRoute({
        id: 'cred-3',
        name: 'ghcr',
        registry_host: 'ghcr.io',
        username: 'bot',
        created_at: '2026-01-01T00:00:00Z',
      }),
      'POST /api/v1/registry-credentials/cred-3/test': jsonRoute(
        { error: 'unauthorized' },
        status,
      ),
    })
    const add = vi.spyOn(toast, 'add')
    renderDialog()
    await openDialog()
    fireEvent.change(screen.getByLabelText('Username'), {
      target: { value: 'bot' },
    })
    fireEvent.change(screen.getByLabelText(/Password/), {
      target: { value: 'super-secret' },
    })
    fireEvent.click(screen.getByRole('button', { name: 'Add credential' }))

    await waitFor(() => {
      expect(add).toHaveBeenLastCalledWith(
        expect.objectContaining({
          title: expect.stringMatching(message) as string,
        }),
      )
    })
    expect(fetchMock).toHaveBeenCalledTimes(2)
    add.mockRestore()
  })
})

function jsonRoute(body: unknown, status = 200): () => Promise<Response> {
  return () => Promise.resolve(fakeJsonResponse(body, status))
}
