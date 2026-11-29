import { useEffect } from 'react'
import { useBeforeUnload, useBlocker } from 'react-router'

export function useLeaveProtection(dirty: boolean, pending: boolean) {
  const blocker = useBlocker(({ currentLocation, nextLocation }) => (dirty || pending) && currentLocation.pathname !== nextLocation.pathname)
  useBeforeUnload(event => { if (dirty || pending) { event.preventDefault(); event.returnValue = '' } })
  useEffect(() => { if (blocker.state === 'blocked' && !pending && !dirty) blocker.proceed() }, [blocker, dirty, pending])
  return blocker
}
