import {
  beforeAll,
  beforeEach,
  describe,
  expect,
  it,
  vi,
  type Mock,
} from "vitest";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import * as XLSX from "xlsx";
import { api } from "../../api/client";
import { mountUniverSheet } from "./univerMount";
import { MAX_COLS, MAX_FILE_BYTES, MAX_ROWS } from "./univerData";
import { rawContentHash } from "./univerSerialize";
import ExcelViewer from "./ExcelViewer";
import {
  ViewerReportContext,
  readViewerController,
  readViewerState,
  resetViewerStates,
  setViewerDoc,
} from "../../lib/viewerContext";

vi.mock("../../api/client", () => ({
  api: { fetchFileRaw: vi.fn(), saveFileRaw: vi.fn() },
}));
// Univer draws to canvas, which jsdom does not have. The converter is covered
// by univerData.test.ts; here the mount is replaced by a spy. The handle's
// onCommandExecuted callback is captured so tests can simulate a mutation.
vi.mock("./univerMount", () => ({ mountUniverSheet: vi.fn() }));

const theme = vi.hoisted(() => ({ appearance: "light" as "light" | "dark" }));
vi.mock("../../hooks/useResolvedEditorTheme", () => ({
  useResolvedEditorTheme: () => ({ effectiveAppearance: theme.appearance }),
}));

// ExcelViewer loads ExcelJS with a dynamic import. Its first evaluation in a
// fresh worker takes ~1.5s, longer than findBy's 1s default, so warm it up once.
beforeAll(async () => {
  await import("exceljs");
});

let handle: {
  activateSheet: Mock;
  setDarkMode: Mock;
  dispose: Mock;
  snapshot: Mock;
  activeSheetName: Mock;
  selection: Mock;
  onSelectionChange: Mock;
  activateRange: Mock;
  sheetNames: Mock;
  viewport: Mock;
};
let dirtyCb: (() => void) | null;

beforeEach(() => {
  vi.mocked(api.fetchFileRaw).mockReset();
  vi.mocked(api.saveFileRaw).mockReset();
  vi.mocked(api.saveFileRaw).mockResolvedValue({ path: "x.xlsx", saved: true });
  dirtyCb = null;
  handle = {
    activateSheet: vi.fn(),
    setDarkMode: vi.fn(),
    dispose: vi.fn(),
    snapshot: vi.fn(),
    activeSheetName: vi.fn(() => "Stock"),
    selection: vi.fn(() => null),
    onSelectionChange: vi.fn(() => () => {}),
    activateRange: vi.fn(),
    sheetNames: vi.fn(() => ["Stock", "Cities"]),
    viewport: vi.fn(() => ({ metrics: () => null, subscribe: () => () => {} })),
  };
  vi.mocked(mountUniverSheet).mockReset();
  vi.mocked(mountUniverSheet).mockImplementation(
    async (_c, _d, _dark, opts) => {
      dirtyCb = opts?.onDirty ?? null;
      // snapshot returns the mounted data so the save path serializes real content.
      handle.snapshot.mockImplementation(() => _d);
      return handle;
    },
  );
  theme.appearance = "light";
});

function xlsxBytes(build: (wb: XLSX.WorkBook) => void): ArrayBuffer {
  const wb = XLSX.utils.book_new();
  build(wb);
  const out = XLSX.write(wb, { type: "array", bookType: "xlsx" });
  // xlsx 0.18 write(array) yields a plain number array; normalize for the reader.
  return new Uint8Array(out as unknown as number[]).buffer as ArrayBuffer;
}

function workbookBytes(): ArrayBuffer {
  return xlsxBytes((wb) => {
    XLSX.utils.book_append_sheet(
      wb,
      XLSX.utils.aoa_to_sheet([
        ["name", "qty"],
        ["apples", 3],
      ]),
      "Stock",
    );
    XLSX.utils.book_append_sheet(
      wb,
      XLSX.utils.aoa_to_sheet([["city"], ["Oslo"]]),
      "Cities",
    );
  });
}

/**
 * An .xlsx whose A1 is a date-only cell (numFmt "m/d/yy"), which the loader
 * tags on its Univer `custom` data so an edited value can round-trip as a
 * serial. `date1904` selects the workbook date system.
 */
async function dateWorkbookBytes(date1904 = false): Promise<ArrayBuffer> {
  const { Workbook } = await import("exceljs");
  const wb = new Workbook();
  wb.properties.date1904 = date1904;
  const ws = wb.addWorksheet("Sheet1");
  ws.getCell("A1").value = new Date(Date.UTC(2023, 2, 15)); // 2023-03-15
  ws.getCell("A1").numFmt = "m/d/yy";
  const buf = await wb.xlsx.writeBuffer();
  // ExcelJS types writeBuffer() as its own `Buffer extends ArrayBuffer`
  // (index.d.ts), shadowing Node's Buffer. The runtime value is a Node Buffer
  // that every loader downstream reads as an ArrayBufferView, so the upcast is
  // sound — the same pattern the image fixture above uses. Do NOT slice it into
  // a separate ArrayBuffer: a sliced Node-realm buffer fails JSZip's realm
  // check, while the Buffer itself passes.
  return buf as ArrayBuffer;
}

function textBytes(text: string): ArrayBuffer {
  return new TextEncoder().encode(text).buffer as ArrayBuffer;
}

/** The IWorkbookData the viewer handed to the (mocked) Univer mount. */
function mountedData(call = 0) {
  const args = vi.mocked(mountUniverSheet).mock.calls[call];
  if (args === undefined) throw new Error(`mount call ${call} did not happen`);
  return args[1];
}

