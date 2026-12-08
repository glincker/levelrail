import { Suspense, type ReactNode } from 'react'
import { CardSkeleton } from '@/components/ui/card-skeleton'
import {
  Sheet,
  SheetContent,
  SheetDescription,
  SheetHeader,
  SheetTitle,
} from '@/components/ui/sheet'
import { cn } from '@/lib/utils'
import { useMediaQuery } from '../../hooks/useMediaQuery'
import type { SettingValues } from '../../lib/settingCommands'
import { StatusPill } from '../kit/StatusPill'
import { CommandTabs, type CommandSource } from './CommandTabs'
import type { SettingValueChip } from './SettingIndexRow'
import { settingRowId } from './settingRowId'

export type SettingSheetProps = CommandSource & {
  open: boolean
  onClose: () => void
  title: string
  help: string
  value?: SettingValueChip | null
  values?: SettingValues
  /** Room for pipeline files and other long content. */
  wide?: boolean
  /** The card; may be lazy. */
  children: ReactNode
}

export function SettingSheet(props: SettingSheetProps) {
  const {
    open,
    onClose,
    settingId,
    title,
    help,
    value,
    values,
    wide = false,
    children,
  } = props
  const source: CommandSource =
    props.commands === undefined
      ? { settingId: props.settingId, app: props.app }
      : { settingId: props.settingId, commands: props.commands }
  const side = useMediaQuery('(min-width: 640px)') ? 'right' : 'bottom'
  return (
    <Sheet
      open={open}
      onOpenChange={(next) => {
        if (!next) onClose()
      }}
    >
      <SheetContent
        side={side}
        // A deep link has no trigger, so focus goes to the setting's row.
        finalFocus={() =>
          document.getElementById(settingRowId(settingId)) ?? true
        }
        className={cn(
          'gap-0 overflow-y-auto',
          wide
            ? 'data-[side=right]:sm:max-w-2xl'
            : 'data-[side=right]:sm:max-w-xl',
        )}
      >
        <SheetHeader>
          <SheetTitle>{title}</SheetTitle>
          {value ? (
            <span>
              <StatusPill tone={value.tone} label={value.label} size="sm" />
            </span>
          ) : null}
          <SheetDescription>{help}</SheetDescription>
        </SheetHeader>
        <div className="px-4 pb-4">
          <CommandTabs
            key={settingId}
            {...source}
            title={title}
            values={values}
          >
            <Suspense fallback={<CardSkeleton titleWidth="w-40" rows={3} />}>
              {children}
            </Suspense>
          </CommandTabs>
        </div>
      </SheetContent>
    </Sheet>
  )
}

// ref: b95641577c21
