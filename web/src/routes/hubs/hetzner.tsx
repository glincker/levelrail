import { createFileRoute } from '@tanstack/react-router'
import { hetznerStatusQueryOptions } from '../../queries/hetznerHub'
import { HetznerHubPage } from '../../components/hetznerHub/HetznerHubPage'

export const Route = createFileRoute('/hubs/hetzner')({
  // Starts the status read beside the lazy chunk so they do not wait on each other.
  loader: ({ context: { queryClient } }) => {
    void queryClient.prefetchQuery(hetznerStatusQueryOptions())
  },
  component: HetznerHubPage,
})

// ref: 50b2656414ff
