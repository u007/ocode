import { describe, it, expect, vi, beforeEach } from "vitest";
import {
  registerFileLinkProvider,
  registerUrlLinkProvider,
  urlAtPoint,
} from "./terminalLinkProvider";
import { OPEN_FILE_EVENT, type OpenFileDetail } from "../../lib/fileLinks";
import type { ILink, ILinkProvider, Terminal } from "ghostty-web";

interface FakeLine {
  translateToString: (trim: boolean) => string;
  isWrapped: boolean;
  length: number;
  getCell: (
    col: number,
  ) => { getChars: () => string; getWidth: () => number } | undefined;
}

interface MockTerminal {
  term: Terminal;
  lines: FakeLine[];
  provider: () => ILinkProvider;
}

function makeMockTerminal(
  lines: string[],
  wrapped: boolean[] = [],
  widthMap?: Map<string, number>,
): MockTerminal {
  const bufferLines: FakeLine[] = lines.map((content, idx) => {
    const line: FakeLine = {
      translateToString: (trim: boolean) =>
        trim ? content.trimEnd() : content,
      isWrapped: wrapped[idx] ?? false,
      length: content.length,
      getCell: (col: number) => {
        if (col >= line.length) return undefined;
        const ch = content[col] ?? "";
        const w = widthMap?.get(`${idx}:${col}`) ?? (ch ? 1 : 0);
        return { getChars: () => ch, getWidth: () => w };
      },
    };
    return line;
  });

  let registered: ILinkProvider | undefined;
  const term = {
    buffer: {
      active: {
        getLine: (idx: number) =>
          idx >= 0 && idx < bufferLines.length ? bufferLines[idx] : undefined,
      },
    },
    registerLinkProvider: vi.fn((p: ILinkProvider) => {
      registered = p;
    }),
  } as unknown as Terminal;

  return {
    term,
    lines: bufferLines,
    provider: () => {
      if (!registered) throw new Error("no provider registered");
      return registered;
    },
  };
}

function linksAt(m: MockTerminal, row: number): ILink[] | undefined {
  let out: ILink[] | undefined = [] as ILink[];
  m.provider().provideLinks(row, (l) => (out = l));
  return out;
}

function captureOpenFile(run: () => void): CustomEvent<OpenFileDetail>[] {
  const events: CustomEvent<OpenFileDetail>[] = [];
  const handler = (e: Event) => events.push(e as CustomEvent<OpenFileDetail>);
  window.addEventListener(OPEN_FILE_EVENT, handler);
  try {
    run();
  } finally {
    window.removeEventListener(OPEN_FILE_EVENT, handler);
  }
  return events;
}

