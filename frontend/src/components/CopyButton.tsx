import { useEffect, useState } from 'react'
import { Button } from './Button'

export function CopyButton({ value, label = 'Copy' }: { value: string; label?: string }) {
  const [state, setState] = useState<'idle' | 'copied' | 'failed'>('idle')

  useEffect(() => {
    if (state === 'idle') {
      return
    }
    const id = window.setTimeout(() => setState('idle'), 2000)
    return () => window.clearTimeout(id)
  }, [state])

  const copy = () => {
    if (!navigator.clipboard) {
      setState('failed')
      return
    }
    navigator.clipboard.writeText(value).then(
      () => setState('copied'),
      () => setState('failed'),
    )
  }

  return (
    <Button variant="secondary" size="sm" onClick={copy} aria-live="polite">
      {state === 'copied' ? 'Copied' : state === 'failed' ? 'Copy failed' : label}
    </Button>
  )
}
