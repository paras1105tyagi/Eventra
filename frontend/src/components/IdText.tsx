import { shortId } from '../lib/format'

export function IdText({ id }: { id: string }) {
  return (
    <span className="font-mono text-xs text-slate-400" title={id}>
      …{shortId(id)}
    </span>
  )
}
