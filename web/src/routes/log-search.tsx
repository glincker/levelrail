import { createFileRoute } from '@tanstack/react-router'
import { LogSearchAllPage } from '../components/logsearch/LogSearchAllPage'

export const Route = createFileRoute('/log-search')({
  component: LogSearchAllPage,
})

// ref: 9a0da6849446
