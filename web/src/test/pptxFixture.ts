import { expect, vi } from "vitest";
import { waitFor } from "@testing-library/react";
import JSZip from "jszip";

// Builds a minimal but complete .pptx package (presentation, master, layout,
// theme, slides) for tests that exercise the real @aiden0z/pptx-renderer. Every
// slide is 960x540 px (16:9). Nothing here is a real Office file; it only carries
// the parts the renderer reads.

const NS =
  'xmlns:p="http://schemas.openxmlformats.org/presentationml/2006/main" ' +
  'xmlns:a="http://schemas.openxmlformats.org/drawingml/2006/main" ' +
  'xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships"';
const REL = "http://schemas.openxmlformats.org/officeDocument/2006/relationships";

/** A hyperlink target: an external URL, or the 1-based number of a slide in this deck. */
export type FixtureLink = { url: string } | { slide: number };

export interface FixtureSlide {
  /** Paragraphs of one text box, in order. */
  paragraphs?: string[];
  /** One text run that carries a hyperlink. */
  textLink?: { text: string; link: FixtureLink };
  /** A shape whose click is a hyperlink. */
  shapeLink?: FixtureLink;
  /** Solid slide background as RRGGBB. */
  background?: string;
  /** Embedded PNG-typed picture. */
  image?: boolean;
  /** Picture whose bytes live at an external URL (the renderer must not fetch it). */
  externalImageUrl?: string;
}

/** Four bytes of PNG signature. Enough for the renderer to hand it to an <img>. */
export const PNG_BYTES = new Uint8Array([0x89, 0x50, 0x4e, 0x47]);

function rels(items: string): string {
  return `<?xml version="1.0" encoding="UTF-8" standalone="yes"?><Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">${items}</Relationships>`;
}

function relationship(id: string, type: string, target: string, external = false): string {
  return `<Relationship Id="${id}" Type="${REL}/${type}" Target="${target}"${external ? ' TargetMode="External"' : ""}/>`;
}

const THEME = `<?xml version="1.0" encoding="UTF-8"?><a:theme xmlns:a="http://schemas.openxmlformats.org/drawingml/2006/main" name="Fixture"><a:themeElements><a:clrScheme name="Fixture"><a:dk1><a:srgbClr val="000000"/></a:dk1><a:lt1><a:srgbClr val="FFFFFF"/></a:lt1><a:dk2><a:srgbClr val="111111"/></a:dk2><a:lt2><a:srgbClr val="EEEEEE"/></a:lt2><a:accent1><a:srgbClr val="4472C4"/></a:accent1><a:accent2><a:srgbClr val="ED7D31"/></a:accent2><a:accent3><a:srgbClr val="A5A5A5"/></a:accent3><a:accent4><a:srgbClr val="FFC000"/></a:accent4><a:accent5><a:srgbClr val="5B9BD5"/></a:accent5><a:accent6><a:srgbClr val="70AD47"/></a:accent6><a:hlink><a:srgbClr val="0563C1"/></a:hlink><a:folHlink><a:srgbClr val="954F72"/></a:folHlink></a:clrScheme><a:fontScheme name="Fixture"><a:majorFont><a:latin typeface="Calibri"/><a:ea typeface=""/><a:cs typeface=""/></a:majorFont><a:minorFont><a:latin typeface="Calibri"/><a:ea typeface=""/><a:cs typeface=""/></a:minorFont></a:fontScheme><a:fmtScheme name="Fixture"><a:fillStyleLst><a:solidFill><a:schemeClr val="phClr"/></a:solidFill><a:solidFill><a:schemeClr val="phClr"/></a:solidFill><a:solidFill><a:schemeClr val="phClr"/></a:solidFill></a:fillStyleLst><a:lnStyleLst><a:ln w="6350"/><a:ln w="12700"/><a:ln w="19050"/></a:lnStyleLst><a:effectStyleLst><a:effectStyle><a:effectLst/></a:effectStyle><a:effectStyle><a:effectLst/></a:effectStyle><a:effectStyle><a:effectLst/></a:effectStyle></a:effectStyleLst><a:bgFillStyleLst><a:solidFill><a:schemeClr val="phClr"/></a:solidFill><a:solidFill><a:schemeClr val="phClr"/></a:solidFill><a:solidFill><a:schemeClr val="phClr"/></a:solidFill></a:bgFillStyleLst></a:fmtScheme></a:themeElements></a:theme>`;

