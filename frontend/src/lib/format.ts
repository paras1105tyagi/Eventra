const dateTimeFormat = new Intl.DateTimeFormat(undefined, { dateStyle: 'medium', timeStyle: 'medium' })
const relativeFormat = new Intl.RelativeTimeFormat(undefined, { numeric: 'auto' })

const units: [Intl.RelativeTimeFormatUnit, number][] = [
  ['year', 365 * 24 * 3600],
  ['month', 30 * 24 * 3600],
  ['week', 7 * 24 * 3600],
  ['day', 24 * 3600],
  ['hour', 3600],
  ['minute', 60],
  ['second', 1],
]

export function formatDateTime(iso: string): string {
  return dateTimeFormat.format(new Date(iso))
}

export function formatRelative(iso: string, now: number = Date.now()): string {
  const seconds = Math.round((new Date(iso).getTime() - now) / 1000)
  for (const [unit, size] of units) {
    if (Math.abs(seconds) >= size || unit === 'second') {
      return relativeFormat.format(Math.round(seconds / size), unit)
    }
  }
  return relativeFormat.format(0, 'second')
}

export function formatDuration(startIso: string, endIso: string | null): string {
  if (!endIso) {
    return '—'
  }
  const ms = new Date(endIso).getTime() - new Date(startIso).getTime()
  if (ms < 1000) {
    return `${Math.max(ms, 0)} ms`
  }
  return `${(ms / 1000).toFixed(1)} s`
}

export function shortId(id: string): string {
  return id.slice(-8)
}

export function actionTarget(type: string, config: Record<string, unknown>): string {
  if (type === 'webhook' && typeof config.url === 'string') {
    return config.url
  }
  if (type === 'email' && typeof config.to === 'string') {
    return config.to
  }
  return '—'
}

export function percent(rate: number | null): string {
  return rate === null ? '—' : `${Math.round(rate * 100)}%`
}
