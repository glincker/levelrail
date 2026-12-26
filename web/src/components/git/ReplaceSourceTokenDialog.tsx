import { useState, type FormEvent } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import { toast } from '@/components/ui/toast'
import { useApiMutation } from '../../queries/useApiMutation'
import { gitHealthKeys } from '../../queries/gitSourceHealth'
import { gitSourceKeys, updateGitSource } from '../../queries/gitSources'

// Only the token is sent, so every other source setting stays as stored.
export function ReplaceSourceTokenDialog({
  app,
  onClose,
}: Readonly<{ app: string; onClose: () => void }>) {
  const { t } = useTranslation('gitRepos')
  const [token, setToken] = useState('')
  const save = useApiMutation({
    meta: { errorToast: false },
    fn: (value: string) => updateGitSource(app, { token: value }),
    invalidate: [gitSourceKeys.detail(app), gitHealthKeys.all],
    onSuccess: () => {
      toast.add({ title: t('token.saved'), type: 'success' })
      onClose()
    },
  })

  function submit(e: FormEvent) {
    e.preventDefault()
    if (token.trim()) save.mutate(token.trim())
  }

  return (
    <ModalShell
      open
      onOpenChange={(open) => {
        if (!open) onClose()
      }}
      size="sm"
      keepOpenOnOutsidePress
      title={t('token.title')}
      subtitle={t('token.subtitle', { app })}
    >
      <form onSubmit={submit} className="space-y-3">
        <div className="space-y-1">
          <Label htmlFor="replace-git-token">{t('token.label')}</Label>
          <Input
            id="replace-git-token"
            type="password"
            autoComplete="off"
            value={token}
            onChange={(e) => {
              setToken(e.target.value)
            }}
          />
          <p className="text-xs text-muted-foreground">{t('token.hint')}</p>
        </div>
        {save.isError ? (
          <p role="alert" className="text-sm text-tone-danger">
            {save.error.message}
          </p>
        ) : null}
        <ModalFooter>
          <Button type="button" variant="outline" onClick={onClose}>
            {t('token.cancel')}
          </Button>
          <Button type="submit" disabled={save.isPending || !token.trim()}>
            {save.isPending ? t('token.saving') : t('token.save')}
          </Button>
        </ModalFooter>
      </form>
    </ModalShell>
  )
}

// ref: 847ce4b0954f
