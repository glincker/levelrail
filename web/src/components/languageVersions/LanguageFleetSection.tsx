import { lazy, Suspense, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from '@/components/ui/card'
import { Checkbox } from '@/components/ui/checkbox'
import { useLanguageFleet } from '../../queries/languageVersions'
import { LoadError } from './LoadError'
import { RuntimeLine } from './RuntimeLine'

const ReviewChangesDialog = lazy(() => import('./ReviewChangesDialog'))

const OLD = new Set(['expired', 'ending'])

// LanguageFleetSection lists the apps on an old version in the update center.
export default function LanguageFleetSection() {
  const { t } = useTranslation('languageVersions')
  const fleet = useLanguageFleet()
  const [picked, setPicked] = useState<string[]>([])
  const [reviewing, setReviewing] = useState<string[] | null>(null)
  const data = fleet.data
  if (fleet.isError) {
    return (
      <LoadError
        message={fleet.error.message}
        onRetry={() => void fleet.refetch()}
      />
    )
  }
  if (!data?.items) return null
  const old = data.items.filter((a) => OLD.has(a.status))
  const unknown = data.items.filter((a) => a.status === 'unknown')
  if (old.length === 0 && unknown.length === 0) return null
  const full = data.max_pick > 0 && picked.length >= data.max_pick
  return (
    <Card>
      <CardHeader>
        <CardTitle>{t('fleet.title')}</CardTitle>
        <CardDescription>
          {t('fleet.summary', {
            expired: data.expired,
            ending: data.ending,
            unknown: data.unknown,
          })}
        </CardDescription>
      </CardHeader>
      <CardContent className="space-y-3 text-sm">
        {data.stale ? (
          <p className="text-muted-foreground">
            {t('stale', { date: data.checked_on })}
          </p>
        ) : null}
        <ul className="space-y-3">
          {old.map((item) => (
            <li key={item.app} className="flex items-start gap-3">
              <Checkbox
                aria-label={t('fleet.pick', { app: item.app })}
                checked={picked.includes(item.app)}
                disabled={full && !picked.includes(item.app)}
                onCheckedChange={(checked) => {
                  setPicked((prev) =>
                    checked
                      ? [...prev, item.app]
                      : prev.filter((a) => a !== item.app),
                  )
                }}
              />
              <div className="min-w-0 space-y-1">
                <p className="font-medium break-all">{item.app}</p>
                <ul className="space-y-1">
                  {(item.runtimes ?? [])
                    .filter((r) => OLD.has(r.status))
                    .map((runtime) => (
                      <RuntimeLine key={runtime.product} runtime={runtime} />
                    ))}
                </ul>
              </div>
            </li>
          ))}
        </ul>
        {full ? (
          <p className="text-muted-foreground">
            {t('fleet.cap', { max: data.max_pick })}
          </p>
        ) : null}
        {unknown.length > 0 ? (
          <details>
            <summary className="cursor-pointer">
              {t('fleet.unknownTitle', { total: unknown.length })}
            </summary>
            <ul className="mt-2 space-y-1">
              {unknown.map((item) => (
                <li key={item.app}>
                  <span className="font-medium break-all">{item.app}</span>
                  {(item.notes ?? []).map((note) => (
                    <p key={note} className="text-muted-foreground">
                      {t(`note.${note}`)}
                    </p>
                  ))}
                </li>
              ))}
            </ul>
          </details>
        ) : null}
        {old.length > 0 ? (
          <Button
            size="sm"
            disabled={picked.length === 0}
            onClick={() => {
              setReviewing(picked)
            }}
          >
            {t('fleet.review', { total: picked.length })}
          </Button>
        ) : null}
        {reviewing ? (
          <Suspense fallback={null}>
            <ReviewChangesDialog
              apps={reviewing}
              onClose={() => {
                setReviewing(null)
                void fleet.refetch()
              }}
            />
          </Suspense>
        ) : null}
      </CardContent>
    </Card>
  )
}

// ref: 5b1e9491d175
