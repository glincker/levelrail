import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { CopyButton } from '@/components/ui/copy-button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { ModalShell } from '@/components/ui/modal-shell'
import { activeClient } from '../../lib/cliCommand'

// Anything else stays a placeholder, so the copied command is shell safe.
const HOSTNAME = /^[a-z0-9]([a-z0-9.-]*[a-z0-9])?$/i

/** Shows the CLI rename for a domain; the dashboard changes nothing here. */
export function RenameDomainDialog({
  app,
  domain,
  open,
  onOpenChange,
}: Readonly<{
  app: string
  domain: string
  open: boolean
  onOpenChange: (open: boolean) => void
}>) {
  const { t } = useTranslation('domains')
  const [next, setNext] = useState('')
  const name = next.trim()
  const command = `${activeClient()} domains rename ${app} ${domain} ${HOSTNAME.test(name) ? name : '<new>'} --dry-run`
  return (
    <ModalShell
      open={open}
      onOpenChange={onOpenChange}
      title={t('lifecycle.rename.title', { domain })}
      focusBody
    >
      <div className="space-y-3 text-sm">
        <p className="text-muted-foreground">{t('lifecycle.rename.body')}</p>
        <div className="space-y-1">
          <Label htmlFor="rename-domain-new">
            {t('lifecycle.rename.newLabel')}
          </Label>
          <Input
            id="rename-domain-new"
            value={next}
            autoComplete="off"
            spellCheck={false}
            onChange={(e) => {
              setNext(e.target.value)
            }}
          />
        </div>
        <code className="block rounded-md border border-input bg-background p-2 text-xs break-all">
          {command}
        </code>
        <p className="text-muted-foreground">{t('lifecycle.rename.dryRun')}</p>
        <CopyButton value={command}>{t('lifecycle.rename.copy')}</CopyButton>
      </div>
    </ModalShell>
  )
}

// ref: d76da8780f0a
