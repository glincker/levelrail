import { lazy, Suspense } from 'react'
import { createFileRoute } from '@tanstack/react-router'
import { ListSkeleton } from '@/components/ui/list-skeleton'

const TemplateSourcesPage = lazy(
  () => import('../../components/templates/sources/TemplateSourcesPage'),
)

export const Route = createFileRoute('/templates/sources')({
  component: () => (
    <Suspense fallback={<ListSkeleton />}>
      <TemplateSourcesPage />
    </Suspense>
  ),
})

// ref: 9c0c97dafe8a
