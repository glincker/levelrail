#!/usr/bin/env node
// Local web vitals on key routes via the agent-browser CLI (no new dependency).
// Usage: PERF_VITALS_LOGIN_URL=<login link> node scripts/perf-vitals.mjs <base-url>
// Budgets come from scripts/perf-budget.txt (vitals_* keys); exit 1 when one is exceeded.
import { execFileSync } from 'node:child_process'
import { readFileSync } from 'node:fs'
import { dirname, join } from 'node:path'
import { fileURLToPath } from 'node:url'

const base = (process.argv[2] ?? '').replace(/\/$/, '')
const loginUrl = process.env.PERF_VITALS_LOGIN_URL ?? ''
if (!base) {
	process.stderr.write('usage: perf-vitals.mjs <base-url>\n')
	process.exit(2)
}
const session = `perf-vitals-${process.pid}`
const budgetFile = join(dirname(fileURLToPath(import.meta.url)), 'perf-budget.txt')
const budgets = Object.fromEntries(
	readFileSync(budgetFile, 'utf8')
		.split('\n')
		.filter((l) => /^vitals_/.test(l))
		.map((l) => l.trim().split(/\s+/))
		.map(([k, v]) => [k, Number(v)]),
)

// Output is never echoed on failure: the login URL is a credential.
function ab(...args) {
	try {
		return execFileSync('agent-browser', ['--session', session, ...args], {
			encoding: 'utf8',
			stdio: ['ignore', 'pipe', 'ignore'],
		}).trim()
	} catch {
		throw new Error(`agent-browser ${args[0]} failed`)
	}
}
function evalJson(js) {
	let out = JSON.parse(ab('eval', js))
	if (typeof out === 'string') out = JSON.parse(out)
	return out
}

const install = `(() => {
  const v = (window.__v = { lcp: 0, cls: 0, ev: [] });
  const obs = (type, fn, opts) => { try { new PerformanceObserver((l) => l.getEntries().forEach(fn)).observe({ type, buffered: true, ...opts }) } catch {} };
  obs('largest-contentful-paint', (e) => { v.lcp = e.startTime });
  obs('layout-shift', (e) => { if (!e.hadRecentInput) v.cls += e.value });
  obs('event', (e) => { v.ev.push([e.name, e.startTime, e.processingStart, e.processingEnd, e.duration]) }, { durationThreshold: 16 });
  return 'ok';
})()`
const read = `JSON.stringify(window.__v)`

function inp(events) {
	const slow = events.filter((e) => e[0] === 'click' || e[0] === 'pointerup' || e[0] === 'pointerdown').sort((a, b) => b[4] - a[4])[0]
	if (!slow) return null
	const [, start, procStart, procEnd, dur] = slow
	return { total: dur, delay: procStart - start, processing: procEnd - procStart, presentation: Math.max(0, start + dur - procEnd) }
}

const fmt = (n) => Math.round(n)
let failed = false
function check(key, value, route) {
	if (budgets[key] !== undefined && value > budgets[key]) {
		process.stdout.write(`vitals budget exceeded: ${key} is ${value} on ${route} (budget ${budgets[key]})\n`)
		failed = true
	}
}

try {
	if (loginUrl) {
		// The link is single use and short lived; agent-browser has no stdin form, so it
		// passes through argv. Keep it out of logs and shell history.
		ab('open', loginUrl)
		ab('wait', '2500')
		// The link page asks for a confirm click before it signs in.
		const confirm = evalJson(`JSON.stringify((() => { const b = document.querySelector('button[type="submit"]') ?? [...document.querySelectorAll('button')].find((x) => x.textContent.trim() === 'Sign in'); if (!b) return 'missing'; b.click(); return 'clicked' })())`)
		if (confirm === 'missing') {
			process.stderr.write('login confirm button not found\n')
			process.exit(2)
		}
		ab('wait', '2500')
	}
	ab('open', `${base}/apps`)
	ab('wait', '2000')
	const first = evalJson(`JSON.stringify(([...document.querySelectorAll('a[href^="/apps/"]')].map((a) => a.getAttribute('href')).find((h) => h.split('/').length === 3 && h !== '/apps/new') ?? '/apps'))`)
	const routes = ['/', '/projects', first, '/nodes', '/inbox', '/query']
	for (const route of routes) {
		ab('open', `${base}${route}`)
		ab('wait', '2500')
		evalJson(`JSON.stringify(${install})`)
		ab('click', 'main')
		ab('wait', '500')
		const v = evalJson(read)
		if (!v) {
			process.stdout.write(`${route}\tno vitals (page navigated away on click)\n`)
			failed = true
			continue
		}
		const i = inp(v.ev)
		const cls = Math.round(v.cls * 1000) / 1000
		const part = i ? `${fmt(i.total)} (${fmt(i.delay)}/${fmt(i.processing)}/${fmt(i.presentation)})` : '<16 (below event timing floor)'
		process.stdout.write(`${route}\tLCP ${fmt(v.lcp)} ms\tCLS ${cls}\tINP ${part} ms\n`)
		check('vitals_lcp_ms', v.lcp, route)
		check('vitals_cls_x1000', cls * 1000, route)
		if (i) {
			check('vitals_inp_ms', i.total, route)
			check('vitals_inp_delay_ms', i.delay, route)
			check('vitals_inp_processing_ms', i.processing, route)
			check('vitals_inp_presentation_ms', i.presentation, route)
		}
	}
} finally {
	try {
		ab('close')
	} catch {
		// session may already be gone
	}
}
process.exit(failed ? 1 : 0)
