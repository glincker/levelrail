import { useState, type FormEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { ConfirmAction } from '@/components/ui/confirm-action'
import { Input } from '@/components/ui/input'
import { Skeleton } from '@/components/ui/skeleton'
import { useAbilities } from '@/hooks/useAbilities'
import { aliasProblem, normalizeAlias } from '../lib/appAliases'
import { useAppAliases, useSetAppAliases } from '../queries/appAliases'

const PROBLEM_KEYS = {
  empty: 'problems.empty',
  wildcard: 'problems.wildcard',
  label: 'problems.label',
  duplicate: 'problems.duplicate',
} as const

// Extra internal DNS names an app answers to on shared networks.
export function AppAliasesCard({ appName }: Readonly<{ appName: string }>) {
  const { t } = useTranslation('appAliases')
  const { can } = useAbilities()
  const canWrite = can('write')
  const query = useAppAliases(appName)
  const save = useSetAppAliases(appName)
  const [draft, setDraft] = useState('')
  const [removeError, setRemoveError] = useState<string | null>(null)
  const aliases = query.data?.aliases ?? []
  const problem = draft.trim() ? aliasProblem(draft, aliases) : null

  const add = (e: FormEvent) => {
    e.preventDefault()
    if (!draft.trim() || problem) return
    save.mutate([...aliases, normalizeAlias(draft)], {
      onSuccess: () => setDraft(''),
    })
  }

  return (
    <Card>
      <CardHeader className="flex flex-row flex-wrap items-center gap-2">
        <CardTitle className="text-base">{t('title')}</CardTitle>
        <span className="text-sm text-muted-foreground">
          {t('description')}
        </span>
      </CardHeader>
      <CardContent className="space-y-3">
        {query.isLoading ? <Skeleton className="h-8 w-full" /> : null}
        {query.error ? (
          <p role="alert" className="text-sm text-destructive">
            {query.error.message}
          </p>
        ) : null}
        {query.data && aliases.length === 0 ? (
          <p className="text-sm text-muted-foreground">{t('empty')}</p>
        ) : null}
        <ul className="flex flex-wrap gap-2">
          {aliases.map((name) => (
            <li key={name} className="flex items-center gap-1">
              <Badge variant="outline" className="font-mono">
                {name}
              </Badge>
              {canWrite ? (
                <ConfirmAction
                  title={t('removeTitle', { name })}
                  consequences={[t('removeConsequence')]}
                  confirmLabel={t('remove')}
                  pendingLabel={t('removing')}
                  pending={save.isPending}
                  error={removeError}
                  onOpenChange={() => {
                    save.reset()
                    setRemoveError(null)
                  }}
                  onConfirm={(close) => {
                    save.mutate(
                      aliases.filter((a) => a !== name),
                      {
                        onSuccess: close,
                        onError: (e) => setRemoveError(e.message),
                      },
                    )
                  }}
                  trigger={(open) => (
                    <Button
                      type="button"
                      size="sm"
                      variant="ghost"
                      aria-label={t('removeTitle', { name })}
                      onClick={open}
                    >
                      {t('remove')}
                    </Button>
                  )}
                />
              ) : null}
            </li>
          ))}
        </ul>
        {canWrite ? (
          <form onSubmit={add} className="flex flex-wrap items-start gap-2">
            <div className="min-w-48 flex-1 space-y-1">
              <Input
                value={draft}
                onChange={(e) => setDraft(e.target.value)}
                placeholder={t('placeholder')}
                aria-label={t('placeholder')}
                aria-invalid={problem ? true : undefined}
                className="h-8 font-mono text-sm"
              />
              {problem ? (
                <p role="alert" className="text-xs text-destructive">
                  {t(PROBLEM_KEYS[problem])}
                </p>
              ) : null}
            </div>
            <Button
              type="submit"
              size="sm"
              disabled={!draft.trim() || problem !== null || save.isPending}
            >
              {save.isPending ? t('adding') : t('add')}
            </Button>
          </form>
        ) : null}
        {save.error && !removeError ? (
          <p role="alert" className="text-sm text-destructive">
            {save.error.message}
          </p>
        ) : null}
      </CardContent>
    </Card>
  )
}

// ref: dfd948fbcbac
