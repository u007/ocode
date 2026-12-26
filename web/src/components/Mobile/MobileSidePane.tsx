import { X } from "lucide-react";
import { useResizableSidebar } from "@/hooks/useResizableSidebar";
import MobilePanel from "./MobilePanel";

interface MobileSidePaneProps {
  onClose: () => void;
}

/**
 * Desktop-only phone preview docked to the right of the chat. Same mirror as
 * the full Mobile view (`MobilePanel`); the App mounts at most one of the two.
 */
export default function MobileSidePane({ onClose }: MobileSidePaneProps) {
  const pane = useResizableSidebar({
    storageKey: "ocode.ui.mobile_pane_width",
    defaultWidth: 400,
    minWidth: 320,
    maxWidth: 900,
    side: "right",
  });

  return (
    <>
      <div
        ref={pane.handleRef}
        role="separator"
        aria-orientation="vertical"
        aria-valuemin={pane.minWidth}
        aria-valuemax={pane.maxWidth}
        aria-valuenow={pane.width}
        aria-label="Resize phone preview"
        tabIndex={0}
        className="w-1 flex-shrink-0 cursor-col-resize bg-transparent hover:bg-primary/40 active:bg-primary/60 transition-colors"
        onPointerDown={pane.onPointerDown}
        onDoubleClick={pane.resetToDefault}
        onKeyDown={(e) => {
          const step = e.shiftKey ? 50 : 10;
          // Right-docked pane: moving the handle left grows it.
          if (e.key === "ArrowLeft") {
            e.preventDefault();
            pane.setWidth(pane.width + step);
          } else if (e.key === "ArrowRight") {
            e.preventDefault();
            pane.setWidth(pane.width - step);
          } else if (e.key === "Home") {
            e.preventDefault();
            pane.resetToDefault();
          }
        }}
      />
      <div
        style={{ width: pane.width }}
        className="flex-shrink-0 h-full min-h-0 flex flex-col border-l border-border"
      >
        <div className="flex shrink-0 items-center justify-between h-8 pl-3 pr-1.5 border-b border-border">
          <span className="min-w-0 truncate text-xs font-medium text-muted-foreground">Phone</span>
          <button
            type="button"
            onClick={onClose}
            title="Close phone preview"
            aria-label="Close phone preview"
            className="p-1 rounded hover:bg-muted text-muted-foreground hover:text-foreground transition-colors"
          >
            <X className="w-3.5 h-3.5" />
          </button>
        </div>
        <div className="flex flex-1 min-h-0 flex-col">
          <MobilePanel />
        </div>
      </div>
    </>
  );
}
