import {
  CircleCheckGlassIcon,
  CpuGlassIcon,
  TriangleAlertGlassIcon,
} from '@thesvg/ui-react'
import { useTranslation } from 'react-i18next'
import { Badge } from '@/components/ui/badge'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import {
  Progress,
  ProgressLabel,
  ProgressValue,
} from '@/components/ui/progress'
import { formatMiB, vramPercent } from '../lib/models'
import type { NodeGpuResource } from '../types/nodeDetail'

// GPU summary on the node detail page: reserved vs total GPUs (what
// placement counts), VRAM used vs total (what nvidia-smi reports) and
// which apps and models hold the reservations. Renders nothing for a node
// without a GPU.
export function NodeGpuCard({ gpu }: { gpu?: NodeGpuResource }) {
  const { t } = useTranslation('nodeFailures')
  if (!gpu?.present) return null
  const runtimeMissing = !gpu.runtime_installed
  return (
    <Card>
      <CardHeader className="flex-row flex-wrap items-center justify-between gap-2">
        <CardTitle className="flex items-center gap-2">
          <CpuGlassIcon className="size-5" aria-hidden="true" />
          GPU
        </CardTitle>
        {runtimeMissing ? (
          <Badge variant="warning">
            <TriangleAlertGlassIcon
              className="size-6 text-tone-warning"
              aria-hidden="true"
            />
            {t('gpu.runtimeMissing')}
          </Badge>
        ) : (
          <Badge variant="success">
            <CircleCheckGlassIcon
              className="size-4.5 text-tone-success"
              aria-hidden="true"
            />
            {t('gpu.ready')}
          </Badge>
        )}
      </CardHeader>
      <CardContent className="space-y-3">
        {runtimeMissing ? (
          <p className="text-sm text-muted-foreground">
            {t('gpu.runtimeHint')}
          </p>
        ) : null}
        <Progress value={vramPercent(gpu.reserved_gpus, gpu.gpu_count)}>
          <ProgressLabel className="text-xs text-muted-foreground">
            {t('gpu.reserved', {
              reserved: gpu.reserved_gpus,
              total: gpu.gpu_count,
              free: gpu.free_gpus,
            })}
          </ProgressLabel>
          <ProgressValue className="ml-auto text-xs text-muted-foreground" />
        </Progress>
        <Progress value={vramPercent(gpu.used_vram_mib, gpu.total_vram_mib)}>
          <ProgressLabel className="text-xs text-muted-foreground">
            {t('gpu.vram', {
              used: formatMiB(gpu.used_vram_mib),
              total: formatMiB(gpu.total_vram_mib),
            })}
          </ProgressLabel>
          <ProgressValue className="ml-auto text-xs text-muted-foreground" />
        </Progress>
        {gpu.reservations.length > 0 ? (
          <p className="text-xs text-muted-foreground">
            {t('gpu.reservedBy')}{' '}
            <span className="font-mono text-foreground">
              {gpu.reservations.join(', ')}
            </span>
          </p>
        ) : null}
        {gpu.driver_version ? (
          <p className="text-xs text-muted-foreground">
            {t('gpu.driver', { version: gpu.driver_version })}
          </p>
        ) : null}
      </CardContent>
    </Card>
  )
}
