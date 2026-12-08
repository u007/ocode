// Monaco ships type declarations only for its public API (`monaco.d.ts`).
// ocode reaches into two internal modules: one neutralizes Monaco's WebKit
// clipboard workaround (`lib/monacoClipboardPatch.ts`), the other fixes its
// WebKit backward-selection keystroke drop (`lib/monacoSelectionPatch.ts`).
// Declaring just the surface we touch keeps that reach explicit instead of
// falling back to `any` from an untyped deep import.
declare module "monaco-editor/esm/vs/platform/clipboard/browser/clipboardService.js" {
  export const BrowserClipboardService: {
    prototype: {
      installWebKitWriteTextWorkaround?: () => void;
    };
  };
}

declare module "monaco-editor/esm/vs/editor/browser/controller/editContext/screenReaderUtils.js" {
  export interface ScreenReaderContentState {
    value: string;
    selectionStart: number;
    selectionEnd: number;
  }

  export const SimplePagedScreenReaderStrategy: {
    new (): {
      fromEditorSelection: (
        model: unknown,
        selection: unknown,
        linesPerPage: number,
        trimLongText?: boolean,
      ) => ScreenReaderContentState;
    };
    prototype: {
      fromEditorSelection: (
        model: unknown,
        selection: unknown,
        linesPerPage: number,
        trimLongText?: boolean,
      ) => ScreenReaderContentState;
    };
  };
}
