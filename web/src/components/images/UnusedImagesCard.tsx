import { TrashGlassIcon } from '@thesvg/ui-react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { ConfirmAction } from '@/components/ui/confirm-action'
import { useAbilities } from '@/hooks/useAbilities'
import { scrollIfHashed } from '../../lib/paletteFields'
import { useImageGC } from '../../queries/imageGC'
import { imageTitle, shortId, sizeLabel } from './imageFormat'

// Preview first: the remove button only appears once a dry run listed candidates.
export function UnusedImagesCard() {
  const { t } = useTranslation('storage')
  const { can } = useAbilities()
  const preview = useImageGC()
  const apply = useImageGC()
  if (!can('root')) return null

  const plan = preview.data
  const candidates = plan?.candidates ?? []
  const skipped = plan?.skipped ?? []
  const done = apply.data
  const failed = done?.failed ?? []

  return (
    <section
      id="unused-images"
      ref={scrollIfHashed}
      className="space-y-3 rounded-lg border p-4"
      aria-label={t('unusedImages.title')}
    >
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="space-y-0.5">
          <h2 className="text-sm font-medium">{t('unusedImages.title')}</h2>
          <p className="text-xs text-muted-foreground">
            {t('unusedImages.description')}
          </p>
        </div>
        <Button
          type="button"
          size="sm"
          variant="outline"
          disabled={preview.isPending || apply.isPending}
          onClick={() => {
            apply.reset()
            preview.mutate(true)
          }}
        >
          {preview.isPending
            ? t('unusedImages.checking')
            : t('unusedImages.preview')}
        </Button>
      </div>

      {preview.isError ? (
        <p role="alert" className="text-sm text-destructive">
          {preview.error.message}
        </p>
      ) : null}

      {plan && candidates.length === 0 ? (
        <p className="text-sm text-muted-foreground">
          {t('unusedImages.none')}
        </p>
      ) : null}

      {plan && candidates.length > 0 ? (
        <>
          <p className="text-sm">
            {t(
              plan.reclaim_exact
                ? 'unusedImages.frees'
                : 'unusedImages.freesUpTo',
              {
                count: candidates.length,
                size: sizeLabel(plan.reclaim_max_bytes),
              },
            )}
          </p>
          <ul className="max-h-60 divide-y overflow-auto rounded-md border">
            {candidates.map((c) => (
              <li
                key={c.id}
                className="flex justify-between gap-3 px-3 py-1.5 text-sm"
              >
                <code className="min-w-0 break-all font-mono">
                  {imageTitle(c) ?? shortId(c.id)}
                </code>
                <span className="text-muted-foreground tabular-nums">
                  {sizeLabel(c.size_bytes)}
                </span>
              </li>
            ))}
          </ul>
        </>
      ) : null}

      {skipped.length > 0 ? (
        <div className="space-y-1">
          <p className="text-xs font-medium">{t('unusedImages.skipped')}</p>
          <ul className="space-y-0.5 text-xs text-muted-foreground">
            {skipped.map((s) => (
              <li key={s.id} className="break-all">
                {s.tags?.[0] ?? shortId(s.id)}: {s.reason}
              </li>
            ))}
          </ul>
        </div>
      ) : null}

      {candidates.length > 0 ? (
        <ConfirmAction
          title={t('unusedImages.confirmTitle', { count: candidates.length })}
          consequences={[t('unusedImages.consequence')]}
          confirmLabel={t('unusedImages.remove')}
          pendingLabel={t('unusedImages.removing')}
          pending={apply.isPending}
          error={apply.isError ? apply.error.message : null}
          onOpenChange={(open) => {
            // Reset on open only, so the result survives the close.
            if (open) apply.reset()
          }}
          onConfirm={(close) => {
            apply.mutate(false, {
              onSuccess: () => {
                close()
                preview.mutate(true)
              },
            })
          }}
          trigger={(open) => (
            <Button type="button" size="sm" onClick={open}>
              <TrashGlassIcon className="size-4" aria-hidden="true" />
              {t('unusedImages.remove')}
            </Button>
          )}
        />
      ) : null}

      {done ? (
        <p role="status" className="text-sm">
          {t('unusedImages.removed', {
            count: done.removed?.length ?? 0,
            size: sizeLabel(done.reclaimed_bytes),
          })}
        </p>
      ) : null}
      {failed.length > 0 ? (
        <ul role="alert" className="space-y-0.5 text-sm text-destructive">
          {failed.map((f) => (
            <li key={f.id} className="break-all">
              {shortId(f.id)}: {f.error}
            </li>
          ))}
        </ul>
      ) : null}
    </section>
  )
}

// ref: 8a00543c11cc
