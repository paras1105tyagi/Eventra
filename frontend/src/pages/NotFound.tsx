import { Link } from 'react-router'
import { buttonClass } from '../components/buttonStyles'
import { useDocumentTitle } from '../lib/hooks'

export function NotFound({ message = 'This page does not exist, or you do not have access to it.' }: { message?: string }) {
  useDocumentTitle('Not found')
  return (
    <div className="mx-auto max-w-md px-6 py-24 text-center">
      <p className="text-sm font-semibold text-indigo-400">404</p>
      <h1 className="mt-2 text-2xl font-semibold tracking-tight text-slate-100">Not found</h1>
      <p className="mt-2 text-sm text-slate-400">{message}</p>
      <Link to="/" className={`${buttonClass('secondary')} mt-6`}>
        Go home
      </Link>
    </div>
  )
}
