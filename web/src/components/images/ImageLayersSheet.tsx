import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { ModalShell } from '@/components/ui/modal-shell'
import { DurationBar } from '@/components/kit/DurationBar'
import { formatSize } from '../../lib/format'
import { useImageLayers } from '../../queries/imageLayers'

/** What makes one image big: its layers by size, with the build step of each. */
export default function ImageLayersSheet({
  node,
  id,
  name,
  onClose,
}: Readonly<{
  node: string
  id: string
  name: string
  onClose: () => void
}>) {
  const { t } = useTranslation('storageList')
  const { data, isPending, isError, refetch } = useImageLayers(node, id)
  const layers = [...(data?.layers ?? [])].sort(
    (a, b) => b.size_bytes - a.size_bytes,
  )
  const max = layers[0]?.size_bytes ?? 0
  return (
    <ModalShell
      open
      onOpenChange={(open) => {
        if (!open) onClose()
      }}
      size="lg"
      title={t('layers.title', { name })}
      subtitle={
        data
          ? t('layers.total', { size: formatSize(data.size_bytes) })
          : undefined
      }
    >
      {isPending && (
        <p role="status" className="text-sm text-muted-foreground">
          {t('layers.loading')}
        </p>
      )}
      {isError && (
        <div role="alert" className="flex items-center gap-3 text-sm">
          <span>{t('layers.error')}</span>
          <Button
            type="button"
            size="sm"
            variant="outline"
            onClick={() => void refetch()}
          >
            {t('retry')}
          </Button>
        </div>
      )}
      {data && layers.length === 0 && (
        <p className="text-sm text-muted-foreground">{t('layers.empty')}</p>
      )}
      {layers.length > 0 && (
        <ol className="divide-y">
          {layers.map((layer, i) => (
            <li
              key={`${layer.id}-${i}`}
              className="grid grid-cols-[6rem_minmax(0,1fr)] gap-3 py-2"
            >
              <span className="text-sm tabular-nums">
                {formatSize(layer.size_bytes)}
                <DurationBar value={layer.size_bytes} max={max} />
              </span>
              <code className="font-mono text-xs break-all text-muted-foreground">
                {layer.created_by || t('layers.unknownStep')}
              </code>
            </li>
          ))}
        </ol>
      )}
    </ModalShell>
  )
}

// ref: d27f71f26bdb