const EMPTY_TREE = '<p:nvGrpSpPr><p:cNvPr id="1" name=""/><p:cNvGrpSpPr/><p:nvPr/></p:nvGrpSpPr><p:grpSpPr/>';

function textBox(id: number, y: number, paragraphs: string[]): string {
  const body = paragraphs
    .map((text) => `<a:p><a:r><a:rPr lang="en-US" sz="2400"/><a:t>${escapeXml(text)}</a:t></a:r></a:p>`)
    .join("");
  return `<p:sp><p:nvSpPr><p:cNvPr id="${id}" name="Text ${id}"/><p:cNvSpPr txBox="1"/><p:nvPr/></p:nvSpPr><p:spPr><a:xfrm><a:off x="457200" y="${y}"/><a:ext cx="8000000" cy="900000"/></a:xfrm><a:prstGeom prst="rect"><a:avLst/></a:prstGeom></p:spPr><p:txBody><a:bodyPr/><a:lstStyle/>${body}</p:txBody></p:sp>`;
}

function actionOf(link: FixtureLink): string {
  return "slide" in link ? ' action="ppaction://hlinksldjump"' : "";
}

function linkedRun(text: string, rid: string, link: FixtureLink): string {
  return `<a:r><a:rPr lang="en-US" sz="2400"><a:hlinkClick r:id="${rid}"${actionOf(link)}/></a:rPr><a:t>${escapeXml(text)}</a:t></a:r>`;
}

function linkShape(id: number, rid: string, link: FixtureLink): string {
  return `<p:sp><p:nvSpPr><p:cNvPr id="${id}" name="Shape link ${id}"><a:hlinkClick r:id="${rid}"${actionOf(link)}/></p:cNvPr><p:cNvSpPr/><p:nvPr/></p:nvSpPr><p:spPr><a:xfrm><a:off x="457200" y="3600000"/><a:ext cx="2800000" cy="600000"/></a:xfrm><a:prstGeom prst="rect"><a:avLst/></a:prstGeom></p:spPr><p:txBody><a:bodyPr/><a:lstStyle/><a:p><a:r><a:rPr lang="en-US" sz="1800"/><a:t>Shape link</a:t></a:r></a:p></p:txBody></p:sp>`;
}

function picture(id: number, embedRid: string, linkRid?: string): string {
  const blip = linkRid ? `<a:blip r:link="${linkRid}"/>` : `<a:blip r:embed="${embedRid}"/>`;
  return `<p:pic><p:nvPicPr><p:cNvPr id="${id}" name="Picture ${id}"/><p:cNvPicPr/><p:nvPr/></p:nvPicPr><p:blipFill>${blip}<a:stretch><a:fillRect/></a:stretch></p:blipFill><p:spPr><a:xfrm><a:off x="457200" y="2400000"/><a:ext cx="2000000" cy="1500000"/></a:xfrm><a:prstGeom prst="rect"><a:avLst/></a:prstGeom></p:spPr></p:pic>`;
}

function escapeXml(text: string): string {
  return text.replace(/&/g, "&amp;").replace(/</g, "&lt;").replace(/>/g, "&gt;");
}

