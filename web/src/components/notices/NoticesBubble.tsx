import { useTranslation } from 'react-i18next'
import { BellGlassIcon } from '@thesvg/ui-react'
import { useDashboardNotices } from '../../hooks/useDashboardNotices'
import { NoticeRows } from '../dashboard/DashboardBanners'
import { DockBubble } from '../dashboard/DockBubble'
import { NoticeRow, type QuietNotice } from './QuietNotices'

/** Platform warnings and quiet notes behind one bell; it is gone when there is nothing to say. */
export function NoticesBubble({ notices }: { notices: QuietNotice[] }) {
  const { t } = useTranslation('dashboard')
  const warnings = useDashboardNotices()
  const count = warnings.length + notices.length
  const label = t('strip.notices', { count })
  return (
    <>
      <p aria-live="polite" className="sr-only">
        {count > 0 ? label : ''}
      </p>
      {count > 0 ? (
        <DockBubble
          label={label}
          badge={count}
          motion="bell"
          tone={
            warnings.some((w) => w.tone === 'danger')
              ? 'danger'
              : warnings.length > 0
                ? 'warning'
                : 'accent'
          }
          icon={<BellGlassIcon aria-hidden="true" />}
        >
          {warnings.length > 0 ? (
            <div className="px-1">
              <NoticeRows notices={warnings} />
            </div>
          ) : null}
          {notices.length > 0 ? (
            <ul className="-mx-2 divide-y divide-border">
              {notices.map((n) => (
                <NoticeRow key={n.id} notice={n} />
              ))}
            </ul>
          ) : null}
        </DockBubble>
      ) : null}
    </>
  )
}

// ref: 2de275a4cede
