import { cleanup, fireEvent, screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import type { UserEvent } from '@testing-library/user-event'
import i18next from 'i18next'
import { initReactI18next } from 'react-i18next'
import { afterEach, describe, expect, it, vi } from 'vitest'
import hubsEn from '../locales/en/hubs.json'
import nodesEn from '../locales/en/nodes.json'
import nodePluginsEn from '../locales/en/nodePlugins.json'
import panelCopyEn from '../locales/en/panelCopy.json'
import settingsEn from '../locales/en/settings.json'
import { AddNodeWizard } from './AddNodeWizard'
import { ApiError } from '../lib/apiError'
import { renderWithQuery } from '../test/renderWithQuery'
import type { Brand } from '../types/brand'
import type {
  NodeProviderRegionResource,
  NodeProviderResource,
  NodeProviderSizeResource,
  NodeProvisionResource,
} from '../types/nodeProvision'
import type {
  SSHNodeProvisionResource,
  SSHProvisionPreflightResource,
} from '../types/nodeSSHProvision'

void i18next.use(initReactI18next).init({
  lng: 'en',
  fallbackLng: 'en',
  ns: ['nodes', 'settings', 'nodePlugins', 'hubs', 'panelCopy'],
  defaultNS: 'nodes',
  resources: {
    en: {
      nodes: nodesEn,
      settings: settingsEn,
      nodePlugins: nodePluginsEn,
      hubs: hubsEn,
      panelCopy: panelCopyEn,
    },
  },
  interpolation: { escapeValue: false },
})

const navigateMock = vi.fn()
vi.mock('@tanstack/react-router', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@tanstack/react-router')>()
  return {
    ...actual,
    useNavigate: () => navigateMock,
    Link: ({
      to,
      children,
      ...rest
    }: {
      to: string
      children: React.ReactNode
    }) => (
      <a href={to} {...rest}>
        {children}
      </a>
    ),
  }
})

vi.mock('../hooks/useBrand', () => ({
  useBrand: (): Brand => ({
    Name: 'Test Brand',
    ShortName: 'testbrand',
    BinaryName: 'testbrand',
    Domain: 'test.example',
    SupportURL: 'https://test.example/support',
    PrimaryColor: '#000',
    LogoSVG: '',
    DocsURL: '',
    DiscussionsURL: '',
    RepoURL: '',
  }),
}))

vi.mock('../queries/nodes', () => ({
  useCreateNodeJoinToken: () => ({
    mutate: vi.fn(),
    reset: vi.fn(),
    isPending: false,
    isError: false,
  }),
}))

const providers: NodeProviderResource[] = [
  { provider: 'hetzner', has_token: true },
  { provider: 'digitalocean', has_token: false },
  { provider: 'aws', has_token: true },
]
const regions: NodeProviderRegionResource[] = [
  { id: 'fsn1', name: 'Falkenstein' },
]
const sizes: NodeProviderSizeResource[] = [
  {
    id: 'cx22',
    name: 'cx22',
    vcpus: 2,
    memory_mb: 4096,
    disk_gb: 40,
    price_monthly: '4.90',
    currency: 'EUR',
  },
  {
    id: 't3.small',
    name: 't3.small',
    vcpus: 2,
    memory_mb: 2048,
    disk_gb: 20,
  },
]

vi.mock('../queries/meshSettings', () => ({
  useMeshSettings: () => ({ data: undefined }),
}))

let pluginList: { name: string; kind: string; state: string }[] = []
let catalogEntries: {
  id: string
  name: string
  categories: string[]
  installed: boolean
}[] = []
vi.mock('../queries/plugins', () => ({
  usePlugins: () => ({ data: pluginList }),
  usePluginAction: () => ({ mutate: vi.fn() }),
}))
vi.mock('../queries/providerCatalog', () => ({
  useProviderCatalog: () => ({ data: [] }),
  useRefreshProviders: () => vi.fn(),
}))
vi.mock('../queries/pluginMarketplace', () => ({
  useMarketplace: () => ({ data: { entries: catalogEntries, sources: [] } }),
}))

