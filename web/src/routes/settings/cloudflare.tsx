import { createFileRoute, redirect } from '@tanstack/react-router'

// The Cloudflare hub moved to /hubs/cloudflare; old links keep working.
export const Route = createFileRoute('/settings/cloudflare')({
  validateSearch: (search: Record<string, unknown>): { tab?: string } =>
    typeof search.tab === 'string' && search.tab ? { tab: search.tab } : {},
  beforeLoad: ({ search }) => {
    redirect({
      to: '/hubs/cloudflare',
      search: search.tab ? { tab: search.tab } : {},
      replace: true,
      throw: true,
    })
  },
})

// ref: 6f6bbe487513
