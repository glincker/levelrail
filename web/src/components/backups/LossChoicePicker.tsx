import { useTranslation } from 'react-i18next'
import { SelectableCard } from '@/components/ui/selectable-card'
import {
  lossOptions,
  recoveryFor,
  type Loss,
  type MinutesBlock,
} from './lossChoice'

/** LossChoicePicker asks how much data can be lost and says plainly what the engine can do. */
export function LossChoicePicker({
  engine,
  value,
  onChange,
  blocked,
}: Readonly<{
  engine?: string
  value: Loss | null
  onChange: (loss: Loss) => void
  blocked?: MinutesBlock | null
}>) {
  const { t } = useTranslation('backups')
  return (
    <div className="space-y-2">
      <p id="loss-question" className="text-sm font-medium">
        {t('loss.question')}
      </p>
      <div
        role="group"
        aria-labelledby="loss-question"
        className="grid gap-2 sm:grid-cols-3"
      >
        {lossOptions(engine).map((loss) => (
          <SelectableCard
            key={loss}
            className="p-3"
            selected={value === loss}
            disabled={loss === 'minutes' && !!blocked}
            onSelect={() => {
              onChange(loss)
            }}
          >
            <span className="block text-sm font-medium">
              {t(`loss.${loss}.title`)}
            </span>
            <span className="block text-xs text-muted-foreground">
              {t(`loss.${loss}.detail`)}
            </span>
          </SelectableCard>
        ))}
      </div>
      <p className="text-xs text-muted-foreground">
        {t(`loss.engine.${engine ? recoveryFor(engine) : 'mixed'}`)}
      </p>
      {blocked ? (
        <p className="text-xs text-muted-foreground">
          {t(`loss.blocked.${blocked}`)}
        </p>
      ) : null}
    </div>
  )
}

// ref: 0d411bd9ec3f
