import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { TriangleAlertGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import {
  attentionFeedKeys,
  attentionFeedQueryOptions,
} from '../../queries/attentionFeed'
import { BulkDialog } from './BulkActionsBar'

/** BaseImageRebuildBanner offers one rebuild for every app on an outdated base image. */
export function BaseImageRebuildBanner({ canAct }: { canAct: boolean }) {
  const { t } = useTranslation('appRows')
  const queryClient = useQueryClient()
  const feed = useQuery({ ...attentionFeedQueryOptions(), retry: false })
  const [open, setOpen] = useState<string[] | null>(null)
  const item = feed.data?.find((i) => i.kind === 'base_image_rebuild')
  const names = item?.params?.apps?.split(',') ?? []

  return (
    <>
      {names.length > 0 ? (
        <div className="flex flex-wrap items-center gap-2 rounded-md border border-border px-3 py-2 text-sm">
          <TriangleAlertGlassIcon
            className="size-5 shrink-0 text-tone-warning"
            aria-hidden="true"
          />
          <span>{t('baseImageBanner.title', { count: names.length })}</span>
          <span className="min-w-0 flex-1 wrap-anywhere text-muted-foreground">
            {names.join(', ')}
          </span>
          <Button
            type="button"
            size="sm"
            disabled={!canAct}
            onClick={() => {
              setOpen(names)
            }}
          >
            {t('baseImageBanner.action')}
          </Button>
        </div>
      ) : null}
      {open ? (
        <BulkDialog
          action="rebuild-base-image"
          value=""
          names={open}
          onClose={() => {
            setOpen(null)
            void queryClient.invalidateQueries({
              queryKey: attentionFeedKeys.all,
            })
          }}
        />
      ) : null}
    </>
  )
}

// ref: c44d1db55ad5
