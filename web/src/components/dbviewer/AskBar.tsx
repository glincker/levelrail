import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { MessagesSquareGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Switch } from '@/components/ui/switch'
import { toast } from '@/components/ui/toast'
import { useAbilities } from '../../hooks/useAbilities'
import {
  useAskDatabase,
  useDatabaseAskStatus,
  useSetDatabaseAsk,
} from '../../queries/databaseAsk'

// A question in, SQL text out. The statement only reaches the editor; running
// it stays the user's own action on the normal query route.
export function AskBar({
  databaseName,
  onSql,
}: {
  databaseName: string
  onSql: (sql: string) => void
}) {
  const { t } = useTranslation('databaseAsk')
  const status = useDatabaseAskStatus(databaseName).data
  const setEnabled = useSetDatabaseAsk(databaseName)
  const ask = useAskDatabase(databaseName)
  const canToggle = useAbilities().can('root')
  const [question, setQuestion] = useState('')

  if (!status?.enabled || !status.supported) return null
  if (!status.database_enabled && !canToggle) return null

  const answer = ask.data
  const canAsk = question.trim() !== '' && !ask.isPending

  return (
    <section
      aria-label={t('title')}
      className="space-y-2 rounded-md border border-border bg-card p-3"
    >
      <div className="flex flex-wrap items-center justify-between gap-2">
        <h3 className="flex items-center gap-2 text-sm font-medium">
          <MessagesSquareGlassIcon className="size-5" aria-hidden="true" />
          {t('title')}
        </h3>
        {canToggle ? (
          <label className="flex items-center gap-2 text-sm">
            <Switch
              checked={status.database_enabled}
              disabled={setEnabled.isPending}
              onCheckedChange={(next) => {
                setEnabled.mutate(next, {
                  onError: (err) => {
                    toast.add({ title: err.message, type: 'error' })
                  },
                })
              }}
            />
            <span>{t('toggle')}</span>
          </label>
        ) : null}
      </div>
      <p className="text-xs text-muted-foreground">
        {status.provider
          ? t('sentTo', { provider: status.provider })
          : t('sent')}{' '}
        {t('namesSensitive')} {t('questionSent')}
      </p>
      {!status.database_enabled ? null : !status.configured ? (
        <p className="text-sm text-muted-foreground">{t('noProvider')}</p>
      ) : (
        <form
          className="flex flex-wrap items-center gap-2"
          onSubmit={(e) => {
            e.preventDefault()
            if (!canAsk) return
            ask.mutate(question, {
              onSuccess: (data) => {
                if (data.sql) onSql(data.sql)
              },
            })
          }}
        >
          <Input
            className="min-w-48 flex-1"
            aria-label={t('questionLabel')}
            placeholder={t('placeholder')}
            maxLength={status.max_question_chars}
            value={question}
            onChange={(e) => {
              setQuestion(e.target.value)
            }}
          />
          <Button type="submit" size="sm" disabled={!canAsk}>
            {ask.isPending ? t('asking') : t('ask')}
          </Button>
        </form>
      )}
      <div role="status" className="space-y-1 text-sm">
        {ask.isError ? (
          <p className="text-destructive">{ask.error.message}</p>
        ) : null}
        {answer && !answer.sql ? (
          <p className="text-destructive">{answer.message ?? t('noAnswer')}</p>
        ) : null}
        {answer?.sql ? (
          <p className="text-muted-foreground">{t('checkBeforeRun')}</p>
        ) : null}
        {answer?.truncated ? (
          <p className="text-muted-foreground">
            {t('truncated', { tables: answer.tables })}
          </p>
        ) : null}
      </div>
    </section>
  )
}
