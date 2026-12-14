import { vi } from "vitest";
import { describe, expect, it } from "vitest";
import JSZip from "jszip";
import { buildDeck } from "../../test/pptxFixture";
import { createDeckRenderer, deckTexts, ignoreLink, loadDeck } from "./pptxDeck";

// Deck parsing and the renderer library load slowly on a loaded machine; the default 5 s is too tight.
vi.setConfig({ testTimeout: 30_000 });

describe("loadDeck", () => {
  it("parses the slides in order, with their text", async () => {
    const deck = await loadDeck(await buildDeck([{ paragraphs: ["One"] }, { paragraphs: ["Two", "More"] }]));
    expect(deck.slides).toHaveLength(2);
    expect(await deckTexts(deck)).toEqual(["One", "Two\nMore"]);
  });

  it("refuses a deck over a RECOMMENDED_ZIP_LIMITS limit and names the limit that tripped", async () => {
    const zip = new JSZip();
    for (let i = 0; i < 4001; i++) zip.file(`misc/f${i}.txt`, "x");
    const bytes = await zip.generateAsync({ type: "arraybuffer" });
    await expect(loadDeck(bytes)).rejects.toThrow("deck refused: it exceeds a size limit for untrusted files (entries 4001 > maxEntries 4000)");
  });
});

describe("createDeckRenderer", () => {
  it("draws a slide background into the rendered slide, and removes its DOM on dispose", async () => {
    const deck = await loadDeck(await buildDeck([{ paragraphs: ["Text"], background: "00FF00" }]));
    const renderer = await createDeckRenderer(deck);
    const host = document.createElement("div");

    const handle = renderer.renderSlide(0, host, 480, ignoreLink);
    if (!handle) throw new Error("slide did not render");
    await handle.ready;
    const slide = host.querySelector<HTMLElement>("[data-pptx-thumbnail] > div");
    expect(slide?.style.backgroundColor).toBe("rgb(0, 255, 0)");

    handle.dispose();
    expect(host.children).toHaveLength(0);
  });

  it("does not draw an external picture, since the deck must not make network requests", async () => {
    const deck = await loadDeck(await buildDeck([{ externalImageUrl: "https://example.com/remote.png" }]));
    const renderer = await createDeckRenderer(deck);
    const host = document.createElement("div");

    const handle = renderer.renderSlide(0, host, 480, ignoreLink);
    if (!handle) throw new Error("slide did not render");
    await handle.ready;
    expect(host.innerHTML).not.toContain("https://example.com/remote.png");
    handle.dispose();
  });
});