describe("registerFileLinkProvider", () => {
  beforeEach(() => {
    vi.restoreAllMocks();
  });

  it("detects ordinary file path with line number", () => {
    const m = makeMockTerminal(["see src/foo/bar.ts:12 for details"]);
    registerFileLinkProvider(m.term, "/proj");
    const links = linksAt(m, 0);
    expect(links!.length).toBe(1);
    expect(links![0].text).toBe("src/foo/bar.ts:12");
  });

  it("dispatches OPEN_FILE_EVENT with projectRoot on ctrl click", () => {
    const m = makeMockTerminal(["open file web/src/App.tsx:42"]);
    registerFileLinkProvider(m.term, "/my/proj");
    const links = linksAt(m, 0)!;
    expect(links.length).toBe(1);
    const events = captureOpenFile(() =>
      links[0].activate(new MouseEvent("click", { ctrlKey: true })),
    );
    expect(events).toHaveLength(1);
    expect(events[0].detail.path).toBe("web/src/App.tsx");
    expect(events[0].detail.line).toBe(42);
    expect(events[0].detail.projectRoot).toBe("/my/proj");
  });

  it("dispatches OPEN_FILE_EVENT with metaKey", () => {
    const m = makeMockTerminal(["open file web/src/App.tsx:42"]);
    registerFileLinkProvider(m.term, "/my/proj");
    const links = linksAt(m, 0)!;
    const events = captureOpenFile(() =>
      links[0].activate(new MouseEvent("click", { metaKey: true })),
    );
    expect(events).toHaveLength(1);
  });

  it("does not dispatch OPEN_FILE_EVENT on ordinary click", () => {
    const m = makeMockTerminal(["open file web/src/App.tsx:42"]);
    registerFileLinkProvider(m.term, "/my/proj");
    const links = linksAt(m, 0)!;
    const events = captureOpenFile(() =>
      links[0].activate(new MouseEvent("click")),
    );
    expect(events).toHaveLength(0);
  });

  it("does not dispatch when the guard reports a drag", () => {
    const m = makeMockTerminal(["open file web/src/App.tsx:42"]);
    registerFileLinkProvider(m.term, "/my/proj", () => true);
    const links = linksAt(m, 0)!;
    const events = captureOpenFile(() =>
      links[0].activate(new MouseEvent("click", { ctrlKey: true })),
    );
    expect(events).toHaveLength(0);
  });

  it("omits projectRoot when no project path is given", () => {
    const m = makeMockTerminal(["open file a/b.ts:1"]);
    registerFileLinkProvider(m.term, undefined);
    const links = linksAt(m, 0)!;
    const events = captureOpenFile(() =>
      links[0].activate(new MouseEvent("click", { ctrlKey: true })),
    );
    expect(events[0].detail.projectRoot).toBeUndefined();
  });

  it("matches .ocode/uploads path with spaces and U+202F", () => {
    const upload = `.ocode/uploads/Screenshot 2026-09-03 at 10.20.33 AM.png`;
    const m = makeMockTerminal([`check ${upload} now`]);
    registerFileLinkProvider(m.term, "/proj");
    const links = linksAt(m, 0)!;
    expect(links.length).toBe(1);
    expect(links[0].text).toBe(upload);
  });

  it("does not match a bare http url (handled by the URL provider)", () => {
    const m = makeMockTerminal(["visit https://localhost:3510/ for app"]);
    registerFileLinkProvider(m.term, "/proj");
    expect(linksAt(m, 0)).toBeUndefined();
  });

  it("handles wrapped lines as single link", () => {
    // Row 1 is a soft-wrapped continuation of row 0, so the path spans both rows.
    const m = makeMockTerminal(
      ["prefix src/very/lo", "ng/path/to/file.ts:123 suffix"],
      [false, true],
    );
    registerFileLinkProvider(m.term, "/proj");
    // Row 0 expands downward into its wrapped successor.
    const links = linksAt(m, 0)!;
    expect(links[0].text).toBe("src/very/long/path/to/file.ts:123");
    expect(links[0].range.start).toEqual({ x: 7, y: 0 });
    expect(links[0].range.end).toEqual({ x: 21, y: 1 });
  });

  it("returns undefined when no file link present", () => {
    const m = makeMockTerminal(["no links here just text"]);
    registerFileLinkProvider(m.term, "/proj");
    expect(linksAt(m, 0)).toBeUndefined();
  });

  it("returns a no-op disposable (ghostty-web unregisters providers on term.dispose())", () => {
    const m = makeMockTerminal(["x"]);
    const disp = registerFileLinkProvider(m.term, "/proj");
    expect(() => disp.dispose()).not.toThrow();
  });

  it("computes 0-based inclusive range for a link ending exactly at the row boundary", () => {
    const line = "src/file.ts:1";
    const m = makeMockTerminal([line]);
    registerFileLinkProvider(m.term, "/proj");
    const links = linksAt(m, 0)!;
    expect(links[0].text).toBe(line);
    // mapStrIdx reports the exclusive end of a boundary-ending link as column 0 of the next
    // row (like xterm's LinkComputer); the range must instead end on the last cell of its row.
    expect(links[0].range.start).toEqual({ x: 0, y: 0 });
    expect(links[0].range.end).toEqual({ x: line.length - 1, y: 0 });
  });

  it("computes range for link starting on wrapped continuation row", () => {
    // "$" cannot merge into the path token, so the link starts cleanly at col 0 of the wrapped
    // row. The prompt has NO trailing space on purpose: translateToString trims trailing
    // whitespace but raw cells keep it, which would misalign the mapped range by one cell.
    const m = makeMockTerminal(["$", "src/wrapped.ts:99 done"], [false, true]);
    registerFileLinkProvider(m.term, "/proj");
    const links = linksAt(m, 1)!;
    expect(links[0].text).toBe("src/wrapped.ts:99");
    expect(links[0].range.start).toEqual({ x: 0, y: 1 });
    expect(links[0].range.end).toEqual({ x: 16, y: 1 }); // 17 chars, inclusive end
  });

  it("handles a double-width character before the link", () => {
    const line = "ab你 src/file.ts:10";
    const m = makeMockTerminal([line], [false], new Map([["0:2", 2]]));
    registerFileLinkProvider(m.term, "/proj");
    const links = linksAt(m, 0)!;
    expect(links.length).toBe(1);
    expect(links[0].text).toBe("src/file.ts:10");
    expect(links[0].range.start.x).toBeGreaterThan(0);
    expect(links[0].range.start.y).toBe(0);
  });

  it("walks the empty-placeholder correction without crashing", () => {
    // Row 0 "ab你" occupies 4 cells: col 3 is the empty second half of the wide char (chars "",
    // width 1). Row 1 is a soft wrap starting with another wide char (width 2 at col 0). Mapping
    // the link start walks through the placeholder cell, entering the `chars === ""` correction
    // branch (which peeks at the wrapped successor's first cell), and still finds the link.
    const m = makeMockTerminal(
      ["ab你", "你 src/file.ts:5 ok"],
      [false, true],
      new Map([
        ["0:3", 1],
        ["1:0", 2],
      ]),
    );
    m.lines[0].length = 4;
    registerFileLinkProvider(m.term, "/proj");
    const links = linksAt(m, 0)!;
    expect(links[0].text).toBe("src/file.ts:5");
  });

  it("stops mapping at a missing cell instead of throwing", () => {
    const m = makeMockTerminal(["see src/a.ts:1 here"]);
    m.lines[0].getCell = () => undefined;
    registerFileLinkProvider(m.term, "/proj");
    expect(() => linksAt(m, 0)).not.toThrow();
  });
});

