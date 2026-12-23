import { createFileRoute, Outlet, redirect } from '@tanstack/react-router'
import {
  projectDetailQueryOptions,
  projectListQueryOptions,
} from '../../queries/projects'
import { projectTopologyQueryOptions } from '../../queries/projectTopology'
import { environmentListQueryOptions } from '../../queries/environments'
import { projectEnvQueryOptions } from '../../queries/projectEnv'
import { projectPathWithId, resolveProjectRef } from '../../lib/projectRef'

// Thin pass-through layout, required only so $id/environments/$envId.tsx
// (a full standalone page, not a section sharing this one's chrome) has
// a registered parent route to attach to in TanStack Router's directory
// convention. The actual project detail page lives at $id/index.tsx.
// beforeLoad also canonicalises a project name in the URL to its id.
export const Route = createFileRoute('/projects/$id')({
  beforeLoad: async ({
    context: { queryClient },
    params: { id },
    location,
  }) => {
    // The API takes a name or an id, so these start beside the list instead of after it.
    void queryClient.prefetchQuery(projectDetailQueryOptions(id))
    void queryClient.prefetchQuery(projectTopologyQueryOptions(id))
    void queryClient.prefetchQuery(environmentListQueryOptions(id))
    void queryClient.prefetchQuery(projectEnvQueryOptions(id))
    const projects = await queryClient
      .ensureQueryData(projectListQueryOptions())
      .catch(() => null)
    const resolved = projects ? resolveProjectRef(projects, id) : null
    if (resolved) {
      redirect({
        href: `${projectPathWithId(location.pathname, id, resolved)}${location.searchStr}${location.hash ? `#${location.hash}` : ''}`,
        replace: true,
        throw: true,
      })
    }
  },
  component: Outlet,
})
