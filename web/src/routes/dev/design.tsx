import { lazy, Suspense } from 'react'
import { createFileRoute } from '@tanstack/react-router'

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
  component: DevDesign,
})
