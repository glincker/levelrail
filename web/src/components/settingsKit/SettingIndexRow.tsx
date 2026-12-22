import type { ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { ChevronRightGlassIcon } from '@thesvg/ui-react'
import { StatusPill } from '../kit/StatusPill'
import type { Tone } from '../kit/tone'
import {
  Tooltip,
  TooltipContent,
  TooltipTrigger,
} from '@/components/ui/tooltip'
import { settingRowId } from './settingRowId'
import { TruncatedText } from '@/components/ui/TruncatedText'

export interface SettingValueChip {
  label: string
  tone: Tone
}

export interface SettingIndexRowProps {
  id: string
  title: string
  description: string
  /** Undefined while the value loads; null when the setting has none. */
  value?: SettingValueChip | null
  icon?: ReactNode
  recommended?: boolean
  /** False when the row navigates instead of opening a sheet. */
  opensDialog?: boolean
  onOpen: () => void
}

export function SettingIndexRow({
  id,
  title,
  description,
  value,
  icon,
  recommended = false,
  opensDialog = true,
  onOpen,
}: SettingIndexRowProps) {
  const { t } = useTranslation('settingsKit')
  const hint = value
    ? t('row.hintWithValue', { value: value.label })
    : t('row.hint')
  return (
    <Tooltip>
      <TooltipTrigger
        render={
          <button
            type="button"
            id={settingRowId(id)}
            aria-haspopup={opensDialog ? 'dialog' : undefined}
            onClick={onOpen}
            className="flex min-h-11 w-full items-center gap-3 px-3 py-2 text-left hover:bg-muted/60 focus-visible:bg-muted/60 focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none focus-visible:ring-inset"
          />
        }
      >
        {icon ? (
          <span aria-hidden="true" className="inline-flex shrink-0">
            {icon}
          </span>
        ) : null}
        <span className="flex min-w-0 flex-1 flex-col gap-1 sm:flex-row sm:items-center sm:gap-3">
          <span className="min-w-0 flex-1">
            <span className="flex items-center gap-1.5 text-sm font-medium text-foreground">
              {title}
              {recommended ? (
                <>
                  <span
                    aria-hidden="true"
                    className="size-1.5 rounded-full bg-primary"
                  />
                  <span className="sr-only">{t('row.recommended')}</span>
                </>
              ) : null}
            </span>
            <TruncatedText
              as="span"
              text={description}
              className="block truncate text-xs text-muted-foreground"
            />
          </span>
          {value === undefined ? (
            <span className="text-xs text-muted-foreground">
              <span aria-hidden="true">...</span>
              <span className="sr-only">{t('row.loading')}</span>
            </span>
          ) : value ? (
            <span className="shrink-0 self-start sm:self-center">
              <StatusPill tone={value.tone} label={value.label} size="sm" />
            </span>
          ) : null}
        </span>
        <ChevronRightGlassIcon size="1.4em" aria-hidden="true" />
      </TooltipTrigger>
      <TooltipContent>{hint}</TooltipContent>
    </Tooltip>
  )
}

// ref: f9e8d552637e
