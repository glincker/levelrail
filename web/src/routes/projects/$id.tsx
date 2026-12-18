import { createFileRoute, Outlet, redirect } from '@tanstack/react-router'
import { projectListQueryOptions } from '../../queries/projects'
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
