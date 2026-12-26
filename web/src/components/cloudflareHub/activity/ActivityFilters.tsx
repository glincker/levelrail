import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import {
  BookmarkGlassIcon,
  ChevronDownGlassIcon,
  DownloadGlassIcon,
  TrashGlassIcon,
} from '@thesvg/ui-react'
import { LoadError } from '@/components/LoadError'
import { Button } from '@/components/ui/button'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu'
import { Input } from '@/components/ui/input'
import { NativeSelect } from '@/components/ui/native-select'
import {
  Popover,
  PopoverContent,
  PopoverTrigger,
} from '@/components/ui/popover'
import { toast } from '@/components/ui/toast'
import {
  ACTIVITY_RESULTS,
  useDeleteSavedFilter,
  useSaveFilter,
  useSavedFilters,
  type ExportFormat,
} from '../../../queries/cloudflareActivity'
import {
  fromSavedQuery,
  toSavedQuery,
  type ActivityView,
} from './activityModel'
import { ClipReveal } from '@/components/ui/ClipReveal'

export interface ChipOption {
  value: string
  label: string
}

const CHIP =
  'h-8 rounded-glinr-pill border-transparent bg-muted/60 pl-3 text-xs shadow-none'

export function ChipSelect({
  label,
  value,
  options,
  onChange,
}: Readonly<{
  label: string
  value: string
  options: ChipOption[]
  onChange: (v: string) => void
}>) {
  const { t } = useTranslation('cloudflareHub')
  return (
    <NativeSelect
      aria-label={label}
      value={value}
      onChange={(e) => onChange(e.target.value)}
      className={`${CHIP} ${value ? 'bg-accent font-medium' : ''}`}
    >
      <option value="">{t('activity.filters.any', { label })}</option>
      {options.map((o) => (
        <option key={o.value} value={o.value}>
          {o.label}
        </option>
      ))}
    </NativeSelect>
  )
}

export function ResultChips({
  value,
  onChange,
}: Readonly<{ value: string; onChange: (v: ActivityView['result']) => void }>) {
  const { t } = useTranslation('cloudflareHub')
  return (
    <div
      role="group"
      aria-label={t('activity.filters.result')}
      className="flex gap-1"
    >
      {ACTIVITY_RESULTS.map((r) => (
        <Button
          key={r}
          type="button"
          size="sm"
          variant={value === r ? 'default' : 'ghost'}
          aria-pressed={value === r}
          onClick={() => onChange(value === r ? '' : r)}
        >
          {t(`activity.status.${r}`)}
        </Button>
      ))}
    </div>
  )
}

export function ExportMenu({
  busy,
  onExport,
}: Readonly<{ busy: boolean; onExport: (f: ExportFormat) => void }>) {
  const { t } = useTranslation('cloudflareHub')
  return (
    <DropdownMenu>
      <DropdownMenuTrigger
        render={
          <Button type="button" size="sm" variant="outline" disabled={busy} />
        }
      >
        <DownloadGlassIcon aria-hidden="true" />
        {t('activity.exportMenu.menu')}
        <ChevronDownGlassIcon aria-hidden="true" />
      </DropdownMenuTrigger>
      <DropdownMenuContent>
        {(['csv', 'ndjson'] as const).map((f) => (
          <DropdownMenuItem key={f} onClick={() => onExport(f)}>
            {t(`activity.exportMenu.${f}`)}
          </DropdownMenuItem>
        ))}
      </DropdownMenuContent>
    </DropdownMenu>
  )
}

export function SavedFilters({
  view,
  savedMax,
  onApply,
}: Readonly<{
  view: ActivityView
  savedMax: number
  onApply: (v: ActivityView) => void
}>) {
  const { t } = useTranslation('cloudflareHub')
  const list = useSavedFilters()
  const save = useSaveFilter()
  const del = useDeleteSavedFilter()
  const [name, setName] = useState('')
  const items = list.data ?? []
  if (list.isError && !list.data) {
    return <LoadError error={list.error} onRetry={() => void list.refetch()} />
  }
  const atCap = savedMax > 0 && items.length >= savedMax
  const fail = (e: Error) => toast.add({ type: 'error', title: e.message })
  const submit = () => {
    const n = name.trim()
    if (!n || atCap) return
    save.mutate(
      { name: n, query: toSavedQuery(view) },
      { onSuccess: () => setName(''), onError: fail },
    )
  }
  return (
    <Popover>
      <PopoverTrigger
        render={<Button type="button" size="sm" variant="outline" />}
      >
        <BookmarkGlassIcon aria-hidden="true" />
        {t('activity.saved.menu')}
        <ChevronDownGlassIcon aria-hidden="true" />
      </PopoverTrigger>
      <PopoverContent align="end" className="w-80">
        {items.length === 0 ? (
          <p className="text-xs text-muted-foreground">
            {t('activity.saved.none')}
          </p>
        ) : (
          <ul className="grid gap-0.5">
            {items.map((f) => (
              <li key={f.id} className="flex items-center gap-1">
                <Button
                  type="button"
                  size="sm"
                  variant="ghost"
                  className="min-w-0 flex-1 justify-start"
                  onClick={() => onApply(fromSavedQuery(f.query))}
                >
                  <span className="truncate">
                    <ClipReveal text={f.name} />
                    {f.name}
                  </span>
                </Button>
                <Button
                  type="button"
                  size="icon"
                  variant="ghost"
                  aria-label={t('activity.saved.delete', { name: f.name })}
                  disabled={del.isPending}
                  onClick={() => del.mutate(f.id, { onError: fail })}
                >
                  <TrashGlassIcon aria-hidden="true" />
                </Button>
              </li>
            ))}
          </ul>
        )}
        <form
          className="flex items-center gap-1"
          onSubmit={(e) => {
            e.preventDefault()
            submit()
          }}
        >
          <Input
            aria-label={t('activity.saved.name')}
            placeholder={t('activity.saved.name')}
            value={name}
            disabled={atCap}
            onChange={(e) => setName(e.target.value)}
          />
          <Button
            type="submit"
            size="sm"
            disabled={atCap || !name.trim() || save.isPending}
          >
            {t('activity.saved.save')}
          </Button>
        </form>
        {atCap ? (
          <p role="status" className="text-xs text-muted-foreground">
            {t('activity.saved.cap', { count: savedMax })}
          </p>
        ) : null}
      </PopoverContent>
    </Popover>
  )
}

// ref: a6f93bd43ba0
