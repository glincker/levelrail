import { act, render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import {
  createMemoryHistory,
  createRootRoute,
  createRoute,
  createRouter,
  RouterProvider,
} from '@tanstack/react-router'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import type { ReactNode } from 'react'
import { describe, expect, it, vi } from 'vitest'
import kitEn from '../../locales/en/settingsKit.json'
import uiSharedEn from '../../locales/en/uiShared.json'
import commonEn from '../../locales/en/common.json'
import { BrandContext } from '../../lib/brandContext'
import type { Brand } from '../../types/brand'
import { useSettingPanel } from '../../hooks/useSettingPanel'
import { useAppSettingPaletteItems } from '../apps/useAppSettingPaletteItems'
import { CommandTabs } from './CommandTabs'
import { FixButton } from './FixButton'
import { InPageSearch } from './InPageSearch'
import { SettingIndexRow } from './SettingIndexRow'
import { SettingSheet } from './SettingSheet'

const i18n = i18next.createInstance()
void i18n.use(initReactI18next).init({
  lng: 'en',
  ns: ['settingsKit', 'common', 'uiShared'],
  defaultNS: 'common',
  resources: {
    en: { settingsKit: kitEn, common: commonEn, uiShared: uiSharedEn },
  },
  interpolation: { escapeValue: false },
})

const brand = {
  Name: 'Testplatform',
  BinaryName: 'testplatform',
  CLIShortName: 'tp',
} as Brand

function Providers({ children }: { children: ReactNode }) {
  return (
    <I18nextProvider i18n={i18n}>
      <BrandContext.Provider value={brand}>{children}</BrandContext.Provider>
    </I18nextProvider>
  )
}

function renderAt(url: string, Page: () => ReactNode) {
  const root = createRootRoute()
  const route = createRoute({
    getParentRoute: () => root,
    path: '/apps/$name/deploy-settings',
    validateSearch: (s: Record<string, unknown>): { panel?: string } =>
      typeof s.panel === 'string' ? { panel: s.panel } : {},
    component: Page,
  })
  const router = createRouter({
    routeTree: root.addChildren([route]),
    history: createMemoryHistory({ initialEntries: [url] }),
  })
  render(
    <Providers>
      <RouterProvider router={router as never} />
    </Providers>,
  )
  return router
}

function PanelPage() {
  const { panel, open, close } = useSettingPanel()
  return (
    <>
      <SettingIndexRow
        id="port"
        title="Port"
        description="Where traffic goes"
        value={{ label: '3000', tone: 'neutral' }}
        onOpen={() => {
          open('port')
        }}
      />
      <SettingSheet
        open={panel === 'port'}
        onClose={close}
        settingId="port"
        app="web"
        title="Port"
        help="The listen port"
        values={{ port: 3000 }}
      >
        <p>port form</p>
      </SettingSheet>
    </>
  )
}

describe('settings kit', () => {
  it('opens a deep link, closes on Escape and returns focus to the row', async () => {
    const user = userEvent.setup()
    const router = renderAt('/apps/web/deploy-settings?panel=port', PanelPage)
    expect(await screen.findByRole('dialog', { name: 'Port' })).toBeVisible()
    expect(screen.getByText('port form')).toBeVisible()
    await user.keyboard('{Escape}')
    await waitFor(() => {
      expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
    })
    expect(router.state.location.search).toEqual({})
    await waitFor(() => {
      expect(screen.getByRole('button', { name: /Port/ })).toHaveFocus()
    })
  })

  it('opens from the row and closes with Back', async () => {
    const user = userEvent.setup()
    const router = renderAt('/apps/web/deploy-settings', PanelPage)
    await user.click(await screen.findByRole('button', { name: /Port/ }))
    expect(await screen.findByRole('dialog')).toBeVisible()
    act(() => {
      router.history.back()
    })
    await waitFor(() => {
      expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
    })
  })

  it('prefills the CLI and agent tabs', async () => {
    const user = userEvent.setup()
    render(
      <Providers>
        <CommandTabs
          settingId="port"
          app="web"
          title="Port"
          values={{ port: 3000 }}
        >
          form
        </CommandTabs>
      </Providers>,
    )
    await user.click(screen.getByRole('tab', { name: 'CLI' }))
    expect(screen.getByRole('tabpanel')).toHaveTextContent(
      'tp apps exposure web --port 3000',
    )
    await user.click(screen.getByRole('tab', { name: 'Agent' }))
    expect(screen.getByRole('tabpanel')).toHaveTextContent(
      'In Testplatform, for app web',
    )
  })

  it('says when there is no CLI command', async () => {
    const user = userEvent.setup()
    render(
      <Providers>
        <CommandTabs settingId="badge" app="web" title="Status badge">
          form
        </CommandTabs>
      </Providers>,
    )
    await user.click(screen.getByRole('tab', { name: 'CLI' }))
    expect(screen.getByRole('tabpanel')).toHaveTextContent(
      'No CLI command yet.',
    )
  })

  it('shows Checking the fix until the source clears the issue', async () => {
    const user = userEvent.setup()
    const onFix = vi.fn().mockResolvedValue(undefined)
    const ui = (active: boolean) => (
      <Providers>
        <FixButton
          label="Turn on"
          effect="auto rollback on"
          active={active}
          onFix={onFix}
        />
      </Providers>
    )
    const view = render(ui(true))
    await user.click(screen.getByRole('button', { name: 'Turn on' }))
    expect(await screen.findByText('Checking the fix')).toBeInTheDocument()
    expect(screen.queryByRole('button')).not.toBeInTheDocument()
    view.rerender(ui(false))
    expect(screen.queryByText('Checking the fix')).not.toBeInTheDocument()
    view.rerender(ui(true))
    expect(screen.getByRole('button', { name: 'Turn on' })).toBeEnabled()
  })

  it('offers the button again when the work settles or the wait ends', async () => {
    const user = userEvent.setup()
    const ui = (settled: boolean, timeoutMs?: number) => (
      <Providers>
        <FixButton
          label="Restart"
          effect="restart"
          active
          settled={settled}
          timeoutMs={timeoutMs}
          onFix={() => Promise.resolve()}
        />
      </Providers>
    )
    const view = render(ui(false))
    await user.click(screen.getByRole('button', { name: 'Restart' }))
    expect(await screen.findByText('Checking the fix')).toBeInTheDocument()
    view.rerender(ui(true))
    expect(screen.getByRole('button', { name: 'Restart' })).toBeEnabled()
    view.rerender(ui(false, 20))
    await user.click(screen.getByRole('button', { name: 'Restart' }))
    expect(await screen.findByRole('button', { name: 'Restart' })).toBeEnabled()
  })

  it('focuses search on slash and opens the first hit on Enter', async () => {
    const user = userEvent.setup()
    const onOpen = vi.fn()
    render(
      <Providers>
        <InPageSearch
          label="Search deploy settings"
          items={[
            { id: 'port', title: 'Port', description: 'a', keywords: '' },
          ]}
          onOpen={onOpen}
        />
      </Providers>,
    )
    await user.keyboard('/')
    expect(screen.getByRole('searchbox')).toHaveFocus()
    await user.keyboard('por{Enter}')
    expect(onOpen).toHaveBeenCalledWith('port')
  })

  it('navigates to a setting panel from its palette item', async () => {
    const user = userEvent.setup()
    function PalettePage() {
      const items = useAppSettingPaletteItems()
      const canary = items.find((i) => i.key === 'app-setting-web-canary')
      return (
        <button type="button" onClick={canary?.run}>
          {canary?.label}
        </button>
      )
    }
    const router = renderAt('/apps/web/deploy-settings', PalettePage)
    await user.click(
      await screen.findByRole('button', { name: 'Canary: open setting' }),
    )
    await waitFor(() => {
      expect(router.state.location.search).toEqual({ panel: 'canary' })
    })
  })
})
