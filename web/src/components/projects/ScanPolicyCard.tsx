import { useTranslation } from 'react-i18next'
import { ShieldCheckGlassIcon } from '@thesvg/ui-react'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import {
  SegmentedControl,
  type SegmentedOption,
} from '@/components/ui/segmented-control'
import { LoadError } from '@/components/LoadError'
import { ApiError } from '../../lib/apiError'
import {
  useProjectScanPolicy,
  useSaveProjectScanPolicy,
} from '../../queries/projectScanPolicy'
import type { ProjectScanPolicyWord } from '../../types/buildAttestation'

type PolicyT = (key: string, options?: Record<string, unknown>) => string

// The namespace stays out of the typed resources, which already sit at the compiler depth limit.
function usePolicyT(): PolicyT {
  const { t } = useTranslation('supplyProvenance' as never)
  // eslint-disable-next-line @typescript-eslint/no-unnecessary-type-assertion
  return t as unknown as PolicyT
}

// Scan policy a project hands to every app that sets none of its own.
export function ScanPolicyCard({ projectId }: Readonly<{ projectId: string }>) {
  const t = usePolicyT()
  const query = useProjectScanPolicy(projectId)
  const save = useSaveProjectScanPolicy(projectId)
  const options: SegmentedOption<ProjectScanPolicyWord>[] = [
    { value: '', label: t('project.inherit') },
    { value: 'off', label: t('project.off') },
    { value: 'warn', label: t('project.warn') },
    { value: 'enforce', label: t('project.enforce') },
  ]
  // A control plane without supply chain visibility answers 501; the card stays out of the way.
  if (query.isError) {
    if (query.error instanceof ApiError && query.error.status === 501) {
      return null
    }
    return (
      <LoadError
        title={t('project.title')}
        error={query.error}
        onRetry={() => void query.refetch()}
      />
    )
  }

  return (
    <Card>
      <CardHeader>
        <CardTitle className="flex items-center gap-2">
          <ShieldCheckGlassIcon className="size-4" aria-hidden="true" />
          {t('project.title')}
        </CardTitle>
        <p className="text-xs text-muted-foreground">
          {t('project.description')}
        </p>
      </CardHeader>
      <CardContent className="space-y-2">
        {query.data ? (
          <SegmentedControl
            aria-label={t('project.title')}
            value={query.data.policy}
            onValueChange={(policy) => save.mutate(policy)}
            options={options}
            disabled={save.isPending}
            className="w-96 max-w-full"
          />
        ) : null}
        {save.error ? (
          <p role="alert" className="text-xs text-tone-danger">
            {save.error.message}
          </p>
        ) : null}
      </CardContent>
    </Card>
  )
}

// ref: 6b3b9d8a2790