describe("ExcelViewer", () => {
  it("renders sheet tabs and mounts every sheet into the Univer grid", async () => {
    vi.mocked(api.fetchFileRaw).mockResolvedValue(workbookBytes());
    render(<ExcelViewer path="budget.xlsx" />);

    expect(await screen.findByRole("tab", { name: "Stock" })).toBeDefined();
    expect(screen.getByRole("tab", { name: "Cities" })).toBeDefined();
    await waitFor(() => expect(mountUniverSheet).toHaveBeenCalledTimes(1));

    const [container, , dark] = vi.mocked(mountUniverSheet).mock.calls[0];
    expect(container).toBeInstanceOf(HTMLElement);
    expect(dark).toBe(false);
    const data = mountedData();
    expect(data.sheetOrder).toEqual(["sheet-1", "sheet-2"]);
    expect(data.sheets["sheet-1"]?.name).toBe("Stock");
    expect(data.sheets["sheet-1"]?.cellData?.[1]?.[0]?.v).toBe("apples");
    // Content is a Univer grid, not an HTML table.
    expect(document.querySelector("table")).toBeNull();
  });

  it("renders a macro-enabled .xlsm through the ExcelJS path", async () => {
    const wb = XLSX.utils.book_new();
    XLSX.utils.book_append_sheet(
      wb,
      XLSX.utils.aoa_to_sheet([
        ["name", "qty"],
        ["apples", 3],
      ]),
      "Stock",
    );
    const out = XLSX.write(wb, { type: "array", bookType: "xlsm" });
    const bytes = new Uint8Array(out as unknown as number[])
      .buffer as ArrayBuffer;
    // STORE packing leaves the content type readable, so this fixture really is
    // macro-typed rather than an xlsx renamed to .xlsm.
    expect(new TextDecoder().decode(bytes)).toContain("macroEnabled");
    vi.mocked(api.fetchFileRaw).mockResolvedValue(bytes);
    render(<ExcelViewer path="budget.xlsm" />);

    expect(await screen.findByRole("tab", { name: "Stock" })).toBeDefined();
    await waitFor(() => expect(mountUniverSheet).toHaveBeenCalledTimes(1));
    expect(mountedData().sheets["sheet-1"]?.cellData?.[1]?.[0]?.v).toBe(
      "apples",
    );
  });

  it("switches the active Univer sheet when a tab is clicked", async () => {
    vi.mocked(api.fetchFileRaw).mockResolvedValue(workbookBytes());
    render(<ExcelViewer path="budget.xlsx" />);

    await waitFor(() =>
      expect(handle.activateSheet).toHaveBeenCalledWith("sheet-1"),
    );
    fireEvent.click(await screen.findByRole("tab", { name: "Cities" }));
    expect(handle.activateSheet).toHaveBeenLastCalledWith("sheet-2");
  });

  it("shows a failure state when the file cannot be read", async () => {
    vi.spyOn(console, "error").mockImplementation(() => {});
    vi.mocked(api.fetchFileRaw).mockRejectedValue(new Error("nope"));
    render(<ExcelViewer path="broken.xlsx" />);
    expect(await screen.findByText(/Spreadsheet failed: nope/)).toBeDefined();
    expect(mountUniverSheet).not.toHaveBeenCalled();
  });

  it("shows the failure state when an .xlsx cannot be parsed", async () => {
    vi.spyOn(console, "error").mockImplementation(() => {});
    vi.mocked(api.fetchFileRaw).mockResolvedValue(textBytes("not a zip"));
    render(<ExcelViewer path="corrupt.xlsx" />);
    expect(await screen.findByText(/Spreadsheet failed/)).toBeDefined();
  });

  it("shows the failure state when the Univer grid cannot mount", async () => {
    vi.spyOn(console, "error").mockImplementation(() => {});
    vi.mocked(api.fetchFileRaw).mockResolvedValue(workbookBytes());
    vi.mocked(mountUniverSheet).mockRejectedValue(new Error("no canvas"));
    render(<ExcelViewer path="budget.xlsx" />);
    expect(
      await screen.findByText(/Spreadsheet failed: no canvas/),
    ).toBeDefined();
  });

  it("refuses a file above 15 MiB before any parser runs", async () => {
    vi.spyOn(console, "error").mockImplementation(() => {});
    vi.mocked(api.fetchFileRaw).mockResolvedValue(
      new ArrayBuffer(MAX_FILE_BYTES + 1),
    );
    render(<ExcelViewer path="huge.xlsx" />);
    expect(await screen.findByText(/refuses files above 15 MiB/)).toBeDefined();
    expect(mountUniverSheet).not.toHaveBeenCalled();
  });

  it("says a capped tall sheet was truncated", async () => {
    const lines = Array.from(
      { length: MAX_ROWS + 1 },
      (_, i) => `row-${i}`,
    ).join("\n");
    vi.mocked(api.fetchFileRaw).mockResolvedValue(textBytes(lines));
    render(<ExcelViewer path="long.csv" />);

    expect(
      await screen.findByText(
        /Showing first 50000 rows — large sheet truncated/,
      ),
    ).toBeDefined();
    const data = mountedData();
    expect(data.sheets?.["sheet-1"]?.rowCount).toBe(MAX_ROWS);
  });

  it("says a capped wide sheet was truncated", async () => {
    const wide = Array.from({ length: MAX_COLS + 1 }, (_, i) => `c${i}`).join(
      ",",
    );
    vi.mocked(api.fetchFileRaw).mockResolvedValue(textBytes(wide));
    render(<ExcelViewer path="wide.csv" />);
    expect(
      await screen.findByText(
        /Showing first 200 columns — large sheet truncated/,
      ),
    ).toBeDefined();
  });

  it("renders empty sheets without crashing", async () => {
    vi.mocked(api.fetchFileRaw).mockResolvedValue(
      xlsxBytes((wb) =>
        XLSX.utils.book_append_sheet(wb, XLSX.utils.aoa_to_sheet([]), "Empty"),
      ),
    );
    render(<ExcelViewer path="empty.xlsx" />);
    expect(await screen.findByText("(empty sheet)")).toBeDefined();
  });

  it("parses CSV files as text instead of binary", async () => {
    vi.mocked(api.fetchFileRaw).mockResolvedValue(textBytes("a,b\n1,2\n"));
    render(<ExcelViewer path="data.csv" />);

    await waitFor(() => expect(mountUniverSheet).toHaveBeenCalledTimes(1));
    const cells = mountedData().sheets["sheet-1"]?.cellData;
    expect(cells?.[0]?.[0]?.v).toBe("a");
    expect(cells?.[1]?.[1]?.v).toBe("2");
  });
});

/**
 * A .tsv from disk took the `type: "array"` branch, which hands SheetJS raw
 * BYTES. SheetJS decodes those as latin-1, so every non-ASCII cell rendered as
 * mojibake ("café" → "cafÃ©"). The .tsv path must decode as UTF-8 first.
 */
