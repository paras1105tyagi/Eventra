import type { ReactNode } from 'react'

export function DetailList({ items }: { items: { label: string; value: ReactNode }[] }) {
  return (
    <dl className="grid grid-cols-1 gap-x-6 gap-y-4 sm:grid-cols-2">
      {items.map((item) => (
        <div key={item.label} className="min-w-0">
          <dt className="text-xs font-medium tracking-wide text-slate-400 uppercase">{item.label}</dt>
          <dd className="mt-1 truncate text-sm text-slate-100">{item.value}</dd>
        </div>
      ))}
    </dl>
  )
}
