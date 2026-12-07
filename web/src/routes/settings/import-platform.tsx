import { createFileRoute, redirect } from '@tanstack/react-router'

// Old address kept for bookmarks and docs; the tools live on /migrate.
export const Route = createFileRoute('/settings/import-platform')({
  beforeLoad: () => {
    // eslint-disable-next-line @typescript-eslint/only-throw-error
    throw redirect({ to: '/migrate', replace: true })
  },
})
