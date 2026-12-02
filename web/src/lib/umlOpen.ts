// Side-by-side UML open request. The chat side preview (PreviewHost) listens
// for this to switch to its UML surface and focus a class/method. `file` is
// relative to `projectRoot`; `line` disambiguates a member. `id` targets a
// symbol directly.

export const OPEN_UML_EVENT = "ocode:open-uml";

export interface OpenUmlDetail {
  projectRoot?: string;
  projectHost?: string;
  sessionId?: string | null;
  /** Symbol id, when known. */
  id?: string;
  /** File relative to projectRoot, with a line, to resolve the symbol. */
  file?: string;
  line?: number;
}

export function dispatchOpenUml(detail: OpenUmlDetail): void {
  window.dispatchEvent(
    new CustomEvent<OpenUmlDetail>(OPEN_UML_EVENT, { detail }),
  );
}
