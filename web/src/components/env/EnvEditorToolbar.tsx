import { useRef } from 'react'
import { useTranslation } from 'react-i18next'
import {
  CodeGlassIcon,
  DownloadGlassIcon,
  ListGlassIcon,
  PlusGlassIcon,
  ShieldGlassIcon,
  UploadGlassIcon,
} from '@thesvg/ui-react'
import type { ExportFormat } from '../../queries/envProtection'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu'
import {
  Popover,
  PopoverContent,
  PopoverDescription,
  PopoverHeader,
  PopoverTitle,
  PopoverTrigger,
} from '@/components/ui/popover'
import { Switch } from '@/components/ui/switch'

export interface EnvEditorToolbarProps {
  mode: 'table' | 'bulk'
  dirty: boolean
  canFullExport: boolean
  writeOnly: boolean
  writeOnlyPending: boolean
  onAdd: () => void
  onToggleMode: () => void
  onImport: (file: File) => void
  onExport: (format: ExportFormat, full: boolean) => void
  onWriteOnly: (value: boolean) => void
  onReview: () => void
  reviewBlocked?: boolean
  onDiscard: () => void
  /** Name filter text; undefined hides the box. */
  filter?: string
  onFilter: (value: string) => void
}

export function EnvEditorToolbar(props: EnvEditorToolbarProps) {
  const { t } = useTranslation('envEditor')
  const fileRef = useRef<HTMLInputElement>(null)

  return (
    <div className="flex flex-wrap items-center gap-2">
      <Button
        type="button"
        size="sm"
        className="max-sm:min-h-10"
        onClick={props.onAdd}
        disabled={props.mode === 'bulk'}
      >
        <PlusGlassIcon size="1.4em" />
        {t('toolbar.add')}
      </Button>
      <Button
        type="button"
        size="sm"
        className="max-sm:min-h-10"
        variant="outline"
        onClick={props.onToggleMode}
      >
        {props.mode === 'table' ? (
          <CodeGlassIcon size="1.4em" />
        ) : (
          <ListGlassIcon size="1.4em" />
        )}
        {props.mode === 'table' ? t('toolbar.bulk') : t('toolbar.table')}
      </Button>
      <Button
        type="button"
        size="sm"
        className="max-sm:min-h-10"
        variant="outline"
        onClick={() => {
          fileRef.current?.click()
        }}
      >
        <UploadGlassIcon size="1.4em" />
        {t('toolbar.import')}
      </Button>
      <input
        ref={fileRef}
        type="file"
        accept=".env,text/plain"
        className="hidden"
        aria-hidden
        tabIndex={-1}
        onChange={(e) => {
          const file = e.target.files?.[0]
          e.target.value = ''
          if (file) props.onImport(file)
        }}
      />
      <DropdownMenu>
        <DropdownMenuTrigger
          render={
            <Button
              type="button"
              size="sm"
              variant="outline"
              className="max-sm:min-h-10"
            />
          }
        >
          <DownloadGlassIcon size="1.4em" />
          {t('toolbar.export')}
        </DropdownMenuTrigger>
        <DropdownMenuContent>
          <DropdownMenuItem
            onClick={() => {
              props.onExport('dotenv', false)
            }}
          >
            {t('toolbar.exportMasked')}
          </DropdownMenuItem>
          {props.canFullExport ? (
            <>
              <DropdownMenuSeparator />
              <DropdownMenuItem
                onClick={() => {
                  props.onExport('dotenv', true)
                }}
              >
                {t('toolbar.exportFull')}
              </DropdownMenuItem>
              <DropdownMenuItem
                onClick={() => {
                  props.onExport('json', true)
                }}
              >
                {t('toolbar.exportFullJson')}
              </DropdownMenuItem>
            </>
          ) : null}
        </DropdownMenuContent>
      </DropdownMenu>
      <Popover>
        <PopoverTrigger
          render={
            <Button
              type="button"
              size="sm"
              variant="outline"
              className="max-sm:min-h-10"
            />
          }
        >
          <ShieldGlassIcon size="1.4em" />
          {t('toolbar.protection')}
        </PopoverTrigger>
        <PopoverContent className="w-80">
          <PopoverHeader>
            <PopoverTitle>{t('toolbar.protection')}</PopoverTitle>
            <PopoverDescription>
              {t('policy.writeOnlyToggleHint')}
            </PopoverDescription>
          </PopoverHeader>
          <label className="flex items-center justify-between gap-3 text-sm">
            {t('policy.writeOnlyToggle')}
            <Switch
              checked={props.writeOnly}
              disabled={props.writeOnlyPending}
              onCheckedChange={(value) => {
                props.onWriteOnly(value)
              }}
            />
          </label>
        </PopoverContent>
      </Popover>
      {props.filter !== undefined ? (
        <Input
          type="search"
          value={props.filter}
          onChange={(e) => {
            props.onFilter(e.target.value)
          }}
          aria-label={t('filter.label')}
          placeholder={t('filter.label')}
          className="h-8 w-48 font-mono max-sm:h-10 max-sm:w-full"
        />
      ) : null}
      {props.dirty ? (
        <div className="ml-auto flex gap-2">
          <Button
            type="button"
            size="sm"
            className="max-sm:min-h-10"
            variant="ghost"
            onClick={props.onDiscard}
          >
            {t('toolbar.discard')}
          </Button>
          <Button
            type="button"
            size="sm"
            disabled={props.reviewBlocked}
            onClick={props.onReview}
          >
            {t('toolbar.review')}
          </Button>
        </div>
      ) : null}
    </div>
  )
}
