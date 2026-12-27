import { TruncatedText } from '@/components/ui/TruncatedText'
import { useState } from 'react'
import { zodResolver } from '@hookform/resolvers/zod'
import { useForm } from 'react-hook-form'
import { useTranslation } from 'react-i18next'
import { z } from 'zod'
import { copyText } from '@/lib/clipboard'
import { pushExecHistory, readExecHistory } from './execHistory'
import {
  CheckGlassIcon,
  CopyGlassIcon,
  LockGlassIcon,
  PlayGlassIcon,
  TerminalGlassIcon,
} from '@thesvg/ui-react'
import { useExecApp, type ExecAppResult } from '../queries/exec'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from '@/components/ui/card'
import { Field, FieldError, FieldLabel } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { Textarea } from '@/components/ui/textarea'

const execSchema = z.object({
  commandLine: z.string().trim().min(1),
})

type ExecFormValues = z.infer<typeof execSchema>

// Pre-filled so a first-time operator never faces a blank required field.
const DEFAULT_COMMAND = 'ls -la /app'

// One-click fillers, all read-only.
const SUGGESTED_COMMANDS = [
  { label: 'execPanel.listFiles', command: 'ls -la /app' },
  { label: 'execPanel.env', command: 'env' },
  { label: 'execPanel.processes', command: 'ps aux' },
  { label: 'execPanel.disk', command: 'df -h' },
] as const

// splitCommandLine splits on whitespace, joining quoted runs to the word they
// sit in (--name="a b"). The backend never shell-interprets (internal/api/exec.go),
// so pipes need an explicit `sh -c "..."`. An unmatched quote stays literal.
function splitCommandLine(line: string): { command: string; args: string[] } {
  const words = line.match(/(?:"[^"]*"|'[^']*'|[^\s"']|["'])+/g) ?? []
  const [command, ...args] = words.map((word) =>
    word.replace(
      /"([^"]*)"|'([^']*)'/g,
      (_, double?: string, single?: string) => double ?? single ?? '',
    ),
  )
  return { command: command ?? '', args }
}

