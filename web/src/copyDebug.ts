// TEMPORARY DIAGNOSTIC: remove once first-press Cmd+C failure is root-caused (TODO.md)
//
// Logs the keydown / copy / selection / focus sequence around a Cmd+C so a
// first-press failure can be lined up against the terminal and chat copy paths.
// Capture-phase observers only: nothing here calls preventDefault or
// stopPropagation, so it changes no behaviour. Logs lengths and element names,
// never selected or clipboard text.

export function copyDebug(event: string, data?: Record<string, unknown>): void {
  console.info(
    "[copy-debug] " +
      JSON.stringify({ event, t: Math.round(performance.now()), ...data }),
  );
}

function state(): Record<string, unknown> {
  const sel = window.getSelection();
  const active = document.activeElement;
  let fieldSelLen: number | null = null;
  if (
    active instanceof HTMLTextAreaElement ||
    active instanceof HTMLInputElement
  ) {
    if (active.selectionStart !== null && active.selectionEnd !== null) {
      fieldSelLen = active.selectionEnd - active.selectionStart;
    }
  }
  const cls =
    active && typeof active.className === "string" ? active.className : "";
  return {
    selLen: sel?.toString().length ?? 0,
    fieldSelLen,
    active: active ? `${active.tagName} ${cls.slice(0, 60)}` : "none",
    hasFocus: document.hasFocus(),
  };
}

let installed = false;

export function installCopyDebug(): void {
  if (installed) return;
  installed = true;

  let buttonDown = false;
  let prevSelLen = 0;
  let prevAnchor: Node | null = null;

  window.addEventListener(
    "keydown",
    (e) => {
      if (e.key === "Meta" && !e.repeat) {
        copyDebug("meta-down", state());
      }
      if (e.key.toLowerCase() === "c" && (e.metaKey || e.ctrlKey)) {
        copyDebug("keydown-c", {
          ...state(),
          meta: e.metaKey,
          ctrl: e.ctrlKey,
          repeat: e.repeat,
        });
        setTimeout(() => {
          copyDebug("keydown-c-after", {
            defaultPrevented: e.defaultPrevented,
            ...state(),
          });
        }, 0);
      }
    },
    true,
  );

  window.addEventListener(
    "keyup",
    (e) => {
      if (e.key === "Meta") {
        copyDebug("meta-up", state());
        return;
      }
      if (e.key.toLowerCase() === "c") {
        copyDebug("keyup", { key: e.key, ...state() });
      }
    },
    true,
  );

  const onCopyOrCut = (e: ClipboardEvent) => {
    copyDebug("copy-event", { type: e.type, ...state() });
    setTimeout(() => {
      copyDebug("copy-event-after", {
        type: e.type,
        defaultPrevented: e.defaultPrevented,
      });
    }, 0);
  };
  document.addEventListener("copy", onCopyOrCut, true);
  document.addEventListener("cut", onCopyOrCut, true);

  window.addEventListener(
    "pointerdown",
    (e) => {
      buttonDown = true;
      copyDebug("pointerdown", { button: e.button, ...state() });
    },
    true,
  );
  window.addEventListener(
    "pointerup",
    (e) => {
      buttonDown = false;
      copyDebug("pointerup", { button: e.button, ...state() });
    },
    true,
  );
  // A cancelled pointer never sends pointerup; without this the tracker would
  // stay "button down" and suppress every later selection log.
  window.addEventListener(
    "pointercancel",
    () => {
      buttonDown = false;
    },
    true,
  );

  document.addEventListener("selectionchange", () => {
    const sel = window.getSelection();
    const len = sel?.toString().length ?? 0;
    const anchor = sel?.anchorNode ?? null;
    if (!buttonDown) {
      if (prevSelLen === 0 && len > 0) {
        copyDebug("selection-gained", state());
      }
      if (len < prevSelLen) {
        copyDebug("selection-dropped", {
          prevLen: prevSelLen,
          ...state(),
          anchorRemoved: prevAnchor !== null && !prevAnchor.isConnected,
        });
      }
    }
    prevSelLen = len;
    prevAnchor = anchor;
  });

  window.addEventListener("focus", () => {
    copyDebug("focus", state());
  });
  window.addEventListener("blur", () => {
    copyDebug("blur", state());
  });
}

// ghostty-web's SelectionManager.clearSelection() fires no change event, and the
// selection is canvas-drawn, so a cleared selection is otherwise invisible. This
// wraps the manager's clearSelection to log the caller's stack when a selection
// is actually being cleared. It only observes: the original runs unchanged and
// its result is returned.
type SelectionManagerLike = {
  hasSelection?: () => boolean;
  clearSelection?: (...args: unknown[]) => unknown;
};

export function traceTerminalSelectionClears(term: unknown, id: string): void {
  const manager = (term as { selectionManager?: unknown } | null | undefined)
    ?.selectionManager as SelectionManagerLike | null | undefined;
  if (!manager || typeof manager.clearSelection !== "function") {
    copyDebug("term-clear-trace-unavailable", { id });
    return;
  }
  const original = manager.clearSelection;
  manager.clearSelection = (...args: unknown[]) => {
    if (typeof manager.hasSelection === "function" && manager.hasSelection()) {
      copyDebug("term-selection-cleared", {
        id,
        stack: new Error().stack?.slice(0, 900),
      });
    }
    return original.apply(manager, args);
  };
}
