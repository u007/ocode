import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import * as XLSX from "xlsx";
import { api } from "../../api/client";
import { buildDeck } from "../../test/pptxFixture";
import { IMAGE_MIME_BY_EXT, imageMimeForPath, previewKindForPath } from "../../lib/previewKind";
import { buildPrintDocument } from "./printPreview";

// Deck parsing and the renderer library load slowly on a loaded machine; the default 5 s is too tight.
const PPTX_TEST_TIMEOUT_MS = 30_000;

const mermaid = vi.hoisted(() => ({
  initialize: vi.fn(),
  render: vi.fn(),
  mermaidAPI: { getConfig: vi.fn(() => ({ theme: "dark", securityLevel: "loose" })) },
}));
vi.mock("mermaid", () => ({ default: mermaid }));

const docx = vi.hoisted(() => ({ renderAsync: vi.fn() }));
vi.mock("docx-preview", () => ({ renderAsync: docx.renderAsync }));

vi.mock("../../api/client", () => ({ api: { fetchFileRaw: vi.fn(), getFileContent: vi.fn() } }));

afterEach(() => {
  vi.clearAllMocks();
});

const PNG_HEADER = new Uint8Array([0x89, 0x50, 0x4e, 0x47]);

function arrayBufferOf(bytes: Uint8Array): ArrayBuffer {
  return bytes.buffer.slice(bytes.byteOffset, bytes.byteOffset + bytes.byteLength) as ArrayBuffer;
}

describe("buildPrintDocument: image", () => {
  it("embeds the saved file as a data URL with its MIME type, fitted to the page", async () => {
    vi.mocked(api.fetchFileRaw).mockResolvedValue(arrayBufferOf(PNG_HEADER));

    const html = await buildPrintDocument("image", { origin: "disk", path: "pics/a.png" }, "a.png");

    expect(html).toContain('src="data:image/png;base64,iVBORw=="');
    expect(html).toContain("max-height: 100vh");
    expect(html).toContain("object-fit: contain");
    expect(api.fetchFileRaw).toHaveBeenCalledWith("pics/a.png", undefined, undefined);
  });

  it("reads remote projects through the same host as the viewer", async () => {
    vi.mocked(api.fetchFileRaw).mockResolvedValue(arrayBufferOf(PNG_HEADER));

    await buildPrintDocument("image", { origin: "disk", path: "pics/a.png", projectRoot: "/srv/p", projectHost: "ssh-1" }, "a.png");

    expect(api.fetchFileRaw).toHaveBeenCalledWith("pics/a.png", "/srv/p", "ssh-1");
  });

  it("escapes the title used as alt text", async () => {
    vi.mocked(api.fetchFileRaw).mockResolvedValue(arrayBufferOf(PNG_HEADER));

    const html = await buildPrintDocument("image", { origin: "disk", path: "a.png" }, 'a"<b>.png');

    expect(html).toContain('alt="a&quot;&lt;b&gt;.png"');
    expect(html).not.toContain("<b>.png");
  });

  it("prints live SVG text from the split view, encoded so it cannot inject markup", async () => {
    const svg = '<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>';

    const html = await buildPrintDocument("image", { origin: "editor", path: "logo.svg", content: svg }, "logo.svg");

    expect(html).toContain("src=\"data:image/svg+xml;charset=utf-8,");
    expect(html).not.toContain("<script>alert");
    expect(api.fetchFileRaw).not.toHaveBeenCalled();
  });

  it("rejects live text for a raster image, which has none", async () => {
    await expect(buildPrintDocument("image", { origin: "editor", path: "a.png", content: "x" }, "a.png")).rejects.toThrow(
      "print: a.png has no editable text",
    );
  });
});