describe("registerUrlLinkProvider", () => {
  it("detects an https url and reports a 0-based inclusive range", () => {
    const m = makeMockTerminal(["go to https://example.com/a?b=1 now"]);
    registerUrlLinkProvider(m.term, vi.fn());
    const links = linksAt(m, 0)!;
    expect(links).toHaveLength(1);
    expect(links[0].text).toBe("https://example.com/a?b=1");
    expect(links[0].range.start).toEqual({ x: 6, y: 0 });
    expect(links[0].range.end).toEqual({
      x: 6 + "https://example.com/a?b=1".length - 1,
      y: 0,
    });
  });

  it("does not open on a plain left click", () => {
    const m = makeMockTerminal(["see http://localhost:3510/x ok"]);
    const open = vi.fn();
    registerUrlLinkProvider(m.term, open);
    linksAt(m, 0)![0].activate(new MouseEvent("click", { button: 0 }));
    expect(open).not.toHaveBeenCalled();
  });

  it("opens on ctrl/cmd left click", () => {
    const m = makeMockTerminal(["see http://localhost:3510/x ok"]);
    const open = vi.fn();
    registerUrlLinkProvider(m.term, open);
    const link = linksAt(m, 0)![0];
    link.activate(new MouseEvent("click", { button: 0, ctrlKey: true }));
    link.activate(new MouseEvent("click", { button: 0, metaKey: true }));
    expect(open).toHaveBeenCalledTimes(2);
    expect(open).toHaveBeenCalledWith("http://localhost:3510/x");
  });

  it("does not open when the guard reports a drag", () => {
    const m = makeMockTerminal(["see http://localhost:3510/x ok"]);
    const open = vi.fn();
    registerUrlLinkProvider(m.term, open, () => true);
    linksAt(m, 0)![0].activate(
      new MouseEvent("click", { button: 0, ctrlKey: true }),
    );
    expect(open).not.toHaveBeenCalled();
  });

  it("does not open on a non-left button", () => {
    const m = makeMockTerminal(["see http://localhost:3510/x ok"]);
    const open = vi.fn();
    registerUrlLinkProvider(m.term, open);
    linksAt(m, 0)![0].activate(
      new MouseEvent("click", { button: 2, ctrlKey: true }),
    );
    expect(open).not.toHaveBeenCalled();
  });

  it("strips trailing punctuation and shrinks the range", () => {
    const line = "(see https://example.com/path).";
    const m = makeMockTerminal([line]);
    const open = vi.fn();
    registerUrlLinkProvider(m.term, open);
    const link = linksAt(m, 0)![0];
    expect(link.text).toBe("https://example.com/path");
    expect(link.range.start.x).toBe(5);
    expect(link.range.end.x).toBe(5 + "https://example.com/path".length - 1);
    link.activate(new MouseEvent("click", { button: 0, ctrlKey: true }));
    expect(open).toHaveBeenCalledWith("https://example.com/path");
  });

  it("strips a run of mixed trailing punctuation", () => {
    const m = makeMockTerminal(["a https://x.io/y?!.,"]);
    registerUrlLinkProvider(m.term, vi.fn());
    expect(linksAt(m, 0)![0].text).toBe("https://x.io/y");
  });

  it("does not absorb a space trimmed at a wrap boundary", () => {
    // Row 0 ends with a printed space; translateToString(true) trims it, so a
    // plain join would turn "road-bearing (102ms)" into "road-bearing(102ms)".
    const m = makeMockTerminal(
      [
        "200 POST https://localhost:3510/api/admin/site-facing-playground/road-bearing ",
        "(102ms)",
      ],
      [false, true],
    );
    registerUrlLinkProvider(m.term, vi.fn());
    expect(linksAt(m, 0)![0].text).toBe(
      "https://localhost:3510/api/admin/site-facing-playground/road-bearing",
    );
  });

  it("joins a url wrapped across rows into one link", () => {
    const m = makeMockTerminal(
      ["see https://exa", "mple.com/long done"],
      [false, true],
    );
    registerUrlLinkProvider(m.term, vi.fn());
    const link = linksAt(m, 0)![0];
    expect(link.text).toBe("https://example.com/long");
    expect(link.range.start).toEqual({ x: 4, y: 0 });
    expect(link.range.end).toEqual({ x: 12, y: 1 });
  });

  it("keeps every trailing space of a wrapped row so the range starts on the url's first cell", () => {
    // Row 0 ends with three printed spaces before the soft wrap. translateToString(true) trims all
    // three; the old join added back only one, so the mapped start landed on the wrong cell.
    const m = makeMockTerminal(["see   ", "https://x.io"], [false, true]);
    registerUrlLinkProvider(m.term, vi.fn());
    const link = linksAt(m, 0)![0];
    expect(link.text).toBe("https://x.io");
    expect(link.range.start).toEqual({ x: 0, y: 1 });
    expect(link.range.end).toEqual({ x: 11, y: 1 });
  });

  it("finds several urls on one row and none when absent", () => {
    const m = makeMockTerminal(["http://a.io and https://b.io"]);
    registerUrlLinkProvider(m.term, vi.fn());
    expect(linksAt(m, 0)!.map((l) => l.text)).toEqual([
      "http://a.io",
      "https://b.io",
    ]);
    const none = makeMockTerminal(["nothing here"]);
    registerUrlLinkProvider(none.term, vi.fn());
    expect(linksAt(none, 0)).toBeUndefined();
  });
});

