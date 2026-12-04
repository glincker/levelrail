import { createFileRoute } from '@tanstack/react-router'
import { PipelineTestHistory } from '../../../../components/PipelineTestHistory'
import { parsePipelineTestsSearch } from '../../../../lib/pipelineTestsSearch'

export const Route = createFileRoute('/apps/$name/pipelines/$pipeline_/tests')({
  validateSearch: parsePipelineTestsSearch,
  component: PipelineTestsPage,
})

function PipelineTestsPage() {
  const { name, pipeline } = Route.useParams()
  const search = Route.useSearch()
  const navigate = Route.useNavigate()
  return (
    <PipelineTestHistory
      appName={name}
      pipelineName={pipeline}
      search={search}
      onSearch={(next) => void navigate({ search: next, replace: true })}
    />
  )
}

// ref: 811c9b167ca0
