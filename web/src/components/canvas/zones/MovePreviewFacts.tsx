import { useUntypedNamespaceT } from '@/i18n/untypedNamespaceT'
import { formatSize } from '@/lib/format'
import type { MovePreview } from '../../../types/nodeMoves'

// The dry run in everyday words: what gets copied and whether it goes offline.
export function MovePreviewFacts({ preview }: { preview: MovePreview }) {
  const t = useUntypedNamespaceT('canvas')
  if (!preview.allowed) {
    return (
      <div className="space-y-1">
        <p className="font-medium text-destructive">{t('zones.move.cannot')}</p>
        <p className="break-words">{preview.refusal}</p>
        {preview.retryable ? (
          <p className="text-muted-foreground">{t('zones.move.retryable')}</p>
        ) : null}
      </div>
    )
  }
  const lines: string[] = [
    t(preview.downtime ? 'zones.move.offline' : 'zones.move.online'),
  ]
  if (preview.stateful && preview.method) {
    lines.push(t(`zones.move.data.${preview.method}`))
  }
  if (preview.image_transfer && preview.image_transfer !== 'none') {
    lines.push(t(`zones.move.${preview.image_transfer}.${preview.kind}`))
  }
  if (preview.stateful) {
    lines.push(
      preview.data_size_bytes === undefined
        ? t('zones.move.sizeUnknown')
        : t('zones.move.size', {
            size: formatSize(preview.data_size_bytes),
          }),
    )
  }
  return (
    <ul className="list-disc space-y-1 pl-4">
      {lines.map((line) => (
        <li key={line}>{line}</li>
      ))}
    </ul>
  )
}

// ref: e5992cb2fe98
