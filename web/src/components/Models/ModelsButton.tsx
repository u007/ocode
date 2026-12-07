import { Cpu } from "lucide-react";
import { Button } from "@/components/ui/button";

/**
 * The app-header entry to the Models view. Sits beside PulseBadge, but unlike
 * the badge it is always shown: it is a navigation control, not a status count.
 */
export function ModelsButton({ onClick }: { onClick: () => void }) {
  return (
    <Button
      type="button"
      variant="ghost"
      size="sm"
      onClick={onClick}
      data-testid="models-button"
      className="shrink-0 h-7 px-2 text-xs font-normal gap-1.5 text-muted-foreground hover:text-foreground whitespace-nowrap"
    >
      <Cpu className="h-3.5 w-3.5" aria-hidden="true" />
      Models
    </Button>
  );
}
