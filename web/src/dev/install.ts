// DEV only entry, loaded from main.tsx behind import.meta.env.DEV so it never ships.
import { createElement } from 'react'
import { createRoot } from 'react-dom/client'
import { toast } from '@/components/ui/toast'
import { createScenarioFetch } from './interceptor'
import {
  installEventSourceGuard,
  installWebSocketGuard,
  installXhrGuard,
} from './guards'
import { DEV_USERNAME, buildScenario } from './fixtures/scenarios'
import { setStoredUsername } from '../lib/authStore'
import { resolveScenario } from './state'
import { previewScene } from './onboardingPreview'
import { DevToolbar } from './toolbar/DevToolbar'

export const DEV_MARKER = 'lr-dev-scenario-toolkit'
const NOTICE = 'DEMO, nothing changed'

function mountToolbar(scenario: ReturnType<typeof resolveScenario>): void {
  const host = document.createElement('div')
  host.setAttribute('data-lr-dev', DEV_MARKER)
  document.body.appendChild(host)
  const root = createRoot(host)
  const render = (locale: string) =>
    root.render(
      createElement(DevToolbar, {
        scenario,
        locale,
        onScenario: (next) => {
          const url = new URL(window.location.href)
          url.searchParams.set('scenario', next)
          window.location.assign(url.toString())
        },
        changeLocale: (code) => {
          void import('../i18n')
            .then(({ default: i18n }) => i18n.changeLanguage(code))
            .then(() => render(code))
        },
      }),
    )
  render(document.documentElement.lang || 'en')
}

export async function installDev(): Promise<void> {
  const scene = previewScene(window.location.search)
  if (scene !== null) {
    const { mountOnboardingPreview } = await import('./OnboardingPreviewApp')
    mountOnboardingPreview(scene)
    // Never resolves: main.tsx waits here, so the real app does not boot behind the preview.
    return new Promise(() => undefined)
  }
  const scenario = resolveScenario(window.location.search, window.localStorage)
  if (scenario) {
    const data = buildScenario(scenario)
    setStoredUsername(DEV_USERNAME)
    // The fleet story is told on the canvas servers view, so open it there.
    if (scenario === 'fleet')
      window.localStorage.setItem('levelrail.canvas.view', 'servers')
    const base = window.fetch.bind(window)
    const onMutation = () => {
      toast.add({ title: NOTICE, type: 'info' })
    }
    window.fetch = createScenarioFetch({
      scenario,
      data,
      base,
      onMutation,
      storage: window.sessionStorage,
      passthrough: import.meta.env.VITE_DEV_SCENARIO_PASSTHROUGH === '1',
    })
    installXhrGuard(onMutation)
    installWebSocketGuard()
    installEventSourceGuard()
  }
  // Waits for the body so the handle exists before the app's first paint settles.
  if (document.body) mountToolbar(scenario)
  else
    document.addEventListener(
      'DOMContentLoaded',
      () => mountToolbar(scenario),
      { once: true },
    )
}
