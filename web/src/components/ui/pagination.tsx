import { useTranslation } from 'react-i18next'
import { ChevronRightGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'

// Prev/next pager with a page count; the caller owns the page state.
export function Pagination({
  page,
  pageCount,
  onPageChange,
}: {
  page: number
  pageCount: number
  onPageChange: (page: number) => void
}) {
  const { t } = useTranslation('uiShared')
  if (pageCount < 1) return null
  // Filtering or deleting the last row may shrink the range before the parent catches up.
  const current = Math.max(1, Math.min(page, pageCount))
  return (
    <nav
      aria-label={t('pagination.label')}
      className="flex flex-wrap items-center justify-end gap-2"
    >
      <span
        role="status"
        className="min-w-0 text-sm wrap-anywhere text-muted-foreground tabular-nums"
      >
        {t('pagination.status', { page: current, count: pageCount })}
      </span>
      <Button
        type="button"
        variant="outline"
        size="icon"
        aria-label={t('pagination.previous')}
        disabled={current <= 1}
        onClick={() => onPageChange(current - 1)}
      >
        <ChevronRightGlassIcon
          aria-hidden="true"
          className="rotate-180 rtl:rotate-0"
        />
      </Button>
      <Button
        type="button"
        variant="outline"
        size="icon"
        aria-label={t('pagination.next')}
        disabled={current >= pageCount}
        onClick={() => onPageChange(current + 1)}
      >
        <ChevronRightGlassIcon aria-hidden="true" className="rtl:rotate-180" />
      </Button>
    </nav>
  )
}
