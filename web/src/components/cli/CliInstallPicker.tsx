import type { ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { TerminalBlock } from '@/components/ui/terminal-block'
import { PlatformMark } from '../PlatformMark'
import type { DesktopOS } from '../../lib/clientPlatform'
import { installCommand, installOrder } from './cliPlatform'

export function CliInstallPicker({
  selected,
  onSelect,
  heading,
  aside,
  comment = true,
}: {
  selected: DesktopOS
  onSelect: (os: DesktopOS) => void
  /** Shares the row of the OS choices, to save height. */
  heading?: ReactNode
  aside?: ReactNode
  comment?: boolean
}) {
  const { t } = useTranslation(['signIn', 'common'], { useSuspense: false })
  const windows = selected === 'windows'
  return (
    <div className="min-w-0 space-y-1.5">
      <div className="flex flex-wrap items-center gap-x-3 gap-y-1.5">
        {heading}
        <div
          role="group"
          aria-label={t('common:platform.choose')}
          className="flex flex-wrap gap-1.5"
        >
          {installOrder().map((os) => (
            <Button
              key={os}
              type="button"
              size="xs"
              variant={os === selected ? 'secondary' : 'ghost'}
              aria-pressed={os === selected}
              onClick={() => {
                onSelect(os)
              }}
            >
              <PlatformMark os={os} className="size-3.5" />
              {t(`common:platform.os.${os}`)}
            </Button>
          ))}
        </div>
        {aside ? <div className="ml-auto">{aside}</div> : null}
      </div>
      <TerminalBlock
        label={t('signIn:cliModal.install.label')}
        prompt={windows ? '>' : '$'}
        wrap
        lines={[
          ...(comment
            ? [
                {
                  kind: 'comment' as const,
                  text: t(
                    windows
                      ? 'signIn:cliModal.install.commentWindows'
                      : 'signIn:cliModal.install.comment',
                  ),
                },
              ]
            : []),
          { kind: 'command', text: installCommand(selected) },
        ]}
      />
    </div>
  )
}

// ref: f8daf0e27a2a