describe("buildPrintDocument: mermaid", () => {
  it("renders the source on the light theme and places the SVG in the document", async () => {
    mermaid.render.mockResolvedValue({ svg: "<svg><text>A &amp; B</text></svg>" });

    const html = await buildPrintDocument("mermaid", { origin: "editor", path: "f.mmd", content: "graph TD; A-->B" }, "f.mmd");

    expect(mermaid.initialize).toHaveBeenCalledWith(expect.objectContaining({ theme: "default", securityLevel: "strict" }));
    expect(mermaid.render).toHaveBeenCalledWith(expect.stringMatching(/^mmd-print-/), "graph TD; A-->B");
    expect(html).toContain("<text>A &amp; B</text>");
    expect(html).toContain("<title>f.mmd</title>");
  });

  it("restores the viewer's theme and security level after rendering", async () => {
    mermaid.render.mockResolvedValue({ svg: "<svg></svg>" });

    await buildPrintDocument("mermaid", { origin: "editor", path: "f.mmd", content: "graph TD; A-->B" }, "f.mmd");

    expect(mermaid.initialize).toHaveBeenLastCalledWith({ startOnLoad: false, securityLevel: "loose", theme: "dark" });
  });

  it("propagates a diagram that fails to render, so the button shows it", async () => {
    mermaid.render.mockRejectedValueOnce(new Error("Parse error on line 1"));

    await expect(
      buildPrintDocument("mermaid", { origin: "editor", path: "f.mmd", content: "graph" }, "f.mmd"),
    ).rejects.toThrow("Parse error on line 1");
    expect(mermaid.initialize).toHaveBeenLastCalledWith({ startOnLoad: false, securityLevel: "loose", theme: "dark" });
  });

  it("keeps flowchart labels in foreignObject, the inline style and marker refs, and removes script and handlers", async () => {
    mermaid.render.mockResolvedValue({
      svg:
        '<svg id="m" xmlns="http://www.w3.org/2000/svg"><style>#m .node rect{fill:#fff}</style><defs><marker id="arrow" viewBox="0 0 10 10"><path d="M 0 0 L 10 5 L 0 10 z"/></marker></defs>' +
        '<g class="node" id="flowchart-A-0"><rect width="40" height="20"/><foreignObject width="40" height="20"><div xmlns="http://www.w3.org/1999/xhtml" class="label"><span class="nodeLabel"><p>Hello</p></span></div></foreignObject></g>' +
        '<path d="M 0 0 L 10 10" marker-end="url(#arrow)" onclick="alert(1)"/><script>alert(2)</script></svg>',
    });

    const html = await buildPrintDocument("mermaid", { origin: "editor", path: "f.mmd", content: "graph TD; A-->B" }, "f.mmd");

    expect(html).toContain('<span class="nodeLabel"><p>Hello</p></span>');
    expect(html).toContain("#m .node rect{fill:#fff}");
    expect(html).toContain('<marker id="arrow"');
    expect(html).toContain('marker-end="url(#arrow)"');
    expect(html).not.toContain("alert(");
    expect(html).not.toContain("onclick");
  });
});

describe("buildPrintDocument: markdown with mermaid fences", () => {
  it("prints each diagram in place, in order, and leaves other code blocks alone", async () => {
    mermaid.render
      .mockResolvedValueOnce({ svg: "<svg><text>first</text></svg>" })
      .mockResolvedValueOnce({ svg: "<svg><text>second</text></svg>" });
    const markdown = [
      "# Doc",
      "",
      "before",
      "",
      "```mermaid",
      "graph TD; A-->B",
      "```",
      "",
      "middle",
      "",
      "```js",
      "const x = 1",
      "```",
      "",
      "```mermaid",
      "graph LR; C-->D",
      "```",
      "",
      "end",
      "",
    ].join("\n");

    const html = await buildPrintDocument("markdown", { origin: "editor", path: "d.md", content: markdown }, "d.md");

    expect(mermaid.render).toHaveBeenCalledTimes(2);
    expect(mermaid.render).toHaveBeenNthCalledWith(1, expect.stringMatching(/^mmd-print-/), "graph TD; A-->B");
    expect(mermaid.render).toHaveBeenNthCalledWith(2, expect.stringMatching(/^mmd-print-/), "graph LR; C-->D");
    expect(html).not.toContain('class="language-mermaid"');
    expect(html).toContain('class="language-js"');
    const first = html.indexOf("<text>first</text>");
    const middle = html.indexOf("<p>middle</p>");
    const second = html.indexOf("<text>second</text>");
    expect(html.indexOf("<p>before</p>")).toBeLessThan(first);
    expect(first).toBeLessThan(middle);
    expect(middle).toBeLessThan(second);
    expect(second).toBeLessThan(html.indexOf("<p>end</p>"));
    expect(html).toContain(".print-mermaid { margin: 1em 0; break-inside: avoid }");
  });

  it("keeps a fence's source when that diagram fails to render", async () => {
    mermaid.render.mockRejectedValueOnce(new Error("Parse error on line 1"));
    const error = vi.spyOn(console, "error").mockImplementation(() => {});

    try {
      const html = await buildPrintDocument("markdown", { origin: "editor", path: "d.md", content: "```mermaid\nbad\n```\n" }, "d.md");

      expect(html).toContain('class="language-mermaid"');
      expect(html).toContain("bad");
      expect(error).toHaveBeenCalledWith("print preview: could not render a mermaid diagram, printing its source", expect.any(Error));
    } finally {
      error.mockRestore();
    }
  });
});

