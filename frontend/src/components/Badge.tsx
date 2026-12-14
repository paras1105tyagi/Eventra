import type { ReactNode } from 'react'

export type BadgeTone = 'slate' | 'emerald' | 'rose' | 'amber' | 'sky' | 'indigo'

const tones: Record<BadgeTone, string> = {
  slate: 'bg-slate-100 text-slate-700 ring-slate-500/20',
  emerald: 'bg-emerald-50 text-emerald-700 ring-emerald-600/20',
  rose: 'bg-rose-50 text-rose-700 ring-rose-600/20',
  amber: 'bg-amber-50 text-amber-800 ring-amber-600/20',
  sky: 'bg-sky-50 text-sky-700 ring-sky-600/20',
  indigo: 'bg-indigo-50 text-indigo-700 ring-indigo-600/20',
}

export function Badge({ tone = 'slate', children }: { tone?: BadgeTone; children: ReactNode }) {
  return (
    <span className={`inline-flex items-center gap-1 rounded-full px-2 py-0.5 text-xs font-medium ring-1 ring-inset ${tones[tone]}`}>
      {children}
    </span>
  )
}

const statusTones: Record<string, BadgeTone> = {
  succeeded: 'emerald',
  failed: 'rose',
  running: 'sky',
  pending: 'amber',
}

export function StatusBadge({ status }: { status: string }) {
  const tone = statusTones[status] ?? 'slate'
  return (
    <Badge tone={tone}>
      <span className={`size-1.5 rounded-full bg-current ${status === 'running' ? 'animate-pulse' : ''}`} aria-hidden="true" />
      {status}
    </Badge>
  )
}
