import { useTranslation } from 'react-i18next'
import {
  ChevronDownGlassIcon,
  DownloadGlassIcon,
  LayoutGridGlassIcon,
  PencilGlassIcon,
  PlusGlassIcon,
  TrashGlassIcon,
  TypeGlassIcon,
  UploadGlassIcon,
} from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu'

export interface ManageMenuProps {
  /** The selected saved board, or null on Start and Metrics. */
  board: { editable: boolean } | null
  editing: boolean
  busy: boolean
  onNew: () => void
  onStarter: () => void
  onImport: () => void
  onEdit: () => void
  onRename: () => void
  onExport: (format: 'yaml' | 'json') => void
  onDelete: () => void
}

/** Board management that used to live on the Dashboards page: create, import, and edit the selected board. */
export function ManageMenu({
  board,
  editing,
  busy,
  onNew,
  onStarter,
  onImport,
  onEdit,
  onRename,
  onExport,
  onDelete,
}: ManageMenuProps) {
  const { t } = useTranslation('dashboard')
  return (
    <>
      <DropdownMenu>
        <DropdownMenuTrigger
          render={
            <Button type="button" variant="ghost" size="sm" disabled={busy} />
          }
        >
          {t('manage.label')}
          <ChevronDownGlassIcon size="1.4em" aria-hidden="true" />
        </DropdownMenuTrigger>
        <DropdownMenuContent align="end">
          <DropdownMenuItem onClick={onNew}>
            <PlusGlassIcon size="1.4em" aria-hidden="true" />
            {t('manage.new')}
          </DropdownMenuItem>
          <DropdownMenuItem onClick={onStarter}>
            <LayoutGridGlassIcon size="1.4em" aria-hidden="true" />
            {t('manage.starter')}
          </DropdownMenuItem>
          <DropdownMenuItem onClick={onImport}>
            <UploadGlassIcon size="1.4em" aria-hidden="true" />
            {t('manage.import')}
          </DropdownMenuItem>
          {board ? (
            <>
              <DropdownMenuSeparator />
              {board.editable ? (
                <DropdownMenuItem onClick={onEdit}>
                  <PencilGlassIcon size="1.4em" aria-hidden="true" />
                  {editing ? t('manage.doneEditing') : t('manage.edit')}
                </DropdownMenuItem>
              ) : null}
              {board.editable ? (
                <DropdownMenuItem onClick={onRename}>
                  <TypeGlassIcon size="1.4em" aria-hidden="true" />
                  {t('manage.rename')}
                </DropdownMenuItem>
              ) : null}
              <DropdownMenuItem
                onClick={() => {
                  onExport('yaml')
                }}
              >
                <DownloadGlassIcon size="1.4em" aria-hidden="true" />
                {t('manage.exportYaml')}
              </DropdownMenuItem>
              <DropdownMenuItem
                onClick={() => {
                  onExport('json')
                }}
              >
                <DownloadGlassIcon size="1.4em" aria-hidden="true" />
                {t('manage.export')}
              </DropdownMenuItem>
              {board.editable ? (
                <DropdownMenuItem onClick={onDelete}>
                  <TrashGlassIcon size="1.4em" aria-hidden="true" />
                  {t('manage.delete')}
                </DropdownMenuItem>
              ) : null}
            </>
          ) : null}
        </DropdownMenuContent>
      </DropdownMenu>
    </>
  )
}
