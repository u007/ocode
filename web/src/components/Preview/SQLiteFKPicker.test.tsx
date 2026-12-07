import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { act, fireEvent, render, screen, within } from "@testing-library/react";
import { ResultGrid } from "./SQLiteResultGrid";
import { ForeignKeyPickerDialog } from "./SQLiteFKPicker";
import { RowEditorDialog, inputToCell } from "./SQLiteDialogs";
import type { DBFKOptions, DBResultSet, DBTableSchema } from "../../api/client";

const OWNERS: DBFKOptions = {
  key_column: "id",
  label_column: "name",
  rows: [
    { key: "9007199254740993", label: "Ann" },
    { key: "2", label: "Bob" },
  ],
  total: 2,
};

// The picker's search is debounced, so a test advances fake timers past it.
const DEBOUNCE_MS = 300;

beforeEach(() => {
  vi.useFakeTimers();
});

afterEach(() => {
  vi.useRealTimers();
});

describe("ResultGrid foreign-key labels", () => {
  const result: DBResultSet = {
    columns: [
      { name: "id", decl_type: "INTEGER" },
      { name: "owner_id", decl_type: "INTEGER" },
    ],
    rows: [
      [1, "9007199254740993"],
      [2, null],
      [3, 999],
    ],
    row_count: 3,
    truncated: false,
    elapsed_ms: 0,
  };

  it("shows the parent label with the raw key still visible", () => {
    const { getByTestId } = render(
      <ResultGrid
        result={result}
        testId="grid"
        fkLabels={{ owner_id: ["Ann", null, null] }}
      />,
    );
    const grid = getByTestId("grid");
    expect(grid.textContent).toContain("Ann");
    expect(within(grid).getByText("9007199254740993")).toBeTruthy();
  });

  it("shows the raw value when a row has no label", () => {
    render(<ResultGrid result={result} testId="grid" fkLabels={{ owner_id: ["Ann", null, null] }} />);
    expect(screen.getByText("999")).toBeTruthy();
    expect(screen.getByText("NULL")).toBeTruthy();
  });

  it("shows raw values when the server sends no labels (older host)", () => {
    render(<ResultGrid result={result} testId="grid" />);
    expect(screen.getByText("999")).toBeTruthy();
  });
});

describe("ForeignKeyPickerDialog", () => {
  it("searches on the server after a pause in typing and passes the trimmed query", () => {
    const load = vi.fn(() => Promise.resolve(OWNERS));
    render(
      <ForeignKeyPickerDialog column="owner_id" load={load} onCancel={() => {}} onPick={() => {}} />,
    );
    expect(load).toHaveBeenLastCalledWith("owner_id", "", 0, 50);

    fireEvent.change(screen.getByTestId("fk-picker-search"), { target: { value: "  ann " } });
    expect(load).toHaveBeenCalledTimes(1);
    act(() => {
      vi.advanceTimersByTime(DEBOUNCE_MS);
    });
    expect(load).toHaveBeenLastCalledWith("owner_id", "ann", 0, 50);
  });

  it("pages with Next and Previous and reports the range", async () => {
    const load = vi.fn((_c: string, _q: string, offset: number): Promise<DBFKOptions> =>
      Promise.resolve({ ...OWNERS, rows: [{ key: String(offset), label: null }], total: 120 }),
    );
    render(
      <ForeignKeyPickerDialog column="owner_id" load={load} onCancel={() => {}} onPick={() => {}} />,
    );
    await act(async () => {});
    expect(screen.getByTestId("fk-picker-range").textContent).toBe("1–1 of 120");
    expect((screen.getByRole("button", { name: "Previous" }) as HTMLButtonElement).disabled).toBe(true);

    fireEvent.click(screen.getByRole("button", { name: "Next" }));
    await act(async () => {});
    expect(load).toHaveBeenLastCalledWith("owner_id", "", 50, 50);
    expect(screen.getByTestId("fk-picker-range").textContent).toBe("51–51 of 120");

    fireEvent.click(screen.getByRole("button", { name: "Previous" }));
    await act(async () => {});
    expect(load).toHaveBeenLastCalledWith("owner_id", "", 0, 50);
  });

  it("does not reset the page when the debounce fires with the query already applied", async () => {
    const load = vi.fn((_c: string, _q: string, offset: number): Promise<DBFKOptions> =>
      Promise.resolve({ ...OWNERS, rows: [{ key: String(offset), label: null }], total: 120 }),
    );
    render(
      <ForeignKeyPickerDialog column="owner_id" load={load} onCancel={() => {}} onPick={() => {}} />,
    );
    await act(async () => {});
    // Next is clicked while the mount-time debounce is still pending.
    fireEvent.click(screen.getByRole("button", { name: "Next" }));
    await act(async () => {});
    expect(load).toHaveBeenLastCalledWith("owner_id", "", 50, 50);

    // The debounce fires with the empty query it already applied: no reset.
    act(() => {
      vi.advanceTimersByTime(DEBOUNCE_MS);
    });
    await act(async () => {});
    expect(load).toHaveBeenLastCalledWith("owner_id", "", 50, 50);
    expect(screen.getByTestId("fk-picker-range").textContent).toBe("51–51 of 120");

    // A genuinely new query still restarts at the first page.
    fireEvent.change(screen.getByTestId("fk-picker-search"), { target: { value: "ann" } });
    act(() => {
      vi.advanceTimersByTime(DEBOUNCE_MS);
    });
    await act(async () => {});
    expect(load).toHaveBeenLastCalledWith("owner_id", "ann", 0, 50);
  });

  it("returns the exact key string of the chosen row", async () => {
    const onPick = vi.fn();
    render(
      <ForeignKeyPickerDialog
        column="owner_id"
        load={() => Promise.resolve(OWNERS)}
        onCancel={() => {}}
        onPick={onPick}
      />,
    );
    await act(async () => {});
    fireEvent.click(screen.getAllByTestId("fk-picker-row")[0]);
    expect(onPick).toHaveBeenCalledWith("9007199254740993");
  });

  it("shows a load failure as an alert", async () => {
    render(
      <ForeignKeyPickerDialog
        column="owner_id"
        load={() => Promise.reject(new Error("boom"))}
        onCancel={() => {}}
        onPick={() => {}}
      />,
    );
    await act(async () => {});
    expect(screen.getByRole("alert").textContent).toBe("boom");
  });
});

