import { useState } from 'react'
import { Link } from '@tanstack/react-router'
import { useQueryClient } from '@tanstack/react-query'
import { useTranslation } from 'react-i18next'
import { Button, buttonVariants } from '@/components/ui/button'
import { DialogDescription, DialogTitle } from '@/components/ui/dialog'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import {
  ModalFooter,
  ModalHeader,
  ModalShell,
} from '@/components/ui/modal-shell'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { toast } from '@/components/ui/toast'
import { useAbilities } from '@/hooks/useAbilities'
import { offerRestart } from '@/lib/offerRestart'
import { useAppListOptional } from '../../../queries/apps'
import { useConnectDatabaseApp } from '../../../queries/databaseLinks'

export function ConnectAppDialog({
  database,
  onOpenChange,
}: Readonly<{
  database: string
  onOpenChange: (open: boolean) => void
}>) {
  const { t } = useTranslation('dbOverview')
  const queryClient = useQueryClient()
  const { can } = useAbilities()
  const allowed = can('write')
  const apps = useAppListOptional(allowed)
  const connect = useConnectDatabaseApp(database)
  const [app, setApp] = useState('')
  const [envVar, setEnvVar] = useState('')
  const names = (apps.data ?? []).map((a) => a.name)
  const noApps = apps.isSuccess && names.length === 0
  // Mirrors defaultConnectionEnvVar in internal/api/apps_connections.go.
  const defaultEnvVar = `${database
    .toUpperCase()
    .replace(/[^A-Z0-9_]+/g, '_')
    .replace(/^_+|_+$/g, '')}_DATABASE_URL`

  function submit() {
    connect.mutate(
      { app, envVar: envVar.trim() || undefined },
      {
        onSuccess: (link) => {
          onOpenChange(false)
          const title = t('appConnected', {
            app: link.app,
            env: link.env_var,
          })
          // Restarting needs its own ability.
          if (can('deploy')) void offerRestart(queryClient, link.app, title)
          else toast.add({ title, type: 'success' })
        },
      },
    )
  }

  return (
    <ModalShell open onOpenChange={onOpenChange} size="md" focusBody>
      <form
        className="grid gap-4"
        onSubmit={(e) => {
          e.preventDefault()
          if (app) submit()
        }}
      >
        <ModalHeader>
          <DialogTitle>{t('appDialogTitle')}</DialogTitle>
          <DialogDescription>{t('appDialogBody')}</DialogDescription>
        </ModalHeader>
        {!allowed ? (
          <p className="text-sm text-muted-foreground">{t('appNoAccess')}</p>
        ) : noApps ? (
          <p className="text-sm text-muted-foreground">{t('appNone')}</p>
        ) : (
          <>
            <div className="space-y-1.5">
              <Label htmlFor="connect-app">{t('appPick')}</Label>
              <Select
                value={app || null}
                onValueChange={(v) => {
                  setApp(v ?? '')
                  connect.reset()
                }}
              >
                <SelectTrigger id="connect-app" className="w-full">
                  <SelectValue placeholder={t('appPickPlaceholder')} />
                </SelectTrigger>
                <SelectContent>
                  {names.map((n) => (
                    <SelectItem key={n} value={n}>
                      {n}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </div>
            <div className="space-y-1.5">
              <Label htmlFor="connect-env">{t('appEnvVar')}</Label>
              <Input
                id="connect-env"
                className="font-mono"
                placeholder={defaultEnvVar}
                value={envVar}
                onChange={(e) => {
                  setEnvVar(e.target.value)
                }}
              />
              <p className="text-xs text-muted-foreground">
                {t('appDialogEnv', { name: defaultEnvVar })}
              </p>
            </div>
          </>
        )}
        {apps.isError ? (
          <p role="alert" className="text-sm text-destructive">
            {apps.error.message}
          </p>
        ) : null}
        {connect.isError ? (
          <p role="alert" className="text-sm wrap-anywhere text-destructive">
            {connect.error.message}
          </p>
        ) : null}
        <ModalFooter>
          <Button
            type="button"
            variant="ghost"
            onClick={() => onOpenChange(false)}
          >
            {t('close')}
          </Button>
          {allowed && noApps ? (
            <Link to="/apps" className={buttonVariants()}>
              {t('appDialogLink')}
            </Link>
          ) : allowed ? (
            <Button type="submit" disabled={!app || connect.isPending}>
              {t('appConnect')}
            </Button>
          ) : null}
        </ModalFooter>
      </form>
    </ModalShell>
  )
}

// ref: 6012580cc406
