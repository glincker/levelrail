import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { CodeBlock } from '@/components/ui/code-block'
import { useBrand } from '../../hooks/useBrand'
import { headerPrefix } from './headerPrefix'

type Kind = 'event' | 'status'

// The signing secret is only ever read from the receiver's own environment.
const SECRET_ENV = 'WEBHOOK_SECRET'
// Runtime names, the same in every language.
const NODE = 'Node.js'
const PYTHON = 'Python'

interface Recipe {
  headers: string
  sample: object
  node: string
  python: string
}

function eventRecipe(prefix: string): Recipe {
  const low = prefix.toLowerCase()
  return {
    headers: [
      `${prefix}-Event: apps.deploy`,
      `${prefix}-Event-Id: evt_9f2c1a`,
      `${prefix}-Timestamp: 1760434200`,
      `${prefix}-Signature: t=1760434200,v1=<hex>`,
    ].join('\n'),
    sample: {
      id: 'evt_9f2c1a',
      type: 'apps.deploy',
      created_at: '2026-10-14T09:30:00Z',
      data: {
        actor_type: 'session',
        actor_name: 'admin',
        method: 'POST',
        path: '/api/v1/apps/web/deploy',
        status: 202,
        audit_id: 'aud_1',
      },
    },
    node: `import { createHmac, timingSafeEqual } from 'node:crypto'

export function verify(headers, rawBody, toleranceSec = 300) {
  const header = headers['${low}-signature'] ?? ''
  const p = Object.fromEntries(header.split(',').map((x) => x.trim().split('=')))
  if (!p.t || !p.v1) return false
  if (Math.abs(Date.now() / 1000 - Number(p.t)) > toleranceSec) return false
  const want = createHmac('sha256', process.env.${SECRET_ENV})
    .update(p.t + '.').update(rawBody).digest('hex')
  return want.length === p.v1.length &&
    timingSafeEqual(Buffer.from(want), Buffer.from(p.v1))
}`,
    python: `import hashlib, hmac, os, time

def verify(headers, body: bytes, tolerance=300) -> bool:
    header = headers.get("${prefix}-Signature", "")
    p = dict(x.strip().split("=", 1) for x in header.split(",") if "=" in x)
    if "t" not in p or "v1" not in p:
        return False
    if abs(time.time() - int(p["t"])) > tolerance:
        return False
    key = os.environ["${SECRET_ENV}"].encode()
    mac = hmac.new(key, p["t"].encode() + b"." + body, hashlib.sha256)
    return hmac.compare_digest(mac.hexdigest(), p["v1"])`,
  }
}

const STATUS_RECIPE: Recipe = {
  headers: [
    'X-Event-Type: component_changed',
    'X-Event-Id: <event id>',
    'X-Timestamp: 1760434200',
    'X-Signature: sha256=<hex>',
  ].join('\n'),
  sample: {
    id: '<event id>',
    type: 'component_changed',
    created_at: '2026-10-14T09:30:00Z',
    page: { title: 'Status', path: '/status' },
    component: { id: 'api', name: 'API', change: 'down' },
  },
  node: `import { createHmac, timingSafeEqual } from 'node:crypto'

export function verify(headers, rawBody, toleranceSec = 300) {
  const ts = headers['x-timestamp'] ?? ''
  if (Math.abs(Date.now() / 1000 - Number(ts)) > toleranceSec) return false
  const mac = createHmac('sha256', process.env.${SECRET_ENV})
    .update(ts + '.').update(rawBody).digest('hex')
  const want = Buffer.from('sha256=' + mac)
  const got = Buffer.from(headers['x-signature'] ?? '')
  return want.length === got.length && timingSafeEqual(want, got)
}`,
  python: `import hashlib, hmac, os, time

def verify(headers, body: bytes, tolerance=300) -> bool:
    ts = headers.get("X-Timestamp", "")
    if not ts or abs(time.time() - int(ts)) > tolerance:
        return False
    key = os.environ["${SECRET_ENV}"].encode()
    mac = hmac.new(key, ts.encode() + b"." + body, hashlib.sha256)
    want = "sha256=" + mac.hexdigest()
    return hmac.compare_digest(want, headers.get("X-Signature", ""))`,
}

function Recipes({ recipe }: Readonly<{ recipe: Recipe }>) {
  const { t } = useTranslation('eventWebhooks')
  return (
    <div className="space-y-3">
      <p className="text-xs text-muted-foreground">
        {t('verify.hint', { env: SECRET_ENV })}
      </p>
      <CodeBlock
        title={t('verify.headers')}
        label={t('verify.headers')}
        code={recipe.headers}
      />
      <CodeBlock
        title={t('verify.sample')}
        label={t('verify.sample')}
        language="json"
        code={JSON.stringify(recipe.sample, null, 2)}
      />
      <CodeBlock title={NODE} label={NODE} code={recipe.node} />
      <CodeBlock title={PYTHON} label={PYTHON} code={recipe.python} />
    </div>
  )
}

function EventRecipes() {
  const brand = useBrand()
  return <Recipes recipe={eventRecipe(headerPrefix(brand.ShortName))} />
}

export function VerifyRequests({ kind }: Readonly<{ kind: Kind }>) {
  const { t } = useTranslation('eventWebhooks')
  const [open, setOpen] = useState(false)
  return (
    <div className="space-y-3">
      <Button
        type="button"
        variant="ghost"
        size="sm"
        aria-expanded={open}
        onClick={() => {
          setOpen((v) => !v)
        }}
      >
        {t('verify.show')}
      </Button>
      {open ? (
        kind === 'event' ? (
          <EventRecipes />
        ) : (
          <Recipes recipe={STATUS_RECIPE} />
        )
      ) : null}
    </div>
  )
}

// ref: ee4c0af349c9
