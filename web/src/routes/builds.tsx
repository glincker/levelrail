import { createFileRoute } from '@tanstack/react-router'
import { BuildsPage } from '../components/builds/BuildsPage'
import { parseBuildStatusFilter } from '../components/builds/buildFormat'

export const Route = createFileRoute('/builds')({
  validateSearch: (
    search: Record<string, unknown>,
  ): { status?: string; q?: string } => {
    const status = parseBuildStatusFilter(search.status)
    const q = typeof search.q === 'string' && search.q ? search.q : undefined
    return { ...(status ? { status } : {}), ...(q ? { q } : {}) }
  },
  component: BuildsPage,
})
