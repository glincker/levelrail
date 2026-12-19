import { lazy, Suspense } from 'react'
import { createFileRoute, notFound } from '@tanstack/react-router'

// The gallery lives under src/dev and loads only in DEV; production renders nothing.
const Gallery = import.meta.env.DEV
  ? lazy(() =>
      import('../../dev/design/DesignGallery').then((m) => ({
        default: m.DesignGallery,
      })),
    )
  : null

function DevDesign() {
  if (!Gallery) return null
  return (
    <Suspense fallback={null}>
      <Gallery />
    </Suspense>
  )
}

export const Route = createFileRoute('/dev/design')({
  beforeLoad: () => {
    // eslint-disable-next-line @typescript-eslint/only-throw-error -- the router's documented not-found signal
    if (!import.meta.env.DEV) throw notFound()
  },
  component: DevDesign,
})
