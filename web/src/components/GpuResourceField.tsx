import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { fetchGpuNodes } from '../queries/models'
import type { GpuMode } from '../lib/gpuRequest'
import { Field, FieldError, FieldLabel } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'

export function GpuResourceField({
  nodeId,
  mode,
  count,
  error,
  hasDevices,
  onMode,
  onCount,
}: {
  nodeId?: string
  mode: GpuMode
  count: string
  error?: string
  hasDevices: boolean
  onMode: (mode: GpuMode) => void
  onCount: (count: string) => void
}) {
  const { t } = useTranslation('appPages')
  const nodes = useQuery({
    queryKey: ['gpu-nodes'],
    queryFn: ({ signal }) => fetchGpuNodes(signal),
    staleTime: 30_000,
  })
  const node = nodes.data?.find((n) =>
    nodeId ? n.node_id === nodeId : n.is_local,
  )
  const modes: GpuMode[] = hasDevices
    ? ['off', 'all', 'count', 'devices']
    : ['off', 'all', 'count']

  return (
    <div className="rounded-md border border-border p-3">
      <Field>
        <FieldLabel htmlFor="gpu-mode">{t('resources.gpu.label')}</FieldLabel>
        <Select
          value={mode}
          onValueChange={(v) => {
            if (v) onMode(v)
          }}
        >
          <SelectTrigger id="gpu-mode" className="w-full">
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            {modes.map((m) => (
              <SelectItem key={m} value={m}>
                {t(`resources.gpu.mode.${m}`)}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
      </Field>
      {mode === 'count' ? (
        <Field className="mt-3">
          <FieldLabel htmlFor="gpu-count">
            {t('resources.gpu.count')}
          </FieldLabel>
          <Input
            id="gpu-count"
            inputMode="numeric"
            value={count}
            onChange={(e) => {
              onCount(e.target.value)
            }}
          />
          <FieldError errors={[error ? { message: t(error) } : undefined]} />
        </Field>
      ) : null}
      {node ? (
        <p className="mt-2 text-xs text-muted-foreground">
          {node.present
            ? t('resources.gpu.free', {
                free: node.free_gpus,
                total: node.gpu_count,
              })
            : t('resources.gpu.none')}
        </p>
      ) : null}
    </div>
  )
}

// ref: 3481769eff85
