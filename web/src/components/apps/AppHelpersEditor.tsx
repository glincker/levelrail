import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { Field, FieldHint, FieldLabel } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import { Textarea } from '@/components/ui/textarea'
import {
  useAppHelpersConfig,
  useSaveAppHelpers,
} from '../../queries/appHelpers'
import type { AppHelperSpec, AppHelpersConfig } from '../../types/appHelpers'

type Kind = 'init' | 'sidecar'

interface Draft {
  id: number
  kind: Kind
  name: string
  image: string
  command: string
  timeout: string
  env: string
  keep: string[]
}

function toDraft(kind: Kind, h: AppHelperSpec, id: number): Draft {
  return {
    id,
    kind,
    name: h.name,
    image: h.image ?? '',
    command: (h.command ?? []).join('\n'),
    timeout: h.timeout ?? '',
    env: '',
    keep: h.env_keys ?? [],
  }
}

function lines(text: string): string[] {
  return text.split('\n').filter((l) => l.trim() !== '')
}

function toSpec(d: Draft): AppHelperSpec {
  const env: Record<string, string> = {}
  for (const line of lines(d.env)) {
    const at = line.indexOf('=')
    if (at > 0) env[line.slice(0, at).trim()] = line.slice(at + 1)
  }
  return {
    name: d.name.trim(),
    image: d.image.trim() || undefined,
    command: lines(d.command),
    timeout: d.kind === 'init' ? d.timeout.trim() || undefined : undefined,
    env,
    keep_env: d.keep.filter((k) => !(k in env)),
  }
}

