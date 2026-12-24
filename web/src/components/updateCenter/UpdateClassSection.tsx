import { useId } from 'react'
import { useTranslation } from 'react-i18next'
import { Link } from '@tanstack/react-router'
import { StatusPill } from '@/components/kit'
import { formatRelative } from '@/components/kit/formatRelative'
import type {
  UpdateClass,
  UpdateClassId,
  UpdateItem,
  UpdateRisk,
  UpdateStatus,
} from '../../queries/updateCenter'
import { shownStatus } from './filters'
import { UpdateItemAction } from './UpdateItemAction'

const STATUS_TONE = {
  pending: 'warning',
  up_to_date: 'success',
  unknown: 'warning',
  none: 'neutral',
  no_access: 'neutral',
} as const satisfies Record<UpdateStatus, string>

const RISK_TONE = {
  high: 'danger',
  medium: 'warning',
  unknown: 'neutral',
  low: 'info',
} as const satisfies Record<UpdateRisk, string>

const LINK_CLASS =
  'rounded-sm text-sm font-medium underline-offset-4 hover:underline focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring'

function ItemRow({
  item,
  classId,
}: {
  item: UpdateItem
  classId: UpdateClassId
}) {
  const { t } = useTranslation('updateCenter')
  const target =
    item.target ??
    (classId === 'images'
      ? t('to.newerImage')
      : classId === 'databases'
        ? t('to.inPreview')
        : undefined)
  return (
    <li className="grid gap-x-4 gap-y-2 px-4 py-3 sm:grid-cols-[minmax(0,1fr)_auto_minmax(0,1.2fr)_auto]">
      <div className="min-w-0">
        <Link to={item.link} className={`${LINK_CLASS} break-words`}>
          {item.name}
        </Link>
        {item.current || target ? (
          <p className="break-all font-mono text-xs text-muted-foreground">
            {[item.current, target].filter(Boolean).join(' -> ')}
          </p>
        ) : null}
        {item.detail ? (
          <p className="break-words text-xs text-muted-foreground">
            {item.detail}
          </p>
        ) : null}
      </div>
      <div className="sm:self-start">
        <StatusPill
          size="sm"
          tone={RISK_TONE[item.risk]}
          label={t(`risk.${item.risk}`)}
        />
      </div>
      <div className="min-w-0 text-xs">
        <p className="font-medium">
          {t(`backup.${item.backup.state}`)}
          {item.backup.at ? (
            <time
              dateTime={item.backup.at}
              title={item.backup.at}
              className="font-normal text-muted-foreground"
            >
              {' '}
              {formatRelative(item.backup.at)}
            </time>
          ) : null}
        </p>
        <p className="font-medium">{t(`undo.${item.undo.kind}`)}</p>
        <p className="break-words text-muted-foreground">{item.undo.note}</p>
      </div>
      <div className="sm:self-start sm:justify-self-end">
        <UpdateItemAction item={item} classId={classId} />
      </div>
    </li>
  )
}

export function UpdateClassSection({ data }: { data: UpdateClass }) {
  const { t } = useTranslation('updateCenter')
  const id = useId()
  const status = shownStatus(data)
  return (
    <section aria-labelledby={id} className="border-b last:border-b-0">
      <div className="flex flex-wrap items-center gap-x-3 gap-y-1 bg-muted/40 px-4 py-2">
        <h2 id={id} className="text-sm font-semibold">
          {t(`class.${data.class}`)}
        </h2>
        <StatusPill
          size="sm"
          tone={STATUS_TONE[status]}
          label={t(`status.${status}`)}
        />
        {status === 'no_access' ? null : (
          <p className="text-xs text-muted-foreground">
            {t('counts', {
              pending: data.pending,
              unknown: data.unknown,
              checked: data.checked,
            })}
          </p>
        )}
        {status !== 'no_access' && data.checked_at ? (
          <p className="text-xs text-muted-foreground">
            <time dateTime={data.checked_at} title={data.checked_at}>
              {t('checkedAt', { when: formatRelative(data.checked_at) })}
            </time>
          </p>
        ) : null}
        <Link to={data.link} className={`${LINK_CLASS} ml-auto`}>
          {t('source')}
          <span className="sr-only"> {t(`class.${data.class}`)}</span>
        </Link>
      </div>
      {data.note ? (
        <p className="px-4 py-2 text-xs text-muted-foreground">{data.note}</p>
      ) : null}
      {data.items.length > 0 ? (
        <ul className="divide-y">
          {data.items.map((item) => (
            <ItemRow key={item.id} item={item} classId={data.class} />
          ))}
        </ul>
      ) : null}
    </section>
  )
}

// ref: 7447a0eb7594
