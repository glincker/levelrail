import { useTranslation } from 'react-i18next'
import {
  CircleAlertGlassIcon,
  CircleCheckGlassIcon,
  CircleMinusGlassIcon,
  RotateCwGlassIcon,
  type UiIcon,
  InboxGlassIcon,
} from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { cn } from '@/lib/utils'
import type { DomainResolver } from '@/queries/domainCheck'
import { useAgeLabel } from './useAgeLabel'

import {
  resolverMatch,
  type ExpectedAnswers,
  type ResolverMatch,
} from '@/lib/trafficResolvers'

const MATCH_ICON: Record<ResolverMatch, UiIcon> = {
  matches: CircleCheckGlassIcon,
  different: CircleAlertGlassIcon,
  noAnswer: CircleMinusGlassIcon,
}

const MATCH_TONE: Record<ResolverMatch, string> = {
  matches: 'text-tone-success',
  different: 'text-tone-warning',
  noAnswer: 'text-muted-foreground',
}

export interface ResolverAnswersProps {
  resolvers: readonly DomainResolver[]
  expected: ExpectedAnswers
  checkedAt?: string
  onRecheck: () => void
  checking?: boolean
  className?: string
}

/** What each public resolver answered, with a timestamp and a live recheck. */
export function ResolverAnswers({
  resolvers,
  expected,
  checkedAt,
  onRecheck,
  checking = false,
  className,
}: Readonly<ResolverAnswersProps>) {
  const { t } = useTranslation('traffic')
  const ageLabel = useAgeLabel(checkedAt)

  return (
    <div className={cn('space-y-2', className)}>
      <div className="flex flex-wrap items-center justify-between gap-2 text-xs text-muted-foreground">
        <div className="space-y-1">
          {resolvers.length === 0 ? (
            <div className="space-y-1">
              <p className="flex items-center gap-2 text-sm text-foreground">
                <InboxGlassIcon
                  aria-hidden="true"
                  className="size-5 shrink-0"
                />
                {t('resolvers.empty')}
              </p>
              <p>{t('resolvers.emptyHint')}</p>
            </div>
          ) : null}
          {ageLabel ? (
            <p className="tabular-nums">
              {t('resolvers.lastChecked', { age: ageLabel })}
            </p>
          ) : null}
          <span className="sr-only" role="status">
            {checking ? t('resolvers.checking') : null}
          </span>
        </div>
        <Button
          type="button"
          variant="outline"
          size="xs"
          disabled={checking}
          aria-busy={checking}
          onClick={onRecheck}
        >
          <RotateCwGlassIcon
            size="1.4em"
            className={cn(
              checking && 'animate-spin motion-reduce:animate-none',
            )}
          />
          {checking ? t('resolvers.checking') : t('resolvers.recheck')}
        </Button>
      </div>
      {resolvers.length === 0 ? null : (
        <div className="overflow-x-auto">
          <table className="w-full text-left text-sm">
            <caption className="sr-only">{t('resolvers.caption')}</caption>
            <thead>
              <tr className="text-xs text-muted-foreground">
                <th scope="col" className="py-1 pr-3 font-medium">
                  {t('resolvers.resolver')}
                </th>
                <th scope="col" className="py-1 pr-3 font-medium">
                  {t('resolvers.answer')}
                </th>
                <th scope="col" className="py-1 font-medium">
                  {t('resolvers.match')}
                </th>
              </tr>
            </thead>
            <tbody>
              {resolvers.map((r) => {
                const match = resolverMatch(r, expected)
                const MatchIcon = MATCH_ICON[match]
                return (
                  <tr key={r.name} className="border-t border-border align-top">
                    <th
                      scope="row"
                      className="py-1.5 pr-3 font-medium wrap-anywhere"
                    >
                      {r.name}
                    </th>
                    <td className="py-1.5 pr-3 font-mono text-xs wrap-anywhere whitespace-pre-line">
                      {r.addresses && r.addresses.length > 0
                        ? r.addresses.join('\n')
                        : (r.error ?? t('resolvers.noAnswer'))}
                    </td>
                    <td className={cn('py-1.5', MATCH_TONE[match])}>
                      <span className="inline-flex items-start gap-1">
                        <MatchIcon
                          aria-hidden="true"
                          className="size-5 shrink-0"
                        />
                        {t(`resolvers.${match}`)}
                      </span>
                    </td>
                  </tr>
                )
              })}
            </tbody>
          </table>
        </div>
      )}
    </div>
  )
}
