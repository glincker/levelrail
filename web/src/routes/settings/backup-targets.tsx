import { createFileRoute, redirect } from '@tanstack/react-router'

// Old links keep working: destinations are managed on the Backups page.
export const Route = createFileRoute('/settings/backup-targets')({
  beforeLoad: () => {
    // eslint-disable-next-line @typescript-eslint/only-throw-error
    throw redirect({
      to: '/backups',
      search: { tab: 'destinations' },
      replace: true,
    })
  },
})
