import { afterEach, beforeAll, beforeEach, describe, expect, it, vi } from "vitest";
import { cleanup, render, waitFor } from "@testing-library/react";
import { api } from "../../api/client";
import { buildDeck, LOAD_WAIT, stubObservers, unstubObservers } from "../../test/pptxFixture";

vi.mock("../../api/client", () => ({
  api: { fetchFileRaw: vi.fn() },
}));

import PptxViewer from "./PptxViewer";
import { ViewerReportContext, readViewerState, resetViewerStates, setViewerDoc } from "../../lib/viewerContext";

// Deck parsing and the renderer library load slowly on a loaded machine; the default 5 s is too tight.
vi.setConfig({ testTimeout: 30_000 });

let deckBytes: ArrayBuffer;

beforeAll(async () => {
  deckBytes = await buildDeck([
    { paragraphs: ["Title", "Body line"] },
    { paragraphs: ["Second"] },
  ]);
});

beforeEach(() => {
  stubObservers();
  vi.mocked(api.fetchFileRaw).mockResolvedValue(deckBytes);
});

afterEach(() => {
  cleanup();
  resetViewerStates();
  unstubObservers();
});

function viewer(slide: number) {
  return (
    <ViewerReportContext.Provider value="s1">
      <PptxViewer path="/deck.pptx" slide={slide} onSlideChange={() => {}} />
    </ViewerReportContext.Provider>
  );
}

describe("PptxViewer report", () => {
  it("reports the current slide's number, count and text", async () => {
    setViewerDoc("s1", { path: "/deck.pptx", kind: "pptx" });
    const view = render(viewer(1));
    await waitFor(() => expect(readViewerState("s1")?.visibleText).toBe("Title\nBody line"), LOAD_WAIT);
    expect(readViewerState("s1")?.location).toEqual({ slide: 1, slideCount: 2 });

    view.rerender(viewer(2));
    await waitFor(() => expect(readViewerState("s1")?.visibleText).toBe("Second"), LOAD_WAIT);
    expect(readViewerState("s1")?.location).toEqual({ slide: 2, slideCount: 2 });
  });
});