function EditorForm({
  appName,
  config,
  onClose,
}: {
  appName: string
  config: AppHelpersConfig
  onClose: () => void
}) {
  const { t } = useTranslation('appContainers')
  const save = useSaveAppHelpers(appName)
  const [drafts, setDrafts] = useState<Draft[]>(() =>
    [
      ...config.init.map((h) => ['init', h] as const),
      ...config.sidecars.map((h) => ['sidecar', h] as const),
    ].map(([kind, h], i) => toDraft(kind, h, i)),
  )
  const patch = (id: number, change: Partial<Draft>) =>
    setDrafts((all) => all.map((d) => (d.id === id ? { ...d, ...change } : d)))
  const move = (id: number, by: number) =>
    setDrafts((all) => {
      const from = all.findIndex((d) => d.id === id)
      const to = from + by
      const moved = all[from]
      const other = all[to]
      if (!moved || !other || moved.kind !== other.kind) return all
      const next = [...all]
      next[from] = other
      next[to] = moved
      return next
    })
  const add = (kind: Kind) =>
    setDrafts((all) => {
      const id = all.reduce((max, d) => Math.max(max, d.id), 0) + 1
      const draft = toDraft(kind, { name: '' }, id)
      // Init steps stay ahead of sidecars so order within a kind is visible.
      return [...all, draft].sort(
        (a, b) => Number(a.kind === 'sidecar') - Number(b.kind === 'sidecar'),
      )
    })

  return (
    <form
      onSubmit={(e) => {
        e.preventDefault()
        save.mutate(
          {
            init: drafts.filter((d) => d.kind === 'init').map(toSpec),
            sidecars: drafts.filter((d) => d.kind === 'sidecar').map(toSpec),
          },
          { onSuccess: onClose },
        )
      }}
      className="space-y-4"
    >
      <p className="text-sm text-muted-foreground">{t('helpers.edit.hint')}</p>
      {drafts.map((d) => (
        <fieldset key={d.id} className="space-y-2 rounded-lg border p-3">
          <legend className="px-1 text-sm font-medium">
            {t(`helpers.kind.${d.kind}`)}
          </legend>
          <div className="grid gap-2 sm:grid-cols-2">
            <Field>
              <FieldLabel>{t('helpers.edit.name')}</FieldLabel>
              <Input
                required
                value={d.name}
                onChange={(e) => patch(d.id, { name: e.target.value })}
              />
            </Field>
            <Field>
              <FieldLabel>{t('helpers.edit.image')}</FieldLabel>
              <Input
                required={d.kind === 'sidecar'}
                value={d.image}
                onChange={(e) => patch(d.id, { image: e.target.value })}
              />
            </Field>
          </div>
          <Field>
            <FieldLabel>{t('helpers.edit.command')}</FieldLabel>
            <Textarea
              required={d.kind === 'init'}
              rows={2}
              value={d.command}
              onChange={(e) => patch(d.id, { command: e.target.value })}
            />
            <FieldHint>{t('helpers.edit.commandHint')}</FieldHint>
          </Field>
          {d.kind === 'init' ? (
            <Field>
              <FieldLabel>{t('helpers.edit.timeout')}</FieldLabel>
              <Input
                placeholder="5m"
                value={d.timeout}
                onChange={(e) => patch(d.id, { timeout: e.target.value })}
              />
            </Field>
          ) : null}
          <Field>
            <FieldLabel>{t('helpers.edit.env')}</FieldLabel>
            <Textarea
              rows={2}
              value={d.env}
              onChange={(e) => patch(d.id, { env: e.target.value })}
            />
          </Field>
          {d.keep.length ? (
            <div className="flex flex-wrap items-center gap-1 text-sm">
              <span className="text-muted-foreground">
                {t('helpers.edit.stored')}
              </span>
              {d.keep.map((key) => (
                <Button
                  key={key}
                  type="button"
                  variant="outline"
                  size="sm"
                  aria-label={t('helpers.edit.removeEnv', { key })}
                  onClick={() =>
                    patch(d.id, { keep: d.keep.filter((k) => k !== key) })
                  }
                >
                  {key} &times;
                </Button>
              ))}
            </div>
          ) : null}
          <div className="flex gap-2">
            <Button
              type="button"
              variant="ghost"
              size="sm"
              onClick={() => move(d.id, -1)}
            >
              {t('helpers.edit.up')}
            </Button>
            <Button
              type="button"
              variant="ghost"
              size="sm"
              onClick={() => move(d.id, 1)}
            >
              {t('helpers.edit.down')}
            </Button>
            <Button
              type="button"
              variant="ghost"
              size="sm"
              className="ml-auto"
              onClick={() =>
                setDrafts((all) => all.filter((x) => x.id !== d.id))
              }
            >
              {t('helpers.edit.remove')}
            </Button>
          </div>
        </fieldset>
      ))}
      <div className="flex flex-wrap gap-2">
        <Button type="button" variant="outline" onClick={() => add('init')}>
          {t('helpers.edit.addInit')}
        </Button>
        <Button type="button" variant="outline" onClick={() => add('sidecar')}>
          {t('helpers.edit.addSidecar')}
        </Button>
      </div>
      <ModalFooter
        status={
          save.error ? (
            <span role="alert" className="text-sm text-destructive">
              {save.error.message}
            </span>
          ) : null
        }
      >
        <Button type="button" variant="outline" onClick={onClose}>
          {t('helpers.edit.cancel')}
        </Button>
        <Button type="submit" disabled={save.isPending}>
          {t('helpers.edit.save')}
        </Button>
      </ModalFooter>
    </form>
  )
}

export function AppHelpersEditor({
  appName,
  onClose,
}: {
  appName: string
  onClose: () => void
}) {
  const { t } = useTranslation('appContainers')
  const { data, error } = useAppHelpersConfig(appName)
  return (
    <ModalShell
      open
      onOpenChange={(open) => (open ? undefined : onClose())}
      keepOpenOnOutsidePress
      size="lg"
      title={t('helpers.title')}
    >
      {data ? (
        <EditorForm appName={appName} config={data} onClose={onClose} />
      ) : (
        <p className="text-sm text-muted-foreground" role="status">
          {error ? error.message : t('loading')}
        </p>
      )}
    </ModalShell>
  )
}

// ref: 6d97279e611b