// A tap never reaches ghostty-web's click path (the fork's canvas touchend
// only focuses), so the panel hit-tests with urlAtPoint: same computeMatches
// the mouse path uses, over fork-style cell math (metrics + viewportY).
describe("urlAtPoint", () => {
  const CELL_W = 8;
  const CELL_H = 15;

  // Canvas stub: 200x300 CSS px at (100, 50); element/rows/cols/getViewportY
  // ride on the mock terminal so the resolver's fork-mirrored math has inputs.
  function makePointTerminal(
    lines: string[],
    wrapped: boolean[] = [],
    rows: number,
    viewportY = 0,
  ) {
    const m = makeMockTerminal(lines, wrapped);
    // The resolver mirrors the fork's handleClick row math, which reads the
    // buffer length (scrollback + viewport rows); the base mock only
    // implements getLine, so length is the total line count.
    (
      m.term as unknown as { buffer: { active: { length: number } } }
    ).buffer.active.length = lines.length;
    const canvas = document.createElement("canvas");
    canvas.getBoundingClientRect = () => new DOMRect(100, 50, 200, 300);
    const element = document.createElement("div");
    element.appendChild(canvas);
    const term = m.term as unknown as Record<string, unknown>;
    term.element = element;
    term.rows = rows;
    term.cols = 80;
    term.getViewportY = () => viewportY;
    term.renderer = { getMetrics: () => ({ width: CELL_W, height: CELL_H }) };
    const cell = (col: number, row: number) => ({
      x: 100 + col * CELL_W + 4,
      y: 50 + row * CELL_H + 7,
    });
    return { term: m.term, cell };
  }

  it("resolves a tap on a URL and misses beside it", () => {
    const { term, cell } = makePointTerminal(
      ["see https://example.com/x ok"],
      [],
      24,
    );
    const onUrl = cell(10, 0);
    expect(urlAtPoint(term, onUrl.x, onUrl.y)).toBe("https://example.com/x");
    const beside = cell(2, 0);
    expect(urlAtPoint(term, beside.x, beside.y)).toBeNull();
  });

  it("resolves a wrapped URL from either row", () => {
    const { term, cell } = makePointTerminal(
      ["see https://exa", "mple.com/long done"],
      [false, true],
      24,
    );
    const first = cell(6, 0);
    expect(urlAtPoint(term, first.x, first.y)).toBe("https://example.com/long");
    const second = cell(2, 1);
    expect(urlAtPoint(term, second.x, second.y)).toBe(
      "https://example.com/long",
    );
  });

  it("strips trailing punctuation at the tap point too", () => {
    const { term, cell } = makePointTerminal(
      ["go https://example.com/path). now"],
      [],
      24,
    );
    const onUrl = cell(6, 0);
    expect(urlAtPoint(term, onUrl.x, onUrl.y)).toBe("https://example.com/path");
    // The closing paren cell is past the stripped range: no hit.
    const parenCol = 3 + "https://example.com/path".length;
    const onParen = cell(parenCol, 0);
    expect(urlAtPoint(term, onParen.x, onParen.y)).toBeNull();
  });

  it("resolves taps in scrollback when the viewport is scrolled back", () => {
    // Fork handleClick: absolute = scrollback + viewportRow - viewportY, with
    // scrollback = buffer.length - rows. 30 absolute rows, 24-row viewport,
    // scrolled 5 into scrollback: scrollback = 6, so viewport row 0 is
    // absolute row 1 and viewport row 4 is absolute row 5 (the URL row).
    const lines = Array.from({ length: 30 }, (_, i) =>
      i === 5 ? "old https://old.example/x here" : `row ${i}`,
    );
    const { term, cell } = makePointTerminal(lines, [], 24, 5);
    const onUrl = cell(8, 4);
    expect(urlAtPoint(term, onUrl.x, onUrl.y)).toBe("https://old.example/x");
    // Viewport row 10 is absolute row 11, which has no URL.
    const miss = cell(8, 10);
    expect(urlAtPoint(term, miss.x, miss.y)).toBeNull();
  });

  it("returns null without a canvas or metrics", () => {
    const m = makeMockTerminal(["see https://example.com/x ok"]);
    expect(urlAtPoint(m.term, 100, 50)).toBeNull();
  });
});
