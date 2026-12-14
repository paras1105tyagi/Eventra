import { Area, AreaChart, Bar, BarChart, CartesianGrid, Cell, Pie, PieChart, ResponsiveContainer, Tooltip, XAxis, YAxis } from 'recharts'
import { statusColors } from '../lib/chartColors'
import type { Stats, StatsPoint, StatsRange } from '../lib/types'


const grid = '#1e293b'
const axisTick = { fill: '#94a3b8', fontSize: 12 }

interface TooltipEntry {
  name?: string | number
  value?: number | string
  color?: string
  payload?: { fill?: string }
}

interface ChartTooltipProps {
  active?: boolean
  label?: string | number
  payload?: TooltipEntry[]
  labelFormatter?: (label: string | number) => string
}

function ChartTooltip({ active, label, payload, labelFormatter }: ChartTooltipProps) {
  if (!active || !payload?.length) {
    return null
  }
  return (
    <div className="rounded-lg border border-white/10 bg-slate-900/95 px-3 py-2 text-xs shadow-xl backdrop-blur">
      {label !== undefined && <p className="mb-1 font-medium text-slate-200">{labelFormatter ? labelFormatter(label) : label}</p>}
      <ul className="space-y-0.5">
        {payload.map((entry) => (
          <li key={String(entry.name)} className="flex items-center gap-2 text-slate-300">
            <span className="size-2 rounded-full" style={{ backgroundColor: entry.color ?? entry.payload?.fill }} aria-hidden="true" />
            <span className="capitalize">{entry.name}</span>
            <span className="ml-auto pl-4 font-medium text-slate-100 tabular-nums">{entry.value}</span>
          </li>
        ))}
      </ul>
    </div>
  )
}

export function Legend({ items }: { items: { label: string; color: string; value?: number | string }[] }) {
  return (
    <ul className="flex flex-wrap items-center gap-x-4 gap-y-1 text-xs text-slate-400">
      {items.map((item) => (
        <li key={item.label} className="flex items-center gap-1.5">
          <span className="size-2.5 rounded-sm" style={{ backgroundColor: item.color }} aria-hidden="true" />
          {item.label}
          {item.value !== undefined && <span className="font-medium text-slate-200 tabular-nums">{item.value}</span>}
        </li>
      ))}
    </ul>
  )
}

function bucketLabel(iso: string, stepSeconds: number): string {
  const date = new Date(iso)
  if (stepSeconds >= 6 * 3600) {
    return date.toLocaleString(undefined, { month: 'short', day: 'numeric', hour: '2-digit', minute: '2-digit' })
  }
  return date.toLocaleTimeString(undefined, { hour: '2-digit', minute: '2-digit' })
}

export function ExecutionsChart({ series, stepSeconds }: { series: StatsPoint[]; stepSeconds: number }) {
  const data = series.map((p) => ({ ...p, label: bucketLabel(p.start, stepSeconds) }))
  const shown = (['succeeded', 'failed', 'running'] as const).filter((key) => series.some((p) => p[key] > 0))
  return (
    <div className="h-72 w-full" role="img" aria-label="Workflow executions over time, stacked by status">
      <ResponsiveContainer>
        <AreaChart data={data} margin={{ top: 8, right: 8, bottom: 0, left: -16 }}>
          <defs>
            {(['succeeded', 'failed', 'running'] as const).map((key) => (
              <linearGradient key={key} id={`fill-${key}`} x1="0" y1="0" x2="0" y2="1">
                <stop offset="0%" stopColor={statusColors[key]} stopOpacity={0.45} />
                <stop offset="100%" stopColor={statusColors[key]} stopOpacity={0.02} />
              </linearGradient>
            ))}
          </defs>
          <CartesianGrid stroke={grid} vertical={false} />
          <XAxis dataKey="label" tick={axisTick} tickLine={false} axisLine={{ stroke: '#334155' }} minTickGap={32} />
          <YAxis allowDecimals={false} tick={axisTick} tickLine={false} axisLine={false} />
          <Tooltip content={<ChartTooltip />} cursor={{ stroke: '#475569', strokeDasharray: '4 4' }} />
          {shown.map((key) => (
            <Area
              key={key}
              type="monotone"
              dataKey={key}
              name={key}
              stackId="executions"
              stroke={statusColors[key]}
              strokeWidth={2}
              fill={`url(#fill-${key})`}
              isAnimationActive={false}
              activeDot={{ r: 4, strokeWidth: 2, stroke: '#0f172a' }}
            />
          ))}
        </AreaChart>
      </ResponsiveContainer>
    </div>
  )
}

export function SuccessRing({ rate, label = 'success rate' }: { rate: number | null; label?: string }) {
  const percent = rate === null ? null : Math.round(rate * 100)
  const color = percent === null ? statusColors.neutral : percent >= 90 ? statusColors.succeeded : percent >= 60 ? statusColors.running : statusColors.failed
  const radius = 52
  const circumference = 2 * Math.PI * radius
  const filled = percent === null ? 0 : (percent / 100) * circumference
  return (
    <div className="relative grid size-40 place-items-center" role="img" aria-label={percent === null ? 'No finished executions yet' : `${percent}% ${label}`}>
      <svg viewBox="0 0 120 120" className="absolute inset-0 -rotate-90">
        <circle cx="60" cy="60" r={radius} fill="none" stroke="#1e293b" strokeWidth="10" />
        <circle
          cx="60"
          cy="60"
          r={radius}
          fill="none"
          stroke={color}
          strokeWidth="10"
          strokeLinecap="round"
          strokeDasharray={`${filled} ${circumference}`}
          style={{ transition: 'stroke-dasharray 600ms ease' }}
        />
      </svg>
      <div className="text-center">
        <p className="text-3xl font-semibold text-slate-50 tabular-nums">{percent === null ? '—' : `${percent}%`}</p>
        <p className="text-xs text-slate-400">{label}</p>
      </div>
    </div>
  )
}

