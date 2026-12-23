import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it, vi } from 'vitest'
import type { AppDetail } from '../../types/appDetail'
import { HeroActions } from './HeroActions'
import commonEn from '../../locales/en/common.json'

// Resolve overviewHero keys to their English copy without a provider.
vi.mock('react-i18next', () => ({
  useTranslation: () => ({
    t: (key: string) =>
      (commonEn.overviewHero as Record<string, string>)[
        key.replace('overviewHero.', '')
      ] ?? key,
  }),
}))

const redeploy = vi.fn()
const openApp = vi.hoisted(() => vi.fn())
const reachState = vi.hoisted(() => ({
  value: { state: 'reachable', reason: 'ok' },
}))
vi.mock('./useUrlReachability', () => ({
  useUrlReachability: () => ({ reach: reachState.value, shareUrl: null }),
}))
vi.mock('./useOverviewActions', () => ({
  useOverviewActions: () => ({
    redeploy,
    redeploying: false,
    restart: vi.fn(),
    restarting: false,
    restartLabel: 'Restart',
    stopping: false,
    slowRestart: false,
    toggleRunning: vi.fn(),
    togglingRunning: false,
    openApp,
    copyUrl: vi.fn(),
    copied: false,
    goToDeploys: vi.fn(),
  }),
}))
const staticSite = vi.hoisted(() => ({ value: false }))
vi.mock('../../queries/staticSites', () => ({
  useIsStaticSite: () => staticSite.value,
}))
vi.mock('../usePublishLockMenuItem', () => ({
  usePublishLockMenuItem: () => null,
}))
vi.mock('../PromoteAppDialog', () => ({ PromoteAppDialog: () => null }))
vi.mock('../CloneAppDialog', () => ({ CloneAppDialog: () => null }))
vi.mock('../DeleteAppDialog', () => ({ DeleteAppDialog: () => null }))
vi.mock('../SaveAsTemplateDialog', () => ({ SaveAsTemplateDialog: () => null }))

const app = { name: 'web', suspended: false } as AppDetail

describe('HeroActions', () => {
  it('has Open app as a link to the live URL', () => {
    render(
      <HeroActions app={app} url="https://a.example.com" onDeploy={vi.fn()} />,
    )
    const link = screen.getByRole('link', { name: /open app/i })
    expect(link).toHaveAttribute('href', 'https://a.example.com')
  })

  it('routes Open app through the shared gate when the app is down', async () => {
    reachState.value = { state: 'down', reason: 'stopped' }
    try {
      render(
        <HeroActions
          app={app}
          url="https://a.example.com"
          onDeploy={vi.fn()}
        />,
      )
      expect(screen.queryByRole('link', { name: /open app/i })).toBeNull()
      await userEvent.click(screen.getByRole('button', { name: /open app/i }))
      expect(openApp).toHaveBeenCalled()
    } finally {
      reachState.value = { state: 'reachable', reason: 'ok' }
    }
  })

  it('hides Open app without a URL', () => {
    render(<HeroActions app={app} url={null} onDeploy={vi.fn()} />)
    expect(screen.queryByRole('link', { name: /open app/i })).toBeNull()
  })

  it('opens the deploy sheet on the existing image tab from the main button', async () => {
    const onDeploy = vi.fn()
    render(<HeroActions app={app} url={null} onDeploy={onDeploy} />)
    await userEvent.click(screen.getByRole('button', { name: 'Deploy' }))
    expect(onDeploy).toHaveBeenCalledWith('existing-image')
  })

  it('offers redeploy, build from source and rollback in the split menu', async () => {
    const onDeploy = vi.fn()
    render(<HeroActions app={app} url={null} onDeploy={onDeploy} />)
    await userEvent.click(
      screen.getByRole('button', { name: 'More deploy options' }),
    )
    await userEvent.click(await screen.findByText('Build from source...'))
    expect(onDeploy).toHaveBeenCalledWith('build-from-source')

    await userEvent.click(
      screen.getByRole('button', { name: 'More deploy options' }),
    )
    await userEvent.click(await screen.findByText('Redeploy current'))
    expect(redeploy).toHaveBeenCalled()
  })

  it('leads with Restart for a live app and Retry deploy after a failure', () => {
    const { rerender } = render(
      <HeroActions app={app} url={null} onDeploy={vi.fn()} primary="restart" />,
    )
    expect(screen.getByRole('button', { name: 'Restart' })).toBeInTheDocument()
    rerender(
      <HeroActions app={app} url={null} onDeploy={vi.fn()} primary="retry" />,
    )
    expect(
      screen.getByRole('button', { name: 'Retry deploy' }),
    ).toBeInTheDocument()
  })

  it('keeps Delete inside the overflow menu, not as a top-level button', async () => {
    render(<HeroActions app={app} url={null} onDeploy={vi.fn()} />)
    expect(screen.queryByRole('button', { name: /delete/i })).toBeNull()
    await userEvent.click(screen.getByRole('button', { name: 'More actions' }))
    expect(await screen.findByText('Delete...')).toBeInTheDocument()
    expect(screen.getByText('Restart')).toBeInTheDocument()
    expect(screen.getByText('Stop')).toBeInTheDocument()
  })

  it('drops the container deploy options and the key hint for a static site', async () => {
    staticSite.value = true
    try {
      render(<HeroActions app={app} url="https://a.test" onDeploy={vi.fn()} />)
      expect(document.querySelector('kbd')).toBeNull()
      await userEvent.click(
        screen.getByRole('button', { name: 'More deploy options' }),
      )
      expect(await screen.findByText('Redeploy current')).toBeInTheDocument()
      expect(screen.queryByText('Build from source...')).toBeNull()
      expect(screen.queryByText('Deploy image...')).toBeNull()
    } finally {
      staticSite.value = false
    }
  })
})
