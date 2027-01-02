import { formatDateTime } from '@/lib/formatDate'
import { LoadError } from '@/components/LoadError'
import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { CodeBlock } from '@/components/ui/code-block'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { CopyButton } from '@/components/ui/copy-button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import { useUndoable } from '@/components/ui/toast'
import { Textarea } from '@/components/ui/textarea'
import {
  appCommandRunsQueryOptions,
  appCommandsQueryOptions,
  useAppCommandActions,
  type AppCommand,
} from '../../queries/appCommands'

/** Named commands for one app, run on demand with their history. */
export function SavedCommandsCard({ appName }: { appName: string }) {
  const { t } = useTranslation('savedCommands')
  const { data, error, refetch } = useQuery(appCommandsQueryOptions(appName))
  const { save, remove, run } = useAppCommandActions(appName)
  const [form, setForm] = useState<{ from?: AppCommand } | null>(null)
  const [asking, setAsking] = useState<AppCommand | null>(null)
  const [history, setHistory] = useState<string | null>(null)
  const failure = run.error ?? remove.error
  const { t: tc } = useTranslation('common')
  const undoable = useUndoable()
  const [hidden, setHidden] = useState<string[]>([])
  const shown = data?.filter((c) => !hidden.includes(c.name))
  const unhide = (name: string) => setHidden((h) => h.filter((x) => x !== name))
  const removeLater = (name: string) => {
    setHidden((h) => [...h, name])
    undoable({
      title: t('removed', { name }),
      undoLabel: tc('undo.action'),
      onCommit: () => remove.mutate(name, { onSettled: () => unhide(name) }),
      onUndo: () => unhide(name),
    })
  }

  const start = (c: AppCommand) => {
    if (c.confirm) setAsking(c)
    else run.mutate(c)
  }

  return (
    <section className="space-y-3 rounded-lg border border-border bg-card p-4">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <h2 className="text-sm font-semibold">{t('title')}</h2>
        <Button size="sm" variant="outline" onClick={() => setForm({})}>
          {t('add')}
        </Button>
      </div>
      {failure ? (
        <Alert variant="destructive">
          <AlertDescription>{failure.message}</AlertDescription>
        </Alert>
      ) : null}
      {error ? (
        <LoadError error={error} onRetry={() => void refetch()} />
      ) : null}
      {shown && shown.length === 0 ? (
        <p className="text-sm text-muted-foreground">{t('empty')}</p>
      ) : null}
      <ul className="space-y-2">
        {shown?.map((c) => (
          <li key={c.name} className="space-y-2">
            <div className="flex flex-wrap items-center gap-2">
              <Button
                size="sm"
                disabled={!c.can_run || run.isPending}
                onClick={() => start(c)}
              >
                {t('run', { name: c.name })}
              </Button>
              <span className="text-xs text-muted-foreground">
                {t(`role.${c.run_ability}`)}
              </span>
              {c.can_run ? (
                <Button
                  size="sm"
                  variant="ghost"
                  aria-expanded={history === c.name}
                  onClick={() => setHistory(history === c.name ? null : c.name)}
                >
                  {t('history')}
                </Button>
              ) : null}
              <Button
                size="sm"
                variant="ghost"
                onClick={() => removeLater(c.name)}
              >
                {t('remove')}
              </Button>
              {c.command ? (
                <>
                  <CopyButton
                    value={c.command}
                    variant="ghost"
                    aria-label={t('copy', { name: c.name })}
                  />
                  <Button
                    size="sm"
                    variant="ghost"
                    aria-label={t('duplicateName', { name: c.name })}
                    onClick={() => setForm({ from: c })}
                  >
                    {t('duplicate')}
                  </Button>
                </>
              ) : null}
            </div>
            {history === c.name ? (
              <CommandHistory appName={appName} name={c.name} />
            ) : null}
          </li>
        ))}
      </ul>
      {run.data ? (
        <CodeBlock
          label={t('result', { code: run.data.exit_code })}
          code={run.data.error || run.data.output || t('noOutput')}
          wrap
        />
      ) : null}
      <ConfirmDialog
        open={asking !== null}
        onOpenChange={(open) => (open ? undefined : setAsking(null))}
        title={t('confirmTitle', { name: asking?.name ?? '' })}
        description={asking?.command}
        confirmLabel={t('confirmRun')}
        onConfirm={() => {
          if (asking) run.mutate(asking)
          setAsking(null)
        }}
      />
      {form ? (
        <AddCommandModal
          from={form.from}
          onClose={() => setForm(null)}
          onSave={(c) => save.mutate(c, { onSuccess: () => setForm(null) })}
          pending={save.isPending}
          error={save.error?.message}
        />
      ) : null}
    </section>
  )
}

