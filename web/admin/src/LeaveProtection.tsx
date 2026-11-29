import { useRef } from 'react'
import { AlertDialog } from 'radix-ui'
import { Button } from '@/components/ui/button'
import type { useLeaveProtection } from './useLeaveProtection'

export function LeaveProtection({ blocker, pending }: { blocker: ReturnType<typeof useLeaveProtection>; pending: boolean }) {
  const previousFocus=useRef<HTMLElement|null>(null)
  return <AlertDialog.Root open={blocker.state === 'blocked' && !pending} onOpenChange={open => { if (!open && blocker.state === 'blocked') blocker.reset() }}><AlertDialog.Portal><div className="leave-overlay" aria-hidden="true" /><AlertDialog.Content className="leave-dialog" onOpenAutoFocus={()=>{previousFocus.current=document.activeElement as HTMLElement}} onCloseAutoFocus={e=>{e.preventDefault();if(previousFocus.current?.isConnected)previousFocus.current.focus()}}><AlertDialog.Title>放弃未保存的修改？</AlertDialog.Title><AlertDialog.Description>离开后，本页尚未保存的修改将丢失。</AlertDialog.Description><div className="button-row"><AlertDialog.Cancel asChild><Button variant="outline">继续编辑</Button></AlertDialog.Cancel><Button variant="destructive" onClick={() => { if (blocker.state === 'blocked') blocker.proceed() }}>放弃并离开</Button></div></AlertDialog.Content></AlertDialog.Portal></AlertDialog.Root>
}
