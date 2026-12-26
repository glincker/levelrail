import { Link } from '@tanstack/react-router'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { TruncatedText } from '@/components/ui/TruncatedText'
import { useAbilities } from '@/hooks/useAbilities'
import {
  useCheckImageIntegrity,
  useImageIntegrity,
} from '../../queries/imageIntegrity'

const PAGE = 50

/** App and rollback images that vanished from the server. */
export default function LostImagesCard() {
  const { t, i18n } = useTranslation('images')
  const { can } = useAbilities()
  const root = can('root')
  const integrity = useImageIntegrity(root)
  const check = useCheckImageIntegrity()
  const [limit, setLimit] = useState(PAGE)

  const report = integrity.data
  if (!root || (!integrity.isError && !report)) {
    return null
  }

  const images = report?.images ?? []
  const lost = images.filter((i) => !i.present)
  const checked = images.some((i) => i.checked_at)

  return (
    <section
      className="space-y-3 rounded-lg border p-4"
      aria-label={t('lost.title')}
    >
      <div className="flex flex-wrap items-center gap-2">
        <h2 className="text-sm font-medium">{t('lost.title')}</h2>
        {report ? (
          <Button
            type="button"
            variant="outline"
            size="sm"
            className="ml-auto"
            disabled={check.isPending}
            onClick={() => {
              check.mutate()
            }}
          >
            {check.isPending ? t('lost.checking') : t('lost.checkNow')}
          </Button>
        ) : null}
      </div>

      {!report ? (
        <Alert>
          <AlertDescription className="flex flex-wrap items-center gap-3">
            {t('lost.loadError')}
            <Button
              variant="outline"
              size="sm"
              onClick={() => {
                void integrity.refetch()
              }}
            >
              {t('lost.retry')}
            </Button>
          </AlertDescription>
        </Alert>
      ) : lost.length > 0 ? (
        <p role="status" className="text-sm text-destructive">
          {t('lost.summary', { count: lost.length })}
        </p>
      ) : (
        <p className="text-xs text-muted-foreground">
          {checked ? t('lost.none') : t('lost.neverChecked')}
        </p>
      )}
      {check.error ? (
        <p role="alert" className="text-sm text-destructive wrap-anywhere">
          {check.error.message}
        </p>
      ) : null}

      {lost.length > 0 ? (
        <ul className="divide-y rounded-md border">
          {lost.slice(0, limit).map((i) => (
            <li
              key={`${i.app}:${i.node_id ?? ''}:${i.image}:${i.deploy_id ?? ''}`}
              className="flex flex-wrap items-center gap-3 px-3 py-1.5 text-sm"
            >
              <TruncatedText text={i.app} />
              <TruncatedText
                text={i.image}
                className="flex-1 basis-40 font-mono text-xs"
              />
              {i.first_missing_at ? (
                <span className="text-xs text-muted-foreground">
                  {t('lost.since', {
                    when: new Date(i.first_missing_at).toLocaleString(
                      i18n.language,
                    ),
                  })}
                </span>
              ) : null}
              <Link
                to="/apps/$name/deploys"
                params={{ name: i.app }}
                className="text-xs underline underline-offset-4"
                aria-label={t('lost.openFor', { app: i.app })}
              >
                {t('lost.open')}
              </Link>
            </li>
          ))}
        </ul>
      ) : null}
      {lost.length > limit ? (
        <Button
          type="button"
          variant="ghost"
          size="sm"
          onClick={() => {
            setLimit(limit + PAGE)
          }}
        >
          {t('lost.more', { count: lost.length - limit })}
        </Button>
      ) : null}
    </section>
  )
}

// ref: 6fffd4c0e0c5
