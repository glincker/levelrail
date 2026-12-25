// DEV only: the scenes and the toolbar of the onboarding preview.
import { Suspense, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { BrandProvider } from '../components/BrandProvider'
import { ThemeProvider, useTheme } from '../components/ThemeProvider'
import { LoginScreen } from '../components/LoginScreen'
import { OnboardingEntry } from '../components/onboarding/OnboardingEntry'
import { Button } from '../components/ui/button'
import { Toaster } from '../components/ui/toast'
import { clearRun, writeRun } from '../lib/onboardingRun'
import { PREVIEW_SCENES } from './onboardingPreview'
import { createPreviewFetch } from './onboardingPreviewFetch'

const sceneAt = (i: number) => PREVIEW_SCENES[i] ?? PREVIEW_SCENES[0]!

function Scene({ index }: { index: number }) {
  const [closed, setClosed] = useState(false)
  if (closed)
    return (
      <p className="flex h-dvh items-center justify-center text-base text-muted-foreground">
        Setup closed. The dashboard would open here.
      </p>
    )
  const scene = sceneAt(index)
  if (scene.returning) return <LoginScreen />
  return scene.step === 'account' ? (
    <LoginScreen setup="preview-token" />
  ) : (
    <OnboardingEntry onLeave={() => setClosed(true)} />
  )
}

function Bar({ index, go }: { index: number; go: (i: number) => void }) {
  const { t } = useTranslation('common')
  const { theme, setTheme } = useTheme()
  const dark = theme !== 'light'
  return (
    <div
      role="toolbar"
      aria-label={t('resourceNotes.preview')}
      className="fixed inset-x-0 bottom-0.5 z-50 mx-auto flex w-fit items-center gap-1 rounded-full bg-popover p-0.5 text-sm text-popover-foreground shadow-(--glinr-elev-3)"
    >
      <Button
        size="sm"
        variant="outline"
        disabled={index === 0}
        onClick={() => go(index - 1)}
      >
        Prev
      </Button>
      <span className="min-w-32 text-center sm:min-w-40 tabular-nums">
        {index + 1} / {PREVIEW_SCENES.length} {sceneAt(index).label}
      </span>
      <Button
        size="sm"
        variant="outline"
        disabled={index === PREVIEW_SCENES.length - 1}
        onClick={() => go(index + 1)}
      >
        Next
      </Button>
      <Button
        size="sm"
        variant="outline"
        onClick={() => setTheme(dark ? 'light' : 'dark')}
      >
        {dark ? 'Light' : 'Dark'}
      </Button>
    </div>
  )
}

// Everything a scene depends on is rebuilt with it, so no step inherits another's data.
function prepare(index: number, baseFetch: typeof fetch): QueryClient {
  const scene = sceneAt(index)
  window.fetch = createPreviewFetch(scene, baseFetch)
  clearRun()
  writeRun(scene.run)
  return new QueryClient({ defaultOptions: { queries: { retry: false } } })
}

export function OnboardingPreview({
  first,
  baseFetch,
}: {
  first: number
  baseFetch: typeof fetch
}) {
  const [{ index, client }, setScene] = useState(() => ({
    index: first,
    client: prepare(first, baseFetch),
  }))
  const go = (next: number) => {
    const url = new URL(window.location.href)
    url.searchParams.set('step', String(next + 1))
    window.history.replaceState(null, '', url)
    setScene({ index: next, client: prepare(next, baseFetch) })
  }
  return (
    <QueryClientProvider client={client} key={index}>
      <ThemeProvider>
        <Suspense fallback={null}>
          <BrandProvider>
            <Scene index={index} />
            <Bar index={index} go={go} />
            <Toaster />
          </BrandProvider>
        </Suspense>
      </ThemeProvider>
    </QueryClientProvider>
  )
}

// ref: 77d273d9e37f