describe("ExcelViewer tab-separated files", () => {
  it("decodes a .tsv as UTF-8 instead of mojibaking non-ASCII cells", async () => {
    vi.mocked(api.fetchFileRaw).mockResolvedValue(
      textBytes("name\tcity\ncafé\tnaïve\n"),
    );
    render(<ExcelViewer path="cities.tsv" />);

    await waitFor(() => expect(mountUniverSheet).toHaveBeenCalledTimes(1));
    const cells = mountedData().sheets["sheet-1"]?.cellData;
    // Not "cafÃ©" / "naÃ¯ve" — the latin-1 reading of the same UTF-8 bytes.
    expect(cells?.[1]?.[0]?.v).toBe("café");
    expect(cells?.[1]?.[1]?.v).toBe("naïve");
  });

  it("still splits a .tsv into columns", async () => {
    vi.mocked(api.fetchFileRaw).mockResolvedValue(
      textBytes("name\tqty\tprice\nwidget\t3\t1.5\n"),
    );
    render(<ExcelViewer path="stock.tsv" />);

    await waitFor(() => expect(mountUniverSheet).toHaveBeenCalledTimes(1));
    const cells = mountedData().sheets["sheet-1"]?.cellData;
    expect(cells?.[0]?.[2]?.v).toBe("price");
    expect(cells?.[1]?.[2]?.v).toBe("1.5");
  });

  it("parses a .tsv from the live editor string too (controlled mode)", async () => {
    render(
      <ExcelViewer path="cities.tsv" content={"name\tcity\ncafé\tnaïve\n"} />,
    );

    await waitFor(() => expect(mountUniverSheet).toHaveBeenCalledTimes(1));
    expect(api.fetchFileRaw).not.toHaveBeenCalled();
    expect(mountedData().sheets["sheet-1"]?.cellData?.[1]?.[0]?.v).toBe("café");
  });

  it("re-mounts on each live edit and disposes the previous grid", async () => {
    const { rerender } = render(
      <ExcelViewer path="cities.tsv" content={"a\tb\n"} />,
    );
    await waitFor(() => expect(mountUniverSheet).toHaveBeenCalledTimes(1));

    rerender(<ExcelViewer path="cities.tsv" content={"a\tb\nc\td\n"} />);
    await waitFor(() => expect(mountUniverSheet).toHaveBeenCalledTimes(2));
    expect(handle.dispose).toHaveBeenCalledTimes(1);
  });

  it("re-mounts a new .xlsx path on the same instance without a failure state", async () => {
    vi.mocked(api.fetchFileRaw).mockImplementation(async (p) =>
      p === "first.xlsx"
        ? workbookBytes()
        : xlsxBytes((wb) => {
            XLSX.utils.book_append_sheet(
              wb,
              XLSX.utils.aoa_to_sheet([["id"], [7]]),
              "Orders",
            );
          }),
    );
    // A real Univer handle throws once disposed, so a stale activateSheet on
    // the old grid surfaces as the failure state rather than passing silently.
    const activations: Mock[] = [];
    vi.mocked(mountUniverSheet).mockImplementation(async () => {
      let disposed = false;
      const activateSheet = vi.fn(() => {
        if (disposed) throw new Error('Univer has no sheet "sheet-1"');
      });
      activations.push(activateSheet);
      return {
        ...handle,
        activateSheet,
        dispose: vi.fn(() => {
          disposed = true;
        }),
      };
    });
    const { rerender } = render(<ExcelViewer path="first.xlsx" />);
    await waitFor(() => expect(mountUniverSheet).toHaveBeenCalledTimes(1));
    // Wait until the first grid is live (its sheet was activated), so the
    // rerender below really changes path under a mounted, undisposed handle.
    await waitFor(() => expect(activations[0]).toHaveBeenCalled());

    rerender(<ExcelViewer path="second.xlsx" />);
    expect(screen.queryByText(/Spreadsheet failed/)).toBeNull();
    await waitFor(() => expect(mountUniverSheet).toHaveBeenCalledTimes(2));
    expect(screen.queryByText(/Spreadsheet failed/)).toBeNull();
    expect(mountedData(1).sheets["sheet-1"]?.name).toBe("Orders");
    expect(await screen.findByRole("tab", { name: "Orders" })).toBeDefined();
  });
});

