export function CodeBlock({ value, className = '' }: { value: unknown; className?: string }) {
  const text = typeof value === 'string' ? value : JSON.stringify(value, null, 2)
  return (
    <pre className={`overflow-x-auto rounded-lg border border-white/5 bg-black/40 px-4 py-3 font-mono text-xs leading-relaxed text-slate-100 ${className}`}>
      <code>{text}</code>
    </pre>
  )
}
