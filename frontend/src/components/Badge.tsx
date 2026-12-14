import type { ReactNode } from 'react'

export type BadgeTone = 'slate' | 'emerald' | 'rose' | 'amber' | 'sky' | 'indigo'

const tones: Record<BadgeTone, string> = {
  slate: 'bg-slate-800 text-slate-300 ring-slate-400/20',
  emerald: 'bg-emerald-500/10 text-emerald-300 ring-emerald-400/30',
  rose: 'bg-rose-500/10 text-rose-300 ring-rose-400/30',
  amber: 'bg-amber-500/10 text-amber-200 ring-amber-400/30',
  sky: 'bg-sky-500/10 text-sky-300 ring-sky-400/30',
  indigo: 'bg-indigo-500/15 text-indigo-300 ring-indigo-400/30',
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
