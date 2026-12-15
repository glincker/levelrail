import { createFileRoute } from '@tanstack/react-router'
import { doStatusQueryOptions } from '../../queries/digitaloceanHub'
import { DigitalOceanHubPage } from '../../components/digitaloceanHub/DigitalOceanHubPage'

export const Route = createFileRoute('/hubs/digitalocean')({
  // Starts the status read beside the lazy chunk so they do not wait on each other.
  loader: ({ context: { queryClient } }) => {
    void queryClient.prefetchQuery(doStatusQueryOptions())
  },
  component: DigitalOceanHubPage,
})

// ref: d672d05ff895
