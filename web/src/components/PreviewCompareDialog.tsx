import { useTranslation } from 'react-i18next'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { LevelrailLoader } from '@/components/ui/levelrail-loader'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from '@/components/ui/table'
import { formatBytes } from '@/lib/format'
import {
  type PreviewCompare,
  type PreviewCompareSide,
  type PreviewVariableKind,
  usePreviewCompare,
} from '../queries/previewCompare'

const SHA_LENGTH = 7
const NANO = 1e9

function CompareTables({ data }: { data: PreviewCompare }) {
  const { t } = useTranslation('previews')
  const rows: [string, (side: PreviewCompareSide) => string][] = [
    [
      t('compare.commit'),
      (s) => s.commit_sha?.slice(0, SHA_LENGTH) || t('compare.unknown'),
    ],
    [
      t('compare.imageSize'),
      (s) =>
        s.image_bytes > 0 ? formatBytes(s.image_bytes) : t('compare.unknown'),
    ],
    [
      t('compare.memory'),
      (s) =>
        s.memory_bytes > 0 ? formatBytes(s.memory_bytes) : t('compare.noLimit'),
    ],
    [
      t('compare.cpu'),
      (s) =>
        s.nano_cpus > 0 ? String(s.nano_cpus / NANO) : t('compare.noLimit'),
    ],
    [t('compare.replicas'), (s) => String(s.replicas)],
  ]
  const kind = (k?: PreviewVariableKind) =>
    k ? t(`compare.kind.${k}`) : t('compare.missing')
  const head = (first: string) => (
    <TableHeader>
      <TableRow>
        <TableHead>{first}</TableHead>
        <TableHead>{t('compare.production')}</TableHead>
        <TableHead>{t('compare.preview')}</TableHead>
      </TableRow>
    </TableHeader>
  )

  return (
    <div className="space-y-6">
      <Table>
        {head(t('compare.what'))}
        <TableBody>
          {rows.map(([label, read]) => {
            const production = read(data.production)
            const preview = read(data.preview)
            return (
              <TableRow key={label}>
                <TableCell>{label}</TableCell>
                <TableCell className="tabular-nums">{production}</TableCell>
                <TableCell
                  className={
                    production === preview
                      ? 'tabular-nums'
                      : 'font-medium tabular-nums'
                  }
                >
                  {preview}
                </TableCell>
              </TableRow>
            )
          })}
        </TableBody>
      </Table>
      {data.variables.length > 0 ? (
        <Table>
          {head(t('compare.variable'))}
          <TableBody>
            {data.variables.map((v) => (
              <TableRow key={v.name}>
                <TableCell className="font-mono text-xs break-all">
                  {v.name}
                </TableCell>
                <TableCell>
                  <Badge variant={v.production ? 'muted' : 'warning'}>
                    {kind(v.production)}
                  </Badge>
                </TableCell>
                <TableCell>
                  <Badge variant={v.preview ? 'muted' : 'warning'}>
                    {kind(v.preview)}
                  </Badge>
                </TableCell>
              </TableRow>
            ))}
          </TableBody>
        </Table>
      ) : (
        <p className="text-sm text-muted-foreground">
          {t('compare.noVariables')}
        </p>
      )}
    </div>
  )
}

export default function PreviewCompareDialog({
  appName,
  prNumber,
  onClose,
}: {
  appName: string
  prNumber: number
  onClose: () => void
}) {
  const { t } = useTranslation('previews')
  const { data, error } = usePreviewCompare(appName, prNumber)
  return (
    <ModalShell
      open
      onOpenChange={(open) => {
        if (!open) onClose()
      }}
      size="lg"
      title={t('compare.title', { number: prNumber })}
      subtitle={t('compare.description')}
    >
      {error ? (
        <p role="alert" className="text-sm text-destructive">
          {error.message}
        </p>
      ) : data ? (
        <CompareTables data={data} />
      ) : (
        <LevelrailLoader size="row" />
      )}
      <ModalFooter>
        <Button type="button" variant="outline" onClick={onClose}>
          {t('compare.close')}
        </Button>
      </ModalFooter>
    </ModalShell>
  )
}