describe("buildPrintDocument: excel", () => {
  it("prints live CSV text as a table with every cell escaped", async () => {
    const csv = 'name,note\n"<img src=x onerror=alert(1)>",ok\n';

    const html = await buildPrintDocument("excel", { origin: "editor", path: "data.csv", content: csv }, "data.csv");

    expect(html).toContain("<table>");
    expect(html).toContain("&lt;img src=x onerror=alert(1)&gt;");
    expect(html).not.toContain("<img src=x");
    expect(html).toContain("<td>ok</td>");
  });

  it("keeps a blank row between two data rows as an empty table row", async () => {
    const html = await buildPrintDocument("excel", { origin: "editor", path: "gaps.csv", content: "a,b\n\nc,d\n" }, "gaps.csv");

    expect(html.match(/<tr>/g)).toHaveLength(3);
    expect(html).toContain("<tr><td>&nbsp;</td><td>&nbsp;</td></tr>");
  });

  it("prints every sheet of a saved workbook under its escaped name, one section per sheet", async () => {
    const wb = XLSX.utils.book_new();
    XLSX.utils.book_append_sheet(wb, XLSX.utils.aoa_to_sheet([["Total", 42], ["<b>x</b>", "a & b"]]), "Q&A");
    XLSX.utils.book_append_sheet(wb, XLSX.utils.aoa_to_sheet([["second"]]), "Two");
    const bytes = XLSX.write(wb, { type: "array", bookType: "xlsx" }) as ArrayBuffer;
    vi.mocked(api.fetchFileRaw).mockResolvedValue(bytes);

    const html = await buildPrintDocument("excel", { origin: "disk", path: "book.xlsx" }, "book.xlsx");

    expect(html).toContain("<h2>Q&amp;A</h2>");
    expect(html).toContain("<h2>Two</h2>");
    expect(html.match(/<section>/g)).toHaveLength(2);
    expect(html).toContain("<td>42</td>");
    expect(html).toContain("<td>a &amp; b</td>");
    expect(html).toContain("&lt;b&gt;x&lt;/b&gt;");
    expect(html).not.toContain("<b>x</b>");
  });
});

