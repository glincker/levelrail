import { copyText } from '@/lib/clipboard'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useQuery } from '@tanstack/react-query'
import {
  CheckGlassIcon,
  CopyGlassIcon,
  KeyGlassIcon,
  ShieldCheckGlassIcon,
  TerminalGlassIcon,
} from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import {
  DialogDescription,
  DialogTitle,
  DialogTrigger,
} from '@/components/ui/dialog'
import { ModalHeader, ModalShell } from '@/components/ui/modal-shell'
import { useBrand } from '../hooks/useBrand'
import { loginOptionsQueryOptions } from '../queries/signIn'
import {
  clientLongName,
  isContainerInstall,
  recoveryCommand,
  usernameArg,
} from '../lib/cliCommand'
import { ContainerNameHint } from './ContainerNameHint'

interface Route {
  id: 'password' | 'twofactor' | 'token' | 'vm.app' | 'vm.terminal'
  icon: typeof KeyGlassIcon
  commands: string[]
}

export function CopyLine({ value }: { value: string }) {
  const { t } = useTranslation('common')
  const [copied, setCopied] = useState(false)
  return (
    <div className="flex items-center gap-2 rounded-md bg-muted px-3 py-2">
      <code className="min-w-0 flex-1 overflow-x-auto font-mono text-xs text-foreground">
        {value}
      </code>
      <Button
        type="button"
        size="icon-sm"
        variant="ghost"
        aria-label={t('lockedOut.copy')}
        onClick={() => {
          void copyText(value, () => {
            setCopied(true)
            window.setTimeout(() => {
              setCopied(false)
            }, 1500)
          })
        }}
      >
        {copied ? (
          <CheckGlassIcon size="1.4em" aria-hidden="true" />
        ) : (
          <CopyGlassIcon size="1.4em" aria-hidden="true" />
        )}
      </Button>
    </div>
  )
}

/** LockedOutDialog keeps the host recovery commands behind a link instead of printing them on the sign-in page. */
export function LockedOutDialog({ username }: { username?: string }) {
  const { t } = useTranslation('common')
  const brand = useBrand()
  const options = useQuery(loginOptionsQueryOptions()).data
  const localVM = options?.local_vm === true
  const installKind = options?.install_kind
  const who = usernameArg(username)
  const run = (args: string) =>
    recoveryCommand(brand, args, localVM, installKind)
  const serverRoutes: Route[] = [
    {
      id: 'password',
      icon: KeyGlassIcon,
      commands: [run(`recover-admin ${who}`)],
    },
    {
      id: 'twofactor',
      icon: KeyGlassIcon,
      commands: [run(`recover-admin ${who} --reset-2fa`)],
    },
    {
      id: 'token',
      icon: ShieldCheckGlassIcon,
      commands: [run('emergency-token --ttl 1h')],
    },
  ]
  // Inside the Mac app's VM the host commands only work from a guest shell.
  const vmRoutes: Route[] = [
    { id: 'vm.app', icon: KeyGlassIcon, commands: [] },
    {
      id: 'vm.terminal',
      icon: TerminalGlassIcon,
      commands: [
        `${clientLongName(brand)} vm shell`,
        run(`recover-admin ${who}`),
      ],
    },
  ]
  const routes = localVM ? vmRoutes : serverRoutes

  return (
    <ModalShell
      size="md"
      trigger={
        <DialogTrigger
          render={
            <button
              type="button"
              className="inline-flex min-h-8 items-center text-xs text-muted-foreground underline underline-offset-4 hover:text-foreground"
            />
          }
        >
          {t('lockedOut.link')}
        </DialogTrigger>
      }
      focusBody
    >
      <div className="grid gap-4">
        <ModalHeader>
          <DialogTitle>
            {t(localVM ? 'lockedOut.vm.title' : 'lockedOut.title')}
          </DialogTitle>
          <DialogDescription>
            {t(localVM ? 'lockedOut.vm.description' : 'lockedOut.description')}
          </DialogDescription>
        </ModalHeader>
        <ol className="space-y-3">
          {routes.map((r, i) => (
            <li
              key={r.id}
              className="space-y-2 rounded-lg border border-border p-3"
            >
              <div className="flex items-start gap-3">
                <span className="flex size-7 shrink-0 items-center justify-center rounded-md bg-muted text-muted-foreground">
                  <r.icon className="size-5" aria-hidden="true" />
                </span>
                <div className="min-w-0">
                  <p className="text-sm font-medium text-foreground">
                    {i + 1}. {t(`lockedOut.routes.${r.id}.title`)}
                  </p>
                  <p className="text-xs text-muted-foreground">
                    {t(`lockedOut.routes.${r.id}.body`)}
                  </p>
                </div>
              </div>
              {r.commands.map((c) => (
                <CopyLine key={c} value={c} />
              ))}
            </li>
          ))}
        </ol>
        {isContainerInstall(installKind) ? (
          <ContainerNameHint kind={installKind} />
        ) : null}
        <p className="text-xs text-muted-foreground">
          {localVM ? null : t('lockedOut.approvalNote')}
          {brand.DocsURL ? (
            <>
              {' '}
              <a
                href={`${brand.DocsURL}/emergency-access`}
                target="_blank"
                rel="noreferrer"
                className="underline"
              >
                {t('loginHelp.emergencyDocs')}
              </a>
            </>
          ) : null}
        </p>
      </div>
    </ModalShell>
  )
}