function slideXml(slide: FixtureSlide, hasPicture: boolean, hasExternal: boolean): string {
  const bg = slide.background
    ? `<p:bg><p:bgPr><a:solidFill><a:srgbClr val="${slide.background}"/></a:solidFill><a:effectLst/></p:bgPr></p:bg>`
    : "";
  let shapes = "";
  if (slide.paragraphs?.length) shapes += textBox(2, 457200, slide.paragraphs);
  if (slide.textLink) {
    shapes += `<p:sp><p:nvSpPr><p:cNvPr id="5" name="Text link"/><p:cNvSpPr txBox="1"/><p:nvPr/></p:nvSpPr><p:spPr><a:xfrm><a:off x="457200" y="1400000"/><a:ext cx="8000000" cy="600000"/></a:xfrm><a:prstGeom prst="rect"><a:avLst/></a:prstGeom></p:spPr><p:txBody><a:bodyPr/><a:lstStyle/><a:p>${linkedRun(slide.textLink.text, "rIdTL", slide.textLink.link)}</a:p></p:txBody></p:sp>`;
  }
  if (slide.shapeLink) shapes += linkShape(6, "rIdSL", slide.shapeLink);
  if (hasPicture) shapes += picture(3, "rIdImage");
  if (hasExternal) shapes += picture(4, "", "rIdExternal");
  return `<?xml version="1.0" encoding="UTF-8" standalone="yes"?><p:sld ${NS}><p:cSld>${bg}<p:spTree>${EMPTY_TREE}${shapes}</p:spTree></p:cSld><p:clrMapOvr><a:masterClrMapping/></p:clrMapOvr></p:sld>`;
}

function linkRelationship(id: string, link: FixtureLink): string {
  return "slide" in link
    ? relationship(id, "slide", `slide${link.slide}.xml`)
    : relationship(id, "hyperlink", link.url, true);
}

/** Builds a .pptx with one slide per entry of `slides`, in order. */
export async function buildDeck(slides: FixtureSlide[]): Promise<ArrayBuffer> {
  const zip = new JSZip();
  zip.file(
    "[Content_Types].xml",
    '<?xml version="1.0" encoding="UTF-8"?><Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"><Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/><Default Extension="xml" ContentType="application/xml"/><Default Extension="png" ContentType="image/png"/></Types>',
  );
  zip.file("_rels/.rels", rels(relationship("rId1", "officeDocument", "ppt/presentation.xml")));

  const sldIds = slides.map((_, i) => `<p:sldId id="${256 + i}" r:id="rIdS${i + 1}"/>`).join("");
  zip.file(
    "ppt/presentation.xml",
    `<?xml version="1.0" encoding="UTF-8"?><p:presentation ${NS}><p:sldMasterIdLst><p:sldMasterId id="2147483648" r:id="rIdM"/></p:sldMasterIdLst><p:sldIdLst>${sldIds}</p:sldIdLst><p:sldSz cx="9144000" cy="5143500"/><p:notesSz cx="6858000" cy="9144000"/></p:presentation>`,
  );
  const presRels = [
    relationship("rIdM", "slideMaster", "slideMasters/slideMaster1.xml"),
    relationship("rIdT", "theme", "theme/theme1.xml"),
    ...slides.map((_, i) => relationship(`rIdS${i + 1}`, "slide", `slides/slide${i + 1}.xml`)),
  ].join("");
  zip.file("ppt/_rels/presentation.xml.rels", rels(presRels));
  zip.file("ppt/theme/theme1.xml", THEME);

  zip.file(
    "ppt/slideMasters/slideMaster1.xml",
    `<?xml version="1.0" encoding="UTF-8"?><p:sldMaster ${NS}><p:cSld><p:bg><p:bgRef idx="1001"><a:schemeClr val="bg1"/></p:bgRef></p:bg><p:spTree>${EMPTY_TREE}</p:spTree></p:cSld><p:clrMap bg1="lt1" tx1="dk1" bg2="lt2" tx2="dk2" accent1="accent1" accent2="accent2" accent3="accent3" accent4="accent4" accent5="accent5" accent6="accent6" hlink="hlink" folHlink="folHlink"/><p:sldLayoutIdLst><p:sldLayoutId id="2147483649" r:id="rIdL"/></p:sldLayoutIdLst></p:sldMaster>`,
  );
  zip.file(
    "ppt/slideMasters/_rels/slideMaster1.xml.rels",
    rels(relationship("rIdL", "slideLayout", "../slideLayouts/slideLayout1.xml") + relationship("rIdT", "theme", "../theme/theme1.xml")),
  );
  zip.file(
    "ppt/slideLayouts/slideLayout1.xml",
    `<?xml version="1.0" encoding="UTF-8"?><p:sldLayout ${NS} type="blank"><p:cSld name="Blank"><p:spTree>${EMPTY_TREE}</p:spTree></p:cSld><p:clrMapOvr><a:masterClrMapping/></p:clrMapOvr></p:sldLayout>`,
  );
  zip.file("ppt/slideLayouts/_rels/slideLayout1.xml.rels", rels(relationship("rIdM", "slideMaster", "../slideMasters/slideMaster1.xml")));

  slides.forEach((slide, i) => {
    const n = i + 1;
    const hasPicture = slide.image === true;
    const hasExternal = slide.externalImageUrl !== undefined;
    zip.file(`ppt/slides/slide${n}.xml`, slideXml(slide, hasPicture, hasExternal));
    const slideRels = [relationship("rIdLayout", "slideLayout", "../slideLayouts/slideLayout1.xml")];
    if (hasPicture) {
      slideRels.push(relationship("rIdImage", "image", `../media/image${n}.png`));
      zip.file(`ppt/media/image${n}.png`, PNG_BYTES);
    }
    if (hasExternal) slideRels.push(relationship("rIdExternal", "image", slide.externalImageUrl ?? "", true));
    if (slide.textLink) slideRels.push(linkRelationship("rIdTL", slide.textLink.link));
    if (slide.shapeLink) slideRels.push(linkRelationship("rIdSL", slide.shapeLink));
    zip.file(`ppt/slides/_rels/slide${n}.xml.rels`, rels(slideRels.join("")));
  });

  return zip.generateAsync({ type: "arraybuffer" });
}

