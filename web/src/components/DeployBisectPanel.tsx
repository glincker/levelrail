import { Link } from '@tanstack/react-router'
import { useState, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { SearchGlassIcon } from '@thesvg/ui-react'
import type { DeployAttempt } from '../types/deployAttempt'
import type { BisectRelease } from '../types/deployBisect'
import { useDeployBisect, type BisectMarks } from '../queries/deployBisect'
import { Button } from '@/components/ui/button'
import { formatDateTime } from '@/lib/formatDate'

const NO_MARKS: BisectMarks = { good: [], bad: [], skip: [] }

// The suggested release renders as an ordinary history row, so rollback keeps its warnings.
export function DeployBisectPanel({
  appName,
  attempts,
  renderRelease,
}: {
  appName: string
  attempts: DeployAttempt[]
  renderRelease: (attempt: DeployAttempt) => ReactNode
}) {
  const { t } = useTranslation('deployBisect')
  const [open, setOpen] = useState(false)
  const [marks, setMarks] = useState(NO_MARKS)
  const { data, error } = useDeployBisect(appName, marks)
  const succeeded = attempts.filter((a) => a.status === 'succeeded')
  if (succeeded.length < 2) return null

  if (!open) {
    return (
      <Button
        size="sm"
        variant="ghost"
        className="mb-3"
        onClick={() => setOpen(true)}
      >
        <SearchGlassIcon className="size-5" data-icon="inline-start" />
        {t('open')}
      </Button>
    )
  }

  const releaseRow = (r: BisectRelease) => {
    const attempt = attempts.find((a) => a.id === r.deploy_id)
    return attempt ? (
      <ul className="overflow-hidden rounded-lg border border-border">
        {renderRelease(attempt)}
      </ul>
    ) : (
      <p className="font-mono text-xs">{r.image}</p>
    )
  }

  const mark = (key: keyof BisectMarks, id: string) =>
    setMarks((m) => ({ ...m, [key]: [...m[key], id] }))

  const picker = (key: 'good' | 'bad') => (
    <label className="flex min-w-48 flex-1 flex-col gap-1 text-xs text-muted-foreground">
      {t(key)}
      <select
        className="rounded-md border border-input bg-background px-2 py-1.5 text-sm text-foreground"
        value={marks[key][0] ?? ''}
        onChange={(e) =>
          setMarks((m) => ({
            ...m,
            skip: [],
            [key]: e.target.value ? [e.target.value] : [],
          }))
        }
      >
        <option value="">{t('pick')}</option>
        {succeeded.map((a) => (
          <option key={a.id} value={a.id}>
            {`${formatDateTime(a.started_at)} · ${a.image}`}
          </option>
        ))}
      </select>
    </label>
  )

  const next = data?.next
  return (
    <section
      aria-label={t('open')}
      className="mb-4 flex flex-col gap-3 rounded-lg border border-border bg-muted/20 p-3"
    >
      <div className="flex items-start justify-between gap-2">
        <p className="text-sm text-muted-foreground">{t('intro')}</p>
        <Button
          size="sm"
          variant="ghost"
          onClick={() => {
            setOpen(false)
            setMarks(NO_MARKS)
          }}
        >
          {t('close')}
        </Button>
      </div>
      <div className="flex flex-wrap gap-3">
        {picker('good')}
        {picker('bad')}
      </div>
      <div aria-live="polite" className="flex flex-col gap-2">
        {error ? (
          <p className="text-sm text-destructive">
            {t('failed')}: {error.message}
          </p>
        ) : null}
        {next ? (
          <>
            <p className="text-sm">{t('next', { count: data.remaining })}</p>
            {releaseRow(next)}
            <div className="flex flex-wrap gap-2">
              <Button
                size="sm"
                variant="outline"
                onClick={() => mark('good', next.deploy_id)}
              >
                {t('works')}
              </Button>
              <Button
                size="sm"
                variant="outline"
                onClick={() => mark('bad', next.deploy_id)}
              >
                {t('broken')}
              </Button>
              <Button
                size="sm"
                variant="ghost"
                onClick={() => mark('skip', next.deploy_id)}
              >
                {t('skip')}
              </Button>
            </div>
          </>
        ) : null}
        {data?.culprit ? (
          <>
            <p className="text-sm font-medium">{t('culprit')}</p>
            {releaseRow(data.culprit)}
            <Button
              size="sm"
              variant="outline"
              className="self-start"
              nativeButton={false}
              render={
                <Link
                  to="/apps/$name/deploys/compare"
                  params={{ name: appName }}
                  search={{
                    from: data.last_good.deploy_id,
                    to: data.culprit.deploy_id,
                  }}
                />
              }
            >
              {t('compare')}
            </Button>
          </>
        ) : null}
        {data?.suspects ? (
          <>
            <p className="text-sm">{t('suspects')}</p>
            {data.suspects.map((r) => (
              <div key={r.deploy_id}>{releaseRow(r)}</div>
            ))}
          </>
        ) : null}
      </div>
      {marks.good.length + marks.bad.length + marks.skip.length > 0 ? (
        <Button
          size="sm"
          variant="ghost"
          className="self-start"
          onClick={() => setMarks(NO_MARKS)}
        >
          {t('restart')}
        </Button>
      ) : null}
    </section>
  )
}

// ref: 134afcb4dcfc
