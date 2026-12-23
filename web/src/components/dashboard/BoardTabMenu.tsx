import { useTranslation } from 'react-i18next'
import {
  ArrowLeftGlassIcon,
  ArrowRightGlassIcon,
  ChevronDownGlassIcon,
  DownloadGlassIcon,
  EyeOffGlassIcon,
  PencilGlassIcon,
  TrashGlassIcon,
  TypeGlassIcon,
} from '@thesvg/ui-react'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu'
import { cn } from '@/lib/utils'

/** What the selected saved board allows; null on Start and Metrics. */
export interface BoardActions {
  editable: boolean
  editing: boolean
  busy: boolean
  onEdit: () => void
  onRename: () => void
  onExport: (format: 'yaml' | 'json') => void
  onDelete: () => void
}

/** The caret on the active tab. It lists only what applies to that tab and renders nothing when nothing does. */
export function BoardTabMenu({
  name,
  board,
  onMoveLeft,
  onMoveRight,
  onHide,
  className,
}: {
  name: string
  board: BoardActions | null
  onMoveLeft?: () => void
  onMoveRight?: () => void
  onHide?: () => void
  className?: string
}) {
  const { t } = useTranslation('dashboard')
  const arrange = Boolean(onMoveLeft || onMoveRight || onHide)
  if (!board && !arrange) return null
  return (
    <DropdownMenu>
      <DropdownMenuTrigger
        render={
          <button
            type="button"
            aria-label={t('tabs.actions', { name })}
            disabled={board?.busy}
            className={cn(
              'flex shrink-0 cursor-pointer items-center pr-2.5 pl-1 outline-none focus-visible:ring-2 focus-visible:ring-ring focus-visible:ring-inset',
              className,
            )}
          />
        }
      >
        <ChevronDownGlassIcon size="1.2em" aria-hidden="true" />
      </DropdownMenuTrigger>
      <DropdownMenuContent align="start">
        {board?.editable ? (
          <>
            <DropdownMenuItem onClick={board.onEdit}>
              <PencilGlassIcon size="1.4em" aria-hidden="true" />
              {board.editing ? t('manage.doneEditing') : t('manage.edit')}
            </DropdownMenuItem>
            <DropdownMenuItem onClick={board.onRename}>
              <TypeGlassIcon size="1.4em" aria-hidden="true" />
              {t('manage.rename')}
            </DropdownMenuItem>
          </>
        ) : null}
        {board ? (
          <>
            <DropdownMenuItem onClick={() => board.onExport('yaml')}>
              <DownloadGlassIcon size="1.4em" aria-hidden="true" />
              {t('manage.exportYaml')}
            </DropdownMenuItem>
            <DropdownMenuItem onClick={() => board.onExport('json')}>
              <DownloadGlassIcon size="1.4em" aria-hidden="true" />
              {t('manage.export')}
            </DropdownMenuItem>
          </>
        ) : null}
        {board && arrange ? <DropdownMenuSeparator /> : null}
        {onMoveLeft ? (
          <DropdownMenuItem onClick={onMoveLeft}>
            <ArrowLeftGlassIcon size="1.4em" aria-hidden="true" />
            {t('tabs.moveLeft')}
          </DropdownMenuItem>
        ) : null}
        {onMoveRight ? (
          <DropdownMenuItem onClick={onMoveRight}>
            <ArrowRightGlassIcon size="1.4em" aria-hidden="true" />
            {t('tabs.moveRight')}
          </DropdownMenuItem>
        ) : null}
        {onHide ? (
          <DropdownMenuItem onClick={onHide}>
            <EyeOffGlassIcon size="1.4em" aria-hidden="true" />
            {t('tabs.hide')}
          </DropdownMenuItem>
        ) : null}
        {board?.editable ? (
          <>
            <DropdownMenuSeparator />
            <DropdownMenuItem
              className="text-destructive data-highlighted:text-destructive [&_svg]:text-destructive"
              onClick={board.onDelete}
            >
              <TrashGlassIcon size="1.4em" aria-hidden="true" />
              {t('manage.delete')}
            </DropdownMenuItem>
          </>
        ) : null}
      </DropdownMenuContent>
    </DropdownMenu>
  )
}

// ref: fb7df6d8ef5d
