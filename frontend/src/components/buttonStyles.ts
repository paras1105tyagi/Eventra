export type Variant = 'primary' | 'secondary' | 'danger' | 'ghost'
export type Size = 'sm' | 'md'

const variants: Record<Variant, string> = {
  primary: 'bg-gradient-to-r from-indigo-500 to-violet-500 text-white hover:from-indigo-400 hover:to-violet-400 shadow-lg shadow-indigo-500/20',
  secondary: 'bg-white/5 text-slate-200 border border-white/10 hover:bg-white/10',
  danger: 'bg-rose-600 text-white hover:bg-rose-500 shadow-sm',
  ghost: 'text-slate-400 hover:bg-white/5 hover:text-slate-100',
}

const sizes: Record<Size, string> = {
  sm: 'px-2.5 py-1 text-xs',
  md: 'px-3.5 py-2 text-sm',
}

const buttonBase =
  'inline-flex items-center justify-center gap-2 rounded-lg font-medium transition-colors focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-indigo-400 disabled:cursor-not-allowed disabled:opacity-50'

export function buttonClass(variant: Variant = 'primary', size: Size = 'md') {
  return `${buttonBase} ${variants[variant]} ${sizes[size]}`
}
