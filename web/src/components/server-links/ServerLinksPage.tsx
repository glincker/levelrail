import { useState } from 'react'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import {
  LinkGlassIcon,
  PlusGlassIcon,
  TriangleAlertGlassIcon,
} from '@thesvg/ui-react'
import { Alert, AlertDescription, AlertTitle } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { ApiErrorAlert } from '../ApiErrorAlert'
import { PageBanner } from '../PageBanner'
import { useProjectListOptional } from '../../queries/projects'
import {
  useResumeServerLink,
  useRevokeServerLink,
  useServerLinks,
  useSuspendServerLink,
  type ServerLink,
} from '../../queries/serverLinks'
import { AcceptDialog } from './AcceptDialog'
import { AccessDialog } from './AccessDialog'
import { InviteDialog } from './InviteDialog'
import { LinkRow, type LinkAction } from './LinkRow'
import { PairingDialog } from './PairingDialog'
import { blockerOf, sortLinks, type Blocker } from './serverLinksModel'
import { shownError, useStepUp } from './useStepUp'

type Open =
  | { kind: 'invite' }
  | { kind: 'accept' }
  | { kind: 'compare'; id: string }
  | { kind: 'access'; link: ServerLink }
  | { kind: 'revoke'; link: ServerLink }

function BlockedNotice({
  blocker,
  reason,
}: Readonly<{ blocker: Blocker; reason?: string }>) {
  const { t } = useTranslation('serverLinks')
  return (
    <Alert variant="warning" role="status">
      <TriangleAlertGlassIcon aria-hidden="true" />
      <AlertTitle>{t(`blocked.${blocker}.title`)}</AlertTitle>
      <AlertDescription>
        {blocker === 'other' ? reason : t(`blocked.${blocker}.body`)}{' '}
        {blocker === 'off' ? (
          <Link
            to="/settings/security-runtime"
            search={{ category: 'security', q: 'linking.enabled' }}
          >
            {t('blocked.off.action')}
          </Link>
        ) : null}
      </AlertDescription>
    </Alert>
  )
}

export function ServerLinksPage() {
  const { t } = useTranslation('serverLinks')
  const list = useServerLinks()
  const projects = useProjectListOptional()
  const suspend = useSuspendServerLink()
  const resume = useResumeServerLink()
  const revoke = useRevokeServerLink()
  const stepUp = useStepUp()
  const [open, setOpen] = useState<Open | null>(null)

  const data = list.data
  const blocker = data ? blockerOf(data) : null
  const cannotAdd = !data || blocker !== null
  const links = sortLinks(data?.links ?? [])
  const close = () => setOpen(null)
  const projectName = (id: string) =>
    projects.data?.find((p) => p.id === id)?.name ?? id

  const resumeLink = (id: string) => {
    resume.mutate(id, { onError: stepUp.onError(() => resumeLink(id)) })
  }
  const act = (action: LinkAction, link: ServerLink) => {
    if (action === 'compare') setOpen({ kind: 'compare', id: link.id })
    else if (action === 'access') setOpen({ kind: 'access', link })
    else if (action === 'revoke') {
      revoke.reset()
      setOpen({ kind: 'revoke', link })
    } else if (action === 'suspend') suspend.mutate(link.id)
    else resumeLink(link.id)
  }
  const resumeError = shownError(resume.error)
  const removal =
    open?.kind === 'revoke' && open.link.state === 'pending'
      ? 'withdraw'
      : 'revoke'

  return (
    <div className="mx-auto flex w-full max-w-(--glinr-content-max) min-w-0 flex-col gap-(--glinr-page-gap)">
      <PageBanner
        size="compact"
        titleKey="serverLinks:title"
        descriptionKey="serverLinks:description"
        action={
          <div className="flex flex-wrap gap-2">
            <Button
              variant="outline"
              disabled={cannotAdd}
              onClick={() => setOpen({ kind: 'accept' })}
            >
              <LinkGlassIcon className="size-4" aria-hidden="true" />
              {t('accept.open')}
            </Button>
            <Button
              disabled={cannotAdd}
              onClick={() => setOpen({ kind: 'invite' })}
            >
              <PlusGlassIcon className="size-4" aria-hidden="true" />
              {t('invite.open')}
            </Button>
          </div>
        }
      />

      {blocker ? (
        <BlockedNotice blocker={blocker} reason={data?.reason} />
      ) : null}
      {list.error ? <ApiErrorAlert error={list.error} /> : null}
      {resumeError ? (
        <Alert variant="destructive" role="alert">
          <AlertDescription>{resumeError}</AlertDescription>
        </Alert>
      ) : null}

      {list.isPending ? (
        <p role="status" className="text-sm text-muted-foreground">
          {t('loading')}
        </p>
      ) : links.length > 0 ? (
        <ul className="glinr-surface divide-y divide-border">
          {links.map((link) => (
            <LinkRow
              key={link.id}
              link={link}
              projectName={projectName}
              blocked={blocker !== null}
              onAction={act}
            />
          ))}
        </ul>
      ) : data ? (
        <div className="glinr-surface space-y-3 p-(--glinr-card-pad)">
          <p className="text-sm font-medium">{t('empty.title')}</p>
          <ol className="grid gap-3 text-sm text-muted-foreground sm:grid-cols-3">
            {(['one', 'two', 'three'] as const).map((step, i) => (
              <li key={step} className="flex gap-2">
                <span
                  aria-hidden="true"
                  className="flex size-6 shrink-0 items-center justify-center rounded-full bg-muted text-xs font-semibold text-foreground"
                >
                  {i + 1}
                </span>
                {t(`empty.${step}`)}
              </li>
            ))}
          </ol>
        </div>
      ) : null}

      {open?.kind === 'invite' ? (
        <InviteDialog
          onClose={close}
          onCompare={(id) => setOpen({ kind: 'compare', id })}
        />
      ) : null}
      {open?.kind === 'accept' ? (
        <AcceptDialog
          onClose={close}
          onCompare={(id) => setOpen({ kind: 'compare', id })}
        />
      ) : null}
      {open?.kind === 'compare' ? (
        <PairingDialog link={{ id: open.id }} onClose={close} />
      ) : null}
      {open?.kind === 'access' ? (
        <AccessDialog link={open.link} onClose={close} />
      ) : null}
      {open?.kind === 'revoke' ? (
        <ConfirmDialog
          open
          onOpenChange={(next) => {
            if (!next) close()
          }}
          tone="destructive"
          title={t(`${removal}.title`, { name: open.link.name })}
          description={t(`${removal}.body`)}
          confirmLabel={t(
            removal === 'withdraw' ? 'action.cancelInvite' : 'action.revoke',
          )}
          cancelLabel={t(removal === 'withdraw' ? 'withdraw.keep' : 'cancel')}
          pending={revoke.isPending}
          error={revoke.error?.message}
          onConfirm={() => revoke.mutate(open.link.id, { onSuccess: close })}
        />
      ) : null}
      {stepUp.dialog}
    </div>
  )
}

// ref: b9f0bd72010b
