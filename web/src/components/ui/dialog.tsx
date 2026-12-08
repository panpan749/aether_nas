import * as Dialog from '@radix-ui/react-dialog'
import { X } from 'lucide-react'
import type { ReactNode } from 'react'
export function Modal({
  title,
  children,
  onClose,
  wide = false,
  description,
}: {
  title: string
  children: ReactNode
  onClose: () => void
  wide?: boolean
  description?: string
}) {
  return (
    <Dialog.Root
      open
      onOpenChange={(v) => {
        if (!v) onClose()
      }}
    >
      <Dialog.Portal>
        <Dialog.Overlay className="scrim" />
        <Dialog.Content
          className={'modal ' + (wide ? 'wide' : '')}
          aria-describedby={description ? 'modal-description' : undefined}
        >
          <header className="modal-head">
            <Dialog.Title>{title}</Dialog.Title>
            <Dialog.Close aria-label="关闭" className="icon-btn">
              <X size={18} />
            </Dialog.Close>
          </header>
          {description && (
            <Dialog.Description id="modal-description" className="hint">
              {description}
            </Dialog.Description>
          )}
          {children}
        </Dialog.Content>
      </Dialog.Portal>
    </Dialog.Root>
  )
}
