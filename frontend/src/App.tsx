import { useCallback, useEffect, useState } from 'react'

type Status = 'checking' | 'up' | 'down'

type Check = {
  label: string
  path: string
}

const checks: Check[] = [
  { label: 'API', path: '/healthz' },
  { label: 'Database', path: '/readyz' },
]

async function probe(path: string, signal: AbortSignal): Promise<Status> {
  try {
    const response = await fetch(path, { signal })
    return response.ok ? 'up' : 'down'
  } catch (error) {
    if (error instanceof DOMException && error.name === 'AbortError') {
      throw error
    }
    return 'down'
  }
}

const statusStyles: Record<Status, string> = {
  checking: 'bg-slate-100 text-slate-600',
  up: 'bg-emerald-100 text-emerald-700',
  down: 'bg-rose-100 text-rose-700',
}

const statusText: Record<Status, string> = {
  checking: 'Checking…',
  up: 'Operational',
  down: 'Unavailable',
}

function App() {
  const [statuses, setStatuses] = useState<Record<string, Status>>({})
  const [refreshKey, setRefreshKey] = useState(0)

  const refresh = useCallback(() => setRefreshKey((key) => key + 1), [])

  useEffect(() => {
    const controller = new AbortController()

    Promise.all(
      checks.map(async (check) => [check.path, await probe(check.path, controller.signal)] as const),
    )
      .then((results) => setStatuses(Object.fromEntries(results)))
      .catch(() => {})

    return () => controller.abort()
  }, [refreshKey])

  const isChecking = checks.some((check) => !statuses[check.path])

  return (
    <main className="min-h-screen bg-slate-50 text-slate-900">
      <div className="mx-auto max-w-xl px-6 py-16">
        <h1 className="text-3xl font-semibold tracking-tight">Eventra</h1>
        <p className="mt-2 text-slate-600">Event ingestion and workflow automation platform.</p>

        <section aria-labelledby="status-heading" className="mt-10 rounded-xl border border-slate-200 bg-white p-6 shadow-sm">
          <div className="flex items-center justify-between">
            <h2 id="status-heading" className="text-lg font-medium">
              System status
            </h2>
            <button
              type="button"
              onClick={() => {
                setStatuses({})
                refresh()
              }}
              disabled={isChecking}
              className="rounded-md border border-slate-300 px-3 py-1.5 text-sm font-medium hover:bg-slate-100 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-indigo-600 disabled:cursor-not-allowed disabled:opacity-50"
            >
              Refresh
            </button>
          </div>

          <ul className="mt-4 divide-y divide-slate-100" aria-live="polite">
            {checks.map((check) => {
              const status = statuses[check.path] ?? 'checking'
              return (
                <li key={check.path} className="flex items-center justify-between py-3">
                  <span className="font-medium">{check.label}</span>
                  <span className={`rounded-full px-2.5 py-0.5 text-sm font-medium ${statusStyles[status]}`}>
                    {statusText[status]}
                  </span>
                </li>
              )
            })}
          </ul>
        </section>
      </div>
    </main>
  )
}

export default App
