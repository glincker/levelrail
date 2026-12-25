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
import { useLanguageVersion } from '../../queries/languageVersions'
import { LoadError } from './LoadError'
import { RuntimeLine } from './RuntimeLine'

const ReviewChangesDialog = lazy(() => import('./ReviewChangesDialog'))

export default function LanguageVersionCard({ appName }: { appName: string }) {
  const { t } = useTranslation('languageVersions')
  const query = useLanguageVersion(appName)
  const [open, setOpen] = useState(false)
  const data = query.data
  if (query.isError) {
    return (
      <LoadError
        message={query.error.message}
        onRetry={() => void query.refetch()}
      />
    )
  }
  if (!data?.runtimes) return null
  return (
    <Card>
      <CardHeader>
        <CardTitle>{t('card.title')}</CardTitle>
        <CardDescription>{t('card.description')}</CardDescription>
      </CardHeader>
      <CardContent className="space-y-3 text-sm">
        {data.runtimes.length > 0 ? (
          <ul className="space-y-2">
            {data.runtimes.map((runtime) => (
              <RuntimeLine key={runtime.product} runtime={runtime} />
            ))}
          </ul>
        ) : (
          <p className="text-muted-foreground">{t('card.unknown')}</p>
        )}
        {(data.notes ?? []).map((note) => (
          <p key={note} className="text-muted-foreground">
            {t(`note.${note}`)}
          </p>
        ))}
        {data.stale ? (
          <p className="text-muted-foreground">
            {t('stale', { date: data.checked_on })}
          </p>
        ) : null}
        {data.change ? (
          <Button
            size="sm"
            onClick={() => {
              setOpen(true)
            }}
          >
            {t('card.review')}
          </Button>
        ) : null}
        {open ? (
          <Suspense fallback={null}>
            <ReviewChangesDialog
              apps={[appName]}
              onClose={() => {
                setOpen(false)
              }}
            />
          </Suspense>
        ) : null}
      </CardContent>
    </Card>
  )
}

// ref: cb1420794e6f
