import { useCallback, useEffect, useEffectEvent, useRef, useState } from 'react'
import { isAbort } from './api'
import type { Page } from './types'

interface QueryResultState<T> {
  key: string
  version: number
  data: T | undefined
  error: unknown
}

export interface QueryResult<T> {
  data: T | undefined
  error: unknown
  loading: boolean
  reload: () => void
  refresh: () => void
}

export function useQuery<T>(key: string, load: (signal: AbortSignal) => Promise<T>): QueryResult<T> {
  const [result, setResult] = useState<QueryResultState<T> | null>(null)
  const [version, setVersion] = useState(0)
  const runLoad = useEffectEvent(load)

  useEffect(() => {
    const controller = new AbortController()
    runLoad(controller.signal).then(
      (data) => setResult({ key, version, data, error: undefined }),
      (error: unknown) => {
        if (!isAbort(error)) {
          setResult((prev) => ({ key, version, data: prev?.key === key ? prev.data : undefined, error }))
        }
      },
    )
    return () => controller.abort()
  }, [key, version])

  const reload = useCallback(() => setVersion((v) => v + 1), [])
  const sameKey = result?.key === key
  const settled = sameKey && result.version === version
  return {
    data: sameKey ? result.data : undefined,
    error: settled ? result.error : undefined,
    loading: !settled,
    reload,
    refresh: () => {
      if (settled) {
        reload()
      }
    },
  }
}

interface ListResultState<T> {
  key: string
  version: number
  items: T[]
  nextCursor: string | null
  pages: number
  error: unknown
}

export interface CursorListResult<T> {
  items: T[]
  hasMore: boolean
  error: unknown
  loading: boolean
  loadMore: () => void
  reload: () => void
  refresh: () => void
}

export function useCursorList<T>(
  key: string,
  fetchPage: (cursor: string | null, signal: AbortSignal) => Promise<Page<T>>,
): CursorListResult<T> {
  const [result, setResult] = useState<ListResultState<T> | null>(null)
  const [version, setVersion] = useState(0)
  const [loadingMore, setLoadingMore] = useState(false)
  const runFetch = useEffectEvent(fetchPage)
  const moreController = useRef<AbortController | null>(null)

  useEffect(() => {
    const controller = new AbortController()
    runFetch(null, controller.signal).then(
      (page) => {
        moreController.current?.abort()
        setLoadingMore(false)
        setResult({ key, version, items: page.items, nextCursor: page.nextCursor, pages: 1, error: undefined })
      },
      (error: unknown) => {
        if (!isAbort(error)) {
          setResult((prev) =>
            prev?.key === key ? { ...prev, version, error } : { key, version, items: [], nextCursor: null, pages: 1, error },
          )
        }
      },
    )
    return () => controller.abort()
  }, [key, version])

  useEffect(() => () => moreController.current?.abort(), [])

  const sameKey = result?.key === key
  const settled = sameKey && result.version === version
  const cursor = sameKey ? result.nextCursor : null
  const extended = sameKey && result.pages > 1

  const loadMore = useCallback(() => {
    if (!cursor || !settled || loadingMore) {
      return
    }
    const controller = new AbortController()
    moreController.current = controller
    setLoadingMore(true)
    fetchPage(cursor, controller.signal).then(
      (page) => {
        setLoadingMore(false)
        setResult((prev) =>
          prev && prev.key === key && prev.nextCursor === cursor
            ? { ...prev, items: [...prev.items, ...page.items], nextCursor: page.nextCursor, pages: prev.pages + 1, error: undefined }
            : prev,
        )
      },
      (error: unknown) => {
        if (!isAbort(error)) {
          setLoadingMore(false)
          setResult((prev) => (prev && prev.key === key ? { ...prev, error } : prev))
        }
      },
    )
  }, [cursor, settled, loadingMore, fetchPage, key])

  const reload = useCallback(() => setVersion((v) => v + 1), [])
  return {
    items: sameKey ? result.items : [],
    hasMore: cursor !== null,
    error: sameKey ? result.error : undefined,
    loading: !settled || loadingMore,
    loadMore,
    reload,
    refresh: () => {
      if (settled && !loadingMore && !extended) {
        reload()
      }
    },
  }
}

export interface ActionState<A extends unknown[], R> {
  run: (...args: A) => Promise<R | undefined>
  pending: boolean
  error: unknown
  reset: () => void
}

export function useAction<A extends unknown[], R>(action: (...args: A) => Promise<R>): ActionState<A, R> {
  const [pending, setPending] = useState(false)
  const [error, setError] = useState<unknown>(undefined)
  const mounted = useRef(true)

  useEffect(() => {
    mounted.current = true
    return () => {
      mounted.current = false
    }
  }, [])

  const run = useCallback(
    async (...args: A) => {
      setPending(true)
      setError(undefined)
      try {
        return await action(...args)
      } catch (err) {
        if (mounted.current) {
          setError(err)
        }
        return undefined
      } finally {
        if (mounted.current) {
          setPending(false)
        }
      }
    },
    [action],
  )

  const reset = useCallback(() => setError(undefined), [])
  return { run, pending, error, reset }
}

export function useInterval(callback: () => void, delayMs: number | null) {
  const onTick = useEffectEvent(callback)
  useEffect(() => {
    if (delayMs === null) {
      return
    }
    const id = window.setInterval(() => onTick(), delayMs)
    return () => window.clearInterval(id)
  }, [delayMs])
}

export function useDocumentTitle(title: string) {
  useEffect(() => {
    document.title = title ? `${title} · Eventra` : 'Eventra'
  }, [title])
}
