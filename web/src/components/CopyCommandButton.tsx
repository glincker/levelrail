import { useTranslation } from 'react-i18next'
import { TerminalGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import {
  Popover,
  PopoverContent,
  PopoverTrigger,
} from '@/components/ui/popover'
import { toast } from '@/components/ui/toast'
import { useCopyToClipboard } from '../hooks/useCopyToClipboard'
import type { CommandResult } from '../lib/createCommands'

/** CopyCommandButton shows a create form's CLI command before copying it. */
export function CopyCommandButton({
  command,
}: Readonly<{
  /** null while the form is not valid yet. */
  command: CommandResult | null
}>) {
  const { t } = useTranslation('common', { useSuspense: false })
  const { copy } = useCopyToClipboard()
  return (
    <Popover>
      <PopoverTrigger
        render={
          <Button
            type="button"
            variant="ghost"
            size="sm"
            disabled={command === null}
          />
        }
      >
        <TerminalGlassIcon size="1.4em" aria-hidden="true" />
        {t('createCommand.button')}
      </PopoverTrigger>
      <PopoverContent className="w-[min(32rem,90vw)]">
        {command && command.notes.length > 0 ? (
          <div className="text-xs text-muted-foreground">
            <p>{t('createCommand.notInCommand')}</p>
            <ul className="list-disc pl-4 break-words">
              {command.notes.map((note) => (
                <li key={`${note.key}:${note.detail ?? ''}`}>
                  {t(`createCommand.notes.${note.key}`, {
                    detail: note.detail,
                  })}
                </li>
              ))}
            </ul>
          </div>
        ) : null}
        {command?.command ? (
          <>
            <pre className="max-h-60 overflow-auto font-mono text-xs break-all whitespace-pre-wrap">
              {command.command}
            </pre>
            <Button
              type="button"
              size="sm"
              onClick={() => {
                copy(command.command ?? '')
                toast.add({
                  title: t('copyCommand.copiedCli'),
                  type: 'success',
                })
              }}
            >
              {t('createCommand.copy')}
            </Button>
          </>
        ) : null}
      </PopoverContent>
    </Popover>
  )
}

// ref: 79529146b5c8
