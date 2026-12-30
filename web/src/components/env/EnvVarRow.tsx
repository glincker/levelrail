import type { ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import {
  EllipsisGlassIcon,
  WrenchGlassIcon,
  LockGlassIcon,
  PencilGlassIcon,
  PlusGlassIcon,
  ReplyGlassIcon,
  ShieldCheckGlassIcon,
  ShieldOffGlassIcon,
  TrashGlassIcon,
} from '@thesvg/ui-react'
import { MASKED_VALUE, isBuildTimeKey, type EnvRow } from '../../lib/envRows'
import type { EnvTier } from '../../lib/envProvenance'
import { EnvVarValue } from './EnvVarValue'
import { EnvValueWarning } from './EnvValueWarning'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import {
  Tooltip,
  TooltipContent,
  TooltipTrigger,
} from '@/components/ui/tooltip'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from '@/components/ui/dropdown-menu'
import { ClipReveal } from '@/components/ui/ClipReveal'

export const ENV_ROW_GRID =
  'grid gap-2 px-3 py-3 @xl:grid-cols-[minmax(0,13rem)_minmax(0,1fr)_5.5rem_9rem_2.5rem] @xl:items-center'

export interface EnvVarRowProps {
  row: EnvRow
  shadows?: EnvTier
  revealed?: string
  expiresAt?: number
  canReveal: boolean
  canConvert: boolean
  onChange: (row: EnvRow) => void
  onReveal: () => void
  onHide: () => void
  onCopy: (value: string) => void
  onOverride: () => void
  onSensitivity: (value: boolean | null) => void
  onConvert: () => void
  /** Absent while there are unsaved edits, which a rename would discard. */
  onRename?: () => void
  note?: string
  onNote?: () => void
  appPort?: number
  /** Full-width line under the row for how a stored secret is delivered. */
  delivery?: ReactNode
  locked?: boolean
  /** Absent without write:sensitive. */
  onToggleLock?: () => void
  /** Removes a saved Vault reference at once, after a confirm. */
  onRemoveVault?: () => void
}

export function EnvVarRow(props: EnvVarRowProps) {
  const { row, shadows } = props
  const { t } = useTranslation('envEditor')
  const tierLabel = (tier: EnvTier) => t(`scope.tiers.${tier}`)
  const inherited = row.origin === 'inherited'
  const existingPlain =
    row.origin === 'own' && row.type === 'plain' && row.original !== undefined

  return (
    <div
      role="listitem"
      data-env-key={row.key}
      className={`${ENV_ROW_GRID} ${row.removed ? 'opacity-60' : ''}`}
    >
      <div className="flex min-w-0 flex-wrap items-center gap-1.5">
        <span
          className={`font-mono text-sm break-all ${row.removed ? 'line-through' : ''}`}
        >
          {row.key}
        </span>
        {isBuildTimeKey(row.key) ? (
          <Tooltip>
            <TooltipTrigger
              render={
                <Badge variant="outline" className="gap-1">
                  <WrenchGlassIcon size="1.4em" aria-hidden />
                  {t('buildTime.badge')}
                </Badge>
              }
            />
            <TooltipContent>{t('buildTime.tooltip')}</TooltipContent>
          </Tooltip>
        ) : null}
        {row.sensitive && row.type === 'plain' ? (
          <Badge variant="outline" className="gap-1">
            <LockGlassIcon size="1.4em" aria-hidden />
            {t('sensitive.badge')}
          </Badge>
        ) : null}
        {props.locked ? (
          <Badge variant="outline" className="gap-1">
            <LockGlassIcon size="1.4em" aria-hidden />
            {t('lock.badge')}
          </Badge>
        ) : null}
        {props.note ? (
          <p className="w-full text-xs wrap-anywhere text-muted-foreground">
            {props.note}
          </p>
        ) : null}
      </div>

      <div className="min-w-0">
        {inherited ? (
          <div className="flex min-w-0 items-center gap-2">
            <span className="truncate font-mono text-sm text-muted-foreground">
              <ClipReveal
                text={row.value === MASKED_VALUE ? MASKED_VALUE : row.value}
              />
              {row.value === MASKED_VALUE ? MASKED_VALUE : row.value}
            </span>
            <Button
              type="button"
              variant="ghost"
              size="sm"
              onClick={props.onOverride}
            >
              <PlusGlassIcon size="1.4em" />
              {t('actions.override')}
            </Button>
          </div>
        ) : row.removed ? (
          <Button
            type="button"
            variant="ghost"
            size="sm"
            onClick={() => {
              props.onChange({ ...row, removed: false })
            }}
          >
            <ReplyGlassIcon size="1.4em" />
            {t('actions.undoRemove')}
          </Button>
        ) : (
          <EnvVarValue
            row={row}
            revealed={props.revealed}
            expiresAt={props.expiresAt}
            canReveal={props.canReveal}
            onChange={props.onChange}
            onReveal={props.onReveal}
            onHide={props.onHide}
            onCopy={props.onCopy}
          />
        )}
        {inherited ||
        row.removed ||
        row.type === 'vault' ||
        row.value === MASKED_VALUE ? null : (
          <EnvValueWarning
            envKey={row.key}
            value={row.value}
            appPort={props.appPort}
            onClean={(value) => {
              props.onChange({ ...row, value })
            }}
          />
        )}
      </div>

      <div>
        <Badge variant={row.type === 'plain' ? 'muted' : 'accent'}>
          {t(`types.${row.type}`)}
        </Badge>
      </div>

      <div className="text-xs text-muted-foreground">
        {inherited && row.tier
          ? t('scope.inherited', { tier: tierLabel(row.tier) })
          : shadows
            ? t('scope.overrides', { tier: tierLabel(shadows) })
            : t('scope.own')}
      </div>

      <div className="flex justify-end">
        {inherited || row.removed ? null : (
          <DropdownMenu>
            <DropdownMenuTrigger
              render={
                <Button
                  type="button"
                  variant="ghost"
                  size="icon-sm"
                  aria-label={t('actions.rowMenu', { key: row.key })}
                  className="max-sm:size-10"
                />
              }
            >
              <EllipsisGlassIcon size="1.4em" />
            </DropdownMenuTrigger>
            <DropdownMenuContent>
              {existingPlain ? (
                <>
                  {row.sensitive ? (
                    <DropdownMenuItem
                      onClick={() => {
                        props.onSensitivity(false)
                      }}
                    >
                      <ShieldOffGlassIcon size="1.4em" />
                      {t('actions.markPlain')}
                    </DropdownMenuItem>
                  ) : (
                    <DropdownMenuItem
                      onClick={() => {
                        props.onSensitivity(true)
                      }}
                    >
                      <ShieldCheckGlassIcon
                        className="text-tone-success"
                        size="1.4em"
                      />
                      {t('actions.markSensitive')}
                    </DropdownMenuItem>
                  )}
                  <DropdownMenuItem
                    onClick={() => {
                      props.onSensitivity(null)
                    }}
                  >
                    {t('actions.useAutomatic')}
                  </DropdownMenuItem>
                  {props.canConvert ? (
                    <DropdownMenuItem onClick={props.onConvert}>
                      <LockGlassIcon size="1.4em" />
                      {t('actions.convert')}
                    </DropdownMenuItem>
                  ) : null}
                  <DropdownMenuSeparator />
                </>
              ) : null}
              {props.onRename && row.original !== undefined ? (
                <DropdownMenuItem onClick={props.onRename}>
                  <PencilGlassIcon size="1.4em" />
                  {t('actions.rename')}
                </DropdownMenuItem>
              ) : null}
              {props.onNote ? (
                <DropdownMenuItem onClick={props.onNote}>
                  <PencilGlassIcon size="1.4em" />
                  {props.note ? t('note.edit') : t('note.add')}
                </DropdownMenuItem>
              ) : null}
              {props.onToggleLock ? (
                <DropdownMenuItem onClick={props.onToggleLock}>
                  {props.locked ? (
                    <ShieldOffGlassIcon size="1.4em" />
                  ) : (
                    <LockGlassIcon size="1.4em" />
                  )}
                  {props.locked ? t('lock.unlock') : t('lock.lock')}
                </DropdownMenuItem>
              ) : null}
              <DropdownMenuItem
                onClick={() => {
                  if (props.onRemoveVault) props.onRemoveVault()
                  else props.onChange({ ...row, removed: true })
                }}
              >
                <TrashGlassIcon size="1.4em" />
                {t('actions.remove')}
              </DropdownMenuItem>
            </DropdownMenuContent>
          </DropdownMenu>
        )}
      </div>

      {props.delivery ? (
        <div className="min-w-0 @xl:col-span-full">{props.delivery}</div>
      ) : null}
    </div>
  )
}
