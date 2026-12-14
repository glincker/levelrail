import { createFileRoute } from '@tanstack/react-router'
import { CloudflareHubPage } from '../../components/cloudflareHub/CloudflareHubPage'

export const Route = createFileRoute('/settings/cloudflare')({
  component: CloudflareHubPage,
})

// ref: 6f6bbe487513
