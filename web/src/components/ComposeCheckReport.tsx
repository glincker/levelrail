import { useTranslation } from 'react-i18next'
import { upsertChoice, portKey } from '../lib/composeChoices'
import type { ComposePreview } from '../types/compose'
import type { PortChoice } from '../types/composeChoices'
import { ComposePortChoiceRow } from './ComposePortChoiceRow'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'

// Verdict, open items with one-click fixes, a choice per port and next steps.
export function ComposeCheckReport({
  data,
  choices,
  onChoicesChange,
}: {
  data: ComposePreview
  choices: PortChoice[]
  onChoicesChange: (choices: PortChoice[]) => void
}) {
  const { t } = useTranslation('compose')
  const answer = (choice: PortChoice) => {
    onChoicesChange(upsertChoice(choices, choice))
  }
  // A choice just made shows before the server echoes it back.
  const local = new Map(choices.map((c) => [portKey(c), c]))
  const ports = data.services.flatMap((svc) =>
    (svc.ports ?? []).map((p) => ({
      suggestion: p.suggestion,
      choice: local.get(portKey(p.suggestion)) ?? p.choice,
    })),
  )
  const items = data.items ?? []
  const steps = data.next_steps ?? []

  return (
    <div className="grid gap-2">
      {data.verdict ? (
        <p role="status" className="text-sm font-medium text-foreground">
          {t(`choices.verdict.${data.verdict}`)}
        </p>
      ) : null}
      {items.length > 0 ? (
        <ul aria-label={t('choices.itemsLabel')} className="grid gap-2">
          {items.map((item) => (
            <li
              key={item.id}
              className="grid gap-1 rounded-md bg-muted/40 p-2 text-xs"
            >
              <div className="flex flex-wrap items-center gap-1.5">
                <Badge variant={item.status === 'blocked' ? 'warning' : 'info'}>
                  {t(`choices.status.${item.status}`)}
                </Badge>
                <span className="text-foreground">{item.message}</span>
              </div>
              {item.fix ? (
                <div className="flex flex-wrap items-center gap-2 text-muted-foreground">
                  <span>{item.fix.summary}</span>
                  {item.fix.options?.map((option) => (
                    <Button
                      key={option.label}
                      type="button"
                      size="sm"
                      variant="outline"
                      onClick={() => {
                        answer(option.choice)
                      }}
                    >
                      {option.label}
                    </Button>
                  ))}
                </div>
              ) : null}
            </li>
          ))}
        </ul>
      ) : null}
      {ports.length > 0 ? (
        <ul aria-label={t('choices.portsLabel')} className="grid gap-2">
          {ports.map((entry) => (
            <ComposePortChoiceRow
              key={portKey(entry.suggestion)}
              entry={entry}
              onChoice={answer}
            />
          ))}
        </ul>
      ) : null}
      {choices.length > 0 ? (
        <Button
          type="button"
          size="sm"
          variant="ghost"
          className="justify-self-start"
          onClick={() => {
            onChoicesChange([])
          }}
        >
          {t('choices.clear')}
        </Button>
      ) : null}
      {steps.length > 0 ? (
        <div className="grid gap-1 text-xs">
          <p className="font-medium text-foreground">
            {t('choices.nextSteps')}
          </p>
          <ul className="grid gap-1 text-muted-foreground">
            {steps.map((step) => (
              <li key={step.code}>
                {step.message}
                {step.command ? (
                  <code className="mt-1 block overflow-x-auto rounded bg-muted/40 px-2 py-1 font-mono whitespace-pre text-foreground">
                    {step.command}
                  </code>
                ) : null}
              </li>
            ))}
          </ul>
        </div>
      ) : null}
    </div>
  )
}

// ref: bc5dfc587f2b
