import { Link } from '@tanstack/react-router'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import {
  ArrowRightGlassIcon,
  ArrowUpGlassIcon,
  XGlassIcon,
} from '@thesvg/ui-react'
import { buttonVariants } from '@/components/ui/button'
import { TONE } from '@/components/kit/tone'
import { cn } from '@/lib/utils'
import { useIsRoot } from '../../hooks/useIsRoot'
import { updatesQueryOptions } from '../../queries/updates'
import { displayVersion } from '../../lib/updateBehind'
import { dismissUpdate, useUpdateDismissed } from '../../lib/updateDismiss'
import {
  safeReleaseUrl,
  updateTone,
  type UpdateInfo,
} from '../../lib/updateNotice'

export function UpdateChipView({ info }: { info: UpdateInfo }) {
  const { t } = useTranslation('dashboard')
  const latest = info.latest_version ?? ''
  const isRoot = useIsRoot()
  const dismissed = useUpdateDismissed(latest)
  const security = info.security_update === true
  if (!info.update_available || !latest) return null
  if (dismissed && !security) return null
  const tone = updateTone(info)
  const releaseHref = safeReleaseUrl(info.release_url)
  const linkClass = buttonVariants({ size: 'xs', variant: 'ghost' })
  return (
    <span
      data-tone={tone}
      className={cn(
        'inline-flex items-center gap-1.5 rounded-full border py-0.5 pr-1 pl-2.5 text-xs font-medium',
        TONE[tone].soft,
        TONE[tone].border,
        TONE[tone].text,
      )}
    >
      <ArrowUpGlassIcon aria-hidden="true" className="size-4.5" />
      <Link
        to="/settings/updates"
        aria-label={t('updateStrip.label')}
        className="inline-flex items-center gap-1 tabular-nums hover:underline"
      >
        {displayVersion(info.current_version)}
        <ArrowRightGlassIcon aria-hidden="true" className="size-4" />
        <span className="sr-only">{t('updateStrip.to')}</span>
        {displayVersion(latest)}
      </Link>
      {releaseHref ? (
        <a
          href={releaseHref}
          target="_blank"
          rel="noreferrer"
          className={linkClass}
        >
          {t('updateStrip.whatsNew')}
        </a>
      ) : null}
      {isRoot ? (
        <Link to="/settings/updates" className={linkClass}>
          {t('updateStrip.update')}
        </Link>
      ) : null}
      {security ? (
        <span className="font-normal">{t('updateStrip.security')}</span>
      ) : (
        <button
          type="button"
          aria-label={t('updateStrip.dismiss', {
            version: displayVersion(latest),
          })}
          onClick={() => {
            dismissUpdate(latest)
          }}
          className="rounded-full p-0.5 hover:bg-muted pointer-coarse:p-1.5"
        >
          <XGlassIcon aria-hidden="true" className="size-4" />
        </button>
      )}
    </span>
  )
}

/** UpdateChip is the rail form of the update notice: version change, link to updates, dismiss. */
export function UpdateChip() {
  const updates = useQuery({
    ...updatesQueryOptions(),
    retry: false,
    staleTime: 60 * 60_000,
  })
  if (!updates.data || updateTone(updates.data) === 'neutral') return null
  return <UpdateChipView info={updates.data} />
}

// ref: 2de8555352b4