describe("ExcelViewer editable mode", () => {
  /** Clicks the toolbar Save, then confirms the first-save dialog. */
  async function clickSaveAndConfirm() {
    fireEvent.click(
      await screen.findByRole("button", { name: "Save spreadsheet" }),
    );
    fireEvent.click(await screen.findByRole("button", { name: "Save" }));
  }

  it("mounts .xlsx editable and shows Save once dirty; save PUTs bytes with the base hash", async () => {
    const onDisk = workbookBytes();
    vi.mocked(api.fetchFileRaw).mockResolvedValue(onDisk);
    render(
      <ExcelViewer path="budget.xlsx" projectRoot="/root" projectHost="h1" />,
    );

    await waitFor(() => expect(mountUniverSheet).toHaveBeenCalledTimes(1));
    const opts = vi.mocked(mountUniverSheet).mock.calls[0][3];
    expect(opts?.editable).toBe(true);

    // No Save button until dirty.
    expect(
      screen.queryByRole("button", { name: "Save spreadsheet" }),
    ).toBeNull();

    // Simulate a mutation through the captured onDirty callback.
    dirtyCb?.();
    await clickSaveAndConfirm();

    await waitFor(() => expect(api.saveFileRaw).toHaveBeenCalledTimes(1));
    const [p, bytes, saveOpts] = vi.mocked(api.saveFileRaw).mock.calls[0];
    expect(p).toBe("budget.xlsx");
    expect(bytes).toBeInstanceOf(ArrayBuffer);
    expect((bytes as ArrayBuffer).byteLength).toBeGreaterThan(0);
    expect(saveOpts?.projectRoot).toBe("/root");
    expect(saveOpts?.host).toBe("h1");
    // The base hash is the SHA-256 of the bytes GET returned, byte for byte.
    expect(saveOpts?.expectedHash).toBe(rawContentHash(onDisk));

    // After a successful save the dirty flag clears: Save disappears.
    await waitFor(() =>
      expect(
        screen.queryByRole("button", { name: "Save spreadsheet" }),
      ).toBeNull(),
    );
  });

  it("stays read-only for .xlsm and CSV", async () => {
    vi.mocked(api.fetchFileRaw).mockResolvedValue(workbookBytes());
    const { unmount } = render(<ExcelViewer path="budget.xlsm" />);
    await waitFor(() => expect(mountUniverSheet).toHaveBeenCalledTimes(1));
    expect(vi.mocked(mountUniverSheet).mock.calls[0][3]?.editable).toBe(false);
    unmount();

    vi.mocked(api.fetchFileRaw).mockResolvedValue(textBytes("a,b\n1,2\n"));
    render(<ExcelViewer path="data.csv" />);
    await waitFor(() => expect(mountUniverSheet).toHaveBeenCalledTimes(2));
    expect(vi.mocked(mountUniverSheet).mock.calls[1][3]?.editable).toBe(false);
    expect(
      screen.queryByRole("button", { name: "Save spreadsheet" }),
    ).toBeNull();
  });

  it("stays read-only when the sheet was truncated", async () => {
    const lines = Array.from(
      { length: MAX_ROWS + 1 },
      (_, i) => `row-${i}`,
    ).join("\n");
    vi.mocked(api.fetchFileRaw).mockResolvedValue(textBytes(lines));
    render(<ExcelViewer path="long.csv" />);
    await waitFor(() => expect(mountUniverSheet).toHaveBeenCalledTimes(1));
    expect(vi.mocked(mountUniverSheet).mock.calls[0][3]?.editable).toBe(false);
  });

  it("shows a save error and stays dirty on 409", async () => {
    vi.mocked(api.fetchFileRaw).mockResolvedValue(workbookBytes());
    vi.mocked(api.saveFileRaw).mockRejectedValue(
      Object.assign(new Error("file has changed on disk"), { status: 409 }),
    );
    render(<ExcelViewer path="ledger.xlsx" />);

    await waitFor(() => expect(mountUniverSheet).toHaveBeenCalledTimes(1));
    dirtyCb?.();
    await clickSaveAndConfirm();

    expect(
      await screen.findByText(/file has changed on disk.*Reload/),
    ).toBeDefined();
    // Still dirty: Save remains.
    expect(
      screen.getByRole("button", { name: "Save spreadsheet" }),
    ).toBeDefined();
  });

  it("asks before the first Save and writes nothing when the user cancels", async () => {
    vi.mocked(api.fetchFileRaw).mockResolvedValue(workbookBytes());
    render(<ExcelViewer path="cancel.xlsx" />);
    await waitFor(() => expect(mountUniverSheet).toHaveBeenCalledTimes(1));
    dirtyCb?.();

    fireEvent.click(
      await screen.findByRole("button", { name: "Save spreadsheet" }),
    );
    expect(await screen.findByText("Save spreadsheet?")).toBeDefined();
    expect(
      screen.getByText(/drawings and images from the original file/i),
    ).toBeDefined();
    expect(screen.getByText(/cancel\.xlsx\.bak/)).toBeDefined();

    fireEvent.click(screen.getByRole("button", { name: "Cancel" }));
    await waitFor(() =>
      expect(screen.queryByText("Save spreadsheet?")).toBeNull(),
    );
    expect(api.saveFileRaw).not.toHaveBeenCalled();
    expect(
      screen.getByRole("button", { name: "Save spreadsheet" }),
    ).toBeDefined();
  });

  it("skips the confirmation on later Saves of the same file in the session", async () => {
    vi.mocked(api.fetchFileRaw).mockResolvedValue(workbookBytes());
    render(<ExcelViewer path="repeat.xlsx" />);
    await waitFor(() => expect(mountUniverSheet).toHaveBeenCalledTimes(1));
    dirtyCb?.();
    await clickSaveAndConfirm();
    await waitFor(() =>
      expect(
        screen.queryByRole("button", { name: "Save spreadsheet" }),
      ).toBeNull(),
    );

    dirtyCb?.();
    fireEvent.click(
      await screen.findByRole("button", { name: "Save spreadsheet" }),
    );
    expect(screen.queryByText("Save spreadsheet?")).toBeNull();
    await waitFor(() => expect(api.saveFileRaw).toHaveBeenCalledTimes(2));
    // The second save's expected_hash is the SHA-256 of what the first save wrote.
    const [, firstBytes] = vi.mocked(api.saveFileRaw).mock.calls[0];
    const [, , secondOpts] = vi.mocked(api.saveFileRaw).mock.calls[1];
    expect(secondOpts?.expectedHash).toBe(
      rawContentHash(firstBytes as ArrayBuffer),
    );
  });

  it("says edits are saved when Save is clicked, not automatically", async () => {
    vi.mocked(api.fetchFileRaw).mockResolvedValue(workbookBytes());
    render(<ExcelViewer path="label.xlsx" />);
    expect(
      await screen.findByText("Editable — edits are saved when you click Save"),
    ).toBeDefined();
  });

  it("clears the dirty flag after an onSave override resolves", async () => {
    vi.mocked(api.fetchFileRaw).mockResolvedValue(workbookBytes());
    const onSave = vi.fn().mockResolvedValue(undefined);
    render(<ExcelViewer path="override.xlsx" onSave={onSave} />);
    await waitFor(() => expect(mountUniverSheet).toHaveBeenCalledTimes(1));
    dirtyCb?.();
    await clickSaveAndConfirm();

    await waitFor(() =>
      expect(
        screen.queryByRole("button", { name: "Save spreadsheet" }),
      ).toBeNull(),
    );
    expect(onSave).toHaveBeenCalledTimes(1);
  });

  it("surfaces an onSave override failure and stays dirty", async () => {
    vi.mocked(api.fetchFileRaw).mockResolvedValue(workbookBytes());
    const onSave = vi.fn().mockRejectedValue(new Error("disk full"));
    render(<ExcelViewer path="override-fail.xlsx" onSave={onSave} />);
    await waitFor(() => expect(mountUniverSheet).toHaveBeenCalledTimes(1));
    dirtyCb?.();
    await clickSaveAndConfirm();

    expect(await screen.findByRole("alert")).toHaveTextContent("disk full");
    expect(
      screen.getByRole("button", { name: "Save spreadsheet" }),
    ).toBeDefined();
  });

  it("reports dirty changes via onDirtyChange", async () => {
    vi.mocked(api.fetchFileRaw).mockResolvedValue(workbookBytes());
    const onDirtyChange = vi.fn();
    render(<ExcelViewer path="budget.xlsx" onDirtyChange={onDirtyChange} />);
    await waitFor(() => expect(mountUniverSheet).toHaveBeenCalledTimes(1));
    expect(onDirtyChange).toHaveBeenLastCalledWith(false);
    dirtyCb?.();
    await waitFor(() => expect(onDirtyChange).toHaveBeenLastCalledWith(true));
  });

  it("exposes its save handler through onSaveRef", async () => {
    vi.mocked(api.fetchFileRaw).mockResolvedValue(workbookBytes());
    const onSaveRef = { current: null as (() => Promise<boolean>) | null };
    render(<ExcelViewer path="budget.xlsx" onSaveRef={onSaveRef} />);
    await waitFor(() => expect(mountUniverSheet).toHaveBeenCalledTimes(1));
    expect(typeof onSaveRef.current).toBe("function");
    const first = onSaveRef.current?.();
    // First save opens the confirm dialog rather than writing, and the handler
    // waits for the user's answer.
    await waitFor(() =>
      expect(screen.getByText(/Save spreadsheet\?/)).toBeDefined(),
    );
    expect(api.saveFileRaw).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole("button", { name: "Save" }));
    expect(await first).toBe(true);
    expect(api.saveFileRaw).toHaveBeenCalledTimes(1);
  });

  it("resolves the first-save request false when the dialog is cancelled", async () => {
    vi.mocked(api.fetchFileRaw).mockResolvedValue(workbookBytes());
    const onSaveRef = { current: null as (() => Promise<boolean>) | null };
    render(<ExcelViewer path="cancel-ref.xlsx" onSaveRef={onSaveRef} />);
    await waitFor(() => expect(mountUniverSheet).toHaveBeenCalledTimes(1));
    const first = onSaveRef.current?.();
    fireEvent.click(await screen.findByRole("button", { name: "Cancel" }));
    expect(await first).toBe(false);
    expect(api.saveFileRaw).not.toHaveBeenCalled();
  });

  it("shares one dialog and one answer between requests made while it is open", async () => {
    vi.mocked(api.fetchFileRaw).mockResolvedValue(workbookBytes());
    const onSaveRef = { current: null as (() => Promise<boolean>) | null };
    render(<ExcelViewer path="shared-ask.xlsx" onSaveRef={onSaveRef} />);
    await waitFor(() => expect(mountUniverSheet).toHaveBeenCalledTimes(1));
    const first = onSaveRef.current?.();
    const second = onSaveRef.current?.();
    await waitFor(() =>
      expect(screen.getAllByText("Save spreadsheet?")).toHaveLength(1),
    );
    fireEvent.click(await screen.findByRole("button", { name: "Save" }));
    expect(await first).toBe(true);
    expect(await second).toBe(true);
    expect(api.saveFileRaw).toHaveBeenCalledTimes(1);
  });

  it("joins a save already in flight instead of sending a second PUT", async () => {
    vi.mocked(api.fetchFileRaw).mockResolvedValue(workbookBytes());
    const onSaveRef = { current: null as (() => Promise<boolean>) | null };
    render(<ExcelViewer path="in-flight.xlsx" onSaveRef={onSaveRef} />);
    await waitFor(() => expect(mountUniverSheet).toHaveBeenCalledTimes(1));
    const confirmed = onSaveRef.current?.();
    fireEvent.click(await screen.findByRole("button", { name: "Save" }));
    expect(await confirmed).toBe(true);

    let release: () => void = () => {};
    vi.mocked(api.saveFileRaw).mockImplementation(
      () =>
        new Promise((resolve) => {
          release = () => resolve({ path: "in-flight.xlsx", saved: true });
        }),
    );
    // Two requests in the same tick, before React re-renders: both see the same
    // closure, so only an in-flight check (not the `saving` state) can join them.
    const a = onSaveRef.current?.();
    const b = onSaveRef.current?.();
    await waitFor(() => expect(api.saveFileRaw).toHaveBeenCalledTimes(2));
    release();
    expect(await a).toBe(true);
    expect(await b).toBe(true);
    expect(api.saveFileRaw).toHaveBeenCalledTimes(2);
  });

  it("resolves a pending first-save request false when the viewer unmounts", async () => {
    vi.mocked(api.fetchFileRaw).mockResolvedValue(workbookBytes());
    const onSaveRef = { current: null as (() => Promise<boolean>) | null };
    const { unmount } = render(
      <ExcelViewer path="unmount-ask.xlsx" onSaveRef={onSaveRef} />,
    );
    await waitFor(() => expect(mountUniverSheet).toHaveBeenCalledTimes(1));
    const pending = onSaveRef.current?.();
    unmount();
    expect(await pending).toBe(false);
  });

  it("clears onSaveRef on unmount", async () => {
    vi.mocked(api.fetchFileRaw).mockResolvedValue(workbookBytes());
    const onSaveRef = { current: null as (() => Promise<boolean>) | null };
    const { unmount } = render(
      <ExcelViewer path="budget.xlsx" onSaveRef={onSaveRef} />,
    );
    await waitFor(() => expect(mountUniverSheet).toHaveBeenCalledTimes(1));
    expect(onSaveRef.current).not.toBeNull();
    unmount();
    expect(onSaveRef.current).toBeNull();
  });

  it("does not show Save in controlled (content) mode", async () => {
    render(<ExcelViewer path="cities.tsv" content={"a\tb\n"} />);
    await waitFor(() => expect(mountUniverSheet).toHaveBeenCalledTimes(1));
    expect(vi.mocked(mountUniverSheet).mock.calls[0][3]?.editable).toBe(false);
    expect(
      screen.queryByRole("button", { name: "Save spreadsheet" }),
    ).toBeNull();
  });
});

