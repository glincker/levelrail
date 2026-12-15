import { useId, useState, type FormEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { ShieldCheckGlassIcon, TrashGlassIcon } from '@thesvg/ui-react'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { ConfirmAction } from '@/components/ui/confirm-action'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { NativeSelect } from '@/components/ui/native-select'
import { useAbilities } from '@/hooks/useAbilities'
import {
  GLOBAL_SCOPE,
  useAddProtectedTag,
  useProtectedTags,
  useRemoveProtectedTag,
} from '../../queries/imageProtectedTags'

type ScopeKind = 'global' | 'app' | 'repo'

// Tag globs that retention and prune never remove, optionally limited to an app or repository.
export function ProtectedTagsCard() {
  const { t } = useTranslation('imageTags')
  const ids = useId()
  const { can } = useAbilities()
  const canWrite = can('write')
  const list = useProtectedTags()
  const add = useAddProtectedTag()
  const remove = useRemoveProtectedTag()
  const [kind, setKind] = useState<ScopeKind>('global')
  const [target, setTarget] = useState('')
  const [pattern, setPattern] = useState('')

  const scope = kind === 'global' ? GLOBAL_SCOPE : `${kind}:${target.trim()}`
  const ready =
    pattern.trim() !== '' && (kind === 'global' || target.trim() !== '')

  const onSubmit = (e: FormEvent) => {
    e.preventDefault()
    if (!canWrite || !ready) return
    add.mutate(
      { scope, pattern: pattern.trim() },
      {
        onSuccess: () => {
          setPattern('')
          setTarget('')
        },
      },
    )
  }

  const rows = list.data ?? []

  return (
    <section
      className="space-y-3 rounded-lg border p-4"
      aria-label={t('title')}
    >
      <div className="space-y-0.5">
        <h2 className="flex items-center gap-2 text-sm font-medium">
          <ShieldCheckGlassIcon
            className="size-5 text-tone-success"
            aria-hidden="true"
          />
          {t('title')}
        </h2>
        <p className="text-xs text-muted-foreground">{t('description')}</p>
      </div>

      {list.isPending ? (
        <p className="text-sm text-muted-foreground">{t('loading')}</p>
      ) : list.isError ? (
        <p role="alert" className="text-sm text-destructive">
          {list.error.message}
        </p>
      ) : rows.length === 0 ? (
        <p className="text-sm text-muted-foreground">{t('empty')}</p>
      ) : (
        <ul className="divide-y rounded-md border">
          {rows.map((r) => (
            <li
              key={`${r.scope}|${r.pattern}`}
              className="flex flex-wrap items-center gap-3 px-3 py-2 text-sm"
            >
              <code className="font-mono">{r.pattern}</code>
              <Badge variant={r.scope === GLOBAL_SCOPE ? 'info' : 'muted'}>
                {r.scope === GLOBAL_SCOPE ? t('scope.global') : r.scope}
              </Badge>
              {canWrite ? (
                <ConfirmAction
                  title={t('removeTitle', { pattern: r.pattern })}
                  consequences={[t('removeConsequence')]}
                  confirmLabel={t('remove')}
                  pending={remove.isPending}
                  error={remove.isError ? remove.error.message : null}
                  onOpenChange={() => {
                    remove.reset()
                  }}
                  onConfirm={(close) => {
                    remove.mutate(r, { onSuccess: close })
                  }}
                  trigger={(open) => (
                    <Button
                      type="button"
                      variant="ghost"
                      size="sm"
                      className="ml-auto"
                      aria-label={t('removeLabel', { pattern: r.pattern })}
                      onClick={open}
                    >
                      <TrashGlassIcon className="size-4" aria-hidden="true" />
                    </Button>
                  )}
                />
              ) : null}
            </li>
          ))}
        </ul>
      )}

      {canWrite ? (
        <form
          onSubmit={onSubmit}
          aria-label={t('addTitle')}
          className="flex flex-wrap items-end gap-2"
        >
          <div className="flex flex-col gap-1">
            <Label htmlFor={`${ids}-kind`}>{t('scope.label')}</Label>
            <NativeSelect
              id={`${ids}-kind`}
              value={kind}
              onChange={(e) => {
                setKind(e.target.value as ScopeKind)
              }}
            >
              <option value="global">{t('scope.global')}</option>
              <option value="app">{t('scope.app')}</option>
              <option value="repo">{t('scope.repo')}</option>
            </NativeSelect>
          </div>
          {kind === 'global' ? null : (
            <div className="flex min-w-40 flex-1 flex-col gap-1">
              <Label htmlFor={`${ids}-target`}>
                {kind === 'app' ? t('scope.appName') : t('scope.repoGlob')}
              </Label>
              <Input
                id={`${ids}-target`}
                value={target}
                placeholder={kind === 'app' ? t('phApp') : t('phRepo')}
                onChange={(e) => {
                  setTarget(e.target.value)
                }}
              />
            </div>
          )}
          <div className="flex min-w-40 flex-1 flex-col gap-1">
            <Label htmlFor={`${ids}-pattern`}>{t('pattern')}</Label>
            <Input
              id={`${ids}-pattern`}
              value={pattern}
              placeholder={t('phPattern')}
              onChange={(e) => {
                setPattern(e.target.value)
              }}
            />
          </div>
          <Button type="submit" size="sm" disabled={!ready || add.isPending}>
            {add.isPending ? t('adding') : t('add')}
          </Button>
        </form>
      ) : (
        <p className="text-xs text-muted-foreground">{t('needAbility')}</p>
      )}
      {add.isError ? (
        <p role="alert" className="text-sm text-destructive">
          {add.error.message}
        </p>
      ) : null}
    </section>
  )
}

// ref: c90df0f31e49
