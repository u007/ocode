import { api } from "../../api/client";
import { imageMimeForPath } from "../../lib/previewKind";
import { localImagePath } from "./localImagePath";

export interface LocalImageReadOptions {
  projectRoot?: string;
  projectHost?: string;
  /** Prefix for the failure log line, e.g. "print preview". */
  logLabel: string;
  /** Optional per-document cache of local path -> data URL promise. */
  cache?: Map<string, Promise<string | null>>;
}

export function blobToDataUrl(blob: Blob): Promise<string> {
  return new Promise((resolve, reject) => {
    const reader = new FileReader();
    reader.onload = () => resolve(String(reader.result));
    reader.onerror = () => reject(new Error(`preview: could not read image bytes: ${String(reader.error)}`));
    reader.readAsDataURL(blob);
  });
}

/**
 * The data: URL of one local image, read through the same api the viewer uses.
 * A failed read is logged and gives null, so the caller keeps the source as
 * written and one missing file does not block the whole preview.
 */
async function localImageDataUrl(path: string, opts: LocalImageReadOptions): Promise<string | null> {
  const mime = imageMimeForPath(path);
  if (mime === null) return null;
  try {
    const bytes = await api.fetchFileRaw(path, opts.projectRoot, opts.projectHost);
    return await blobToDataUrl(new Blob([bytes], { type: mime }));
  } catch (err) {
    console.error(`${opts.logLabel}: could not read a local image, leaving it as written`, { path }, err);
    return null;
  }
}

/**
 * Gives every local image in a parsed document its bytes as a data: URL. A
 * sandboxed `srcDoc` iframe and the print window have no origin, so a relative
 * or disk path cannot load there. A srcset that names a local file is dropped,
 * because the browser prefers it over the inlined src.
 */
export async function inlineLocalImages(doc: Document, docPath: string, opts: LocalImageReadOptions): Promise<void> {
  const urls = opts.cache ?? new Map<string, Promise<string | null>>();
  const read = (local: string): Promise<string | null> => {
    let url = urls.get(local);
    if (url === undefined) {
      url = localImageDataUrl(local, opts);
      urls.set(local, url);
    }
    return url;
  };
  const localImages: Array<{ img: Element; local: string }> = [];
  for (const img of Array.from(doc.querySelectorAll("img[src]"))) {
    const local = localImagePath(docPath, img.getAttribute("src") ?? "");
    if (local !== null) localImages.push({ img, local });
  }
  const dataUrls = await Promise.all(localImages.map(({ local }) => read(local)));
  localImages.forEach(({ img }, i) => {
    const dataUrl = dataUrls[i] ?? null;
    if (dataUrl !== null) img.setAttribute("src", dataUrl);
  });
  for (const el of Array.from(doc.querySelectorAll("img[srcset], source[srcset]"))) {
    const candidates = (el.getAttribute("srcset") ?? "").split(",");
    if (candidates.some((c) => localImagePath(docPath, c.trim().split(/\s+/)[0] ?? "") !== null)) el.removeAttribute("srcset");
  }
}

function hasLocalImages(doc: Document, docPath: string): boolean {
  for (const img of Array.from(doc.querySelectorAll("img[src]"))) {
    if (localImagePath(docPath, img.getAttribute("src") ?? "") !== null) return true;
  }
  for (const el of Array.from(doc.querySelectorAll("img[srcset], source[srcset]"))) {
    const candidates = (el.getAttribute("srcset") ?? "").split(",");
    if (candidates.some((c) => localImagePath(docPath, c.trim().split(/\s+/)[0] ?? "") !== null)) return true;
  }
  return false;
}

const HTML_DOCTYPE = /^\s*<!doctype html\b[^>]*>/i;

/**
 * True when the HTML references a local file image, so the viewer must wait
 * for `inlineHtmlLocalImages` before building the srcDoc.
 */
export function htmlNeedsLocalImage(html: string, docPath: string): boolean {
  return hasLocalImages(new DOMParser().parseFromString(html, "text/html"), docPath);
}

/**
 * Rewrites a previewed HTML document so its relative local images load inside
 * the sandboxed srcDoc iframe. Returns the input untouched when no local image
 * is referenced.
 */
export async function inlineHtmlLocalImages(html: string, docPath: string, opts: LocalImageReadOptions): Promise<string> {
  const doc = new DOMParser().parseFromString(html, "text/html");
  if (!hasLocalImages(doc, docPath)) return html;
  await inlineLocalImages(doc, docPath, opts);
  const doctype = HTML_DOCTYPE.test(html) ? "<!doctype html>" : "";
  return `${doctype}${doc.documentElement.outerHTML}`;
}