describe("ExcelViewer report to the chat session", () => {
  beforeEach(() => resetViewerStates());

  it("reports the selected cells, tab-separated, when the selection changes", async () => {
    vi.mocked(api.fetchFileRaw).mockResolvedValue(workbookBytes());
    setViewerDoc("s1", { path: "budget.xlsx", kind: "excel" });
    const listener = { cb: null as (() => void) | null };
    handle.onSelectionChange.mockImplementation((cb: () => void) => {
      listener.cb = cb;
      return () => {};
    });
    render(
      <ViewerReportContext.Provider value="s1">
        <ExcelViewer path="budget.xlsx" />
      </ViewerReportContext.Provider>,
    );
    await waitFor(() => expect(mountUniverSheet).toHaveBeenCalledTimes(1));
    await waitFor(() =>
      expect(readViewerState("s1")?.location.sheet).toBe("Stock"),
    );

    handle.selection.mockReturnValue({
      sheet: "Stock",
      range: "A1:B2",
      values: [
        ["name", "qty"],
        ["apples", "3"],
      ],
    });
    listener.cb?.();

    const state = readViewerState("s1");
    expect(state?.location).toEqual({ sheet: "Stock", range: "A1:B2" });
    // The store keeps tabs (column boundaries) and drops blank lines.
    expect(state?.selection).toBe("name\tqty\napples\t3");
  });

  it("reports the new sheet with no range when a sheet tab is clicked", async () => {
    vi.mocked(api.fetchFileRaw).mockResolvedValue(workbookBytes());
    setViewerDoc("s1", { path: "budget.xlsx", kind: "excel" });
    const listener = { cb: null as (() => void) | null };
    handle.onSelectionChange.mockImplementation((cb: () => void) => {
      listener.cb = cb;
      return () => {};
    });
    render(
      <ViewerReportContext.Provider value="s1">
        <ExcelViewer path="budget.xlsx" />
      </ViewerReportContext.Provider>,
    );
    await waitFor(() => expect(mountUniverSheet).toHaveBeenCalledTimes(1));
    await waitFor(() =>
      expect(readViewerState("s1")?.location.sheet).toBe("Stock"),
    );

    // After a switch, Univer activates the sheet, fires its change event and
    // reports the sheet's default selection: A1, no cell content.
    handle.activeSheetName.mockReturnValue("Cities");
    handle.selection.mockReturnValue({
      sheet: "Cities",
      range: "A1",
      values: [[""]],
    });
    fireEvent.click(await screen.findByRole("tab", { name: "Cities" }));
    listener.cb?.();

    const state = readViewerState("s1");
    expect(state?.location).toEqual({ sheet: "Cities", range: undefined });
    expect(state?.selection).toBeNull();
  });

  it("keeps the range of a single non-empty cell the user selected", async () => {
    vi.mocked(api.fetchFileRaw).mockResolvedValue(workbookBytes());
    setViewerDoc("s1", { path: "budget.xlsx", kind: "excel" });
    const listener = { cb: null as (() => void) | null };
    handle.onSelectionChange.mockImplementation((cb: () => void) => {
      listener.cb = cb;
      return () => {};
    });
    render(
      <ViewerReportContext.Provider value="s1">
        <ExcelViewer path="budget.xlsx" />
      </ViewerReportContext.Provider>,
    );
    await waitFor(() => expect(mountUniverSheet).toHaveBeenCalledTimes(1));
    await waitFor(() =>
      expect(readViewerState("s1")?.location.sheet).toBe("Stock"),
    );

    handle.selection.mockReturnValue({
      sheet: "Stock",
      range: "B2",
      values: [["3"]],
    });
    listener.cb?.();

    const state = readViewerState("s1");
    expect(state?.location).toEqual({ sheet: "Stock", range: "B2" });
    expect(state?.selection).toBe("3");
  });
});

