import { useTranslation } from 'react-i18next'
import {
  EllipsisGlassIcon,
  RefreshCwGlassIcon,
  ShareGlassIcon,
  TrashGlassIcon,
} from '@thesvg/ui-react'
import {
  ActionMenu,
  AnimatedNumber,
  InfoTip,
  StatusPill,
} from '@/components/kit'
import { Button } from '@/components/ui/button'
import { ALGORITHM_OPTIONS } from '../../lib/loadBalancer'
import type { LoadBalancerAlgorithm } from '../../queries/appLoadBalancer'
import { unsupportedHint } from './adminActions'
import { StateGlyphIcon } from './StateGlyphIcon'
import type { PoolRollup } from './rollup'

interface Props {
  rollup: PoolRollup
  algorithm: LoadBalancerAlgorithm
  checkSupported: boolean
  checking: boolean
  cooldown: number
  checkNote?: string
  onCheck: () => void
  onExport: () => void
  onImport: () => void
  onRemove: () => void
}

const GLYPH = {
  balancing: 'ok',
  degraded: 'warn',
  down: 'down',
  idle: 'unknown',
} as const

export function LbHeader({
  rollup,
  algorithm,
  checkSupported,
  checking,
  cooldown,
  checkNote,
  onCheck,
  onExport,
  onImport,
  onRemove,
}: Props) {
  const { t } = useTranslation('statePlaceholders')
  const algo = ALGORITHM_OPTIONS.find((o) => o.value === algorithm)
  return (
    <header className="flex flex-wrap items-center gap-x-3 gap-y-2">
      <StatusPill
        tone={rollup.tone}
        label={rollup.label}
        live={rollup.level === 'balancing'}
        icon={<StateGlyphIcon glyph={GLYPH[rollup.level]} />}
      />
      <p className="text-lg font-semibold" aria-live="polite">
        <AnimatedNumber value={rollup.healthy} /> {t('lb.header.of')}{' '}
        <AnimatedNumber value={rollup.total} /> {t('lb.header.healthy')}
      </p>
      <span className="inline-flex items-center gap-1 rounded-full border px-2.5 py-0.5 text-xs">
        {algo?.label ?? algorithm}
        <InfoTip label={t('lb.header.aboutAlgorithm')}>
          {algo?.description}
        </InfoTip>
      </span>
      <div className="ml-auto flex items-center gap-2">
        <Button
          type="button"
          size="sm"
          variant="outline"
          disabled={!checkSupported || checking || cooldown > 0}
          title={checkSupported ? undefined : unsupportedHint()}
          onClick={onCheck}
        >
          <RefreshCwGlassIcon
            size="1.4em"
            data-icon="inline-start"
            className={
              checking ? 'animate-spin motion-reduce:animate-none' : undefined
            }
          />
          {cooldown > 0
            ? t('lb.header.checkNowCooldown', { seconds: cooldown })
            : t('lb.header.checkNow')}
        </Button>
        <Button type="button" size="sm" variant="outline" onClick={onExport}>
          <ShareGlassIcon size="1.4em" data-icon="inline-start" />
          {t('lb.header.export')}
        </Button>
        <ActionMenu
          trigger={
            <Button
              type="button"
              size="icon"
              variant="ghost"
              aria-label={t('lb.header.moreActions')}
            >
              <EllipsisGlassIcon size="1.4em" />
            </Button>
          }
          items={[
            {
              id: 'import',
              label: t('lb.import.open'),
              description: t('lb.import.title'),
              icon: <ShareGlassIcon size="1.4em" />,
              onSelect: onImport,
            },
            {
              id: 'remove',
              label: t('lb.header.remove'),
              description: t('lb.header.removeHint'),
              icon: <TrashGlassIcon size="1.4em" />,
              tone: 'danger',
              onSelect: onRemove,
            },
          ]}
        />
      </div>
      {checkNote ? (
        <p className="basis-full text-xs text-muted-foreground">{checkNote}</p>
      ) : null}
    </header>
  )
}
