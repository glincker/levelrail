import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { PackageGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { Input } from '@/components/ui/input'
import { toast } from '@/components/ui/toast'
import { useActionFeedbackT } from '@/lib/useActionFeedbackT'
import {
  useArtifactRetention,
  useClearArtifactRetention,
  useSaveArtifactRetention,
  type ArtifactRetention,
} from '../../queries/projectArtifactRetention'

const MAX_LIMIT = 3650

function validLimit(raw: string): boolean {
  const n = Number(raw)
  return raw.trim() !== '' && Number.isInteger(n) && n >= 0 && n <= MAX_LIMIT
}

function Form({
  projectId,
  current,
}: Readonly<{ projectId: string; current: ArtifactRetention }>) {
  const { t } = useTranslation('projectArtifactRetention')
  const tf = useActionFeedbackT()
  const save = useSaveArtifactRetention(projectId)
  const clear = useClearArtifactRetention(projectId)
  const [runs, setRuns] = useState(String(current.keep_runs))
  const [days, setDays] = useState(String(current.keep_days))
  const valid = validLimit(runs) && validLimit(days)
  const error = save.error ?? clear.error

  return (
    <form
      className="space-y-2"
      onSubmit={(e) => {
        e.preventDefault()
        if (!valid) return
        void save
          .mutateAsync({ keep_runs: Number(runs), keep_days: Number(days) })
          .then(
            () => toast.add({ title: tf('retentionSaved'), type: 'success' }),
            () => {},
          )
      }}
    >
      <div className="flex flex-wrap items-end gap-3">
        <label className="space-y-1 text-xs text-muted-foreground">
          {t('keepRuns')}
          <Input
            type="number"
            min={0}
            max={MAX_LIMIT}
            value={runs}
            onChange={(e) => setRuns(e.target.value)}
            className="h-8 w-24"
          />
        </label>
        <label className="space-y-1 text-xs text-muted-foreground">
          {t('keepDays')}
          <Input
            type="number"
            min={0}
            max={MAX_LIMIT}
            value={days}
            onChange={(e) => setDays(e.target.value)}
            className="h-8 w-24"
          />
        </label>
        <Button type="submit" size="sm" disabled={!valid || save.isPending}>
          {t('save')}
        </Button>
        {current.own ? (
          <Button
            type="button"
            size="sm"
            variant="outline"
            disabled={clear.isPending}
            onClick={() => {
              void clear.mutateAsync().then(
                () =>
                  toast.add({ title: tf('retentionCleared'), type: 'success' }),
                () => {},
              )
            }}
          >
            {t('clear')}
          </Button>
        ) : null}
      </div>
      <p className="text-xs text-muted-foreground">
        {current.own
          ? t('own')
          : t('inherited', {
              runs: current.keep_runs,
              days: current.keep_days,
            })}
      </p>
      {error ? (
        <p role="alert" className="text-xs text-tone-danger">
          {error.message}
        </p>
      ) : null}
    </form>
  )
}

// Keep-last-N and keep-days limits for the project's pipeline artifacts; 0 means no limit on that axis.
export function ArtifactRetentionCard({
  projectId,
}: Readonly<{ projectId: string }>) {
  const { t } = useTranslation('projectArtifactRetention')
  const query = useArtifactRetention(projectId)
  const data = query.data

  return (
    <Card>
      <CardHeader>
        <CardTitle className="flex items-center gap-2">
          <PackageGlassIcon className="size-4" aria-hidden="true" />
          {t('title')}
        </CardTitle>
        <p className="text-xs text-muted-foreground">{t('description')}</p>
      </CardHeader>
      <CardContent>
        {query.error ? (
          <p role="alert" className="text-xs text-tone-danger">
            {query.error.message}
          </p>
        ) : null}
        {data ? (
          <Form
            // Remount when the stored values change so the inputs follow a save or a clear.
            key={`${data.own}-${data.keep_runs}-${data.keep_days}`}
            projectId={projectId}
            current={data}
          />
        ) : null}
      </CardContent>
    </Card>
  )
}

// ref: bf44563969e1