describe("ExcelViewer lifecycle and appearance", () => {
  it("disposes the Univer grid on unmount", async () => {
    vi.mocked(api.fetchFileRaw).mockResolvedValue(workbookBytes());
    const { unmount } = render(<ExcelViewer path="budget.xlsx" />);
    await waitFor(() => expect(mountUniverSheet).toHaveBeenCalledTimes(1));

    unmount();
    expect(handle.dispose).toHaveBeenCalledTimes(1);
  });

  it("mounts the grid in dark mode when the editor appearance is dark", async () => {
    theme.appearance = "dark";
    vi.mocked(api.fetchFileRaw).mockResolvedValue(workbookBytes());
    render(<ExcelViewer path="budget.xlsx" />);

    await waitFor(() => expect(mountUniverSheet).toHaveBeenCalledTimes(1));
    expect(vi.mocked(mountUniverSheet).mock.calls[0][2]).toBe(true);
  });

  it("toggles the open grid's dark mode when the appearance changes", async () => {
    vi.mocked(api.fetchFileRaw).mockResolvedValue(workbookBytes());
    const { rerender } = render(<ExcelViewer path="budget.xlsx" />);
    await waitFor(() => expect(mountUniverSheet).toHaveBeenCalledTimes(1));

    theme.appearance = "dark";
    rerender(<ExcelViewer path="budget.xlsx" />);
    await waitFor(() =>
      expect(handle.setDarkMode).toHaveBeenLastCalledWith(true),
    );
    expect(mountUniverSheet).toHaveBeenCalledTimes(1);
  });
});

