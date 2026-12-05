import { PageSpinner } from '@/components/ui/page-spinner'

/** Route pending and in-page loading share the app-wide pending shape. */
export function DashboardPending() {
  return <PageSpinner />
}
