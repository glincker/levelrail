import { useId, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link } from '@tanstack/react-router'
import {
  BugGlassIcon,
  ExternalLinkGlassIcon,
  SendGlassIcon,
} from '@thesvg/ui-react'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@/components/ui/card'
import { EmptyState } from '@/components/ui/empty-state'
import { Field, FieldLabel } from '@/components/ui/field'
import { NativeSelect } from '@/components/ui/native-select'
import { RoleGate } from '@/components/ui/RoleGate'
import { Skeleton } from '@/components/ui/skeleton'
import { StatusBadge } from '@/components/ui/status-badge'
import { toast } from '@/components/ui/toast'
import { logoIdForIntegration } from '../../lib/brandLogos'
import {
  useAppTracking,
  useAttachTracking,
  useDetachTracking,
  useTestTracking,
  useTrackingProjects,
} from '../../queries/trackingServers'
import type { AppTracking, AppTrackingLink } from '../../types/trackingServers'
import { BrandLogoBadge } from '../BrandLogoBadge'
import { DisconnectConnectionDialog } from '../ConnectionCard'
import { ReleaseLine } from './ReleaseLine'

function LinkRow({
  appName,
  link,
}: {
  appName: string
  link: AppTrackingLink
}) {
  const { t } = useTranslation('errorTracking')
  const detach = useDetachTracking(appName)
  const test = useTestTracking(appName)
  const [open, setOpen] = useState(false)
  const latest = link.releases?.[0]
  const failed = (error: Error) => {
    toast.add({ title: error.message, type: 'error' })
  }

  return (
    <li className="flex flex-wrap items-start gap-3 py-2.5 first:pt-0 last:pb-0">
      <BrandLogoBadge
        logoId={logoIdForIntegration(link.provider)}
        className="size-6"
        fallback={<BugGlassIcon className="size-5" aria-hidden="true" />}
      />
      <div className="min-w-0 flex-1 space-y-1">
        <p className="flex flex-wrap items-center gap-2 text-sm font-medium text-foreground">
          {link.provider_name}
          {link.project_url ? (
            <a
              href={link.project_url}
              target="_blank"
              rel="noreferrer noopener"
              className="inline-flex items-center gap-1 font-normal text-primary underline underline-offset-4"
            >
              {link.project_name}
              <ExternalLinkGlassIcon className="size-3.5" aria-hidden="true" />
            </a>
          ) : null}
          {link.sends_events ? (
            <StatusBadge
              tone={
                link.event_error
                  ? 'danger'
                  : link.event_checked_at
                    ? 'success'
                    : 'neutral'
              }
              label={t(
                link.event_error
                  ? 'event.failed'
                  : link.event_checked_at
                    ? 'event.arrived'
                    : 'event.waiting',
              )}
            />
          ) : null}
        </p>
        {link.event_error ? (
          <p className="text-xs break-words text-tone-danger">
            {link.event_error}
          </p>
        ) : null}
        {latest ? (
          <ReleaseLine link={link} release={latest} />
        ) : (
          <p className="text-xs text-muted-foreground">{t('noReleases')}</p>
        )}
      </div>
      <div className="flex flex-wrap gap-2">
        {link.sends_events ? (
          <RoleGate ability="write:sensitive">
            <Button
              variant="outline"
              size="sm"
              disabled={test.isPending}
              onClick={() => {
                test.mutate(link.id, { onError: failed })
              }}
            >
              <SendGlassIcon className="size-4" aria-hidden="true" />
              {test.isPending ? t('event.sending') : t('event.send')}
            </Button>
          </RoleGate>
        ) : null}
        <DisconnectConnectionDialog
          open={open}
          onOpenChange={setOpen}
          title={t('detach.title', { name: link.provider_name })}
          description={t('detach.body', { app: appName })}
          pending={detach.isPending}
          actionLabel={t('detach.action')}
          pendingLabel={t('detach.pending')}
          onConfirm={() => {
            detach.mutate(link.id, { onError: failed })
          }}
        />
      </div>
    </li>
  )
}

