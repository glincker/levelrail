import { createFileRoute } from '@tanstack/react-router'
import { awsStatusQueryOptions } from '../../queries/awsHub'
import { AwsHubPage } from '../../components/awsHub/AwsHubPage'

export const Route = createFileRoute('/hubs/aws')({
  // Starts the status read beside the lazy chunk so they do not wait on each other.
  loader: ({ context: { queryClient } }) => {
    void queryClient.prefetchQuery(awsStatusQueryOptions())
  },
  component: AwsHubPage,
})

// ref: 76312f90d064
