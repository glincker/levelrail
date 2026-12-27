import { useState } from 'react'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { TriangleAlertGlassIcon } from '@thesvg/ui-react'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button, buttonVariants } from '@/components/ui/button'
import { Skeleton } from '@/components/ui/skeleton'
import { TruncatedText } from '@/components/ui/TruncatedText'
import {
  useUnsavedFleet,
  type UnsavedFleetItem,
} from '../../queries/unsavedData'
import { sizeText } from '../unsavedData/unsavedText'

const PAGE_SIZE = 10
const PREVIEW = 3
const PARTIAL = ['not_checked', 'incomplete', 'set_aside']

function AppName({ app }: Readonly<{ app: string }>) {
  return (
    <TruncatedText
      as={Link}
      text={app}
      className="font-medium underline-offset-4 hover:underline"
      tagProps={{ to: '/apps/$name/volumes', params: { name: app } }}
    />
  )
}

function OpenApp({ app }: Readonly<{ app: string }>) {
  const { t } = useTranslation('unsavedData')
  return (
    <Link
      to="/apps/$name/volumes"
      params={{ name: app }}
      aria-label={t('fleet.openName', { app })}
      className={buttonVariants({ variant: 'outline', size: 'sm' })}
    >
      {t('fleet.open')}
    </Link>
  )
}

function Unchecked({ items }: Readonly<{ items: UnsavedFleetItem[] }>) {
  const { t } = useTranslation('unsavedData')
  const why = (i: UnsavedFleetItem) =>
    i.status === 'not_checked'
      ? t(`notChecked.${i.code ?? 'unreadable'}`, {
          defaultValue: t('notChecked.unreadable'),
        })
      : t(`fleet.${i.status}`)
  const [all, setAll] = useState(false)
  return (
    <div className="grid gap-2">
      <p className="text-sm text-muted-foreground">
        {t('fleet.unchecked', { count: items.length })}
      </p>
      <ul className="grid max-h-60 gap-1 overflow-y-auto text-sm">
        {(all ? items : items.slice(0, PREVIEW)).map((i) => (
          <li key={i.app} className="flex min-w-0 flex-wrap items-center gap-2">
            <AppName app={i.app} />
            <span className="min-w-0 flex-1 basis-40 break-words text-muted-foreground">
              {why(i)}
            </span>
            <OpenApp app={i.app} />
          </li>
        ))}
      </ul>
      {items.length > PREVIEW ? (
        <Button
          type="button"
          size="sm"
          variant="outline"
          className="justify-self-start"
          aria-expanded={all}
          onClick={() => setAll((v) => !v)}
        >
          {all
            ? t('fleet.showFewer')
            : t('fleet.showAll', { count: items.length })}
        </Button>
      ) : null}
    </div>
  )
}

/** Every app whose files the next deploy would delete, one link each to keep them. */
export default function UnsavedAppsSection() {
  const { t } = useTranslation('unsavedData')
  const query = useUnsavedFleet()
  const [shown, setShown] = useState(PAGE_SIZE)

  if (query.isPending) {
    return (
      <div role="status" aria-label={t('fleet.loading')}>
        <Skeleton className="h-10 w-full" decorative />
      </div>
    )
  }
  if (query.isError) {
    return (
      <Alert>
        <AlertDescription className="flex flex-wrap items-center gap-3">
          {t('fleet.loadFailed', { error: query.error.message })}
          <Button
            type="button"
            size="sm"
            variant="outline"
            onClick={() => void query.refetch()}
          >
            {t('fleet.retry')}
          </Button>
        </AlertDescription>
      </Alert>
    )
  }

  const items = query.data.items ?? []
  const found = items.filter((i) => i.status === 'found')
  const unchecked = items.filter((i) => PARTIAL.includes(i.status))
  const checking = query.data.checking ? (
    <p role="status" className="text-sm text-muted-foreground">
      {t('fleet.checking')}
    </p>
  ) : null

  if (found.length === 0) {
    return (
      <div className="grid gap-1">
        <p className="text-sm text-muted-foreground">{t('fleet.none')}</p>
        {checking}
        {unchecked.length > 0 ? <Unchecked items={unchecked} /> : null}
      </div>
    )
  }
  return (
    <section
      aria-labelledby="unsaved-apps-title"
      className="grid gap-2 rounded-lg border border-border px-4 py-3"
    >
      <h2
        id="unsaved-apps-title"
        className="flex items-center gap-2 text-sm font-medium"
      >
        <TriangleAlertGlassIcon
          aria-hidden="true"
          className="size-5 text-tone-warning"
        />
        {t('fleet.title')}
      </h2>
      <ul className="divide-y divide-border">
        {found.slice(0, shown).map((i) => (
          <li
            key={i.app}
            className="flex flex-wrap items-center gap-x-3 gap-y-1 py-2 text-sm"
          >
            <span className="min-w-0 flex-1 basis-32">
              <AppName app={i.app} />
            </span>
            <span className="text-muted-foreground">
              {t('fleet.folders', { count: i.folders })}
            </span>
            <span>{sizeText(t, i.bytes, i.at_least)}</span>
            <OpenApp app={i.app} />
          </li>
        ))}
      </ul>
      {found.length > shown ? (
        <Button
          type="button"
          size="sm"
          variant="outline"
          className="justify-self-start"
          onClick={() => setShown((n) => n + PAGE_SIZE)}
        >
          {t('fleet.showMore', { count: found.length - shown })}
        </Button>
      ) : null}
      {checking}
      {unchecked.length > 0 ? <Unchecked items={unchecked} /> : null}
    </section>
  )
}

// ref: ad47c19a0696