function AttachRow({ appName, data }: { appName: string; data: AppTracking }) {
  const { t } = useTranslation('errorTracking')
  const id = useId()
  const attach = useAttachTracking(appName)
  const choices = data.connections ?? []
  const [picked, setPicked] = useState('')
  const [project, setProject] = useState('')
  const choice = choices.find((c) => c.id === picked) ?? choices[0]
  const pickProject = data.can_manage && (choice?.projects ?? false)
  const projects = useTrackingProjects(choice?.id ?? '', pickProject)
  if (!choice) return null

  return (
    <div className="space-y-3">
      <div className="flex flex-wrap items-end gap-3">
        <Field className="w-auto min-w-40 flex-1">
          <FieldLabel htmlFor={`${id}-server`}>{t('attach.server')}</FieldLabel>
          <NativeSelect
            id={`${id}-server`}
            value={choice.id}
            onChange={(e) => {
              setPicked(e.target.value)
              setProject('')
            }}
          >
            {choices.map((c) => (
              <option key={c.id} value={c.id}>
                {`${c.provider_name} (${c.name})`}
              </option>
            ))}
          </NativeSelect>
        </Field>
        {pickProject ? (
          <Field className="w-auto min-w-40 flex-1">
            <FieldLabel htmlFor={`${id}-project`}>
              {t('attach.project')}
            </FieldLabel>
            <NativeSelect
              id={`${id}-project`}
              value={project}
              onChange={(e) => {
                setProject(e.target.value)
              }}
            >
              <option value="">{t('attach.create', { app: appName })}</option>
              {(projects.data ?? []).map((p) => (
                <option key={p.id} value={p.slug}>
                  {p.name}
                </option>
              ))}
            </NativeSelect>
          </Field>
        ) : null}
        <RoleGate ability="write:sensitive">
          <Button
            disabled={attach.isPending}
            onClick={() => {
              attach.mutate(
                { connection_id: choice.id, project },
                {
                  onSuccess: (link) => {
                    toast.add({
                      title: t('attach.done', { name: link.provider_name }),
                      description: link.sends_events
                        ? t('attach.nextDeploy')
                        : undefined,
                      type: 'success',
                    })
                  },
                },
              )
            }}
          >
            {attach.isPending ? t('attach.pending') : t('attach.action')}
          </Button>
        </RoleGate>
      </div>
      {projects.isError ? (
        <Alert variant="destructive">
          <AlertDescription>{projects.error.message}</AlertDescription>
        </Alert>
      ) : null}
      {attach.isError ? (
        <Alert variant="destructive">
          <AlertDescription>{attach.error.message}</AlertDescription>
        </Alert>
      ) : null}
    </div>
  )
}

/** AppTrackingCard attaches an app to a connected error tracking or analytics server. */
export function AppTrackingCard({ appName }: { appName: string }) {
  const { t } = useTranslation('errorTracking')
  const query = useAppTracking(appName)
  const links = query.data?.links ?? []
  const choices = query.data?.connections ?? []

  return (
    <Card>
      <CardHeader>
        <CardTitle>{t('title')}</CardTitle>
      </CardHeader>
      <CardContent className="space-y-4">
        {query.isPending ? (
          <Skeleton className="h-10 w-full" />
        ) : query.isError ? (
          <Alert variant="destructive">
            <AlertDescription className="flex flex-wrap items-center gap-2">
              {query.error.message}
              <Button
                variant="outline"
                size="sm"
                onClick={() => {
                  void query.refetch()
                }}
              >
                {t('retry')}
              </Button>
            </AlertDescription>
          </Alert>
        ) : (
          <>
            {links.length > 0 ? (
              <ul className="divide-y divide-border">
                {links.map((l) => (
                  <LinkRow key={l.id} appName={appName} link={l} />
                ))}
              </ul>
            ) : null}
            {choices.length > 0 ? (
              <>
                {links.length === 0 ? (
                  <p className="text-sm text-muted-foreground">
                    {t('description')}
                  </p>
                ) : null}
                <AttachRow appName={appName} data={query.data} />
              </>
            ) : links.length === 0 ? (
              <EmptyState
                icon={<BugGlassIcon className="size-6" />}
                title={t('empty.title')}
                description={t(
                  query.data.can_manage ? 'empty.admin' : 'empty.member',
                )}
                action={
                  query.data.can_manage ? (
                    <Button size="sm" render={<Link to="/integrations" />}>
                      {t('servers.connect')}
                    </Button>
                  ) : undefined
                }
              />
            ) : null}
          </>
        )}
      </CardContent>
    </Card>
  )
}

// ref: f6bd41ddcca9