// ExecPanel is the one-off command runner: a command input, a Run
// button, and a read-only output area. Not a terminal, on purpose: it
// runs one command and hands back its whole output and real exit code,
// which is what a scripted check wants and what a shell makes awkward.
// AppTerminal, above it on the same page, is the interactive half.
//
// execEnabled mirrors GET /api/v1/apps/{name}/exec-access
// (queries/execAccess.ts, ExecAccessCard on the same route): when false,
// this renders an explanatory disabled state instead of the form, since
// POST .../exec would just be refused server-side anyway
// (internal/api/exec.go's requireExecAccess).
export function ExecPanel({
  name,
  execEnabled = true,
  replica,
}: {
  name: string
  execEnabled?: boolean
  replica?: number
}) {
  const { t } = useTranslation('uiShared')
  const execApp = useExecApp(name, replica)
  const { register, handleSubmit, formState, setValue, setFocus } =
    useForm<ExecFormValues>({
      resolver: zodResolver(execSchema),
      defaultValues: { commandLine: DEFAULT_COMMAND },
    })
  const [history, setHistory] = useState(() => readExecHistory(name))
  const [copied, setCopied] = useState(false)

  const onSubmit = handleSubmit((values) => {
    const { command, args } = splitCommandLine(values.commandLine)
    setHistory(pushExecHistory(name, values.commandLine))
    execApp.mutate({ command, args })
  })

  const fill = (command: string) => {
    setValue('commandLine', command, { shouldValidate: true })
    setFocus('commandLine')
  }

  const result: ExecAppResult | undefined = execApp.data

  const copyResult = async () => {
    if (!result) return
    const text = [result.stdout, result.stderr].filter(Boolean).join('\n')
    if ((await copyText(text)) === false) return
    setCopied(true)
    window.setTimeout(() => setCopied(false), 1500)
  }

  if (!execEnabled) {
    return (
      <Card>
        <CardHeader>
          <CardTitle className="flex items-center gap-2">
            <TerminalGlassIcon className="size-5" />
            {t('execPanel.title')}
          </CardTitle>
          <CardDescription>{t('execPanel.summary')}</CardDescription>
        </CardHeader>
        <CardContent>
          <div className="flex items-center gap-3 rounded-md border border-dashed p-4 text-sm text-muted-foreground">
            <LockGlassIcon className="size-6 shrink-0" />
            <p>{t('execPanel.disabled')}</p>
          </div>
        </CardContent>
      </Card>
    )
  }

  return (
    <Card>
      <CardHeader>
        <CardTitle className="flex items-center gap-2">
          <TerminalGlassIcon className="size-5" />
          {t('execPanel.title')}
        </CardTitle>
        <CardDescription>
          {t('execPanel.summary')} {t('execPanel.noShell')}
        </CardDescription>
      </CardHeader>
      <CardContent className="space-y-4">
        <div className="flex flex-wrap items-center gap-2">
          <span className="text-xs font-medium text-muted-foreground">
            {t('execPanel.quickPicks')}
          </span>
          {SUGGESTED_COMMANDS.map((suggestion) => (
            <Button
              key={suggestion.command}
              type="button"
              variant="outline"
              size="sm"
              onClick={() => fill(suggestion.command)}
            >
              {t(suggestion.label)}
            </Button>
          ))}
        </div>
        {history.length > 0 ? (
          <div className="flex flex-wrap items-center gap-2">
            <span className="text-xs font-medium text-muted-foreground">
              {t('execPanel.recent')}
            </span>
            {history.map((line) => (
              <Button
                key={line}
                type="button"
                variant="ghost"
                size="sm"
                className="max-w-56 font-mono"
                title={line}
                onClick={() => fill(line)}
              >
                <TruncatedText text={line} />
              </Button>
            ))}
          </div>
        ) : null}

        <form
          onSubmit={(e) => {
            void onSubmit(e)
          }}
          className="flex flex-col items-start gap-3 sm:flex-row"
        >
          <Field className="flex-1">
            <FieldLabel htmlFor="exec-command">
              {t('execPanel.command')}
            </FieldLabel>
            <Input
              id="exec-command"
              {...register('commandLine')}
              className="font-mono"
              placeholder="ls -la /app"
              autoComplete="off"
              spellCheck={false}
              disabled={execApp.isPending}
            />
            <FieldError
              errors={
                formState.errors.commandLine
                  ? [{ message: t('execPanel.required') }]
                  : undefined
              }
            />
          </Field>
          <Button
            type="submit"
            disabled={execApp.isPending}
            className="sm:self-end"
          >
            <PlayGlassIcon className="size-5" data-icon="inline-start" />
            {execApp.isPending ? t('execPanel.running') : t('execPanel.run')}
          </Button>
        </form>

        {execApp.isError ? (
          <Alert variant="destructive">
            <AlertDescription>{execApp.error.message}</AlertDescription>
          </Alert>
        ) : null}

        {result ? (
          <div className="space-y-2">
            <div className="flex items-center gap-2">
              <span className="text-sm font-medium text-muted-foreground">
                {t('execPanel.exitCode')}
              </span>
              <Badge
                variant={result.exit_code === 0 ? 'success' : 'destructive'}
              >
                {result.exit_code}
              </Badge>
              {result.truncated ? (
                <Badge variant="warning">{t('execPanel.truncated')}</Badge>
              ) : null}
              {result.stdout || result.stderr ? (
                <Button
                  type="button"
                  variant="outline"
                  size="sm"
                  className="ml-auto"
                  onClick={() => void copyResult()}
                >
                  {copied ? (
                    <CheckGlassIcon
                      className="size-5"
                      data-icon="inline-start"
                    />
                  ) : (
                    <CopyGlassIcon
                      className="size-5"
                      data-icon="inline-start"
                    />
                  )}
                  {copied ? t('execPanel.copied') : t('execPanel.copy')}
                </Button>
              ) : null}
            </div>
            <Field>
              <FieldLabel htmlFor="exec-stdout">stdout</FieldLabel>
              <Textarea
                id="exec-stdout"
                readOnly
                className="min-h-32 font-mono text-xs"
                value={result.stdout || t('execPanel.empty')}
              />
            </Field>
            {result.stderr ? (
              <Field>
                <FieldLabel htmlFor="exec-stderr">stderr</FieldLabel>
                <Textarea
                  id="exec-stderr"
                  readOnly
                  className="min-h-20 font-mono text-xs"
                  value={result.stderr}
                />
              </Field>
            ) : null}
          </div>
        ) : null}
      </CardContent>
    </Card>
  )
}
