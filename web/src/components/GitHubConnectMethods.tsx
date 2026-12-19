import { useState, type ReactElement, type ReactNode } from 'react'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import {
  KeyGlassIcon,
  LockGlassIcon,
  SocialGithubGlassIcon,
  WorkflowGlassIcon,
} from '@thesvg/ui-react'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { NativeSelect } from '@/components/ui/native-select'
import { BrandTile } from '@/components/BrandLogoBadge'
import { useAppListOptional } from '../queries/apps'

// Every option here ends in a flow that already exists; the per-app ones
// need an app picked first.
export function GitHubConnectMethods({
  canRegisterApp,
  onAddApp,
  onConnectManually,
}: Readonly<{
  canRegisterApp: boolean
  onAddApp: () => void
  onConnectManually: () => void
}>) {
  const { t } = useTranslation('settings')
  const apps = useAppListOptional()
  const names = (apps.data ?? []).map((a) => a.name)
  const [picked, setPicked] = useState('')
  const app = picked || names[0]

  return (
    <div className="space-y-3">
      <div className="flex flex-wrap items-center gap-3 rounded-lg border border-state-selected-border bg-state-selected p-4">
        <BrandTile
          name="github"
          label={t('gitConnectionsHub.hosts.github.name')}
          size="md"
        />
        <div className="min-w-0 flex-1">
          <p className="flex flex-wrap items-center gap-2 text-sm font-medium text-foreground">
            {t('githubConnect.app.title')}
            <Badge variant="success">{t('githubConnect.recommended')}</Badge>
          </p>
          <p className="text-xs text-muted-foreground">
            {t('githubConnect.app.body')}
          </p>
        </div>
        <Button
          type="button"
          variant="outline"
          size="sm"
          onClick={onConnectManually}
        >
          {t('githubConnect.app.manual')}
        </Button>
        <Button
          type="button"
          size="sm"
          disabled={!canRegisterApp}
          onClick={onAddApp}
        >
          <SocialGithubGlassIcon className="size-5" />
          {t('githubConnect.app.add')}
        </Button>
      </div>

      {names.length > 1 ? (
        <label className="flex items-center gap-2 text-xs text-muted-foreground">
          {t('githubConnect.appLabel')}
          <NativeSelect value={app} onChange={(e) => setPicked(e.target.value)}>
            {names.map((name) => (
              <option key={name} value={name}>
                {name}
              </option>
            ))}
          </NativeSelect>
        </label>
      ) : null}

      <div className="grid gap-3 sm:grid-cols-3">
        <Method
          icon={<LockGlassIcon className="size-7" />}
          title={t('githubConnect.token.title')}
          body={t('githubConnect.token.body')}
          action={t('githubConnect.token.action')}
          link={<Link to="/apps/new" />}
        />
        <Method
          icon={<KeyGlassIcon className="size-7" />}
          title={t('githubConnect.key.title')}
          body={t('githubConnect.key.body')}
          action={
            app ? t('githubConnect.key.action') : t('githubConnect.createApp')
          }
          link={
            app ? (
              <Link
                to="/apps/$name/source"
                params={{ name: app }}
                search={{ connect: true }}
              />
            ) : (
              <Link to="/apps/new" />
            )
          }
        />
        <Method
          icon={<WorkflowGlassIcon className="size-7" />}
          title={t('githubConnect.actions.title')}
          body={t('githubConnect.actions.body')}
          action={
            app
              ? t('githubConnect.actions.action')
              : t('githubConnect.createApp')
          }
          link={
            app ? (
              <Link
                to="/apps/$name/deploy-settings"
                params={{ name: app }}
                search={{ panel: 'ciDeploy' }}
              />
            ) : (
              <Link to="/apps/new" />
            )
          }
        />
      </div>
    </div>
  )
}

function Method({
  icon,
  title,
  body,
  action,
  link,
}: Readonly<{
  icon: ReactNode
  title: string
  body: string
  action: string
  link: ReactElement
}>) {
  return (
    <div className="flex flex-col items-start gap-2 rounded-lg border border-border p-4">
      {icon}
      <p className="text-sm font-medium text-foreground">{title}</p>
      <p className="flex-1 text-xs text-muted-foreground">{body}</p>
      <Button type="button" variant="outline" size="sm" render={link}>
        {action}
      </Button>
    </div>
  )
}

// ref: fa0f1b94f89d