/** Layout jsdom cannot compute: the main pane's width, the filmstrip box's width (after a scrollbar), and every element's height. */
export const TEST_PANE_WIDTH = 800;
export const TEST_FILMSTRIP_BOX_WIDTH = 90;
export const TEST_LAYOUT_HEIGHT = 600;

/**
 * jsdom has no ResizeObserver, IntersectionObserver or layout. The PPTX viewer
 * measures its panes with the first and mounts filmstrip thumbnails with the
 * second. Observers here report at once, sizes come from TEST_* above (the
 * filmstrip box is narrower than the pane, as with a scrollbar), and every
 * filmstrip thumbnail counts as near the viewport.
 */
export function stubObservers(): void {
  class ResizeObserverStub {
    private readonly callback: ResizeObserverCallback;
    constructor(callback: ResizeObserverCallback) {
      this.callback = callback;
    }
    observe(): void {
      this.callback([], this as unknown as ResizeObserver);
    }
    unobserve(): void {}
    disconnect(): void {}
  }
  class IntersectionObserverStub {
    private readonly callback: IntersectionObserverCallback;
    constructor(callback: IntersectionObserverCallback) {
      this.callback = callback;
    }
    observe(target: Element): void {
      const entry = { isIntersecting: true, target } as IntersectionObserverEntry;
      this.callback([entry], this as unknown as IntersectionObserver);
    }
    unobserve(): void {}
    disconnect(): void {}
    takeRecords(): IntersectionObserverEntry[] {
      return [];
    }
  }
  vi.stubGlobal("ResizeObserver", ResizeObserverStub);
  vi.stubGlobal("IntersectionObserver", IntersectionObserverStub);
  vi.spyOn(Element.prototype, "clientWidth", "get").mockImplementation(function (this: Element) {
    return this.closest('[aria-label="Slides filmstrip"] button') ? TEST_FILMSTRIP_BOX_WIDTH : TEST_PANE_WIDTH;
  });
  vi.spyOn(Element.prototype, "clientHeight", "get").mockImplementation(() => TEST_LAYOUT_HEIGHT);
}

export function unstubObservers(): void {
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
}

/** Deck loads and measured renders take longer than the default wait on a busy machine. */
export const LOAD_WAIT = { timeout: 10_000 };

/** Waits until the main pane has drawn its slide, which happens after the pane is measured. */
export async function waitForMainSlide(): Promise<void> {
  await waitFor(
    () =>
      expect(
        Array.from(document.querySelectorAll("[data-pptx-thumbnail]")).some((el) => !el.closest('[aria-label="Slides filmstrip"]')),
      ).toBe(true),
    LOAD_WAIT,
  );
}