const createNodeProvisionMutate = vi.fn()
let createError: Error | null = null
vi.mock('../queries/nodeProvision', () => ({
  useNodeProviders: () => ({ data: providers, isLoading: false }),
  useNodeProviderRegions: () => ({
    data: regions,
    isLoading: false,
    isError: false,
  }),
  useNodeProviderSizes: () => ({
    data: sizes,
    isLoading: false,
    isError: false,
  }),
  useCreateNodeProvision: () => ({
    mutate: createNodeProvisionMutate,
    isPending: false,
    isError: createError !== null,
    error: createError,
  }),
  useNodeProvision: () => ({ data: undefined }),
}))

const createSSHNodeProvisionMutate = vi.fn()
const preflightSSHMutate = vi.fn()
let sshProvisionData: SSHNodeProvisionResource | undefined
const TEST_FP = 'SHA256:' + 'k'.repeat(43)
vi.mock('../queries/nodeSSHProvision', () => ({
  useCreateSSHNodeProvision: () => ({
    mutate: createSSHNodeProvisionMutate,
    isPending: false,
    isError: false,
  }),
  usePreflightSSHNodeProvision: () => ({
    mutate: preflightSSHMutate,
    isPending: false,
    isError: false,
  }),
  useSSHNodeProvision: () => ({ data: sshProvisionData }),
}))

function selectOptionByText(text: string): Element {
  const items = Array.from(
    document.body.querySelectorAll('[data-slot="select-item"]'),
  )
  const match = items.find((el) => el.textContent?.trim() === text)
  if (!match) throw new Error(`no select option with text "${text}"`)
  return match
}

// Same open+pick shape PromoteAppDialog.test.tsx's own pickOption
// documents: a plain fireEvent opens the trigger (unaffected by base-ui's
// pointer-events:none guard during popup positioning), userEvent commits
// the item pick (a bare fireEvent.click on the item is a no-op there).
async function pickOption(
  user: UserEvent,
  trigger: Element,
  optionText: string,
) {
  fireEvent.click(trigger)
  await user.click(selectOptionByText(optionText))
}

// Walks the SSH path's host and verify steps, returning on the credentials form.
async function verifySSHHost() {
  preflightSSHMutate.mockImplementation(
    (
      _input: unknown,
      opts: { onSuccess: (r: SSHProvisionPreflightResource) => void },
    ) => {
      opts.onSuccess({
        host: '192.0.2.10',
        port: 22,
        host_keys: [{ type: 'ssh-ed25519', fingerprint: TEST_FP }],
      })
    },
  )
  fireEvent.change(await screen.findByLabelText('Host'), {
    target: { value: '192.0.2.10' },
  })
  fireEvent.click(screen.getByRole('button', { name: 'Verify server' }))
  expect(preflightSSHMutate).toHaveBeenCalledWith(
    { host: '192.0.2.10', port: 22 },
    expect.anything(),
  )
  expect(screen.getByText(TEST_FP)).toBeVisible()
  const continueButton = screen.getByRole('button', { name: 'Continue' })
  expect(continueButton).toBeDisabled()
  fireEvent.click(
    screen.getByRole('checkbox', {
      name: 'I compared this fingerprint with the server and it matches',
    }),
  )
  expect(continueButton).toBeEnabled()
  fireEvent.click(continueButton)
}

