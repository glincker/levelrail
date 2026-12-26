import { createFileRoute } from '@tanstack/react-router'
import { AssetRecordsPage } from '../../components/assetRecords/AssetRecordsPage'

export const Route = createFileRoute('/nodes/assets')({
  component: AssetRecordsPage,
})

// ref: d4251831a4cf
