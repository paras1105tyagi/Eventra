import { Button } from './Button'

export function LoadMore({ hasMore, loading, onLoadMore }: { hasMore: boolean; loading: boolean; onLoadMore: () => void }) {
  if (!hasMore) {
    return null
  }
  return (
    <div className="flex justify-center border-t border-slate-100 py-3">
      <Button variant="secondary" size="sm" onClick={onLoadMore} loading={loading}>
        Load more
      </Button>
    </div>
  )
}
