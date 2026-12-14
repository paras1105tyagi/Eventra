import type { LucideIcon } from 'lucide-react'
import type { ReactNode } from 'react'

interface CardProps {
  title?: ReactNode
  description?: ReactNode
  actions?: ReactNode
  children: ReactNode
  flush?: boolean
  className?: string
}

export const surfaceClass = 'rounded-xl border border-white/[0.07] bg-slate-900/60 shadow-xl shadow-black/20 backdrop-blur'

export function Card({ title, description, actions, children, flush = false, className = '' }: CardProps) {
  return (
    <section className={`overflow-hidden ${surfaceClass} ${className}`}>
      {(title || actions) && (
        <header className="flex items-start justify-between gap-4 border-b border-white/[0.06] px-5 py-4">
          <div>
            {title && <h2 className="text-sm font-semibold text-slate-100">{title}</h2>}
            {description && <p className="mt-0.5 text-sm text-slate-400">{description}</p>}
          </div>
          {actions && <div className="flex shrink-0 items-center gap-2">{actions}</div>}
        </header>
      )}
      <div className={flush ? '' : 'px-5 py-4'}>{children}</div>
    </section>
  )
}

export type KpiTone = 'indigo' | 'emerald' | 'rose' | 'amber' | 'sky'

const kpiTones: Record<KpiTone, { icon: string; glow: string }> = {
  indigo: { icon: 'bg-indigo-500/15 text-indigo-300 ring-indigo-400/20', glow: 'from-indigo-500/10' },
  emerald: { icon: 'bg-emerald-500/15 text-emerald-300 ring-emerald-400/20', glow: 'from-emerald-500/10' },
  rose: { icon: 'bg-rose-500/15 text-rose-300 ring-rose-400/20', glow: 'from-rose-500/10' },
  amber: { icon: 'bg-amber-500/15 text-amber-300 ring-amber-400/20', glow: 'from-amber-500/10' },
  sky: { icon: 'bg-sky-500/15 text-sky-300 ring-sky-400/20', glow: 'from-sky-500/10' },
}

interface KpiCardProps {
  label: string
  value: ReactNode
  hint?: ReactNode
  icon: LucideIcon
  tone?: KpiTone
}

export function KpiCard({ label, value, hint, icon: Icon, tone = 'indigo' }: KpiCardProps) {
  const t = kpiTones[tone]
  return (
    <div className={`relative overflow-hidden px-5 py-4 ${surfaceClass}`}>
      <div className={`pointer-events-none absolute inset-0 bg-gradient-to-br ${t.glow} to-transparent`} aria-hidden="true" />
      <div className="relative flex items-start justify-between gap-3">
        <div className="min-w-0">
          <p className="text-sm text-slate-400">{label}</p>
          <p className="mt-1.5 text-3xl font-semibold tracking-tight text-slate-50 tabular-nums">{value}</p>
          {hint && <p className="mt-1 truncate text-xs text-slate-400">{hint}</p>}
        </div>
        <span className={`grid size-10 shrink-0 place-items-center rounded-lg ring-1 ring-inset ${t.icon}`} aria-hidden="true">
          <Icon className="size-5" />
        </span>
      </div>
    </div>
  )
}
