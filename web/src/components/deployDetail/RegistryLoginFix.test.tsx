import { fireEvent, render, screen } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import connectSetupEn from '../../locales/en/connectSetup.json'
import { ApiError } from '../../lib/apiError'
import { RegistryLoginFix } from './RegistryLoginFix'

let gitBuilt = false
let app = { name: 'web', image: 'ghcr.io/acme/web:1' }
const updateApp = vi.fn()
const deploy = vi.fn()

vi.mock('../../queries/apps', () => ({
  appDetailQueryOptions: (name: string) => ({
    queryKey: ['app', name],
    queryFn: () => Promise.resolve(app),
  }),
  useUpdateApp: () => ({ mutateAsync: updateApp }),
}))
vi.mock('../../queries/gitSources', () => ({
  gitSourceQueryOptions: (name: string) => ({
    queryKey: ['git', name],
    queryFn: () =>
      gitBuilt
        ? Promise.resolve({})
        : Promise.reject(new ApiError(404, 'none')),
    retry: false,
  }),
}))
vi.mock('../../queries/registryCredentials', () => ({
  useRegistryCredentialsOptional: () => ({
    data: [{ name: 'gh', registry_host: 'ghcr.io' }],
  }),
}))
vi.mock('../../queries/deploys', () => ({
  useTriggerDeploy: () => ({ mutateAsync: deploy }),
  isPendingApproval: () => false,
}))

const testI18n = i18next.createInstance()
void testI18n.use(initReactI18next).init({
  lng: 'en',
  ns: ['connectSetup'],
  defaultNS: 'connectSetup',
  resources: { en: { connectSetup: connectSetupEn } },
  interpolation: { escapeValue: false },
})

function renderFix(code = 'registry_auth_failed') {
  return render(
    <QueryClientProvider client={new QueryClient()}>
      <I18nextProvider i18n={testI18n}>
        <RegistryLoginFix
          appName="web"
          image="ghcr.io/acme/web:1"
          code={code}
          rerunOf="d1"
          fallback={<span>fallback</span>}
        />
      </I18nextProvider>
    </QueryClientProvider>,
  )
}

describe('RegistryLoginFix', () => {
  beforeEach(() => {
    gitBuilt = false
    app = { name: 'web', image: 'ghcr.io/acme/web:1' }
    updateApp.mockReset().mockResolvedValue({})
    deploy.mockReset().mockResolvedValue({})
  })

  it('attaches the saved login and redeploys', async () => {
    renderFix()
    fireEvent.click(
      await screen.findByRole('button', { name: /Use gh and redeploy/ }),
    )
    await screen.findByText('Login gh attached and a redeploy started.')
    expect(updateApp).toHaveBeenCalledWith({
      name: 'web',
      registry_credential: 'gh',
    })
    expect(deploy).toHaveBeenCalledWith({ image: app.image, rerunOf: 'd1' })
  })

  it('writes nothing when the app changed after it was shown', async () => {
    renderFix()
    const use = await screen.findByRole('button', { name: /Use gh/ })
    app = { name: 'web', image: 'ghcr.io/acme/web:2' }
    fireEvent.click(use)
    await screen.findByText(/nothing was attached/)
    expect(updateApp).not.toHaveBeenCalled()
    expect(deploy).not.toHaveBeenCalled()
  })

  it('says the login is attached when only the redeploy fails', async () => {
    deploy.mockRejectedValue(new Error('frozen'))
    renderFix()
    fireEvent.click(await screen.findByRole('button', { name: /Use gh/ }))
    await screen.findByText(
      'Login gh is attached, but the redeploy failed: frozen',
    )
  })

  it('offers no login for a git built app or another failure', async () => {
    gitBuilt = true
    renderFix()
    await new Promise((resolve) => setTimeout(resolve, 20))
    expect(screen.getByText('fallback')).toBeTruthy()
    expect(screen.queryByRole('button')).toBeNull()
  })

  it('ignores a package registry refusal', () => {
    renderFix('npm-registry-auth')
    expect(screen.getByText('fallback')).toBeTruthy()
  })
})
