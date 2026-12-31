import React, { useEffect, useId, useRef } from 'react';
import { X } from 'lucide-react';

export interface ModalShellProps {
  title?: React.ReactNode;
  icon?: React.ReactNode;
  badge?: React.ReactNode;
  headerContent?: React.ReactNode;
  headerExtra?: React.ReactNode;
  ariaLabel?: string;
  closeLabel?: string;
  maxWidthClass?: string;
  maxHeightClass?: string;
  onClose: () => void;
  closeOnBackdrop?: boolean;
  closeOnEscape?: boolean;
  footer?: React.ReactNode;
  children: React.ReactNode;
}

export const ModalShell: React.FC<ModalShellProps> = ({
  title,
  icon,
  badge,
  headerContent,
  headerExtra,
  ariaLabel,
  closeLabel = '关闭弹窗',
  maxWidthClass = 'max-w-xl',
  maxHeightClass = '',
  onClose,
  closeOnBackdrop = true,
  closeOnEscape = true,
  footer,
  children,
}) => {
  const dialogRef = useRef<HTMLDialogElement>(null);
  const titleId = useId();
  const onCloseRef = useRef(onClose);
  onCloseRef.current = onClose;
  const closeOnEscapeRef = useRef(closeOnEscape);
  closeOnEscapeRef.current = closeOnEscape;
  const closeOnBackdropRef = useRef(closeOnBackdrop);
  closeOnBackdropRef.current = closeOnBackdrop;

  useEffect(() => {
    const dialog = dialogRef.current;
    if (!dialog) return;

    if (!dialog.open) {
      dialog.showModal();
    }

    const handleCancel = (e: Event) => {
      if (!closeOnEscapeRef.current) {
        e.preventDefault();
      }
    };

    const handleNativeClose = () => {
      onCloseRef.current();
    };

    // Fallback light-dismiss for browsers lacking native `closedby="any"` support.
    let pressedOutside = false;
    const isOutsideDialog = (e: PointerEvent) => {
      const r = dialog.getBoundingClientRect();
      return e.clientX < r.left || e.clientX > r.right || e.clientY < r.top || e.clientY > r.bottom;
    };
    const supportsClosedBy = 'closedBy' in HTMLDialogElement.prototype;
    const handlePointerDown = (e: PointerEvent) => {
      if (!closeOnBackdropRef.current || supportsClosedBy) return;
      pressedOutside = isOutsideDialog(e);
    };
    const handlePointerUp = (e: PointerEvent) => {
      if (!closeOnBackdropRef.current || supportsClosedBy) return;
      if (pressedOutside && isOutsideDialog(e)) {
        dialog.close();
      }
      pressedOutside = false;
    };

    dialog.addEventListener('cancel', handleCancel);
    dialog.addEventListener('close', handleNativeClose);
    dialog.addEventListener('pointerdown', handlePointerDown);
    dialog.addEventListener('pointerup', handlePointerUp);

    return () => {
      dialog.removeEventListener('cancel', handleCancel);
      dialog.removeEventListener('close', handleNativeClose);
      dialog.removeEventListener('pointerdown', handlePointerDown);
      dialog.removeEventListener('pointerup', handlePointerUp);
      if (dialog.open) {
        dialog.close();
      }
    };
  }, []);

  const closedByAttr = closeOnBackdrop ? 'any' : 'closerequest';
  const labelledBy = title !== undefined && !headerContent ? titleId : undefined;

  return (
    <dialog
      ref={dialogRef}
      {...({ closedby: closedByAttr } as Record<string, string>)}
      aria-labelledby={labelledBy}
      aria-label={labelledBy ? undefined : ariaLabel}
      className={`m-auto p-0 bg-transparent border-0 max-w-none max-h-none w-[calc(100%-2rem)] ${maxWidthClass} overflow-visible`}
    >
      <div
        className={`w-full ${maxHeightClass} rounded-xl bg-surface shadow-modal flex flex-col overflow-hidden text-ink`}
      >
        <div className="px-5 py-3.5 border-b border-hairline flex items-center justify-between gap-4 shrink-0">
          <div className="flex items-center gap-2.5 flex-wrap min-w-0">
            {headerContent ?? (
              <>
                {icon}
                {title !== undefined && (
                  <h2 id={titleId} className="text-sm font-semibold text-ink">
                    {title}
                  </h2>
                )}
                {badge}
              </>
            )}
          </div>
          <div className="flex items-center gap-2 shrink-0">
            {headerExtra}
            <button
              type="button"
              onClick={onClose}
              aria-label={closeLabel}
              className="p-1.5 rounded-lg text-ink-muted hover:text-ink hover:bg-subtle transition-colors cursor-pointer shrink-0"
            >
              <X className="w-4 h-4" />
            </button>
          </div>
        </div>

        {children}

        {footer && (
          <div className="px-5 py-3 border-t border-hairline bg-canvas/50 flex items-center justify-end gap-2 shrink-0">
            {footer}
          </div>
        )}
      </div>
    </dialog>
  );
};