describe("ExcelViewer agent control", () => {
  beforeEach(() => resetViewerStates());

  /** Renders the viewer under session s1 and waits until the grid is mounted. */
  async function mountControlled() {
    vi.mocked(api.fetchFileRaw).mockResolvedValue(workbookBytes());
    setViewerDoc("s1", { path: "budget.xlsx", kind: "excel" });
    render(
      <ViewerReportContext.Provider value="s1">
        <ExcelViewer path="budget.xlsx" />
      </ViewerReportContext.Provider>,
    );
    await waitFor(() => expect(mountUniverSheet).toHaveBeenCalledTimes(1));
    await waitFor(() =>
      expect(readViewerState("s1")?.location.sheet).toBe("Stock"),
    );
    const controller = readViewerController("s1");
    if (controller === null) throw new Error("no controller registered");
    return controller;
  }

  it("activates a sheet-qualified range and moves the tab bar to that sheet", async () => {
    const controller = await mountControlled();
    expect(controller.select?.({ range: "Cities!A1:B2" })).toBe(true);
    expect(handle.activateRange).toHaveBeenCalledWith("Cities", "A1:B2");
    await waitFor(() =>
      expect(
        screen
          .getByRole("tab", { name: "Cities" })
          .getAttribute("aria-selected"),
      ).toBe("true"),
    );
  });

  it("activates a bare A1 range on the active sheet and keeps the tab", async () => {
    const controller = await mountControlled();
    expect(controller.select?.({ range: "B2" })).toBe(true);
    expect(handle.activateRange).toHaveBeenCalledWith(null, "B2");
    expect(
      screen.getByRole("tab", { name: "Stock" }).getAttribute("aria-selected"),
    ).toBe("true");
  });

  it("throws sheet not found for an unknown sheet and changes nothing", async () => {
    const controller = await mountControlled();
    expect(() => controller.select?.({ range: "Nope!A1" })).toThrow(
      "sheet not found",
    );
    expect(handle.activateRange).not.toHaveBeenCalled();
  });

  it("returns false for a target this viewer does not understand", async () => {
    const controller = await mountControlled();
    expect(controller.select?.({ lines: { start: 1, end: 2 } })).toBe(false);
    expect(controller.scroll?.({ line: 1 })).toBe(false);
    expect(handle.activateRange).not.toHaveBeenCalled();
  });
  it("shows an image thumbnail when the workbook has a drawing on the active sheet", async () => {
    const { Workbook } = await import("exceljs");
    const wb = new Workbook();
    const ws = wb.addWorksheet("Stock");
    const pngBase64 =
      "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg==";
    const buf = Buffer.from(pngBase64, "base64");
    const id = wb.addImage({ buffer: buf as any, extension: "png" });
    ws.addImage(id, { tl: { col: 0, row: 0 }, ext: { width: 10, height: 10 } });
    const bytes = await wb.xlsx.writeBuffer();
    vi.mocked(api.fetchFileRaw).mockResolvedValue(bytes as ArrayBuffer);
    render(
      <ViewerReportContext.Provider value="s1">
        <ExcelViewer path="img.xlsx" projectRoot="/tmp" />
      </ViewerReportContext.Provider>,
    );
    await waitFor(() => expect(screen.getByAltText("")).toBeDefined());
  });

  it("shows 'No images on this sheet' when drawings are on another sheet", async () => {
    const { Workbook } = await import("exceljs");
    const wb = new Workbook();
    wb.addWorksheet("Stock");
    const ws2 = wb.addWorksheet("Cities");
    const pngBase64 =
      "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg==";
    const buf = Buffer.from(pngBase64, "base64");
    const id = wb.addImage({ buffer: buf as any, extension: "png" });
    ws2.addImage(id, {
      tl: { col: 0, row: 0 },
      ext: { width: 10, height: 10 },
    });
    const bytes = await wb.xlsx.writeBuffer();
    vi.mocked(api.fetchFileRaw).mockResolvedValue(bytes as ArrayBuffer);
    render(
      <ViewerReportContext.Provider value="s1">
        <ExcelViewer path="img.xlsx" projectRoot="/tmp" />
      </ViewerReportContext.Provider>,
    );
    await waitFor(() =>
      expect(screen.getByText(/No images on this sheet/i)).toBeDefined(),
    );
  });

  it("shows an image thumbnail when the workbook has a drawing on the active sheet", async () => {
    const { Workbook } = await import("exceljs");
    const wb = new Workbook();
    const ws = wb.addWorksheet("Stock");
    const pngBase64 =
      "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg==";
    const buf = Buffer.from(pngBase64, "base64");
    const id = wb.addImage({ buffer: buf as any, extension: "png" });
    ws.addImage(id, { tl: { col: 0, row: 0 }, ext: { width: 10, height: 10 } });
    const bytes = await wb.xlsx.writeBuffer();
    vi.mocked(api.fetchFileRaw).mockResolvedValue(bytes as ArrayBuffer);
    render(
      <ViewerReportContext.Provider value="s1">
        <ExcelViewer path="img.xlsx" projectRoot="/tmp" />
      </ViewerReportContext.Provider>,
    );
    await waitFor(() => expect(screen.getByAltText("")).toBeDefined());
  });

  it("shows 'No images on this sheet' when drawings are on another sheet", async () => {
    const { Workbook } = await import("exceljs");
    const wb = new Workbook();
    wb.addWorksheet("Stock");
    const ws2 = wb.addWorksheet("Cities");
    const pngBase64 =
      "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg==";
    const buf = Buffer.from(pngBase64, "base64");
    const id = wb.addImage({ buffer: buf as any, extension: "png" });
    ws2.addImage(id, {
      tl: { col: 0, row: 0 },
      ext: { width: 10, height: 10 },
    });
    const bytes = await wb.xlsx.writeBuffer();
    vi.mocked(api.fetchFileRaw).mockResolvedValue(bytes as ArrayBuffer);
    render(
      <ViewerReportContext.Provider value="s1">
        <ExcelViewer path="img.xlsx" projectRoot="/tmp" />
      </ViewerReportContext.Provider>,
    );
    await waitFor(() =>
      expect(screen.getByText(/No images on this sheet/i)).toBeDefined(),
    );
  });

  it("offers an explicit values-only save when the patcher reports a structural change", async () => {
    vi.mocked(api.fetchFileRaw).mockResolvedValue(workbookBytes());
    render(<ExcelViewer path="struct.xlsx" />);
    await waitFor(() => expect(mountUniverSheet).toHaveBeenCalledTimes(1));
    const [, mountedData] = vi.mocked(mountUniverSheet).mock.calls[0];
    const structurallyChanged = JSON.parse(JSON.stringify(mountedData));
    structurallyChanged.sheets[structurallyChanged.sheetOrder[0]].rowCount =
      999;
    handle.snapshot.mockImplementation(() => structurallyChanged);
    dirtyCb?.();

    fireEvent.click(
      await screen.findByRole("button", { name: "Save spreadsheet" }),
    );
    fireEvent.click(await screen.findByRole("button", { name: "Save" }));
    const fallback = await screen.findByRole("button", {
      name: "Save without drawings",
    });
    expect(api.saveFileRaw).not.toHaveBeenCalled();

    fireEvent.click(fallback);
    await waitFor(() => expect(api.saveFileRaw).toHaveBeenCalledTimes(1));
  });

  it("Save button writes bytes that keep the workbook images", async () => {
    const { Workbook } = await import("exceljs");
    const wb = new Workbook();
    const ws = wb.addWorksheet("Stock");
    const pngBase64 =
      "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg==";
    const buf = Buffer.from(pngBase64, "base64");
    const id = wb.addImage({ buffer: buf as any, extension: "png" });
    ws.addImage(id, { tl: { col: 0, row: 0 }, ext: { width: 10, height: 10 } });
    const imageBytes = await wb.xlsx.writeBuffer();
    vi.mocked(api.fetchFileRaw).mockResolvedValue(imageBytes as ArrayBuffer);
    render(
      <ViewerReportContext.Provider value="s1">
        <ExcelViewer path="save-img.xlsx" projectRoot="/tmp" />
      </ViewerReportContext.Provider>,
    );
    await waitFor(() => expect(mountUniverSheet).toHaveBeenCalledTimes(1));
    dirtyCb?.();
    const tab = await screen.findByRole("button", { name: "Save spreadsheet" });
    fireEvent.click(tab);
    fireEvent.click(await screen.findByRole("button", { name: "Save" }));
    await waitFor(() => expect(api.saveFileRaw).toHaveBeenCalledTimes(1));
    const saved = vi.mocked(api.saveFileRaw).mock.calls[0][1] as ArrayBuffer;
    const JSZip = (await import("jszip")).default;
    const zip = await JSZip.loadAsync(saved);
    expect(zip.file("xl/media/image1.png")).not.toBeNull();
  });

  it("requires an explicit checkbox before saving a date-like edit", async () => {
    vi.mocked(api.fetchFileRaw).mockResolvedValue(workbookBytes());
    render(<ExcelViewer path="dates.xlsx" projectRoot="/tmp" />);
    await waitFor(() => expect(mountUniverSheet).toHaveBeenCalledTimes(1));
    const live = JSON.parse(JSON.stringify(mountedData()));
    live.sheets["sheet-1"].cellData[1][1] = { v: "3/15/23", t: 1 };
    handle.snapshot.mockImplementation(() => live);
    dirtyCb?.();
    fireEvent.click(
      await screen.findByRole("button", { name: "Save spreadsheet" }),
    );
    const save = await screen.findByRole("button", { name: "Save" });
    expect((save as HTMLButtonElement).disabled).toBe(true);
    fireEvent.click(
      screen.getByRole("checkbox", {
        name: /I understand some edited dates become text/i,
      }),
    );
    expect((save as HTMLButtonElement).disabled).toBe(false);
    fireEvent.click(save);
    await waitFor(() => expect(api.saveFileRaw).toHaveBeenCalledTimes(1));
  });

  it.each([
    ["1-2-3", "not flagged (mixed-separator, version-like)"],
    ["10/2-11/3", "not flagged (mixed separators, a range)"],
    ["3/15/23", "flagged (same separator, 2-digit year)"],
    ["2026-01-05", "flagged (same separator, 4-digit year)"],
    ["15 Mar 2026", "flagged (month name)"],
  ])("date gate: %s is %s", async (value, expected) => {
    vi.mocked(api.fetchFileRaw).mockResolvedValue(workbookBytes());
    // A distinct path per case: confirmedSaveKeys is module-level, so a shared
    // path would make later cases skip the dialog entirely.
    render(
      <ExcelViewer
        path={`dates-${expected.replace(/\W+/g, "-")}.xlsx`}
        projectRoot="/tmp"
      />,
    );
    await waitFor(() => expect(mountUniverSheet).toHaveBeenCalledTimes(1));
    const live = JSON.parse(JSON.stringify(mountedData()));
    live.sheets["sheet-1"].cellData[1][1] = { v: value, t: 1 };
    handle.snapshot.mockImplementation(() => live);
    dirtyCb?.();
    const wantGate = expected.startsWith("flagged");
    fireEvent.click(
      await screen.findByRole("button", { name: "Save spreadsheet" }),
    );
    if (wantGate) {
      // The gate holds: the dialog's Save is disabled until the checkbox.
      const save = await screen.findByRole("button", { name: "Save" });
      expect((save as HTMLButtonElement).disabled).toBe(true);
    } else {
      // A non-date edit saves straight through the confirm dialog.
      fireEvent.click(await screen.findByRole("button", { name: "Save" }));
      await waitFor(() => expect(api.saveFileRaw).toHaveBeenCalledTimes(1));
    }
  });

  it("re-gates a date-like edit typed while the save dialog is already open", async () => {
    vi.mocked(api.fetchFileRaw).mockResolvedValue(workbookBytes());
    render(<ExcelViewer path="dates-late.xlsx" projectRoot="/tmp" />);
    await waitFor(() => expect(mountUniverSheet).toHaveBeenCalledTimes(1));
    // First edit is date-free: the dialog opens with the checkbox hidden and
    // Save enabled.
    dirtyCb?.();
    fireEvent.click(
      await screen.findByRole("button", { name: "Save spreadsheet" }),
    );
    const save = await screen.findByRole("button", { name: "Save" });
    expect((save as HTMLButtonElement).disabled).toBe(false);
    // A date-like cell is edited WHILE the dialog is open (Univer keeps
    // running; the dialog is non-blocking).
    const live = JSON.parse(JSON.stringify(mountedData()));
    live.sheets["sheet-1"].cellData[1][1] = { v: "3/15/23", t: 1 };
    handle.snapshot.mockImplementation(() => live);
    // Save must refuse: no acknowledgement was recorded for this edit. The
    // dialog closes with the attempt; the re-gate appears on the next
    // Save click.
    fireEvent.click(save);
    await waitFor(() => expect(api.saveFileRaw).not.toHaveBeenCalled());
    fireEvent.click(
      await screen.findByRole("button", { name: "Save spreadsheet" }),
    );
    const save2 = await screen.findByRole("button", { name: "Save" });
    expect((save2 as HTMLButtonElement).disabled).toBe(true);
    expect(api.saveFileRaw).not.toHaveBeenCalled();
    // Ticking the acknowledgement now releases the save.
    fireEvent.click(
      screen.getByRole("checkbox", {
        name: /I understand some edited dates become text/i,
      }),
    );
    fireEvent.click(save2);
    await waitFor(() => expect(api.saveFileRaw).toHaveBeenCalledTimes(1));
  });

  it("saves an edited date-only cell as a serial without the checkbox", async () => {
    vi.mocked(api.fetchFileRaw).mockResolvedValue(await dateWorkbookBytes());
    render(
      <ExcelViewer path="date-serial-roundtrip.xlsx" projectRoot="/tmp" />,
    );
    await waitFor(() => expect(mountUniverSheet).toHaveBeenCalledTimes(1));
    // A1 is a tagged date-only cell; edit it to a parseable ISO date.
    const live = JSON.parse(JSON.stringify(mountedData()));
    live.sheets["sheet-1"].cellData[0][0] = { v: "2026-03-15", t: 1 };
    handle.snapshot.mockImplementation(() => live);
    dirtyCb?.();
    fireEvent.click(
      await screen.findByRole("button", { name: "Save spreadsheet" }),
    );
    const save = await screen.findByRole("button", { name: "Save" });
    // The edit parses back to a date, so there is no acknowledgement checkbox
    // and Save is enabled straight away.
    expect(
      screen.queryByRole("checkbox", {
        name: /I understand some edited dates become text/i,
      }),
    ).toBeNull();
    expect((save as HTMLButtonElement).disabled).toBe(false);
    fireEvent.click(save);
    await waitFor(() => expect(api.saveFileRaw).toHaveBeenCalledTimes(1));
    // The saved package holds the date serial (2026-03-15 = 46096), not text.
    const saved = vi.mocked(api.saveFileRaw).mock.calls[0][1] as ArrayBuffer;
    const JSZip = (await import("jszip")).default;
    const zip = await JSZip.loadAsync(saved);
    const sheetXml = await zip
      .file("xl/worksheets/sheet1.xml")!
      .async("string");
    expect(sheetXml).toContain("<v>46096</v>");
    expect(sheetXml).not.toContain("<is><t>2026-03-15</t></is>");
  });

  it("shows the checkbox for a date-like edit that cannot be parsed back", async () => {
    vi.mocked(api.fetchFileRaw).mockResolvedValue(await dateWorkbookBytes());
    render(<ExcelViewer path="date-serial-lossy.xlsx" projectRoot="/tmp" />);
    await waitFor(() => expect(mountUniverSheet).toHaveBeenCalledTimes(1));
    // Edit the tagged date cell to a date-shaped value that is not a real date
    // (30 Feb), so the writer cannot keep it a date and the warning appears.
    const live = JSON.parse(JSON.stringify(mountedData()));
    live.sheets["sheet-1"].cellData[0][0] = { v: "2/30/2026", t: 1 };
    handle.snapshot.mockImplementation(() => live);
    dirtyCb?.();
    fireEvent.click(
      await screen.findByRole("button", { name: "Save spreadsheet" }),
    );
    const save = await screen.findByRole("button", { name: "Save" });
    expect((save as HTMLButtonElement).disabled).toBe(true);
    fireEvent.click(
      screen.getByRole("checkbox", {
        name: /I understand some edited dates become text/i,
      }),
    );
    expect((save as HTMLButtonElement).disabled).toBe(false);
    fireEvent.click(save);
    await waitFor(() => expect(api.saveFileRaw).toHaveBeenCalledTimes(1));
    // The unparseable edit is written as text, not a serial.
    const saved = vi.mocked(api.saveFileRaw).mock.calls[0][1] as ArrayBuffer;
    const JSZip = (await import("jszip")).default;
    const zip = await JSZip.loadAsync(saved);
    const sheetXml = await zip
      .file("xl/worksheets/sheet1.xml")!
      .async("string");
    expect(sheetXml).toContain("<is><t>2/30/2026</t></is>");
  });
});