describe('AddNodeWizard', () => {
  afterEach(() => {
    cleanup()
    createNodeProvisionMutate.mockReset()
    createError = null
    createSSHNodeProvisionMutate.mockReset()
    preflightSSHMutate.mockReset()
    sshProvisionData = undefined
    pluginList = []
    catalogEntries = []
    navigateMock.mockReset()
  })

  it('opens on the method step, offering a connect action for a provider with no stored token', () => {
    renderWithQuery(<AddNodeWizard />)
    fireEvent.click(screen.getByRole('button', { name: /Add server/ }))

    const hetzner = screen.getByRole('radio', { name: /Hetzner/ })
    expect(hetzner).toBeEnabled()
    expect(within(hetzner).getByText('Connected')).toBeVisible()
    expect(screen.queryByText('DigitalOcean')).toBeNull()
    expect(screen.queryByRole('link', { name: 'Connect' })).toBeNull()
    const more = screen.getByRole('button', { name: 'More providers' })
    expect(
      more.querySelector('[data-provider-mark="digitalocean"]'),
    ).not.toBeNull()
    fireEvent.click(more)
    expect(screen.getAllByRole('link', { name: 'Connect' })).toHaveLength(6)
    expect(
      screen.getByRole('radio', { name: /Enroll with a join token/ }),
    ).toBeEnabled()
    expect(
      screen.getByRole('radio', { name: /Connect over SSH/ }),
    ).toBeEnabled()
  })

  it('goes back to the map it was opened from when closed', () => {
    window.history.pushState({}, '', '/nodes?return=%2Fapps%3Fview%3Dmap')
    renderWithQuery(<AddNodeWizard />)
    fireEvent.click(screen.getByRole('button', { name: /Add server/ }))
    fireEvent.click(screen.getByRole('button', { name: 'Close' }))
    expect(navigateMock).toHaveBeenCalledWith({
      to: '/apps',
      search: { view: 'map' },
    })
    window.history.pushState({}, '', '/')
  })

  it('marks the SSH server on the map when closed while provisioning', async () => {
    window.history.pushState({}, '', '/nodes?return=%2Fapps%3Fview%3Dmap')
    createSSHNodeProvisionMutate.mockImplementation(
      (_input: unknown, opts: { onSuccess: (r: { id: string }) => void }) => {
        opts.onSuccess({ id: 'nsp_1' })
      },
    )
    renderWithQuery(<AddNodeWizard />)
    fireEvent.click(screen.getByRole('button', { name: /Add server/ }))
    fireEvent.click(screen.getByRole('radio', { name: /Connect over SSH/ }))
    fireEvent.click(screen.getByRole('button', { name: 'Continue' }))
    await verifySSHHost()
    fireEvent.change(screen.getByLabelText('Private key'), {
      target: { value: 'k' },
    })
    fireEvent.change(screen.getByLabelText('Name'), {
      target: { value: 'home' },
    })
    fireEvent.click(screen.getByRole('button', { name: 'Connect' }))
    fireEvent.click(screen.getByRole('button', { name: 'Close' }))
    expect(navigateMock).toHaveBeenCalledWith({
      to: '/apps',
      search: { view: 'map', arriving: 'home' },
    })
    window.history.pushState({}, '', '/')
  })

  it('switches to the manual join-token flow', async () => {
    renderWithQuery(<AddNodeWizard />)
    fireEvent.click(screen.getByRole('button', { name: /Add server/ }))
    fireEvent.click(
      screen.getByRole('radio', { name: /Enroll with a join token/ }),
    )

    fireEvent.click(screen.getByRole('button', { name: 'Continue' }))
    expect(
      await screen.findByRole('button', { name: 'Generate join token' }),
    ).toBeVisible()
  })

  it('walks the cloud path through to creating a provision', async () => {
    const user = userEvent.setup()
    const created: NodeProvisionResource = {
      id: 'npv_1',
      provider: 'hetzner',
      region: 'fsn1',
      size: 'cx22',
      name: 'web-1',
      role: 'general',
      status: 'creating',
      created_at: '2026-09-27T00:00:00Z',
      updated_at: '2026-09-27T00:00:00Z',
    }
    createNodeProvisionMutate.mockImplementation(
      (
        _input: unknown,
        opts: { onSuccess: (r: NodeProvisionResource) => void },
      ) => {
        opts.onSuccess(created)
      },
    )

    renderWithQuery(<AddNodeWizard />)
    fireEvent.click(screen.getByRole('button', { name: /Add server/ }))
    fireEvent.click(screen.getByRole('radio', { name: /Hetzner/ }))
    fireEvent.click(screen.getByRole('button', { name: 'Continue' }))

    // Region step.
    expect(screen.getByText('Choose a region')).toBeVisible()
    await pickOption(
      user,
      document.querySelector('[data-slot="select-trigger"]') as Element,
      'Falkenstein',
    )
    fireEvent.click(screen.getByRole('button', { name: 'Continue' }))

    // Size step.
    expect(screen.getByText('Choose a size')).toBeVisible()
    fireEvent.click(screen.getByText(/cx22 · 2 vCPU/))
    fireEvent.click(screen.getByRole('button', { name: 'Continue' }))

    // Details step.
    expect(screen.getByText('Name and role')).toBeVisible()
    fireEvent.change(screen.getByLabelText('Name'), {
      target: { value: 'web-1' },
    })
    fireEvent.click(screen.getByRole('button', { name: 'Continue' }))

    // Confirm step.
    expect(screen.getByText('Confirm')).toBeVisible()
    expect(screen.getByText('web-1')).toBeVisible()
    fireEvent.click(screen.getByRole('button', { name: 'Create' }))

    expect(createNodeProvisionMutate).toHaveBeenCalledWith(
      expect.objectContaining({
        provider: 'hetzner',
        region: 'fsn1',
        size: 'cx22',
        name: 'web-1',
        role: 'general',
      }),
      expect.anything(),
    )
    expect(screen.getByText('Creating node')).toBeVisible()
  })

  it('shows a live price for a size that has one, and a fallback for one that does not', async () => {
    const user = userEvent.setup()
    renderWithQuery(<AddNodeWizard />)
    fireEvent.click(screen.getByRole('button', { name: /Add server/ }))
    fireEvent.click(screen.getByRole('radio', { name: /Hetzner/ }))
    fireEvent.click(screen.getByRole('button', { name: 'Continue' }))
    await pickOption(
      user,
      document.querySelector('[data-slot="select-trigger"]') as Element,
      'Falkenstein',
    )
    fireEvent.click(screen.getByRole('button', { name: 'Continue' }))

    expect(screen.getByText('4.90 EUR/mo')).toBeVisible()
    expect(
      screen.getByText('pricing varies, see provider console'),
    ).toBeVisible()
  })

  async function reachConfirm() {
    const user = userEvent.setup()
    renderWithQuery(<AddNodeWizard />)
    fireEvent.click(screen.getByRole('button', { name: /Add server/ }))
    fireEvent.click(screen.getByRole('radio', { name: /Hetzner/ }))
    fireEvent.click(screen.getByRole('button', { name: 'Continue' }))
    await pickOption(
      user,
      document.querySelector('[data-slot="select-trigger"]') as Element,
      'Falkenstein',
    )
    fireEvent.click(screen.getByRole('button', { name: 'Continue' }))
    fireEvent.click(screen.getByText(/cx22 · 2 vCPU/))
    fireEvent.click(screen.getByRole('button', { name: 'Continue' }))
    fireEvent.change(screen.getByLabelText('Name'), {
      target: { value: 'web-1' },
    })
    fireEvent.click(screen.getByRole('button', { name: 'Continue' }))
  }

  it('titles a spend budget refusal as one and links the provider', async () => {
    createError = new ApiError(409, 'instance budget reached', {
      code: 'budget_exceeded',
    })
    await reachConfirm()

    expect(
      await screen.findByText('A spend budget refused this server'),
    ).toBeVisible()
    expect(screen.queryByText('Server limit reached')).toBeNull()
    expect(
      screen.getByRole('link', { name: 'Open the provider budget' }),
    ).toBeVisible()
  })

  it('keeps the server limit title for the cap only', async () => {
    createError = new ApiError(
      409,
      'provision limit reached: 2 of 2 servers exist',
    )
    await reachConfirm()

    expect(screen.getByText('Server limit reached')).toBeVisible()
  })

  it('opts an AWS provision into SSH inbound via the wizard toggle', async () => {
    const user = userEvent.setup()
    createNodeProvisionMutate.mockImplementation(() => {})

    renderWithQuery(<AddNodeWizard />)
    fireEvent.click(screen.getByRole('button', { name: /Add server/ }))
    fireEvent.click(screen.getByRole('radio', { name: /AWS/ }))
    fireEvent.click(screen.getByRole('button', { name: 'Continue' }))
    await pickOption(
      user,
      document.querySelector('[data-slot="select-trigger"]') as Element,
      'Falkenstein',
    )
    fireEvent.click(screen.getByRole('button', { name: 'Continue' }))
    fireEvent.click(screen.getByText(/t3\.small/))
    fireEvent.click(screen.getByRole('button', { name: 'Continue' }))

    // Details step: the SSH toggle only renders for aws.
    fireEvent.change(screen.getByLabelText('Name'), {
      target: { value: 'web-2' },
    })
    const sshToggle = screen.getByRole('checkbox', {
      name: /Allow SSH inbound/,
    })
    expect(sshToggle).toBeVisible()
    fireEvent.click(sshToggle)
    fireEvent.click(screen.getByRole('button', { name: 'Continue' }))

    expect(screen.getByText('Allowed')).toBeVisible()
    fireEvent.click(screen.getByRole('button', { name: 'Create' }))

    expect(createNodeProvisionMutate).toHaveBeenCalledWith(
      expect.objectContaining({ provider: 'aws', allow_ssh_inbound: true }),
      expect.anything(),
    )
  })

  it('walks the SSH path through to creating a provision', async () => {
    const created: SSHNodeProvisionResource = {
      id: 'sshp_1',
      name: 'home-server',
      role: 'general',
      status: 'connecting',
      host_key_verified: true,
      created_at: '2026-09-27T00:00:00Z',
      updated_at: '2026-09-27T00:00:00Z',
    }
    createSSHNodeProvisionMutate.mockImplementation(
      (
        _input: unknown,
        opts: { onSuccess: (r: SSHNodeProvisionResource) => void },
      ) => {
        sshProvisionData = created
        opts.onSuccess(created)
      },
    )

    renderWithQuery(<AddNodeWizard />)
    fireEvent.click(screen.getByRole('button', { name: /Add server/ }))
    fireEvent.click(screen.getByRole('radio', { name: /Connect over SSH/ }))
    fireEvent.click(screen.getByRole('button', { name: 'Continue' }))

    expect(await screen.findByText('Connect over SSH')).toBeVisible()
    await verifySSHHost()
    fireEvent.change(screen.getByLabelText('Username'), {
      target: { value: 'root' },
    })
    fireEvent.change(screen.getByLabelText('Private key'), {
      target: { value: 'fake-key-material-for-test' },
    })
    fireEvent.change(screen.getByLabelText('Name'), {
      target: { value: 'home-server' },
    })

    const connectButton = screen.getByRole('button', { name: 'Connect' })
    expect(connectButton).toBeEnabled()
    fireEvent.click(connectButton)

    expect(createSSHNodeProvisionMutate).toHaveBeenCalledWith(
      expect.objectContaining({
        host: '192.0.2.10',
        username: 'root',
        name: 'home-server',
        role: 'general',
        host_key_fingerprint: TEST_FP,
        auth: {
          type: 'key',
          private_key: 'fake-key-material-for-test',
        },
      }),
      expect.anything(),
    )
    expect(screen.getByText('Connecting over SSH')).toBeVisible()
  })

  it('requires a name and a credential before the SSH Connect button enables', async () => {
    renderWithQuery(<AddNodeWizard />)
    fireEvent.click(screen.getByRole('button', { name: /Add server/ }))
    fireEvent.click(screen.getByRole('radio', { name: /Connect over SSH/ }))
    fireEvent.click(screen.getByRole('button', { name: 'Continue' }))

    await verifySSHHost()
    fireEvent.change(screen.getByLabelText('Username'), {
      target: { value: 'root' },
    })
    expect(screen.getByRole('button', { name: 'Connect' })).toBeDisabled()

    fireEvent.change(screen.getByLabelText('Name'), {
      target: { value: 'Not-Valid-Name' },
    })
    fireEvent.change(screen.getByLabelText('Private key'), {
      target: { value: 'key-content' },
    })
    expect(screen.getByRole('button', { name: 'Connect' })).toBeDisabled()

    fireEvent.change(screen.getByLabelText('Name'), {
      target: { value: 'valid-name' },
    })
    expect(screen.getByRole('button', { name: 'Connect' })).toBeEnabled()
  })

  it('never shows credential fields before the host key is confirmed', async () => {
    renderWithQuery(<AddNodeWizard />)
    fireEvent.click(screen.getByRole('button', { name: /Add server/ }))
    fireEvent.click(screen.getByRole('radio', { name: /Connect over SSH/ }))
    fireEvent.click(screen.getByRole('button', { name: 'Continue' }))

    expect(screen.queryByLabelText('Private key')).toBeNull()
    expect(screen.queryByLabelText('Password')).toBeNull()
    expect(
      await screen.findByRole('button', { name: 'Verify server' }),
    ).toBeDisabled()
    expect(createSSHNodeProvisionMutate).not.toHaveBeenCalled()
  })

  it('shows no plugin tiles when the server knows no provider plugins', () => {
    pluginList = [{ name: 'dns-x', kind: 'dns_provider', state: 'enabled' }]
    renderWithQuery(<AddNodeWizard />)
    fireEvent.click(screen.getByRole('button', { name: /Add server/ }))
    fireEvent.click(screen.getByRole('button', { name: /more/i }))
    expect(screen.getAllByRole('link', { name: 'Connect' })).toHaveLength(6)
    expect(screen.queryByRole('link', { name: 'Install' })).toBeNull()
    expect(screen.queryByText('Plugin')).toBeNull()
  })

  it('lists an available provider plugin after More with an Install action', () => {
    catalogEntries = [
      {
        id: 'scaleway',
        name: 'Scaleway',
        categories: ['cloud_provider'],
        installed: false,
      },
    ]
    renderWithQuery(<AddNodeWizard />)
    fireEvent.click(screen.getByRole('button', { name: /Add server/ }))
    expect(screen.queryByText('Scaleway')).toBeNull()
    fireEvent.click(screen.getByRole('button', { name: /more/i }))
    expect(screen.getByText('Scaleway')).toBeVisible()
    expect(screen.getByRole('link', { name: 'Install' })).toHaveAttribute(
      'href',
      '/settings/plugins',
    )
  })

  it('starts the region step for a connected provider plugin', () => {
    pluginList = [
      { name: 'scaleway', kind: 'cloud_provider', state: 'enabled' },
    ]
    providers.push({ provider: 'scaleway', has_token: true })
    renderWithQuery(<AddNodeWizard />)
    fireEvent.click(screen.getByRole('button', { name: /Add server/ }))
    const tile = screen.getByRole('radio', { name: /scaleway/ })
    fireEvent.click(tile)
    expect(tile).toHaveAttribute('aria-checked', 'true')
    fireEvent.click(screen.getByRole('button', { name: 'Continue' }))
    expect(screen.getByText('Choose a region')).toBeVisible()
    providers.pop()
  })
})