export function OutcomeDonut({ actions }: { actions: Stats['actions'] }) {
  const slices = [
    { name: 'first try', value: actions.first_try, fill: statusColors.succeeded },
    { name: 'after retries', value: actions.recovered, fill: statusColors.running },
    { name: 'failed', value: actions.failed, fill: statusColors.failed },
    { name: 'in progress', value: actions.in_progress, fill: statusColors.neutral },
  ]
  const total = slices.reduce((sum, s) => sum + s.value, 0)
  return (
    <div className="flex flex-col items-center gap-4 sm:flex-row">
      <div className="relative size-40 shrink-0" role="img" aria-label="Action outcomes">
        {total > 0 ? (
          <ResponsiveContainer>
            <PieChart>
              <Pie data={slices} dataKey="value" nameKey="name" innerRadius={48} outerRadius={70} paddingAngle={2} stroke="#0f172a" strokeWidth={2} isAnimationActive={false}>
                {slices.map((s) => (
                  <Cell key={s.name} fill={s.fill} />
                ))}
              </Pie>
              <Tooltip content={<ChartTooltip />} />
            </PieChart>
          </ResponsiveContainer>
        ) : (
          <div className="size-full rounded-full border-[10px] border-slate-800" />
        )}
        <div className="pointer-events-none absolute inset-0 grid place-items-center text-center">
          <div>
            <p className="text-2xl font-semibold text-slate-50 tabular-nums">{total}</p>
            <p className="text-xs text-slate-400">actions</p>
          </div>
        </div>
      </div>
      <ul className="w-full space-y-2 text-sm">
        {slices.map((s) => (
          <li key={s.name} className="flex items-center gap-2">
            <span className="size-2.5 rounded-sm" style={{ backgroundColor: s.fill }} aria-hidden="true" />
            <span className="text-slate-300 capitalize">{s.name}</span>
            <span className="ml-auto font-medium text-slate-100 tabular-nums">{s.value}</span>
          </li>
        ))}
      </ul>
    </div>
  )
}

interface StackedBarDatum {
  name: string
  succeeded: number
  failed: number
}

export function StackedBars({ data, label }: { data: StackedBarDatum[]; label: string }) {
  const height = Math.max(160, data.length * 44 + 24)
  return (
    <div className="w-full" style={{ height }} role="img" aria-label={label}>
      <ResponsiveContainer>
        <BarChart data={data} layout="vertical" margin={{ top: 0, right: 16, bottom: 0, left: 8 }} barCategoryGap={10}>
          <CartesianGrid stroke={grid} horizontal={false} />
          <XAxis type="number" allowDecimals={false} tick={axisTick} tickLine={false} axisLine={false} />
          <YAxis type="category" dataKey="name" width={150} tick={{ ...axisTick, fill: '#cbd5e1' }} tickLine={false} axisLine={false} />
          <Tooltip content={<ChartTooltip />} cursor={{ fill: 'rgba(255,255,255,0.03)' }} />
          <Bar dataKey="succeeded" name="succeeded" stackId="s" fill={statusColors.succeeded} stroke="#0f172a" strokeWidth={2} isAnimationActive={false} />
          <Bar dataKey="failed" name="failed" stackId="s" fill={statusColors.failed} stroke="#0f172a" strokeWidth={2} radius={[0, 4, 4, 0]} isAnimationActive={false} />
        </BarChart>
      </ResponsiveContainer>
    </div>
  )
}

const rangeLabels: Record<StatsRange, string> = { '1h': 'Last hour', '24h': '24 hours', '7d': '7 days' }

export function RangeTabs({ value, onChange }: { value: StatsRange; onChange: (range: StatsRange) => void }) {
  return (
    <div role="radiogroup" aria-label="Time range" className="inline-flex rounded-lg border border-white/10 bg-white/5 p-0.5">
      {(Object.keys(rangeLabels) as StatsRange[]).map((range) => (
        <button
          key={range}
          type="button"
          role="radio"
          aria-checked={value === range}
          onClick={() => onChange(range)}
          className={`rounded-md px-3 py-1 text-xs font-medium transition-colors ${
            value === range ? 'bg-indigo-500 text-white shadow' : 'text-slate-400 hover:text-slate-100'
          }`}
        >
          {rangeLabels[range]}
        </button>
      ))}
    </div>
  )
}

export function LiveDot() {
  return (
    <span className="inline-flex items-center gap-1.5 text-xs text-slate-400">
      <span className="relative flex size-2">
        <span className="absolute inline-flex size-full animate-ping rounded-full bg-emerald-400 opacity-60" />
        <span className="relative inline-flex size-2 rounded-full bg-emerald-400" />
      </span>
      Live
    </span>
  )
}
