import { copyText } from '@/lib/clipboard'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { CheckGlassIcon, CopyGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import {
  Sheet,
  SheetContent,
  SheetDescription,
  SheetFooter,
  SheetHeader,
  SheetTitle,
} from '@/components/ui/sheet'
import type { TunnelRun } from '../../../queries/cloudflareTunnels'

const KINDS = ['docker', 'systemd', 'levelrail'] as const

function Snippet({
  kind,
  text,
}: Readonly<{ kind: (typeof KINDS)[number]; text: string }>) {
  const { t } = useTranslation('cloudflareHub')
  const [copied, setCopied] = useState(false)
  const copy = () => {
    void copyText(text, () => setCopied(true))
  }
  return (
    <section className="grid gap-1">
      <div className="flex items-center justify-between gap-2">
        <h3 className="text-xs font-medium">{t(`tunnels.run.${kind}`)}</h3>
        <Button type="button" size="sm" variant="ghost" onClick={copy}>
          {copied ? <CheckGlassIcon /> : <CopyGlassIcon />}
          {copied ? t('copied') : t('tunnels.run.copy')}
        </Button>
      </div>
      <pre className="overflow-x-auto rounded-lg bg-muted p-2 font-mono text-xs break-all whitespace-pre-wrap">
        {text}
      </pre>
    </section>
  )
}

// The token lives only in this component's props; closing drops it.
export function RunSheet({
  run,
  name,
  onClose,
}: Readonly<{ run: TunnelRun; name: string; onClose: () => void }>) {
  const { t } = useTranslation('cloudflareHub')
  return (
    <Sheet open onOpenChange={(o) => !o && onClose()}>
      <SheetContent className="overflow-y-auto sm:max-w-xl">
        <SheetHeader>
          <SheetTitle>{t('tunnels.run.title', { name })}</SheetTitle>
          <SheetDescription>{t('tunnels.run.body')}</SheetDescription>
        </SheetHeader>
        <div className="grid gap-3 px-4 pb-4">
          <p
            role="alert"
            className="rounded-lg bg-tone-warning-soft p-2 text-xs text-tone-warning"
          >
            {t('tunnels.run.shownOnce')}
          </p>
          {KINDS.map((k) => (
            <Snippet key={k} kind={k} text={run[k]} />
          ))}
        </div>
        <SheetFooter className="flex-row justify-end">
          <Button type="button" onClick={onClose}>
            {t('tunnels.run.done')}
          </Button>
        </SheetFooter>
      </SheetContent>
    </Sheet>
  )
}

// ref: 03e8e963a627