describe("buildPrintDocument: docx", () => {
  it("serializes docx-preview's body and styles, with images inlined", async () => {
    docx.renderAsync.mockImplementation(async (_data: unknown, body: HTMLElement, styles: HTMLElement) => {
      styles.innerHTML = "<style>.docx{color:#000}</style>";
      body.innerHTML = '<div class="docx-wrapper"><section class="docx"><p>Tom &amp; Jerry &lt;b&gt;</p></section></div>';
    });
    vi.mocked(api.fetchFileRaw).mockResolvedValue(arrayBufferOf(PNG_HEADER));

    const html = await buildPrintDocument("docx", { origin: "disk", path: "a.docx" }, "a.docx");

    expect(html).toContain(".docx{color:#000}");
    expect(html).toContain("<p>Tom &amp; Jerry &lt;b&gt;</p>");
    expect(html).toContain("section.docx");
    const options = docx.renderAsync.mock.calls[0][3];
    expect(options).toEqual({ inWrapper: true, useBase64URL: true });
  });

  it("drops javascript: hyperlinks and keeps web links", async () => {
    docx.renderAsync.mockImplementation(async (_data: unknown, body: HTMLElement) => {
      body.innerHTML =
        '<a href="javascript:alert(1)">bad</a><a href="https://example.com/x">good</a><a href="#top">anchor</a>';
    });
    vi.mocked(api.fetchFileRaw).mockResolvedValue(arrayBufferOf(PNG_HEADER));

    const html = await buildPrintDocument("docx", { origin: "disk", path: "a.docx" }, "a.docx");

    expect(html).not.toContain("javascript:");
    expect(html).toContain('<a>bad</a>');
    expect(html).toContain('<a href="https://example.com/x">good</a>');
    expect(html).toContain('<a href="#top">anchor</a>');
  });

  it("removes script, event handlers and javascript: URLs from the body, and keeps data: images and style attributes", async () => {
    docx.renderAsync.mockImplementation(async (_data: unknown, body: HTMLElement) => {
      body.innerHTML =
        '<p onclick="x()" style="color:red">hi <img src="data:image/png;base64,iVBORw==" onerror="alert(1)"><script>alert(2)</script></p>';
    });
    vi.mocked(api.fetchFileRaw).mockResolvedValue(arrayBufferOf(PNG_HEADER));

    const html = await buildPrintDocument("docx", { origin: "disk", path: "a.docx" }, "a.docx");

    expect(html).not.toContain("alert(");
    expect(html).not.toContain("onclick");
    expect(html).not.toContain("onerror");
    expect(html).toContain('<p style="color:red">hi <img src="data:image/png;base64,iVBORw=="></p>');
  });

  it("does not let a font name in the styles break out of its <style> element", async () => {
    docx.renderAsync.mockImplementation(async (_data: unknown, body: HTMLElement, styles: HTMLElement) => {
      const style = document.createElement("style");
      style.textContent = "@font-face{font-family:X</style><script>window.pwned=1</script><style>}";
      styles.appendChild(style);
      body.innerHTML = "<p>x</p>";
    });
    vi.mocked(api.fetchFileRaw).mockResolvedValue(arrayBufferOf(PNG_HEADER));

    const html = await buildPrintDocument("docx", { origin: "disk", path: "a.docx" }, "a.docx");

    expect(html).not.toContain("window.pwned");
    expect(html).toContain("<p>x</p>");
  });

  it("refuses live editor text, since a Word file has no text to edit", async () => {
    await expect(buildPrintDocument("docx", { origin: "editor", path: "a.docx", content: "" }, "a.docx")).rejects.toThrow(
      "print: a.docx can only be printed from the saved file",
    );
  });
});

