import { useState } from 'react'
import { Link, useNavigate } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { UnlinkGlassIcon } from '@thesvg/ui-react'
import { PageTemplate } from '@/components/shell/PageTemplate'
import { Banner } from '@/components/ui/banner'
import { Button } from '@/components/ui/button'
import { Card } from '@/components/ui/card'
import { CommandBlock } from '@/components/ui/code-block'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { Label } from '@/components/ui/label'
import { NativeSelect } from '@/components/ui/native-select'
import { Skeleton } from '@/components/ui/skeleton'
import { useAppListOptional } from '../../queries/apps'
import {
  useExternalApp,
  useExternalAppLogs,
  useReleaseExternalApp,
  useSetExternalAppProject,
  type ExternalApp,
} from '../../queries/externalApps'
import { CreateProjectSelect } from '../projects/CreateProjectSelect'
import { ExternalAppBackups } from './ExternalAppBackups'
import { ExternalAppControls, ExternalStatus } from './ExternalAppControls'
import { ExternalAppDomains } from './ExternalAppDomains'
import { ExternalAppNextSteps } from './ExternalAppNextSteps'

// Levelrail does not write the compose file, so the user pulls in its folder.
function ImageUpdate({
  image,
  service,
}: Readonly<{ image: string; service?: string }>) {
  const { t } = useTranslation('liftExternal')
  const command = service
    ? `docker compose pull ${service} && docker compose up -d ${service}`
    : `docker pull ${image}`
  return (
    <div className="space-y-1">
      <p className="font-medium">{t('newer')}</p>
      <p className="text-muted-foreground">
        {service ? t('composeHint') : t('pullHint')}
      </p>
      <CommandBlock code={command} />
    </div>
  )
}

function Containers({ app }: Readonly<{ app: ExternalApp }>) {
  const { t } = useTranslation('externalApps')
  const managed = useAppListOptional().data ?? []
  return (
    <Card className="gap-0 py-0">
      <h2 className="p-4 text-base font-semibold">{t('containers')}</h2>
      <ul className="border-t border-border text-sm">
        {(app.containers ?? []).map((c) => {
          const copy = managed.find((a) => a.image === c.image)
          const ports = (c.ports ?? []).filter((p) => p.host_port > 0)
          return (
            <li
              key={c.name}
              className="space-y-1 border-b border-border px-4 py-3 last:border-b-0"
            >
              <div className="flex flex-wrap items-center gap-2">
                <span className="font-medium break-all">{c.name}</span>
                <ExternalStatus status={c.state} />
                {c.health ? (
                  <span className="text-muted-foreground">{c.health}</span>
                ) : null}
              </div>
              <p className="font-mono break-all text-muted-foreground">
                {c.image}
              </p>
              {ports.length > 0 ? (
                <p className="font-mono text-muted-foreground">
                  {ports
                    .map(
                      (p) => `${p.host_port}:${p.container_port}/${p.protocol}`,
                    )
                    .join(', ')}
                </p>
              ) : null}
              {c.update?.available ? (
                <ImageUpdate
                  image={c.image}
                  service={app.compose_project ? c.service : undefined}
                />
              ) : null}
              {copy ? (
                <Link
                  to="/apps/$name"
                  params={{ name: copy.name }}
                  className="block text-muted-foreground underline"
                >
                  {t('duplicate', { name: copy.name })}
                </Link>
              ) : null}
            </li>
          )
        })}
      </ul>
    </Card>
  )
}

function Logs({ app }: Readonly<{ app: ExternalApp }>) {
  const { t } = useTranslation('externalApps')
  const names = (app.containers ?? [])
    .filter((c) => c.state !== 'missing')
    .map((c) => c.name)
  const [picked, setPicked] = useState('')
  const container = names.includes(picked) ? picked : (names[0] ?? '')
  const logs = useExternalAppLogs(app.name, container)
  if (container === '') return null
  return (
    <Card className="gap-3 p-4">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <h2 className="text-base font-semibold">{t('logs')}</h2>
        <div className="flex items-center gap-2">
          <Label htmlFor="external-app-container">{t('container')}</Label>
          <NativeSelect
            id="external-app-container"
            value={container}
            onChange={(e) => {
              setPicked(e.target.value)
            }}
          >
            {names.map((n) => (
              <option key={n} value={n}>
                {n}
              </option>
            ))}
          </NativeSelect>
        </div>
      </div>
      {logs.isError ? (
        <Banner variant="critical" title={logs.error.message} />
      ) : (
        <pre
          tabIndex={0}
          aria-label={t('logs')}
          className="max-h-96 overflow-auto rounded-md bg-muted p-3 font-mono text-xs break-all whitespace-pre-wrap"
        >
          {logs.isPending ? t('loading') : logs.data.logs || t('noLogs')}
        </pre>
      )}
    </Card>
  )
}

function Release({ name }: Readonly<{ name: string }>) {
  const { t } = useTranslation('externalApps')
  const navigate = useNavigate()
  const release = useReleaseExternalApp()
  const [open, setOpen] = useState(false)
  return (
    <>
      <Button
        size="sm"
        variant="outline"
        onClick={() => {
          setOpen(true)
        }}
      >
        <UnlinkGlassIcon size="1.4em" />
        {t('release')}
      </Button>
      <ConfirmDialog
        open={open}
        onOpenChange={setOpen}
        title={t('releaseTitle', { name })}
        description={t('releaseBody')}
        confirmLabel={t('release')}
        pending={release.isPending}
        error={release.error?.message}
        onConfirm={() => {
          release.mutate(name, {
            onSuccess: () => {
              void navigate({ to: '/apps' })
            },
          })
        }}
      />
    </>
  )
}

export function ExternalAppPage({ name }: Readonly<{ name: string }>) {
  const { t } = useTranslation('externalApps')
  const query = useExternalApp(name)
  const setProject = useSetExternalAppProject(name)
  const app = query.data
  return (
    <PageTemplate
      title={name}
      description={t('hint')}
      status={app ? <ExternalStatus status={app.status} /> : undefined}
      actions={
        app ? (
          <>
            <ExternalAppControls app={app} onPage />
            <Release name={name} />
          </>
        ) : undefined
      }
    >
      {query.isPending ? <Skeleton className="h-40 w-full rounded-lg" /> : null}
      {query.isError ? (
        <Banner variant="critical" title={query.error.message} />
      ) : null}
      {app ? (
        <div className="space-y-4">
          {app.status === 'missing' ? (
            <Banner variant="warning" title={t('missingTitle')}>
              {t('missingBody')}
            </Banner>
          ) : null}
          <ExternalAppNextSteps app={app} />
          <CreateProjectSelect
            id="external-app-project"
            value={app.project_id ?? ''}
            onChange={(id) => {
              setProject.mutate(id)
            }}
          />
          <Containers app={app} />
          <div id="external-domains">
            <ExternalAppDomains app={app} />
          </div>
          <div id="external-backups">
            <ExternalAppBackups name={name} />
          </div>
          <Logs app={app} />
        </div>
      ) : null}
    </PageTemplate>
  )
}
