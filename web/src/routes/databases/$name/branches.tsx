import { createFileRoute } from '@tanstack/react-router'
import { BranchesPage } from '../../../components/databases/home/BranchesPage'
import { MaskingRulesCard } from '../../../components/databases/home/MaskingRulesCard'

export const Route = createFileRoute('/databases/$name/branches')({
  component: BranchesSection,
})

function BranchesSection() {
  const { name } = Route.useParams()
  return (
    <div className="space-y-6">
      <BranchesPage name={name} />
      <MaskingRulesCard name={name} />
    </div>
  )
}