describe("buildPrintDocument: pptx", () => {
  const PRINT_BLOB_URL = "blob:print/picture";
  const realFetch = globalThis.fetch;

  beforeEach(() => {
    // jsdom has no blob URLs. The renderer makes one per picture; print reads it back with fetch.
    Object.assign(URL, { createObjectURL: vi.fn(() => PRINT_BLOB_URL), revokeObjectURL: vi.fn() });
    vi.stubGlobal(
      "fetch",
      vi.fn(async (input: string) =>
        input.startsWith("blob:") ? { blob: async () => new Blob([PNG_HEADER], { type: "image/png" }) } : realFetch(input),
      ),
    );
  });

  afterEach(() => {
    vi.unstubAllGlobals();
    Reflect.deleteProperty(URL, "createObjectURL");
    Reflect.deleteProperty(URL, "revokeObjectURL");
  });

  it("prints each slide as the renderer draws it: text escaped, background kept, picture inlined", async () => {
    vi.mocked(api.fetchFileRaw).mockResolvedValue(
      await buildDeck([{ paragraphs: ["Q3 & <b>growth</b>"], background: "FF0000", image: true }]),
    );

    const html = await buildPrintDocument("pptx", { origin: "disk", path: "deck.pptx" }, "deck.pptx");

    expect(api.fetchFileRaw).toHaveBeenCalledWith("deck.pptx", undefined, undefined);
    expect(html).toContain("Q3 &amp; &lt;b&gt;growth&lt;/b&gt;");
    expect(html).not.toContain("<b>growth</b>");
    expect(html).toContain("background-color: rgb(255, 0, 0)");
    expect(html).toContain('src="data:image/png;base64,iVBORw=="');
    expect(html).not.toContain("blob:");
    expect(html.match(/class="slide"/g)).toHaveLength(1);
  }, PPTX_TEST_TIMEOUT_MS);

  it("keeps slide text that looks like a blob URL, since only URL attributes are inlined", async () => {
    vi.mocked(api.fetchFileRaw).mockResolvedValue(await buildDeck([{ paragraphs: ["see blob:container here"], image: true }]));

    const html = await buildPrintDocument("pptx", { origin: "disk", path: "deck.pptx" }, "deck.pptx");

    expect(html).toContain("see blob:container here");
  }, PPTX_TEST_TIMEOUT_MS);

  it("prints a slide link as text with no live address", async () => {
    vi.mocked(api.fetchFileRaw).mockResolvedValue(
      await buildDeck([{ paragraphs: ["x"], textLink: { text: "Read more", link: { url: "https://example.com/print" } } }]),
    );

    const html = await buildPrintDocument("pptx", { origin: "disk", path: "deck.pptx" }, "deck.pptx");

    expect(html).toContain("Read more");
    expect(html).not.toContain("https://example.com/print");
    expect(html).not.toContain("target=");
  }, PPTX_TEST_TIMEOUT_MS);

  it("prints landscape pages with exact colour printing and a light colour scheme", async () => {
    vi.mocked(api.fetchFileRaw).mockResolvedValue(await buildDeck([{ paragraphs: ["x"] }]));

    const html = await buildPrintDocument("pptx", { origin: "disk", path: "deck.pptx" }, "deck.pptx");

    expect(html).toContain("@page { size: landscape; margin: 12mm }");
    expect(html).toContain("-webkit-print-color-adjust: exact; print-color-adjust: exact");
    expect(html).toContain(":root { color-scheme: light; background: #fff }");
  }, PPTX_TEST_TIMEOUT_MS);

  it("fits each slide inside the printable landscape box, at the deck's aspect ratio", async () => {
    vi.mocked(api.fetchFileRaw).mockResolvedValue(await buildDeck([{ paragraphs: ["x"] }]));

    const html = await buildPrintDocument("pptx", { origin: "disk", path: "deck.pptx" }, "deck.pptx");

    const match = /data-pptx-thumbnail="true" style="width: ([\d.]+)px; height: ([\d.]+)px;/.exec(html);
    if (!match) throw new Error("slide wrapper not found in print document");
    const width = Number(match[1]);
    const height = Number(match[2]);
    expect(width).toBeLessThanOrEqual(965.01);
    expect(height).toBeLessThanOrEqual(703.01);
    expect(width / height).toBeCloseTo(960 / 540, 2);
  }, PPTX_TEST_TIMEOUT_MS);

  it("prints one page per slide, in deck order", async () => {
    vi.mocked(api.fetchFileRaw).mockResolvedValue(await buildDeck([{ paragraphs: ["First"] }, { paragraphs: ["Second"] }]));

    const html = await buildPrintDocument("pptx", { origin: "disk", path: "deck.pptx" }, "deck.pptx");

    expect(html.match(/class="slide"/g)).toHaveLength(2);
    expect(html.indexOf("First")).toBeLessThan(html.indexOf("Second"));
  }, PPTX_TEST_TIMEOUT_MS);

  it("refuses live editor text, since a deck has no text to edit", async () => {
    await expect(buildPrintDocument("pptx", { origin: "editor", path: "d.pptx", content: "" }, "d.pptx")).rejects.toThrow(
      "print: d.pptx can only be printed from the saved file",
    );
  }, PPTX_TEST_TIMEOUT_MS);

  it("refuses a deck above the slide cap instead of printing part of it", async () => {
    vi.mocked(api.fetchFileRaw).mockResolvedValue(await buildDeck(Array.from({ length: 201 }, (_, i) => ({ paragraphs: [`s${i}`] }))));

    await expect(buildPrintDocument("pptx", { origin: "disk", path: "big.pptx" }, "big.pptx")).rejects.toThrow(
      "print: big.pptx has 201 slides; printing is limited to 200",
    );
  }, PPTX_TEST_TIMEOUT_MS);
});

describe("image kinds", () => {
  // IMAGE_MIME_BY_EXT is the single source for image extensions: every entry is
  // an image kind that prints with its MIME type, and an extension outside it is
  // neither, so the kind classifier and the print MIME table cannot drift apart.
  it.each([...IMAGE_MIME_BY_EXT])("%s is an image kind with its print MIME type", (ext, mime) => {
    const path = `pic${ext}`;
    expect(previewKindForPath(path)).toBe("image");
    expect(imageMimeForPath(path)).toBe(mime);
  });

  it.each([".bmp", ".ico", ".avif", ".tif", ".tiff", ".heic", ".jxl"])("%s is not an image kind and has no print MIME type", (ext) => {
    const path = `pic${ext}`;
    expect(previewKindForPath(path)).not.toBe("image");
    expect(imageMimeForPath(path)).toBeNull();
  });
});
