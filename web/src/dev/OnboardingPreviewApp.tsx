// DEV only: renders one onboarding screen with local data, outside the app's router, session and storage.
import { StrictMode } from 'react'
import { createRoot } from 'react-dom/client'
import {
  RouterProvider,
  createMemoryHistory,
  createRootRoute,
  createRouter,
  type AnyRouter,
} from '@tanstack/react-router'
import '../i18n'
import { setStoredUsername } from '../lib/authStore'
import {
  installEventSourceGuard,
  installWebSocketGuard,
  installXhrGuard,
} from './guards'
import { OnboardingPreview } from './OnboardingPreviewScene'
import { memoryStorage } from './onboardingPreview'
import { PREVIEW_USERNAME } from './onboardingPreviewFetch'

const THEME_KEY = 'levelrail-theme'

export function mountOnboardingPreview(first: number): void {
  const theme = window.localStorage.getItem(THEME_KEY)
  for (const [name, seed] of [
    ['localStorage', theme ? { [THEME_KEY]: theme } : {}],
    ['sessionStorage', {}],
  ] as const) {
    Object.defineProperty(window, name, {
      value: memoryStorage(seed),
      configurable: true,
    })
  }
  setStoredUsername(PREVIEW_USERNAME)
  const baseFetch = window.fetch.bind(window)
  installXhrGuard(() => undefined)
  installWebSocketGuard()
  installEventSourceGuard()

  const router: AnyRouter = createRouter({
    routeTree: createRootRoute({
      component: () => (
        <OnboardingPreview first={first} baseFetch={baseFetch} />
      ),
      notFoundComponent: () => null,
    }),
    history: createMemoryHistory({ initialEntries: ['/'] }),
  })
  const host = document.getElementById('root')
  if (!host) throw new Error('root element not found')
  createRoot(host).render(
    <StrictMode>
      <RouterProvider router={router} />
    </StrictMode>,
  )
}

// ref: 858b9aedaf1f
