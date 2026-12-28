import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { useAbilities } from '@/hooks/useAbilities'
import {
  useDomainWellKnown,
  useSaveDomainWellKnown,
} from '@/queries/domainWellKnown'
import { extendSecurityTxt, isPgpSigned, oneYearFrom } from './securityTxt'
import { ActionError, type FixActionProps } from './shared'
import { useRefreshFeed } from './useRefreshFeed'

export function ExtendSecurityTxtAction({ feed }: FixActionProps) {
  const { can } = useAbilities()
  const app = feed.params?.app
  if (!app || !can('write:sensitive')) return null
  return <Extend app={app} domain={feed.subject} link={feed.link} />
}

function Extend({
  app,
  domain,
  link,
}: {
  app: string
  domain: string
  link: string
}) {
  const { t } = useTranslation('statusFix')
  // The file is only read once the button is used.
  const [expires, setExpires] = useState<string | null>(null)
  return (
    <>
      <Button
        size="sm"
        onClick={() => {
          setExpires(oneYearFrom(new Date()))
        }}
      >
        {t('securityTxt.button')}
      </Button>
      {expires ? (
        <Confirm
          app={app}
          domain={domain}
          link={link}
          expires={expires}
          onClose={() => {
            setExpires(null)
          }}
        />
      ) : null}
    </>
  )
}

function Confirm({
  app,
  domain,
  link,
  expires,
  onClose,
}: {
  app: string
  domain: string
  link: string
  expires: string
  onClose: () => void
}) {
  const { t } = useTranslation('statusFix')
  const files = useDomainWellKnown(app, domain)
  const save = useSaveDomainWellKnown(app, domain)
  const refresh = useRefreshFeed()
  const content = files.data?.files.find(
    (f) => f.kind === 'security.txt',
  )?.content

  if (content !== undefined && isPgpSigned(content)) {
    return (
      <p className="w-full text-xs text-muted-foreground">
        {t('securityTxt.signed')}{' '}
        <a className="underline" href={link}>
          {t('securityTxt.open')}
        </a>
      </p>
    )
  }
  if (content === undefined) return <ActionError error={files.error} />
  return (
    <ConfirmDialog
      open
      onOpenChange={(next) => {
        if (!next) onClose()
      }}
      title={t('securityTxt.title', { domain })}
      description={t('securityTxt.description', {
        date: expires.slice(0, 10),
      })}
      confirmLabel={t('securityTxt.confirm')}
      pending={save.isPending}
      error={save.error?.message}
      onConfirm={() => {
        save.mutate(
          {
            kind: 'security.txt',
            content: extendSecurityTxt(content, expires),
          },
          {
            onSuccess: () => {
              onClose()
              refresh()
            },
          },
        )
      }}
    />
  )
}

// ref: 4d0c163d6b21
