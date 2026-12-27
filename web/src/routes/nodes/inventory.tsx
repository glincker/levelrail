import { createFileRoute } from '@tanstack/react-router'
import { NodeInventoryPage } from '../../components/nodes/NodeInventoryPage'

export const Route = createFileRoute('/nodes/inventory')({
  component: NodeInventoryPage,
})

// ref: 7cf7f9a162e7
