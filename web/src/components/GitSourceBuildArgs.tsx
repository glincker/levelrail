import { useState, type FormEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Textarea } from '@/components/ui/textarea'
import { toast } from '@/components/ui/toast'
import { apiRequest } from '../lib/apiRequest'
import { gitSourceKeys } from '../queries/gitSources'
import { useApiMutation } from '../queries/useApiMutation'
import type { GitSourceResource } from '../types/gitSource'

function parseArgs(text: string): Record<string, string> {
  const out: Record<string, string> = {}
  for (const line of text.split('\n')) {
    const at = line.indexOf('=')
    if (at > 0) out[line.slice(0, at).trim()] = line.slice(at + 1)
  }
  return out
}

/** GitSourceBuildArgs edits what every build of the connected repository receives. */
export function GitSourceBuildArgs({
  app,
  source,
}: {
  app: string
  source: GitSourceResource
}) {
  const { t } = useTranslation('gitSource')
  const [args, setArgs] = useState(() =>
    Object.entries(source.build_args ?? {})
      .map(([k, v]) => `${k}=${v}`)
      .join('\n'),
  )
  const [secrets, setSecrets] = useState(
    (source.build_secret_names ?? []).join(', '),
  )
  const save = useApiMutation({
    fn: () =>
      apiRequest(
        `/api/v1/apps/${encodeURIComponent(app)}/git-source/build-args`,
        {
          method: 'PUT',
          body: {
            args: parseArgs(args),
            secret_names: secrets
              .split(',')
              .map((s) => s.trim())
              .filter((s) => s !== ''),
          },
          fallbackMessage: 'save build arguments failed',
        },
      ),
    invalidate: [gitSourceKeys.detail(app)],
  })

  const submit = (e: FormEvent) => {
    e.preventDefault()
    save.mutate(undefined, {
      onSuccess: () => {
        toast.add({ title: t('buildInputs.saved'), type: 'success' })
      },
      onError: (err) => {
        toast.add({
          title: t('buildInputs.failed'),
          description: err.message,
          type: 'error',
        })
      },
    })
  }

  return (
    <form className="space-y-2" onSubmit={submit}>
      <div className="space-y-1">
        <Label htmlFor="git-build-args">{t('buildInputs.args')}</Label>
        <Textarea
          id="git-build-args"
          rows={3}
          className="font-mono"
          placeholder="NODE_ENV=production"
          value={args}
          onChange={(e) => {
            setArgs(e.target.value)
          }}
        />
      </div>
      <div className="space-y-1">
        <Label htmlFor="git-build-secrets">{t('buildInputs.secrets')}</Label>
        <Input
          id="git-build-secrets"
          className="font-mono"
          placeholder="NPM_TOKEN"
          value={secrets}
          onChange={(e) => {
            setSecrets(e.target.value)
          }}
        />
        <p className="text-xs text-muted-foreground">{t('buildInputs.hint')}</p>
      </div>
      <Button type="submit" size="sm" disabled={save.isPending}>
        {t('buildInputs.save')}
      </Button>
    </form>
  )
}

// ref: 4dafe65bd0b4
