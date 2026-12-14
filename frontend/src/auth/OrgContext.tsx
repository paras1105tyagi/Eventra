import { createContext, use } from 'react'
import type { Membership } from '../lib/types'

export const OrgContext = createContext<Membership | null>(null)

export function useOrg(): Membership {
  const org = use(OrgContext)
  if (!org) {
    throw new Error('useOrg must be used inside an organization route')
  }
  return org
}

export function useIsOwner(): boolean {
  return useOrg().role === 'owner'
}

export function useOrgPath(): (path?: string) => string {
  const org = useOrg()
  return (path = '') => `/orgs/${org.id}${path}`
}
