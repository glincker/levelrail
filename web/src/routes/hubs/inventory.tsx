import { createFileRoute } from '@tanstack/react-router'
import { HubInventoryPage } from '../../components/hubInventory/HubInventoryPage'

export const Route = createFileRoute('/hubs/inventory')({
  component: HubInventoryPage,
})