const PETS: DBTableSchema = {
  name: "pets",
  type: "table",
  columns: [
    { name: "id", decl_type: "INTEGER", not_null: false, pk: 1, generated: false },
    { name: "owner_id", decl_type: "INTEGER", not_null: false, pk: 0, generated: false },
  ],
  indexes: [],
  foreign_keys: [{ from: "owner_id", table: "owners", to: "id" }],
  ddl: "",
  rowid: true,
};

describe("RowEditorDialog foreign-key picker", () => {
  it("fills the foreign-key field from the picked row and keeps the editor open", async () => {
    const load = vi.fn(() => Promise.resolve(OWNERS));
    render(
      <RowEditorDialog
        open
        schema={PETS}
        initial={null}
        busy={false}
        error={null}
        parseInput={inputToCell}
        loadForeignKeyOptions={load}
        onCancel={() => {}}
        onSubmit={() => {}}
      />,
    );
    fireEvent.click(screen.getByTestId("db-fk-choose-owner_id"));
    await act(async () => {});
    fireEvent.click(screen.getAllByTestId("fk-picker-row")[1]);

    expect(screen.queryByTestId("sqlite-fk-picker")).toBeNull();
    expect(screen.getByTestId("sqlite-row-dialog")).toBeTruthy();
    expect((screen.getByTestId("db-field-owner_id") as HTMLInputElement).value).toBe("2");
  });

  it("Escape closes only the picker, not the row editor", async () => {
    const onCancel = vi.fn();
    render(
      <RowEditorDialog
        open
        schema={PETS}
        initial={null}
        busy={false}
        error={null}
        parseInput={inputToCell}
        loadForeignKeyOptions={() => Promise.resolve(OWNERS)}
        onCancel={onCancel}
        onSubmit={() => {}}
      />,
    );
    fireEvent.click(screen.getByTestId("db-fk-choose-owner_id"));
    await act(async () => {});
    expect(screen.getByTestId("sqlite-fk-picker")).toBeTruthy();

    fireEvent.keyDown(screen.getByTestId("fk-picker-search"), { key: "Escape" });
    await act(async () => {});
    expect(screen.queryByTestId("sqlite-fk-picker")).toBeNull();
    expect(onCancel).not.toHaveBeenCalled();
    expect(screen.getByTestId("sqlite-row-dialog")).toBeTruthy();
  });

  it("offers no picker without a loader or for a composite key", () => {
    const composite: DBTableSchema = {
      ...PETS,
      foreign_keys: [{ from: "owner_id", table: "owners", to: "id", composite: true }],
    };
    const { unmount } = render(
      <RowEditorDialog
        open
        schema={PETS}
        initial={null}
        busy={false}
        error={null}
        parseInput={inputToCell}
        onCancel={() => {}}
        onSubmit={() => {}}
      />,
    );
    expect(screen.queryByTestId("db-fk-choose-owner_id")).toBeNull();
    unmount();
    render(
      <RowEditorDialog
        open
        schema={composite}
        initial={null}
        busy={false}
        error={null}
        parseInput={inputToCell}
        loadForeignKeyOptions={() => Promise.resolve(OWNERS)}
        onCancel={() => {}}
        onSubmit={() => {}}
      />,
    );
    expect(screen.queryByTestId("db-fk-choose-owner_id")).toBeNull();
  });

  it("offers no picker for a column with two foreign keys", () => {
    const twoParents: DBTableSchema = {
      ...PETS,
      foreign_keys: [
        { from: "owner_id", table: "owners", to: "id" },
        { from: "owner_id", table: "shelters", to: "id" },
      ],
    };
    render(
      <RowEditorDialog
        open
        schema={twoParents}
        initial={null}
        busy={false}
        error={null}
        parseInput={inputToCell}
        loadForeignKeyOptions={() => Promise.resolve(OWNERS)}
        onCancel={() => {}}
        onSubmit={() => {}}
      />,
    );
    expect(screen.queryByTestId("db-fk-choose-owner_id")).toBeNull();
    expect(screen.queryByText(/→ owners/)).toBeNull();
  });
});
