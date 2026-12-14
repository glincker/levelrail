import { useTranslation } from 'react-i18next'
import { PlusGlassIcon, TrashGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { headerProblems, type HeaderProblem } from '../../lib/headerMatch'
import { FieldMessage, NativeSelect } from './PolicyShared'
import type { HeaderMatch } from '../../queries/domainPolicyTypes'

const PROBLEM_KEYS = {
  name: 'forwarders.headers.problems.name',
  duplicate: 'forwarders.headers.problems.duplicate',
  valueRequired: 'forwarders.headers.problems.valueRequired',
  valueChars: 'forwarders.headers.problems.valueChars',
  valueTooLong: 'forwarders.headers.problems.valueTooLong',
  wildcard: 'forwarders.headers.problems.wildcard',
  regex: 'forwarders.headers.problems.regex',
} as const satisfies Record<HeaderProblem, string>

const PLACEHOLDER = 'X-Env'

// Extra header conditions of one forwarder rule: every listed header must match.
export function HeaderMatchEditor({
  idPrefix,
  headers,
  onChange,
  maxValueLen,
}: Readonly<{
  idPrefix: string
  headers: HeaderMatch[]
  onChange: (headers: HeaderMatch[] | undefined) => void
  maxValueLen: number
}>) {
  const { t } = useTranslation('domainPolicies')
  const problems = headerProblems(headers, maxValueLen)
  const set = (next: HeaderMatch[]) => onChange(next.length ? next : undefined)
  const patch = (i: number, p: Partial<HeaderMatch>) =>
    set(headers.map((h, j) => (j === i ? { ...h, ...p } : h)))

  return (
    <div className="space-y-1">
      {headers.map((h, i) => {
        const problem = problems[i]
        return (
          <div key={i} className="space-y-1">
            <div className="flex flex-wrap items-end gap-2">
              <label className="flex w-40 flex-col gap-1 text-xs">
                <span className="text-muted-foreground">
                  {t('forwarders.headers.name')}
                </span>
                <Input
                  value={h.name}
                  placeholder={PLACEHOLDER}
                  aria-invalid={problem === 'name' || problem === 'duplicate'}
                  onChange={(e) => patch(i, { name: e.target.value })}
                />
              </label>
              <NativeSelect
                id={`${idPrefix}-hdr-type-${i}`}
                label={t('forwarders.headers.type')}
                value={h.regex ? 'regex' : 'exact'}
                options={[
                  { value: 'exact', label: t('forwarders.headers.exact') },
                  { value: 'regex', label: t('forwarders.headers.regex') },
                ]}
                onChange={(v) =>
                  patch(i, { regex: v === 'regex' || undefined })
                }
              />
              <label className="flex min-w-40 flex-1 flex-col gap-1 text-xs">
                <span className="text-muted-foreground">
                  {t('forwarders.headers.value')}
                </span>
                <Input
                  value={h.value}
                  aria-invalid={Boolean(problem) && problem !== 'name'}
                  onChange={(e) => patch(i, { value: e.target.value })}
                />
              </label>
              <Button
                type="button"
                size="icon-sm"
                variant="ghost"
                aria-label={t('forwarders.headers.remove')}
                onClick={() => set(headers.filter((_, j) => j !== i))}
              >
                <TrashGlassIcon size="1.4em" />
              </Button>
            </div>
            {problem ? (
              <FieldMessage message={t(PROBLEM_KEYS[problem])} />
            ) : null}
          </div>
        )
      })}
      <Button
        type="button"
        size="sm"
        variant="ghost"
        onClick={() => set([...headers, { name: '', value: '' }])}
      >
        <PlusGlassIcon size="1.4em" />
        {t('forwarders.headers.add')}
      </Button>
    </div>
  )
}

// ref: ee7867417801
