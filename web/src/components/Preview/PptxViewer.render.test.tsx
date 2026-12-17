import { afterEach, beforeAll, beforeEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { api } from "../../api/client";
import { buildDeck, LOAD_WAIT, stubObservers, TEST_FILMSTRIP_BOX_WIDTH, TEST_PANE_WIDTH, unstubObservers, waitForMainSlide } from "../../test/pptxFixture";

vi.mock("../../api/client", () => ({
  api: { fetchFileRaw: vi.fn() },
}));

vi.mock("../../lib/externalLinks", async (importOriginal) => ({
  ...(await importOriginal<typeof import("../../lib/externalLinks")>()),
  requestURLOpen: vi.fn(),
}));

import PptxViewer from "./PptxViewer";
import { ViewerReportContext, resetViewerStates, setViewerDoc } from "../../lib/viewerContext";
import { requestURLOpen } from "../../lib/externalLinks";

// Deck parsing and the renderer library load slowly on a loaded machine; the default 5 s is too tight.
vi.setConfig({ testTimeout: 30_000 });

// The viewer draws with the real @aiden0z/pptx-renderer in jsdom: these tests
// check the DOM the renderer produces for the slides the user sees.

const BLOB_URL = "blob:test/picture";
const createObjectURL = vi.fn(() => BLOB_URL);
const revokeObjectURL = vi.fn();

let plainDeck: ArrayBuffer;
let pictureDeck: ArrayBuffer;
let linkDeck: ArrayBuffer;

beforeAll(async () => {
  plainDeck = await buildDeck([
    { paragraphs: ["Title", "Body line"], background: "FF0000" },
    { paragraphs: ["Second"] },
  ]);
  pictureDeck = await buildDeck([{ paragraphs: ["Caption"], image: true, externalImageUrl: "https://example.com/remote.png" }]);
  linkDeck = await buildDeck([
    {
      paragraphs: ["Links"],
      textLink: { text: "Open site", link: { url: "https://example.com/text" } },
      shapeLink: { url: "https://example.com/shape" },
    },
    { paragraphs: ["Target"], textLink: { text: "Back to start", link: { slide: 1 } } },
  ]);
});

beforeEach(() => {
  stubObservers();
  // jsdom has no blob URLs. The renderer creates one per picture and revokes it when its slide is disposed.
  Object.assign(URL, { createObjectURL, revokeObjectURL });
  vi.mocked(api.fetchFileRaw).mockResolvedValue(plainDeck);
  setViewerDoc("s1", { path: "/deck.pptx", kind: "pptx" });
});

afterEach(() => {
  cleanup();
  resetViewerStates();
  unstubObservers();
  Reflect.deleteProperty(URL, "createObjectURL");
  Reflect.deleteProperty(URL, "revokeObjectURL");
  createObjectURL.mockClear();
  revokeObjectURL.mockClear();
  vi.restoreAllMocks();
});

async function loaded(): Promise<void> {
  await screen.findByText("Slide 1 / 2", undefined, LOAD_WAIT);
  await waitForMainSlide();
}

function viewer(path = "/deck.pptx", slide = 1, onSlideChange = vi.fn()) {
  return (
    <ViewerReportContext.Provider value="s1">
      <PptxViewer path={path} slide={slide} onSlideChange={onSlideChange} />
    </ViewerReportContext.Provider>
  );
}

/** The renderer's thumbnail wrappers in the main pane (the filmstrip is excluded). */
function mainThumbnails(): HTMLElement[] {
  return Array.from(document.querySelectorAll<HTMLElement>("[data-pptx-thumbnail]")).filter(
    (el) => !el.closest('[aria-label="Slides filmstrip"]'),
  );
}

describe("PptxViewer rendering", () => {
  it("draws the slide background, not only its text", async () => {
    render(viewer());
    await waitFor(() => expect(mainThumbnails()).toHaveLength(1), LOAD_WAIT);
    const slideElement = mainThumbnails()[0].firstElementChild as HTMLElement;
    expect(slideElement.style.backgroundColor).toBe("rgb(255, 0, 0)");
    expect(within(slideElement).getByText("Title")).toBeInTheDocument();
  });

  it("mounts a thumbnail for every slide in the filmstrip", async () => {
    render(viewer());
    await loaded();
    const strip = screen.getByLabelText("Slides filmstrip");
    expect(within(strip).getByRole("button", { name: "Slide 1" })).toBeInTheDocument();
    expect(within(strip).getByRole("button", { name: "Slide 2" })).toBeInTheDocument();
    await waitFor(() => expect(strip.querySelectorAll("[data-pptx-thumbnail]")).toHaveLength(2), LOAD_WAIT);
  });

  it("sizes each thumbnail to its own box, so a filmstrip narrowed by a scrollbar does not clip its slides", async () => {
    render(viewer());
    await loaded();
    const strip = screen.getByLabelText("Slides filmstrip");
    await waitFor(() => expect(strip.querySelectorAll("[data-pptx-thumbnail]")).toHaveLength(2), LOAD_WAIT);
    const thumb = strip.querySelector<HTMLElement>("[data-pptx-thumbnail]");
    if (!thumb) throw new Error("filmstrip thumbnail not rendered");
    expect(parseFloat(thumb.style.width)).toBeCloseTo(TEST_FILMSTRIP_BOX_WIDTH, 0);
    expect(parseFloat(mainThumbnails()[0].style.width)).toBeCloseTo(TEST_PANE_WIDTH, 0);
  });

  it("draws a picture from a blob URL and revokes it when the slide is torn down", async () => {
    vi.mocked(api.fetchFileRaw).mockResolvedValue(pictureDeck);
    const view = render(viewer());
    await waitFor(() => expect(mainThumbnails()[0]?.querySelector(`img[src="${BLOB_URL}"]`)).toBeTruthy(), LOAD_WAIT);
    expect(createObjectURL).toHaveBeenCalled();

    view.unmount();
    expect(revokeObjectURL).toHaveBeenCalledWith(BLOB_URL);
  });

  it("does not fetch an external picture, since the deck is untrusted", async () => {
    vi.mocked(api.fetchFileRaw).mockResolvedValue(pictureDeck);
    render(viewer());
    await waitFor(() => expect(mainThumbnails()).toHaveLength(1), LOAD_WAIT);
    expect(mainThumbnails()[0].innerHTML).not.toContain("https://example.com/remote.png");
  });
});

describe("PptxViewer present mode", () => {
  it("opens fullscreen, advances with the keyboard and closes on Escape", async () => {
    const onSlideChange = vi.fn();
    render(viewer("/deck.pptx", 1, onSlideChange));
    await loaded();

    fireEvent.click(screen.getByRole("button", { name: "Present" }));
    expect(screen.getByRole("dialog", { name: "Presenting slide 1 of 2" })).toBeInTheDocument();

    fireEvent.keyDown(window, { key: "ArrowRight" });
    expect(onSlideChange).toHaveBeenLastCalledWith(2);
    fireEvent.keyDown(window, { key: " " });
    expect(onSlideChange).toHaveBeenLastCalledWith(2);
    fireEvent.keyDown(window, { key: "ArrowLeft" });
    expect(onSlideChange).toHaveBeenLastCalledWith(1);

    fireEvent.keyDown(window, { key: "Escape" });
    expect(screen.queryByRole("dialog")).toBeNull();
  });

  it("advances when the presented slide is clicked, and exits from the Exit button", async () => {
    const onSlideChange = vi.fn();
    render(viewer("/deck.pptx", 1, onSlideChange));
    await loaded();

    fireEvent.click(screen.getByRole("button", { name: "Present" }));
    const dialog = screen.getByRole("dialog", { name: "Presenting slide 1 of 2" });
    const presented = dialog.querySelector<HTMLElement>("[data-pptx-thumbnail]");
    if (!presented) throw new Error("presented slide not rendered");
    fireEvent.click(presented);
    expect(onSlideChange).toHaveBeenLastCalledWith(2);

    fireEvent.click(screen.getByRole("button", { name: "Exit" }));
    expect(onSlideChange).toHaveBeenCalledTimes(1);
    expect(screen.queryByRole("dialog")).toBeNull();
  });

  it("ignores Present keys while another dialog is open, so one Escape closes only that dialog", async () => {
    const onSlideChange = vi.fn();
    render(viewer("/deck.pptx", 1, onSlideChange));
    await loaded();
    fireEvent.click(screen.getByRole("button", { name: "Present" }));
    // Stands in for the open-link chooser, a dialog rendered over the presentation.
    const chooser = document.createElement("div");
    chooser.setAttribute("role", "dialog");
    document.body.appendChild(chooser);
    try {
      fireEvent.keyDown(window, { key: "ArrowRight" });
      expect(onSlideChange).not.toHaveBeenCalled();
      fireEvent.keyDown(window, { key: "Escape" });
      expect(screen.getByRole("dialog", { name: "Presenting slide 1 of 2" })).toBeInTheDocument();
    } finally {
      chooser.remove();
    }
  });
});

describe("PptxViewer disposal", () => {
  it("removes its slides from the page on unmount", async () => {
    const view = render(viewer());
    await waitFor(() => expect(mainThumbnails()).toHaveLength(1), LOAD_WAIT);
    view.unmount();
    expect(document.querySelectorAll("[data-pptx-thumbnail]")).toHaveLength(0);
  });

  it("removes the previous deck's slides when the deck changes", async () => {
    const view = render(viewer("/one.pptx"));
    await waitFor(() => expect(mainThumbnails()).toHaveLength(1), LOAD_WAIT);

    view.rerender(viewer("/two.pptx"));
    await waitFor(() => expect(api.fetchFileRaw).toHaveBeenLastCalledWith("/two.pptx", undefined, undefined, expect.any(AbortSignal)), LOAD_WAIT);
    await waitFor(() => expect(mainThumbnails()).toHaveLength(1), LOAD_WAIT);
    expect(document.querySelectorAll("[data-pptx-thumbnail]").length).toBe(mainThumbnails().length + 2);
  });
});

describe("PptxViewer links", () => {
  let windowOpen: ReturnType<typeof vi.spyOn>;

  beforeEach(() => {
    vi.mocked(api.fetchFileRaw).mockResolvedValue(linkDeck);
    vi.mocked(requestURLOpen).mockClear();
    windowOpen = vi.spyOn(window, "open").mockReturnValue(null);
  });

  it("asks before opening a shape's URL, and never calls window.open itself", async () => {
    render(viewer());
    await loaded();
    fireEvent.click(within(mainPane()).getByText("Shape link"));
    expect(requestURLOpen).toHaveBeenCalledWith("https://example.com/shape", undefined);
    expect(windowOpen).not.toHaveBeenCalled();
  });

  it("asks before opening a text link's URL, and does not follow the link itself", async () => {
    render(viewer());
    await loaded();
    const anchor = within(mainPane()).getByText("Open site").closest("a");
    if (!anchor) throw new Error("text link not rendered as an anchor");
    expect(fireEvent.click(anchor)).toBe(false);
    expect(requestURLOpen).toHaveBeenCalledWith("https://example.com/text", undefined);
    expect(windowOpen).not.toHaveBeenCalled();
  });

  it("never follows a link from a filmstrip thumbnail", async () => {
    render(viewer());
    await loaded();
    const strip = screen.getByLabelText("Slides filmstrip");
    await waitFor(() => expect(strip.querySelectorAll("[data-pptx-thumbnail]")).toHaveLength(2), LOAD_WAIT);
    const anchor = strip.querySelector("a");
    if (!anchor) throw new Error("thumbnail link not rendered");
    expect(fireEvent.click(anchor)).toBe(false);
    fireEvent.click(within(strip).getByText("Shape link"));
    expect(requestURLOpen).not.toHaveBeenCalled();
    expect(windowOpen).not.toHaveBeenCalled();
  });

  it("lets a click on a filmstrip thumbnail's link reach the button that selects the slide", async () => {
    const onSlideChange = vi.fn();
    render(viewer("/deck.pptx", 1, onSlideChange));
    await loaded();
    const strip = screen.getByLabelText("Slides filmstrip");
    await waitFor(() => expect(strip.querySelectorAll("[data-pptx-thumbnail]")).toHaveLength(2), LOAD_WAIT);
    // A thumbnail takes no pointer events of its own, so a click on its link lands on the slide's button.
    const thumb = strip.querySelector<HTMLElement>("[data-pptx-thumbnail]");
    expect(thumb?.closest(".pointer-events-none")).not.toBeNull();
    expect(thumb?.closest("button")).toBe(strip.querySelectorAll("button")[0]);
  });

  it("moves to the target slide when a slide link is clicked in the main view", async () => {
    const onSlideChange = vi.fn();
    render(viewer("/deck.pptx", 2, onSlideChange));
    await screen.findByText("Slide 2 / 2", undefined, LOAD_WAIT);
    await waitForMainSlide();
    fireEvent.click(within(mainPane()).getByText("Back to start"));
    expect(onSlideChange).toHaveBeenCalledWith(1);
  });

  it("moves to the target slide from Present, and does not also advance", async () => {
    const onSlideChange = vi.fn();
    render(viewer("/deck.pptx", 2, onSlideChange));
    await screen.findByText("Slide 2 / 2", undefined, LOAD_WAIT);
    await waitForMainSlide();
    fireEvent.click(screen.getByRole("button", { name: "Present" }));
    fireEvent.click(within(screen.getByRole("dialog")).getByText("Back to start"));
    expect(onSlideChange).toHaveBeenCalledTimes(1);
    expect(onSlideChange).toHaveBeenCalledWith(1);
  });
});

/** The main pane, which holds the open slide (the filmstrip is excluded). */
function mainPane(): HTMLElement {
  return mainThumbnails()[0];
}
