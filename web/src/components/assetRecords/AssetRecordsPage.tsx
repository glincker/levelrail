import { useId, useState } from 'react'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { DownloadGlassIcon, ServerGlassIcon } from '@thesvg/ui-react'
import { PageTemplate } from '@/components/shell/PageTemplate'
import { TabPageHeader } from '@/components/ui/tab-page-header'
import { Badge } from '@/components/ui/badge'
import { Button, buttonVariants } from '@/components/ui/button'
import { Card } from '@/components/ui/card'
import { Input } from '@/components/ui/input'
import { ModalShell } from '@/components/ui/modal-shell'
import { Skeleton } from '@/components/ui/skeleton'
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from '@/components/ui/table'
import { useIsRoot } from '@/hooks/useIsRoot'
import { cn } from '@/lib/utils'
import {
  ASSET_CSV_URL,
  useAssetRecords,
  useImportAssetRecords,
  type AssetRecord,
} from '../../queries/assetRecords'
import { AssetRecordCard } from './AssetRecordCard'

const CHIPS = ['all', 'ended', 'ending', 'ok', 'empty'] as const
type Chip = (typeof CHIPS)[number]

function warrantyOf(r: AssetRecord): Exclude<Chip, 'all'> {
  if (r.warranty_status) return r.warranty_status
  return r.warranty_until ? 'ok' : 'empty'
}

const WARRANTY_VARIANT = {
  ended: 'destructive',
  ending: 'warning',
  ok: 'success',
  empty: 'muted',
} as const

function ImportButton() {
  const { t } = useTranslation('assetRecords')
  const fileId = useId()
  const upload = useImportAssetRecords()
  return (
    <>
      <label
        htmlFor={fileId}
        className={cn(
          buttonVariants({ size: 'sm', variant: 'outline' }),
          'cursor-pointer has-focus-visible:ring-2 has-focus-visible:ring-ring',
        )}
      >
        {t('import')}
        <input
          id={fileId}
          type="file"
          accept=".csv,text/csv"
          className="sr-only"
          disabled={upload.isPending}
          onChange={(e) => {
            const file = e.target.files?.[0]
            e.target.value = ''
            if (file) upload.mutate(file)
          }}
        />
      </label>
      {upload.error ? (
        <p role="alert" className="w-full text-sm text-destructive">
          {upload.error.message}
        </p>
      ) : upload.data ? (
        <p role="status" className="w-full text-sm">
          {t('list.imported', { count: upload.data.imported })}
        </p>
      ) : null}
    </>
  )
}

export function AssetRecordsPage() {
  const { t } = useTranslation('assetRecords')
  const isRoot = useIsRoot()
  const { data, isPending, error } = useAssetRecords(isRoot)
  const [query, setQuery] = useState('')
  const [chip, setChip] = useState<Chip>('all')
  const [open, setOpen] = useState<AssetRecord | null>(null)

  const items = data?.items ?? []
  const q = query.trim().toLowerCase()
  const rows = items.filter(
    (r) =>
      (chip === 'all' || warrantyOf(r) === chip) &&
      (!q ||
        [r.name, r.serial, r.owner, r.rack].some((v) =>
          v?.toLowerCase().includes(q),
        )),
  )
  const count = (c: Chip) =>
    c === 'all' ? items.length : items.filter((r) => warrantyOf(r) === c).length

  return (
    <PageTemplate
      title={t('list.title')}
      banner={
        <TabPageHeader
          icon={<ServerGlassIcon size="1.4em" />}
          title={t('list.title')}
          description={t('list.description')}
          actions={
            isRoot ? (
              <>
                <Button
                  size="sm"
                  variant="ghost"
                  render={<Link to="/nodes/inventory" />}
                >
                  {t('list.inventory')}
                </Button>
                <a
                  href={ASSET_CSV_URL}
                  download
                  className={buttonVariants({ size: 'sm', variant: 'outline' })}
                >
                  <DownloadGlassIcon size="1.4em" />
                  {t('export')}
                </a>
                <ImportButton />
              </>
            ) : null
          }
        />
      }
    >
      {!isRoot ? (
        <p className="text-sm text-muted-foreground">{t('list.rootOnly')}</p>
      ) : error ? (
        <p role="alert" className="text-sm text-destructive">
          {error.message}
        </p>
      ) : isPending ? (
        <Skeleton className="h-40 w-full" />
      ) : (
        <div className="space-y-3">
          <div className="flex flex-wrap items-center gap-2">
            <Input
              type="search"
              aria-label={t('list.filter')}
              placeholder={t('list.filter')}
              value={query}
              onChange={(e) => setQuery(e.target.value)}
              className="max-w-sm"
            />
            {CHIPS.map((c) => (
              <Button
                key={c}
                size="sm"
                variant={chip === c ? 'default' : 'outline'}
                aria-pressed={chip === c}
                onClick={() => setChip(c)}
              >
                {t(`list.chip.${c}`)} {count(c)}
              </Button>
            ))}
          </div>
          <Card className="overflow-x-auto">
            <Table>
              <TableHeader>
                <TableRow>
                  <TableHead>{t('list.name')}</TableHead>
                  <TableHead>{t('field.warranty_until')}</TableHead>
                  <TableHead>{t('field.serial')}</TableHead>
                  <TableHead>{t('field.owner')}</TableHead>
                  <TableHead>{t('field.rack')}</TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                {rows.map((r) => (
                  <TableRow key={`${r.kind}/${r.id}`}>
                    <TableCell>
                      <button
                        type="button"
                        onClick={() => setOpen(r)}
                        className="font-medium underline-offset-2 hover:underline focus-visible:underline"
                      >
                        {r.name}
                      </button>
                      <div className="text-xs text-muted-foreground">
                        {t(`list.kind.${r.kind}`)}
                      </div>
                    </TableCell>
                    <TableCell>
                      <Badge variant={WARRANTY_VARIANT[warrantyOf(r)]}>
                        {r.warranty_until || t('list.chip.empty')}
                      </Badge>
                    </TableCell>
                    <TableCell className="font-mono">{r.serial}</TableCell>
                    <TableCell>{r.owner}</TableCell>
                    <TableCell>{r.rack}</TableCell>
                  </TableRow>
                ))}
              </TableBody>
            </Table>
            {rows.length === 0 && (
              <p className="p-4 text-sm text-muted-foreground">
                {items.length ? t('list.noMatch') : t('list.none')}
              </p>
            )}
          </Card>
        </div>
      )}
      <ModalShell
        open={open !== null}
        onOpenChange={(next) => !next && setOpen(null)}
        title={open?.name}
        keepOpenOnOutsidePress
      >
        {open ? <AssetRecordCard kind={open.kind} id={open.id} /> : null}
      </ModalShell>
    </PageTemplate>
  )
}

// ref: 34b464e8d2fe
