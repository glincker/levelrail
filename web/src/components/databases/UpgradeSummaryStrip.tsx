import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link } from '@tanstack/react-router'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import {
  useDatabaseUpgradeSummary,
  type DatabaseUpgradeSummaryItem,
} from '../../queries/databaseUpgradeSummary'

const SHOWN = 4

function rank(item: DatabaseUpgradeSummaryItem): number {
  if (item.security) return 0
  return item.support === 'eol' ? 1 : 2
}

/** One line on the database list naming the databases with an upgrade waiting. Silent when there are none. */
export function UpgradeSummaryStrip() {
  const { t } = useTranslation('databaseUpgrades')
  const { data } = useDatabaseUpgradeSummary()
  const [all, setAll] = useState(false)
  const waiting = (data?.items ?? [])
    .filter((item) => item.available > 0 && !item.active_state)
    .sort((a, b) => rank(a) - rank(b) || a.database.localeCompare(b.database))
  if (waiting.length === 0) return null
  const shown = all ? waiting : waiting.slice(0, SHOWN)
  return (
    <section
      aria-label={t('strip.label')}
      className="flex flex-wrap items-center gap-x-3 gap-y-2 rounded-lg border border-border bg-muted/40 px-3 py-2 text-sm"
    >
      <span className="font-medium">
        {t('strip.waiting', { count: waiting.length })}
      </span>
      <ul className="flex min-w-0 flex-wrap items-center gap-2">
        {shown.map((item) => (
          <li key={item.database} className="min-w-0">
            <Link
              to="/databases/$name/settings"
              params={{ name: item.database }}
              search={{ section: 'backups' }}
              className="inline-flex max-w-full flex-wrap items-center gap-1.5 rounded-md border border-border bg-background px-2 py-1 hover:bg-accent"
            >
              <span className="wrap-anywhere">{item.database}</span>
              <span className="text-xs text-muted-foreground">
                {item.engine} {item.version}
              </span>
              {item.security ? (
                <Badge variant="destructive">{t('strip.security')}</Badge>
              ) : null}
              {item.support === 'eol' ? (
                <Badge variant="muted">{t('support.eol')}</Badge>
              ) : null}
            </Link>
          </li>
        ))}
      </ul>
      {waiting.length > shown.length ? (
        <Button
          type="button"
          size="sm"
          variant="ghost"
          onClick={() => {
            setAll(true)
          }}
        >
          {t('strip.more', { count: waiting.length - shown.length })}
        </Button>
      ) : null}
    </section>
  )
}