function CommandHistory({ appName, name }: { appName: string; name: string }) {
  const { t } = useTranslation('savedCommands')
  const query = useQuery(appCommandRunsQueryOptions(appName, name))
  const { data } = query
  if (query.isError && !data) {
    return (
      <LoadError error={query.error} onRetry={() => void query.refetch()} />
    )
  }
  if (!data) return null
  if (data.length === 0)
    return <p className="text-xs text-muted-foreground">{t('noRuns')}</p>
  return (
    <ul className="space-y-1 text-xs text-muted-foreground">
      {data.map((r) => (
        <li key={r.id}>
          {formatDateTime(r.started_at)} · {t('result', { code: r.exit_code })}{' '}
          · {r.actor}
        </li>
      ))}
    </ul>
  )
}

function AddCommandModal({
  from,
  onClose,
  onSave,
  pending,
  error,
}: {
  from?: AppCommand
  onClose: () => void
  onSave: (c: {
    name: string
    command: string
    confirm: boolean
    run_ability: string
  }) => void
  pending: boolean
  error?: string
}) {
  const { t } = useTranslation('savedCommands')
  const [name, setName] = useState('')
  const [command, setCommand] = useState(from?.command ?? '')
  const [confirm, setConfirm] = useState(from?.confirm ?? true)
  const [deployRole, setDeployRole] = useState(from?.run_ability === 'deploy')
  return (
    <ModalShell
      open
      onOpenChange={(open) => (open ? undefined : onClose())}
      title={t('add')}
      size="md"
      keepOpenOnOutsidePress
      focusBody
    >
      <form
        className="space-y-3"
        onSubmit={(e) => {
          e.preventDefault()
          onSave({
            name,
            command,
            confirm,
            run_ability: deployRole ? 'deploy' : 'root',
          })
        }}
      >
        <div className="space-y-1">
          <Label htmlFor="command-name">{t('name')}</Label>
          <Input
            id="command-name"
            value={name}
            required
            pattern="[a-z0-9][a-z0-9\-]{0,39}"
            title={t('nameHint')}
            onChange={(e) => setName(e.target.value)}
          />
        </div>
        <div className="space-y-1">
          <Label htmlFor="command-line">{t('command')}</Label>
          <Textarea
            id="command-line"
            value={command}
            required
            onChange={(e) => setCommand(e.target.value)}
          />
        </div>
        <Label className="flex items-center gap-2">
          <Checkbox
            checked={confirm}
            onCheckedChange={(v) => setConfirm(v === true)}
          />
          {t('askFirst')}
        </Label>
        <Label className="flex items-center gap-2">
          <Checkbox
            checked={deployRole}
            onCheckedChange={(v) => setDeployRole(v === true)}
          />
          {t('allowDeploy')}
        </Label>
        {error ? (
          <Alert variant="destructive">
            <AlertDescription>{error}</AlertDescription>
          </Alert>
        ) : null}
        <ModalFooter>
          <Button type="submit" disabled={pending}>
            {t('save')}
          </Button>
        </ModalFooter>
      </form>
    </ModalShell>
  )
}

// ref: 37bbfaa6a9b6
