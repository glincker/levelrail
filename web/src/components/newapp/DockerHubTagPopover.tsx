import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import {
  Popover,
  PopoverContent,
  PopoverTrigger,
} from '@/components/ui/popover'
import { useDebouncedValue } from '../../hooks/useDebouncedValue'
import { dockerHubBrowseName, withImageTag } from '../../lib/dockerHubImage'
import { formatBytes } from '../../lib/format'
import { formatRelativeTime } from '../../lib/relativeTime'
import { useDockerHubTagBrowse } from '../../queries/dockerhubTags'
import { ClipReveal } from '@/components/ui/ClipReveal'

const FILTER_DEBOUNCE_MS = 300

// Browse tags next to the image field: lists Docker Hub tags of the typed
// image and writes the picked one back as image:tag.
export function DockerHubTagPopover({
  image,
  onPick,
}: {
  image: string
  onPick: (imageRef: string) => void
}) {
  const { t } = useTranslation('newApp')
  const [open, setOpen] = useState(false)
  const [filter, setFilter] = useState('')
  const debounced = useDebouncedValue(
    filter.trim().toLowerCase(),
    FILTER_DEBOUNCE_MS,
  )
  const name = dockerHubBrowseName(image)
  const result = useDockerHubTagBrowse(name, debounced, open)
  const limit = result.data?.pull_limit ?? null

  return (
    <Popover open={open} onOpenChange={setOpen}>
      <PopoverTrigger
        render={
          <Button type="button" variant="outline" size="sm" disabled={!name} />
        }
      >
        {t('tagBrowse.button')}
      </PopoverTrigger>
      <PopoverContent align="end" className="w-80">
        <p className="text-xs text-muted-foreground">
          {result.data?.authenticated
            ? t('tagBrowse.signedIn', { image: name })
            : t('tagBrowse.public', { image: name })}
        </p>
        <Input
          aria-label={t('tagBrowse.filter')}
          placeholder={t('tagBrowse.filter')}
          value={filter}
          onChange={(e) => setFilter(e.target.value)}
        />
        {result.isLoading ? (
          <p role="status" className="text-xs text-muted-foreground">
            {t('tagBrowse.loading')}
          </p>
        ) : null}
        {result.isError ? (
          <p role="alert" className="text-xs text-destructive">
            {t('tagBrowse.failed', { message: result.error.message })}
          </p>
        ) : null}
        {result.data && result.data.tags.length === 0 ? (
          <p className="text-xs text-muted-foreground">{t('tagBrowse.none')}</p>
        ) : null}
        <ul className="max-h-60 space-y-0.5 overflow-y-auto">
          {(result.data?.tags ?? []).map((tag) => (
            <li key={tag.name}>
              <button
                type="button"
                className="flex w-full items-baseline justify-between gap-2 rounded-md px-2 py-1 text-left text-xs hover:bg-accent focus-visible:bg-accent"
                onClick={() => {
                  onPick(withImageTag(image, tag.name))
                  setOpen(false)
                }}
              >
                <span className="truncate font-mono">
                  <ClipReveal text={tag.name} />
                  {tag.name}
                </span>
                <span className="shrink-0 text-muted-foreground">
                  {formatBytes(tag.size_bytes)}
                  {tag.updated_at
                    ? `, ${formatRelativeTime(tag.updated_at)}`
                    : ''}
                </span>
              </button>
            </li>
          ))}
        </ul>
        {result.data?.has_more ? (
          <p className="text-xs text-muted-foreground">{t('tagBrowse.more')}</p>
        ) : null}
        {limit?.known ? (
          <p
            role={limit.low ? 'alert' : undefined}
            className={
              limit.low
                ? 'text-xs text-destructive'
                : 'text-xs text-muted-foreground'
            }
          >
            {t(limit.low ? 'tagBrowse.limitLow' : 'tagBrowse.limit', {
              remaining: limit.remaining,
              limit: limit.limit,
            })}
          </p>
        ) : null}
      </PopoverContent>
    </Popover>
  )
}
