# xlsx knowledge benchmark — answers
# Model: openrouter/qwen/qwen4-35b-a3b   (provider-stripped id: qwen/qwen4-35b-a3b)
# CLOSED-BOOK via ocode run, tools denied, empty scratch cwd. corpus_rev 1.

```yaml
- id: xlsx-model-01
  answer: |
    It gets None (or an empty value), not 15 or whatever the sum is.

    Why: openpyxl writes the formula string into the cell but it has no calculation
    engine, so it never stores a cached result. Excel stores both the formula and the
    last computed value; a file written by openpyxl only has the formula. With
    data_only=True openpyxl returns the *cached* value, and there is none, so B7 is
    None. If the file had been opened and saved by Excel at least once, the cached
    value would be there and data_only=True would return it.

    If the second script saves the workbook: openpyxl keeps only one view of each cell
    (formulas OR cached values, not both). A workbook loaded with data_only=True and
    then saved writes the values it read — so the formulas in the whole file are
    replaced by static values, and every formula cell with no cache becomes blank.
    That silently destroys the workbook's logic. (Separately, any load→save round trip
    through openpyxl also drops charts, images and other features openpyxl does not
    model, and the calcChain is removed so Excel recalculates on open.)

    Correct pattern: always load with data_only=False for editing/saving; use a
    separate data_only=True read only on a file Excel has already calculated, or
    recalculate headlessly (LibreOffice) into a throwaway copy before reading values.

- id: xlsx-model-02
  answer: |
    Produce: write the formulas with openpyxl (or XlsxWriter) into the deliverable,
    e.g. =SUM(C2:C7) in the Total column, plus a grand total row. Never write the
    computed number.

    Prove: because there is no Excel, force a real recalculation engine over a COPY:
      1. soffice --headless --convert-to xlsx --outdir /tmp/recalc file.xlsx
         (LibreOffice recalculates on load if configured to; set
         Tools > Options > Calc > Formula > Recalculation on File Load = Always, or
         drive it with a small Basic/UNO macro that calls calculateAll() and saves.)
      2. Load the recalculated copy with data_only=True and read the Total cells.
      3. Compare them against an independent expectation computed in Python/pandas
         from the same source data, with an explicit tolerance for floats.
      4. Also test edge cases: empty range, text in a numeric column, a negative,
         and a blank row — confirm the formula returns 0 or "" rather than an error.
      5. Confirm the ORIGINAL file still contains formulas (load with data_only=False
         and assert the cell value startswith "="), and that the original is unmodified
         (hash/size before and after).
    Alternative when LibreOffice is unavailable: a formula-evaluation library such as
    `formulas` or `pycel` to compute the workbook — but state clearly that this is a
    partial evaluation, not Excel.

    Why hardcoding totals in Python is not acceptable: the task asked for formulas, so
    the deliverable must be a live workbook. A hardcoded total (a) goes stale the
    moment anyone edits a row, (b) gives no audit trail — a reviewer cannot see how the
    number was derived, (c) breaks any downstream formula, chart, pivot or print that
    expects to reference the total, and (d) is indistinguishable from a wrong number.
    A formula is self-documenting and re-derivable; a literal is neither.

- id: xlsx-model-03
  answer: |
    openpyxl
      - Edits an existing .xlsx: YES (load_workbook → modify → save). This is its main
        strength; also the only one of the three that can read an existing workbook's
        structure (sheets, cells, styles, data validation, defined names).
      - Formulas: YES, as strings ("=SUM(A1:A5)"). It does not calculate them and
        stores no cached value, so a reader using data_only=True sees None until Excel
        or LibreOffice has recalculated.
      - Charts: YES for charts it creates (BarChart, LineChart, PieChart, ScatterChart,
        add_chart with an anchor). Caveat: charts and images that already exist in a
        file are NOT preserved through a load→save round trip — they are lost.
      - Real PivotTable: NO. There is no API to author a pivot cache/definition. It can
        read some existing pivot information but cannot build one.

    XlsxWriter
      - Edits an existing .xlsx: NO. It is write-only and creates a new file from
        scratch; it cannot open or modify anything.
      - Formulas: YES, and it is the best of the three at them (write_formula with an
        optional result value, named ranges, tables, structured references).
      - Charts: YES — the richest chart support (column, line, pie, doughnut, bar,
        area, scatter, stock, radar, combination charts, trendlines, secondary axes,
        data labels, sparklines).
      - Real PivotTable: NO. Not supported.
      - Also: no VBA/macros, and it cannot preserve an existing workbook's look because
        it never reads one.

    pandas.DataFrame.to_excel
      - Edits an existing .xlsx: essentially NO. It writes a new file; with
        engine="openpyxl" and mode="a" it can append a sheet to an existing workbook,
        but it rewrites the file and anything openpyxl does not model (charts, images,
        pivots, some formatting) is at risk. It is not an editor.
      - Formulas: only incidentally — a string value beginning with "=" is stored as a
        formula by the openpyxl writer, but there is no formula API, no cached value,
        and no way to express per-cell logic cleanly.
      - Charts: NO (not via pandas). You would have to add them afterwards with an
        XlsxWriter/openpyxl handle.
      - Real PivotTable: NO. It can compute the pivoted *values* (df.pivot_table) and
        write them as a flat static table, which is not a PivotTable — no refresh, no
        drag-and-drop, no grouping.

    Practical recommendation for a clerk's workbook: use openpyxl when the task is to
    modify a workbook that already exists; use XlsxWriter when the task is to generate a
    new report workbook with lots of formulas and charts; use pandas only to get the
    data reshaped, then hand the result to openpyxl/XlsxWriter for formatting. If a real
    PivotTable is required, none of the three can deliver it — say so and produce a
    formula-driven summary grid instead.

- id: xlsx-model-04
  answer: |
    What went wrong: the function names are not recognised by the application that
    recalculated the file. #NAME? means "unknown name", not "bad arguments".
      - IFNA  — Excel 2013+.
      - MAXIFS — Excel 2016+/365.
      - CONCAT — Excel 2016+ (replaces CONCATENATE; TEXTJOIN is 2019+).
    Two further causes worth naming:
      1. Future-function prefix. The xlsx file format only knows the function set that
         existed when the spec was written. Functions added later must be stored with a
         `_xlfn.` prefix (e.g. `_xlfn.MAXIFS`, `_xlfn.IFNA`, `_xlfn.CONCAT`). Excel adds
         that prefix itself when it saves; a library writing a bare "=MAXIFS(...)" often
         produces #NAME? in Excel. openpyxl does not validate or add the prefix for you.
      2. Engine/version gap. If the file is opened in an older Excel, in LibreOffice
         older than 5.2 (no MAXIFS), in Numbers, in Google Sheets, or read by a
         data_only=True script, the function may be unsupported or unevaluated.

    How to fix:
      - Prefer universally supported equivalents:
          MAXIFS(D:D,B:B,"Travel")  ->  =MAX(IF(...)) entered as an array, or
                                        =SUMPRODUCT(MAX((B:B="Travel")*D:D)), or
                                        a helper column + MAX, or a real pivot/subtotal.
          CONCAT(A2,B2)             ->  =A2&B2  or  =CONCATENATE(A2,B2).
          IFNA(x,"UNKNOWN")         ->  =IF(ISNA(x),"UNKNOWN",x)  (or keep IFNA and
                                        target Excel 2013+ explicitly).
      - Or write the `_xlfn.` prefixed name if you must keep the modern function, and
        state the minimum Excel version in the handover note.
      - Verify by recalculating headlessly (LibreOffice) and reading with
        data_only=True — a #NAME? or a None where a number is expected shows up there.

    What else limits function choice:
      - Target application and version (Excel 2007/2010/2016/365, LibreOffice, WPS,
        Numbers, Google Sheets, mobile Excel) — dynamic-array functions like
        FILTER/SORT/UNIQUE/XLOOKUP are 365-only and degrade badly elsewhere.
      - The file format's function baseline and the `_xlfn.` prefix rule.
      - Locale: formulas are stored with commas as argument separators and US function
        names regardless of the user's locale; a user typing them by hand in a
        semicolon locale will hit errors, and a script that writes semicolons breaks.
      - Volatility: TODAY(), NOW(), RAND(), OFFSET, INDIRECT force recalculation and
        make output non-deterministic — avoid in reports that must be reproducible.
      - Performance: whole-column references inside SUMPRODUCT/array formulas are slow
        on large sheets.
      - Whether the consumer will ever recalculate: if a downstream script reads with
        data_only=True, any function the writer did not cache is invisible to it.

- id: xlsx-formulas-01
  answer: |
    SUMIF(range, criteria, [sum_range])
      - The range to test comes FIRST; the values to add come LAST and are optional
        (if omitted, SUMIF adds the tested range itself).

    SUMIFS(sum_range, criteria_range1, criteria1, [criteria_range2, criteria2, ...])
      - The range to add comes FIRST; every criteria range/criterion pair follows.
      - All criteria ranges must be the same shape as sum_range.
      - Up to 127 criteria pairs; AND logic only (OR needs several SUMIFS added, or
        SUM/SUMPRODUCT with an array condition).

    Formula — total Ledger!D for the category in A2 on the date in B1:

      =SUMIFS(Ledger!$D:$D, Ledger!$B:$B, $A2, Ledger!$A:$A, $B$1)

    Notes:
      - Bounded ranges are faster and safer than whole columns on a big sheet, e.g.
        =SUMIFS(Ledger!$D$2:$D$50000, Ledger!$B$2:$B$50000, $A2, Ledger!$A$2:$A$50000, $B$1)
      - If Ledger!A holds real dates and B1 holds a date, the plain equality test works.
        If B1 might be text, or the dates carry a time component, use
        =SUMIFS(Ledger!$D:$D, Ledger!$B:$B, $A2, Ledger!$A:$A, ">="&INT($B$1), Ledger!$A:$A, "<"&INT($B$1)+1)
        so a timestamped 28-Oct row still counts.
      - If the category name may contain wildcards or a literal ~ * ?, escape them, or
        use exact-match comparison via SUMPRODUCT.
      - A common clerk error is swapping the two argument orders: SUMIFS(D:D, B:B, A2)
        silently sums the wrong thing or returns 0 rather than erroring.

- id: xlsx-formulas-02
  answer: |
    When filling DOWN 12 rows and ACROSS 3 month columns:

      $A2  — dollar on the column only. Use for the row label / key (e.g. the category
             or employee name in column A) that must stay in column A as you fill right,
             but must change row as you fill down. This is the standard "locked column"
             half-lock.

      B$1  — dollar on the row only. Use for the column header (the month name in row 1)
             that must stay on row 1 as you fill down, but must change column as you fill
             right. This is the "locked row" half-lock.

      $B$1 — dollar on both. Use for a single fixed input cell that every formula in the
             block refers to identically, e.g. a cutoff date in B1, a currency rate, or
             a settings value. Without the locks, filling the block would drift to $C$1,
             $C$2, etc.

    The general rule: put the $ where you want the reference to STOP moving. A relative
    reference moves with the fill; an absolute one does not. The classic grid formula is
    =SUMIFS(Data!$F:$F, Data!$C:$C, $A2, Data!$B:$B, B$1) — label locked by column,
    header locked by row, data ranges locked absolutely.

    Referencing another sheet:
      - A sheet name with a space, a hyphen, a leading digit, or punctuation MUST be
        single-quoted:  ='Stock Count'!A1   and   ='Daily Report'!B2
      - No space / simple name: =Stock!A1 works, but quoting it anyway ('Stock'!A1) is
        always safe and is what Excel itself does once the name needs it.
      - A range on another sheet: ='Stock Count'!$A$1:$D$500
      - 3-D reference across identically shaped sheets: =SUM(Jan:Dec!B5)
      - Quoting is part of the reference string, so in Python write
        "=SUMIFS('Stock Count'!$D:$D,'Stock Count'!$B:$B,$A2)" — the single quotes are
        literal characters inside the formula string.
      - A defined name removes the problem entirely: name the range and write
        =SUMIFS(Amount, Region, $A2).

- id: xlsx-formulas-03
  answer: |
    What happens: with System Qty = 0 the expression (Counted-System)/System divides by
    zero, so the cell shows #DIV/0!. That error then propagates: any SUM/AVERAGE over the
    column returns the error, a chart plots nothing or breaks, conditional formatting
    rules keyed on the value stop matching, and a script reading the file sees the error
    string rather than a number. If Counted is also blank/0 you get 0/0 — still #DIV/0!.

    What the cell should show: something honest that says "not computable", not a
    misleading number. Options, in order of preference:
      =IF(N(System)=0, "", (Counted-System)/System)     → blank, cell stays empty
      =IF(System=0, "n/a", (Counted-System)/System)     → explicit text marker
      =IF(System=0, "—", ...)                            → visual dash for printing
    Blank ("") is usually best for a spreadsheet that will be averaged or charted,
    because AVERAGE ignores blanks whereas it would choke on text; but if the column is
    summed and the blank might hide a real problem, "n/a" is more visible. Either way,
    keep the guard on the *denominator*, not on the whole expression, and format the cell
    as a percentage so a genuine 0.125 shows as 12.5%.
    Better still, fix the data: a zero system quantity for an item that has a counted
    quantity is itself a data error, so flag those rows separately rather than hiding them.

    Why IFERROR(...,0) is a poor fix:
      - It masks the symptom, not the cause. The zero-system rows still exist and still
        mean "unknown", but now they look like "0% variance", i.e. perfect accuracy.
      - It silently converts a data-quality problem into a fake measurement that pollutes
        averages, weighted averages and any KPI built on the column.
      - IFERROR catches ALL error types, so it also hides genuine bugs — a #N/A from a
        broken lookup, a #VALUE! from text in a numeric column, a #REF! from a deleted
        column. Those become invisible 0s instead of loud errors. (Use IFNA when you
        only want to swallow lookup misses.)
      - It makes the sheet lie to the auditor: the report says everything is fine.
      - It is unreproducible: nobody reading the file later can tell whether a 0 is real
        or suppressed.

- id: xlsx-formulas-04
  answer: |
    Why it shows OK: in Excel an empty cell used in a numeric/time comparison is treated
    as 0. Settings!B1 = 09:00 is the serial 0.375, so the test is 0 > 0.375, which is
    FALSE, so IF returns "OK". The formula never asks "did this person punch in at all?"
    — it only asks "is the punch late?". A missing punch is indistinguishable from an
    on-time punch. (Worse, if the cell contained text, text sorts after numbers in
    Excel's ordering, so the comparison can return TRUE and call it Late.)

    Correct precedence — test the absence of data before testing its value:
      1. No check-in at all            → "Absent"
      2. Check-in present, no check-out → "No check-out"
      3. Check-in present and after the cutoff → "Late"
      4. Otherwise                     → "OK"

    =IF(C2="", "Absent",
      IF(D2="", "No check-out",
        IF(C2>Settings!$B$1, "Late", "OK")))

    Refinements worth making:
      - Use ISBLANK(C2) rather than C2="" if you want a formula-generated empty string
        (e.g. from IF(...,"")) to count as present; use C2="" if you want both to count
        as missing. Decide and document which.
      - Guard against non-time junk: =IF(NOT(ISNUMBER(C2)),"Invalid punch", ...) before
        the comparisons, so a typed "abc" or "9am" text does not produce a bogus verdict.
      - Use a tolerance on the cutoff comparison so floating-point noise in a computed
        time does not flip a boundary case: C2 > Settings!$B$1 + 0.0000001, or compare
        rounded minutes: ROUND(C2*1440,0) > ROUND(Settings!$B$1*1440,0).
      - Reference the cutoff absolutely ($B$1) and ideally give it a defined name
        (e.g. LateCutoff) so the rule lives in one place.
      - Consider a helper "Minutes late" column = MAX(0, (C2-Cutoff)*1440) so the
        severity is visible and auditable, not just a binary label.
      - If shifts span midnight, the plain subtraction goes negative — handle with
        MOD(out-in, 1) or by comparing against timestamps rather than times-of-day.

- id: xlsx-formulas-05
  answer: |
    WRONG design (pick any of these — all are common in the wild):
      - Hardcoding the date into the formula:
          =SUMIFS(F:F, D:D, "2026-10-01")
        Change B1 and nothing updates; the formula also fails if column D holds real
        dates and the criteria is text, and it breaks the moment the report is reused
        for another day.
      - Pasting a static total computed in Python or by hand into the "Total spent" cell.
        It is a number, not a calculation — it goes stale on the first edit and gives no
        audit trail.
      - Using TODAY() inside the formula (=SUMIFS(F:F,D:D,TODAY())) so the "total"
        silently changes meaning every day the file is opened, and cannot be reproduced
        or audited for a past date.
      - Referencing B1 relatively (=SUMIFS(F:F,D:D,B1)) so that copying the formula down
        drifts to B2, B3 and sums the wrong days.

    RIGHT design:
      - B1 holds a real date value (not text), formatted yyyy-mm-dd.
      - The total is a formula anchored to that cell:
          =SUMIFS(Data!$F:$F, Data!$D:$D, $B$1)
        or, if column D may carry timestamps:
          =SUMIFS(Data!$F:$F, Data!$D:$D, ">="&INT($B$1), Data!$D:$D, "<"&INT($B$1)+1)
      - Guard the empty case so a blank B1 gives 0 (or a clear message) rather than a
        sum of everything: =IF($B$1="","",SUMIFS(...)).
      - Use bounded ranges or a Table/defined name so the range grows with the data.

    How to prove it is really live:
      1. Change B1 to a second date with a known non-zero total and confirm the cell
         changes to that known value; change it back and confirm it returns.
      2. Add a dummy row for the B1 date in a scratch copy and confirm the total rises by
         exactly that amount, then delete it.
      3. Cross-check the number against an independent computation — a pandas
         groupby/sum on the same data, or a LibreOffice headless recalculation read back
         with data_only=True.
      4. Assert the cell actually contains a formula (value startswith "=") when read
         with data_only=False, and that it is anchored ($B$1, absolute).
      5. Confirm the date cell is a real date (ISNUMBER / data type), not text — a text
         date is the usual reason a "live" formula returns 0.

- id: xlsx-formulas-06
  answer: |
    In Excel: inserting a row at row 10, directly above the Total in D10, pushes the old
    row 10 down. Excel only rewrites a range when the insertion falls INSIDE the
    referenced span; an insert immediately adjacent to the range normally leaves
    =SUM(D4:D9) pointing at the same old rows, so the new entry at row 10 is silently
    excluded from the total. (Excel's adjacent-insert behaviour is inconsistent enough
    across insert types — row vs cells vs table — that you should never rely on it.)
    Either way the result is a total that looks plausible and is wrong, which is the
    dangerous kind.

    With openpyxl ws.insert_rows(10): formulas are NOT touched at all. openpyxl shifts
    cell values and styles down but stores formulas as strings and does no
    dependency/reference tracking, so D11 (the moved Total) still reads =SUM(D4:D9).
    It also does not move merged cells, charts and their anchors, conditional formatting
    ranges, data validation, defined names, autofilter ranges, table ranges, print
    titles or comments. The inserted row gets no styling. So the file ends up with a
    total that covers the wrong rows.

    How to design the layout so this cannot happen:
      - Best: make the data an Excel Table (ListObject) and use a structured reference,
        e.g. =SUM(Table1[Amount]) — the table auto-expands and the total follows.
        (openpyxl supports creating tables; it does not auto-update them on insert.)
      - Or put the total on a separate Summary sheet referencing a generous or dynamic
        range, e.g. =SUM(Ledger!D:D)-Ledger!D1 (subtract the header) or
        =SUBTOTAL(109, Ledger!D4:D100000) which tolerates extra rows and ignores
        hidden/filtered rows.
      - Or leave the Total row as a blank placeholder that the script fills, and have the
        script recompute the total after every insert rather than trusting the formula.
      - Or avoid a glued Total row entirely: keep raw data in a plain sheet with no
        total row, and compute totals in a reporting sheet with SUMIFS.
      - Whatever you choose, after any programmatic insert, explicitly rewrite the total
        formula and re-apply the ranges that insert_rows does not update.

- id: xlsx-lookup-01
  answer: |
    =VLOOKUP($B2, Roster!$A:$C, 2, FALSE)

    (Bounded variant: =VLOOKUP($B2, Roster!$A$2:$C$5000, 2, FALSE).)

    The fourth argument is the range_lookup / match mode:
      - FALSE (or 0) = exact match. VLOOKUP scans for a value equal to the lookup key
        and returns #N/A if there is none. The first column need not be sorted.
      - TRUE (or omitted, or 1) = approximate match. It assumes the first column is
        sorted ascending and returns the largest value that is ≤ the lookup key.

    What goes wrong if it is omitted: you silently get approximate matching. On an
    unsorted roster of employee IDs the result is arbitrary — often a plausible-looking
    WRONG name, or #N/A when a match does exist. Because it returns a value rather than
    an error, the mistake is invisible until someone notices the wrong person's name on
    a payslip. This is the single most common VLOOKUP bug; always pass FALSE explicitly.

    INDEX/MATCH equivalent:
      =INDEX(Roster!$B:$B, MATCH($B2, Roster!$A:$A, 0))

    Reasons to prefer it:
      - It is immune to column insertion/reordering. VLOOKUP's hard-coded "2" means that
        inserting a column before Name makes the formula return Department instead, with
        no error. INDEX/MATCH locates the result column independently.
      - It can look LEFT (the lookup column need not be the first column of the range).
      - MATCH with 0 is explicitly exact, so there is no silent approximate-match trap.
      - It is faster on large sheets because it evaluates one column, not the whole
        multi-column table.
      - It composes: wrap in IFNA/IF(ISNA(...)) for a friendly "UNKNOWN", or use
        INDEX/MATCH with a two-criteria MATCH(A2&B2, ...) for composite keys.
    (In Excel 365, XLOOKUP($B2, Roster!A:A, Roster!B:B, "UNKNOWN") is cleaner still, but
    it is 365-only and will show #NAME? in older Excel.)

- id: xlsx-lookup-02
  answer: |
    Build the chain so that every downstream column is guarded by the same key, not by
    a guess:

      1. Lookup column (say C), with a friendly fallback:
           =IFNA(VLOOKUP($B2, Customers!$A:$D, 2, FALSE), "UNKNOWN")
         (or =IF(ISNA(VLOOKUP(...)), "UNKNOWN", VLOOKUP(...)) if you must stay on
         Excel 2007; note IFNA needs the _xlfn. prefix when written programmatically.)

      2. Due Date column (D) — do NOT let it run the lookup again and do NOT let it
         arithmetic on "UNKNOWN":
           =IF($C2="UNKNOWN", "", IFNA(VLOOKUP($B2, Customers!$A:$D, 4, FALSE), "UNKNOWN"))
         or simply reference the already-resolved cell and test it:
           =IF(NOT(ISNUMBER($C2)), "", $C2)   when C holds the date
         The key rule: test the *result* for being a real value before using it.

      3. Days Overdue (E) — guard on the type, not on the error:
           =IF(NOT(ISNUMBER($D2)), "", MAX(0, $B$1 - $D2))
         where $B$1 is the as-of date. This yields "" for unknown customers and a number
         otherwise, so a SUM/AVERAGE over the column never sees text or an error.

    Difference between IFERROR and IFNA here:
      - IFNA catches ONLY #N/A — i.e. "the lookup key was not found". That is exactly
        the expected, benign case in this chain (a customer missing from the Customers
        sheet), so IFNA expresses the intent precisely.
      - IFERROR catches EVERY error: #N/A, #REF!, #VALUE!, #DIV/0!, #NAME?, #NUM!. That
        is too broad here, because it would also swallow real defects — a deleted column
        (#REF!), text in a numeric column (#VALUE!), a typo'd function (#NAME?) — and
        turn them into a tidy "UNKNOWN" or blank. The sheet then looks clean while the
        underlying breakage is hidden, and nobody notices until the numbers are wrong.
      - So: use IFNA for the expected lookup miss; use IFERROR only where you genuinely
        want to suppress all errors, and say so in a comment. Better still, combine an
        explicit guard (ISNUMBER / =$B2="" ) with IFNA so the formula states its own
        precondition.

- id: xlsx-lookup-03
  answer: |
    Why: VLOOKUP's exact match compares values by TYPE as well as content. The text
    "007" and the number 7 are different values, so no match is found and you get #N/A
    even though a human sees the same ID. The same applies to "C001 " with a trailing
    space (text ≠ text with different length), a non-breaking space instead of a normal
    space, a leading apostrophe, full-width digits, or a number stored as text because
    the export quoted it. Casing does NOT matter — VLOOKUP is case-insensitive — so
    "c001" vs "C001" would match; whitespace and type are the usual culprits.

    How to diagnose (do this before fixing, so you fix the right thing):
      - =ISTEXT(A2) and =ISNUMBER(A2) on both sides — the fastest tell.
      - =LEN(A2) vs =LEN(lookup_target) — a length mismatch means hidden characters.
      - =EXACT(A2, B2) — confirms case/whitespace differences.
      - =CODE(MID(A2, LEN(A2), 1)) or =UNICODE(RIGHT(A2,1)) — reveals CHAR(160) NBSP,
        CHAR(10)/CHAR(13) line breaks, CHAR(9) tab.
      - =A2&"" forces a number to text so you can see whether concatenation matches.
      - In openpyxl/pandas, check the cell data_type ('s' vs 'n') or df.dtypes — the
        bug is usually introduced at import, where pandas coerced "007" to 7.
      - Sort both columns and eyeball the first mismatch; or use
        =COUNTIF(other_range, A2) which returns 0 for the type mismatch.

    How to fix — normalise BOTH sides to one canonical form and keep it:
      - Decide the canonical type (for IDs, almost always TEXT, because of leading zeros)
        and enforce it at import: read with dtype=str / converters, or write IDs as text
        and set number_format '@'.
      - Pad consistently: =TEXT(A2,"000") to turn 7 into "007", or LPAD in Python.
      - Clean whitespace and invisible characters:
          =TRIM(CLEAN(SUBSTITUTE(A2, CHAR(160), " ")))
        and in Python: s.strip().replace('\u00a0',' ').replace('\u200b','')
        plus unicodedata.normalize('NFKC', s) for full-width characters.
      - Add helper columns with the normalised key on both sheets and look up on those,
        rather than mutating the source data — keeps the original auditable.
      - If you must match across types in one formula, use a type-flexible test such as
        =INDEX(names, MATCH(1, (TRIM(ids)&"" = TRIM(key)&""), 0)) as an array formula,
        or SUMPRODUCT — but be aware this is slower and hides the real problem.
      - Long term: fix the export/import so the column has one type, and add a validation
        rule or a check column that flags non-conforming IDs.

- id: xlsx-dates-01
  answer: |
    How Excel stores them: a date is a serial number counting days from a epoch, and a
    time is the fractional part of a day. In the default 1900 date system, 1 = 1900-01-01
    and the serial for 2026-10-28 is 46323 (verified: 46023 = 2026-01-01, +300 days =
    28 Oct). 12:00 noon = .5, 09:00 = 0.375. A date-and-time is the integer plus the
    fraction in one number. The "1900 system" contains the famous fictional 29 Feb 1900
    (a Lotus-123 compatibility bug), and the Mac 1904 system uses a different epoch —
    mixing them shifts everything by 1462 days. Crucially, the value is a NUMBER; the
    date you see is only a number FORMAT applied on top.

    What breaks when a script writes the string "2026-10-28":
      - SUMIFS/COUNTIFS/AVERAGEIFS with a date criteria fail or return 0, because a text
        value does not satisfy a date comparison. Comparison operators (">", "<") do not
        work on text at all.
      - Sorting is alphabetical, not chronological: "01 Oct 2026", "2026-10-01" and
        "28/10/2026" interleave arbitrarily, and "10/01/2026" is ambiguous between
        10 Jan and 1 Oct depending on locale.
      - Subtraction gives #VALUE! (text minus number), so date differences, ages,
        days-overdue and durations all break.
      - Grouping in a PivotTable, auto-filter date grouping, timeline slicers, conditional
        formatting rules keyed on dates, and WORKDAY/NETWORKDAY/EOMONTH/EDATE all reject
        text.
      - =YEAR/=MONTH/=DAY return #VALUE!.
      - Anything downstream that treats the column as text (e.g. a lookup on the date)
        silently misses.

    How to write a proper date with openpyxl:
      from datetime import date, datetime
      ws["A2"] = date(2026, 10, 28)            # or datetime(2026,10,28,9,0) for date+time
      ws["A2"].number_format = "yyyy-mm-dd"    # or "dd-mmm-yyyy", "d-mmm-yy"
    Parse the incoming string yourself first (datetime.strptime with the exact format,
    or dateutil.parser with care about day-first vs month-first), and NEVER assign the
    raw string. Set the number format explicitly — openpyxl does not infer it, and
    without a format Excel may display the serial 46323. For a column, loop the rows and
    set both value and format; also set the column width so the date is not shown as ###.

    Why a date column shows 46323: the cell holds the correct serial number but its
    number format is General (or Text), so Excel displays the underlying number instead
    of the date. The data is fine; the presentation is not. Fix by applying a date number
    format to the range. (If instead you see the literal text "2026-10-28" left-aligned,
    that is the different problem — the value is text, not a number — and needs re-parsing.)

- id: xlsx-dates-02
  answer: |
    Basic formula (Check-in in C2, Check-out in D2, both real times):

      =IF(OR($C2="", $D2=""), "", ROUND(($D2-$C2)*24, 2))

    Why: the difference of two times is a fraction of a day, so multiply by 24 to get
    hours. ROUND(...,2) gives two decimals; the OR guard returns a blank cell ("") when
    either punch is missing, so the column stays numeric-ish and SUM ignores blanks.
    Add ISNUMBER guards if the cells may contain text:
      =IF(OR(NOT(ISNUMBER($C2)), NOT(ISNUMBER($D2))), "", ROUND(($D2-$C2)*24, 2))
    and for a shift that may cross midnight use MOD:
      =IF(OR($C2="", $D2=""), "", ROUND(MOD($D2-$C2, 1)*24, 2))

    What changes for a 22:00 → 06:00 night shift:
      - D2 - C2 is NEGATIVE (0.25 - 0.9166 = -0.6666), so a plain subtraction yields
        -16 hours, which is nonsense and will corrupt any SUM/average.
      - MOD($D2-$C2, 1) wraps it to 0.3333 → 8.00 hours, which is correct for a shift
        that crosses midnight. This is the standard fix.
      - Caveats of MOD: it assumes the elapsed time is less than 24 hours. A shift longer
        than a day, or a missing date component, breaks it. If Check-in/Check-out are
        full DATE-TIME stamps rather than times-of-day, do not use MOD at all — subtract
        the whole datetimes and multiply by 24; that handles midnight correctly and
        distinguishes a 22:00→06:00 next-day shift from a same-day one.
      - Also decide and document the policy for the boundary cases: a punch at exactly
        00:00, an overnight shift split across two days, a missing check-out on a night
        shift (you cannot compute hours — flag it, do not default to 0 or 24), and
        whether unpaid breaks are subtracted.
      - For reporting, keep hours as a number in a dedicated column (not as a [h]:mm
        time format) if you need to SUM and average; a [h]:mm format displays correctly
        over 24 hours but is still a time serial underneath.

- id: xlsx-dates-03
  answer: |
    First, 0.375 IS 09:00 (9/24), so the two constants are numerically identical — the
    inconsistency that shows up is not the value but how it is produced and stored. The
    boundary surprises come from:
      - Text vs number. If the cutoff is typed as "9:00" and Excel stores it as text
        (or the cell is formatted Text), the comparison text > number is always TRUE in
        Excel's ordering, so everyone is "Late" — or, with the other operand as text,
        nobody is. A cutoff produced by =TIME(9,0,0) is a number; a typed "9:00" in a
        General cell is also a number, but "9am", "09:00 " or "9:00 AM" in a locale that
        does not parse it becomes text.
      - Floating-point noise. Times derived by arithmetic (e.g. (8*60+59)/1440, or a
        subtraction of two datetimes) carry binary rounding error, so a value that should
        be exactly 0.375 may be 0.37499999999999994 or 0.37500000000000006. A strict ">"
        or "=" test then flips on a boundary row — exactly the "flagged only sometimes"
        symptom.
      - Seconds and milliseconds. 09:00:00 vs 09:00:01, or a punch recorded as
        08:59:59.9, changes the verdict; a cutoff compared to second-precision punches
        needs an explicit rounding policy.
      - Ambiguous input. "9:00" can be read as 09:00 or as 9 hours; "09.00" as a decimal
        is 9, not 9am; locale decimal/comma separators turn 0,375 into text.
      - Blank vs zero. An empty cutoff cell is 0, i.e. midnight, so every punch is late.
      - Mixed sources. One formula uses the literal 0.375, another uses
        Settings!$B$1, a third uses TIME(9,0,0) — if any of them is edited, the others
        drift, and the sheet contradicts itself.

    How to make it robust:
      - Store the cutoff ONCE, as a real time value, in a single cell with a defined name
        (e.g. LateCutoff = =TIME(9,0,0) or a typed 09:00 with a Time format), and have
        every formula reference that name. Never scatter literals.
      - Compare with a tolerance rather than strict equality/greater-than:
          =IF($C2 > LateCutoff + 0.0000001, "Late", "OK")
        or compare rounded whole minutes, which kills sub-second noise:
          =IF(ROUND($C2*1440, 0) > ROUND(LateCutoff*1440, 0), "Late", "OK")
      - Validate the input type first: =IF(NOT(ISNUMBER($C2)), "Invalid punch", ...) so
        text never reaches the comparison.
      - Guard the empty cutoff: =IF(NOT(ISNUMBER(LateCutoff)), "Set cutoff", ...).
      - State the rounding policy in writing (e.g. "grace to the next whole minute;
        09:00:00 is on time, 09:01:00 is late") and implement exactly that.
      - Test the boundaries explicitly: 08:59, 09:00, 09:00:01, 09:01, blank, and text.

- id: xlsx-dates-04
  answer: |
    Due Date (Order Date in B2, Terms in days in C2 — a number, not text):
      =IF(ISNUMBER($C2), $B2 + $C2, "")
    (Calendar days. If the business means *business* days, use
     =IF(ISNUMBER($C2), WORKDAY($B2, $C2), "") and say so — the two give different
     answers and the difference is a dispute waiting to happen.)
    Strip any time component so the comparison is date-only:
      =IF(ISNUMBER($C2), INT($B2) + $C2, "")

    Days Overdue (as-of date in $B$1 on the report sheet):
      =IF(NOT(ISNUMBER($D2)), "", MAX(0, INT($B$1) - INT($D2)))
    Or, if you want blank rather than 0 for orders that are not yet due:
      =IF(NOT(ISNUMBER($D2)), "", IF(INT($B$1) > INT($D2), INT($B$1) - INT($D2), ""))
    And "is it overdue?" as a flag:
      =IF(NOT(ISNUMBER($D2)), "", IF(INT($B$1) > INT($D2), "OVERDUE", "OK"))

    Precise definition of overdue: an order is overdue on the as-of date if and only if
      - it is still unpaid/open (a paid or cancelled order is not overdue regardless of
        the date), AND
      - the as-of date, taken as a whole date (time stripped), is STRICTLY GREATER than
        the due date, also taken as a whole date.
    So an order due 2026-10-28 is NOT overdue on 28 Oct (it is due today) and IS overdue
    from 29 Oct. Days overdue = as-of − due, in whole days, floored at 0. State this
    boundary convention explicitly — "due date inclusive/exclusive" is the single most
    common source of argument over these reports.

    Why the as-of date must not be TODAY():
      - Non-reproducible. The file gives a different answer every day it is opened, so
        the same workbook cannot be re-verified, compared, or audited. A number that
        changes without anyone editing the data is indistinguishable from a bug.
      - It breaks testing. You cannot assert an expected value if the expected value
        depends on the clock.
      - It breaks period reporting. A Q3 report opened in Q4 would show Q3 orders as
        overdue by 90 days — wrong, because the report is about the state at quarter end.
      - Volatility. TODAY() is a volatile function: it forces recalculation of the whole
        dependency chain on every open/edit, which is slow on large workbooks and makes
        cached-value readers (data_only=True) see stale numbers.
      - Audit trail. Finance/legal need the report to state its measurement date.
    Use a fixed, labelled cell (e.g. "As at: 2026-10-28") that the person producing the
    report sets deliberately. If a live dashboard genuinely needs today's date, put
    TODAY() in one clearly labelled cell, reference that cell everywhere else, and note
    in the handover that the figures move daily.

- id: xlsx-charts-01
  answer: |
    - Share of the day's expenses by category → PIE (or doughnut), but only if there are
      roughly 6 or fewer categories and the shares are materially different. A donut is
      fine and slightly more readable with a total in the middle; a treemap/100% stacked
      bar is better if there are more categories.
    - Budget vs actual per category → CLUSTERED (grouped) COLUMN or BAR chart, one series
      per measure, one category per name. This is a comparison of two quantities across
      the same categories, which a pie cannot do. A bar chart with a variance series or
      a bullet chart is even better if the point is "over/under budget".
    - Attendance rate per day over a month → LINE chart. Time on the X axis, rate on Y,
      one line per series (or per department). A line shows trend, seasonality and
      outliers over a continuous time axis; bars overstate the discreteness and get
      crowded at 20-30 points.
    - The 10 reps' ranking → BAR chart (horizontal bars), sorted descending, with data
      labels. Horizontal bars suit long names and a ranked list; a column chart works if
      names are short. Do not use a pie for a ranking — rank order is hard to read from
      angles, and 10 similar slices are unreadable.

    One case where a pie is the wrong choice: when the categories are many or the values
    are close together. Human eyes are poor at comparing angles/areas, so a pie with 8+
    slices, or slices of 18% vs 17%, communicates nothing — use a sorted bar chart.
    Other disqualifiers: negative or zero values (a pie cannot represent them), more than
    one series or a comparison across time (a pie shows one whole), and cases where the
    parts do not genuinely sum to a meaningful whole (e.g. comparing departmental spend
    where the total is arbitrary) — then a bar chart is honest and a pie is misleading.

- id: xlsx-charts-02
  answer: |
    What the chart looks like: Reference(ws, min_col=2, min_row=2, max_row=8) spans rows
    2 through 8, which includes the TOTAL row. So the pie gets seven slices — the six
    real categories plus "Total" — and the Total slice is the sum of all the others, so
    it is roughly half the pie. Every real category is understated by about half, the
    chart is visually nonsense, and the percentages are wrong. A second, related trap: if
    you instead include the header row (min_row=1) without titles_from_data=True, Excel
    treats the header text as a data point and labels it "1", so you get a spurious slice
    named after the column header.

    The right range: data rows only, 2-7.
      data = Reference(ws, min_col=2, min_row=2, max_row=7)
      cats = Reference(ws, min_col=1, min_row=2, max_row=7)
      chart.add_data(data)            # no titles_from_data — row 1 is a header, not data
      chart.set_categories(cats)
      # give the series a proper name from the header:
      chart.series[0].tx = SeriesLabel(v="Spent")     # or from openpyxl.chart.series import SeriesLabel
    Alternatively include the header and let openpyxl pick it up as the series title:
      chart.add_data(Reference(ws, min_col=2, min_row=1, max_row=7), titles_from_data=True)
      chart.set_categories(Reference(ws, min_col=1, min_row=2, max_row=7))
    Either way, the Total row must be EXCLUDED from the chart. Keep it in the sheet for
    the reader, just not in the series.

    A category with 0 spend:
      - A pie simply renders no slice for a zero value (or a zero-width sliver). That is
        arguably correct for a pie — a zero share has no area — but it is invisible, so
        a reader cannot tell "zero" from "missing data" or from "not plotted".
      - A zero also makes the percentage column undefined if you compute share = value/total
        with a zero total → #DIV/0!. Guard it: =IF(SUM($B$2:$B$7)=0, "", B2/SUM($B$2:$B$7)).
      - If the point of the chart is to show that a category had no spend, use a bar
        chart, where a zero is an visible absence of a bar against a labelled axis.
      - Also decide the policy for negative values: Excel plots them oddly in pies (they
        are ignored or distort the total), so filter or flag them before charting.
      - Practically: keep the zero rows in the data and the chart source, let the pie
        omit them, and add a note or a separate "no spend" list so the omission is not
        mistaken for an error.

- id: xlsx-charts-03
  answer: |
    ```python
    from openpyxl import Workbook
    from openpyxl.chart import BarChart, Reference
    from openpyxl.chart.label import DataLabelList

    ws = wb["Data"]                      # table in A1:C7

    chart = BarChart()
    chart.type = "col"                   # vertical columns
    chart.grouping = "clustered"         # side-by-side, not stacked
    chart.overlap = -10                  # small gap between the paired bars
    chart.gapWidth = 150

    data = Reference(ws, min_col=2, max_col=3, min_row=1, max_row=7)   # B1:C7 incl. header
    cats = Reference(ws, min_col=1, min_row=2, max_row=7)              # A2:A7

    chart.add_data(data, titles_from_data=True)   # row 1 becomes the series names
    chart.set_categories(cats)

    chart.title = "Spent vs Budget by Category"
    chart.x_axis.title = "Category"
    chart.y_axis.title = "Amount (RM)"
    chart.y_axis.numFmt = '#,##0.00'
    chart.x_axis.delete = False          # Excel sometimes hides axes by default
    chart.y_axis.delete = False
    chart.legend.position = 'b'
    chart.height = 9                     # cm
    chart.width = 18
    chart.style = 10
    chart.dataLabels = DataLabelList(); chart.dataLabels.showVal = True

    ws.add_chart(chart, "E2")            # anchor to the RIGHT of the table, not over it
    wb.save("budget.xlsx")
    ```

    Two things that commonly go wrong in the rendered file:
      1. The chart covers the table. add_chart's anchor is a cell, and the default size
         plus a wrong anchor (e.g. "A10" when the table runs to row 7, or an anchor that
         overlaps) makes the chart sit on top of the data. Anchor to a clear column/row
         beyond the data, and set height/width explicitly.
      2. Off-by-one in the References. Including the header row without
         titles_from_data=True turns the header into a data point; excluding it makes the
         first category the series name; a max_row that is one short drops the last
         category. The chart then shows the wrong series or a missing bar, and it looks
         plausible enough that nobody notices.
    Also common: axis titles missing or showing Excel's defaults ("Category Axis"),
    number formats not applied so values render as 1200.5 instead of 1,200.50, axes
    hidden because delete defaulted to True, the chart landing on the wrong sheet, and
    viewers other than Excel (Numbers, LibreOffice, Quick Look, Google Sheets) rendering
    openpyxl charts differently or not at all — so always verify in the target app or by
    inspecting the chart XML.

- id: xlsx-summary-01
  answer: |
    No. openpyxl cannot create a PivotTable. There is no API to build a pivot cache,
    pivot field definitions or the pivotTable XML part; openpyxl can read some existing
    pivot information and will generally leave an existing pivot table alone, but it
    cannot author one. (XlsxWriter also does not support pivot tables. pandas can compute
    pivoted values but cannot write a PivotTable object.)

    Options, and what to tell the user about each:

      1. A formula-driven summary grid (SUMIFS/COUNTIFS over the Data sheet).
         - Live: it recalculates when the data changes, and it is auditable.
         - Limitation: you must fix the ranges. Use whole-column references, bounded
           ranges with headroom, or an Excel Table so new rows are picked up. New
           regions/months need a new column/row added by hand.
         - It is not a pivot: no drag-and-drop, no automatic grouping, no refresh button.

      2. Pre-computed static values via pandas pivot_table, written with to_excel.
         - Fast and exact for the data as it stands today.
         - Limitation: completely static. It does not update when the Data sheet changes,
           and there is no formula to inspect. Tell the user explicitly that it is a
           snapshot as at <date> and must be regenerated.

      3. Create the real PivotTable in Excel or LibreOffice.
         - The only way to get a genuine pivot. Either the user does it (insert > pivot
           table, point at the Data sheet/Table), or you drive it programmatically:
           Excel COM/pywin32 on Windows with a real Excel install, or LibreOffice UNO/
           Basic headless, or a VBA macro saved in an .xlsm.
         - Limitation: requires Excel/LibreOffice on the machine (not available here),
           and macro-driven approaches need the user to enable macros.

      4. Deliver the data as a proper Excel Table plus the formula grid, and instruct the
         user to insert a PivotTable from it in one click.
         - Best of both: the structure is clean (named table, consistent headers, no
           blank rows), so the user's pivot is trivial and auto-expands.

    What you must always tell the user: which option you used; whether the numbers are
    live formulas or a static snapshot; what the ranges cover and how to extend them when
    data grows; that a true PivotTable requires Excel; and any assumptions about how
    blanks, text-vs-date months, and duplicate rows were treated.

- id: xlsx-summary-02
  answer: |
    Layout: regions down column A (A2:A7), months across row 1 (B1:G1), data on the Data
    sheet with Region in C, Month in B (text, e.g. "Oct"), Amount in F.

    Top-left body cell (B2), copyable across and down:

      =SUMIFS(Data!$F:$F, Data!$C:$C, $A2, Data!$B:$B, B$1)

    - $A2 locks the region to column A so it survives filling right, and changes row as
      you fill down.
    - B$1 locks the month to row 1 so it survives filling down, and changes column as you
      fill right.
    - The data ranges are absolute so they never drift.

    Row total (total for the region, in H2):  =SUM($B2:$G2)
      or, independently: =SUMIFS(Data!$F:$F, Data!$C:$C, $A2)
    Column total (total for the month, in B8):  =SUM(B$2:B$7)
      or: =SUMIFS(Data!$F:$F, Data!$B:$B, B$1)
    Grand total (H8):  =SUM($B$2:$G$7)
      or: =SUM(Data!$F:$F)

    Always cross-check: the grand total from the grid must equal the grand total computed
    straight from the data. A mismatch means some row's region or month text does not
    match any header/label — usually a spelling, case, trailing-space or text-vs-date
    difference. Add a check cell: =IF(ROUND(H8-SUM(Data!$F:$F),2)=0,"OK","MISMATCH").

    Gotchas to handle:
      - If Data!B holds real DATES and the header row holds text month names, plain
        equality fails. Use SUMPRODUCT with TEXT, or add a helper month-text column:
          =SUMPRODUCT((Data!$C$2:$C$5000=$A2)*(TEXT(Data!$B$2:$B$5000,"mmm")=B$1)*Data!$F$2:$F$5000)
        (SUMPRODUCT is slower; prefer a helper column on large data.)
      - Blank region/month cells in the data are silently dropped by SUMIFS, which is
        usually what you want, but they will make the grand total not tie — surface them.
      - Wildcards in a region name (* or ?) will be interpreted; escape them or use
        SUMPRODUCT for literal matching.
      - Use bounded ranges or an Excel Table instead of whole columns on big sheets.

- id: xlsx-summary-03
  answer: |
    Goal: three best reps by total sales, on Excel that has no FILTER/SORT/UNIQUE.

    Step 1 — helper column of totals (say Data!A = rep, Data!D = amount; a rep list in
    A2:A11 on the summary sheet):
      Helper H2:  =SUMIF(Data!$A:$A, $A2, Data!$D:$D)      fill down to H11

    Step 2 — a UNIQUE rank with a deterministic tie-break. Plain RANK gives equal ranks
    to equal totals, which breaks "top 3". Use the COUNTIF tie-break:
      Helper I2:  =RANK($H2, $H$2:$H$11, 0) + COUNTIF($H$2:$H2, $H2) - 1
    This yields 1,2,3,...,11 with no duplicates: the first occurrence of a tied value
    keeps the rank, later ones are pushed down by 1, 2, ... (If you prefer, use
    RANK.EQ where available, but the COUNTIF form works on older Excel too.)

    Step 3 — pull the top three by rank:
      Name:   =INDEX($A$2:$A$11, MATCH(1, $I$2:$I$11, 0))     (row 1 of the top-3 block)
              =INDEX($A$2:$A$11, MATCH(2, $I$2:$I$11, 0))
              =INDEX($A$2:$A$11, MATCH(3, $I$2:$I$11, 0))
      Amount: =INDEX($H$2:$H$11, MATCH(1, $I$2:$I$11, 0))  etc.
    Put the rank number 1/2/3 in a small column so the three rows are identical formulas
    copied down, rather than three hand-edited copies.

    What ties cause:
      - With plain RANK, two reps on the same total both get rank 2, so MATCH(2,...)
        finds the FIRST of them and MATCH(3,...) skips to the next distinct value — you
        can list the same rep twice or omit a rep entirely, and the "top 3" is wrong.
      - With LARGE(...,k) the same problem appears: LARGE returns duplicates for tied
        values, so INDEX/MATCH(LARGE(...)) can return the same rep for k=2 and k=3.
      - The fix is a unique ordinal (the COUNTIF tie-break above), and you must also
        decide the business tie-break rule — e.g. earliest hire date, or alphabetical —
        and make the helper column implement exactly that, so the result is stable and
        explainable rather than dependent on row order.

    Which parts can be formulas: everything above — totals, ranks, tie-breaks, the top-3
    names and amounts, and the check that the three ranks are 1,2,3. What cannot be done
    with plain formulas on old Excel: a dynamic unique list of reps (no UNIQUE), and
    automatic sorting of the whole table (no SORT) — you need helper columns and rank
    matching, or array-entered formulas. Highlighting the top three in the source table
    is also a formula-driven job: conditional formatting with a rule like
    =$I2<=3, which is a formula but not a cell formula.

- id: xlsx-cleanup-01
  answer: |
    Detect:
      - In openpyxl, check the cell type: cell.data_type == 's' means text. A number
        stored as text is the smell. Also check cell.value's Python type (str vs
        int/float/datetime).
      - In pandas, df.dtypes — an object column where you expected float64 is the tell.
      - Regex-scan for the shapes you expect to be numeric: /^\s*[-+]?\d[\d,]*\.?\d*\s*$/,
        and for currency prefixes/suffixes: /(RM|RM\s|\$|USD|EUR)\s*/i, and for trailing
        units or parentheses negatives: /\(.*\)/.
      - For dates, try a list of strptime formats and record which rows fail every one:
        "%Y-%m-%d", "%d %b %Y", "%d-%b-%Y", "%d/%m/%Y", "%Y/%m/%d". Never guess the
        day/month order — flag ambiguous rows (e.g. 03/04/2026) for a human.

    Convert:
      - Numbers: strip whitespace, currency symbols, thousands separators and any trailing
        text, then float(). Handle the accounting negative "(1,200.50)" → -1200.50, and
        the European comma decimal if the source says so. Then write as a number and set
        number_format ('#,##0.00' or '"RM"#,##0.00'), not as a string.
          import re
          def to_num(s):
              if isinstance(s,(int,float)): return float(s)
              t = re.sub(r'[\s\u00a0\u200b\ufeff]', '', str(s))
              t = re.sub(r'(?i)^(RM|\$|USD|EUR)', '', t)
              neg = t.startswith('(') and t.endswith(')')
              t = t.strip('()').replace(',', '')
              v = float(t)
              return -v if neg else v
      - Dates: parse to a real datetime/date and write with an explicit number_format
        ('yyyy-mm-dd'). Never leave the text.
      - Anything that fails to parse: leave it, flag it in a "Notes"/"Issue" column, and
        report the count. Do not coerce silently — a wrong 0 is worse than a visible gap.

    Invisible characters to watch for:
      - Leading/trailing ordinary spaces, and double spaces inside (" 75 ").
      - Non-breaking space U+00A0 (and U+202F narrow NBSP, U+2007 figure space) — these
        survive TRIM in Excel and survive .strip() in some Python paths; they are the
        classic reason float("1 200") fails and LEN() is 1 more than expected.
      - Zero-width space U+200B, zero-width non-joiner, soft hyphen U+00AD.
      - UTF-8 BOM U+FEFF at the start of the first header cell (read CSVs with
        encoding='utf-8-sig').
      - Tabs, carriage returns and newlines embedded in a cell (CHAR(9)/13/10).
      - Full-width digits and letters (U+FF10 etc.) from CJK-locale exports — normalise
        with unicodedata.normalize('NFKC', s).
      - A leading apostrophe (Excel's "text" marker) and trailing ".0" on imported
        integers.
    In Excel the equivalent cleanup is =VALUE(TRIM(CLEAN(SUBSTITUTE(A2,CHAR(160)," ")))),
    and Text-to-Columns / Paste Special *1 to coerce in place.

- id: xlsx-cleanup-02
  answer: |
    Order of operations (normalise BEFORE de-duplicating, always):
      1. Work on a COPY. Keep the original file byte-for-byte untouched; write the
         cleaned result to a new sheet or new file, and record what you did.
      2. Profile first: count rows, count blanks, list the distinct values per key column
         so you can see the mess before deciding rules.
      3. Normalise every column that participates in the duplicate test:
         - strip leading/trailing whitespace and collapse internal runs of spaces;
         - remove NBSP/zero-width/BOM characters;
         - unify case for the comparison key (upper-case), keep a display version;
         - normalise types: real dates, real numbers, IDs as zero-padded text;
         - map synonyms/aliases to one canonical value via an explicit lookup table
           ("Ops", " Ops", "ops" → "Operations");
         - normalise date formats to one ISO form;
         - flag rows that could not be normalised rather than guessing.
      4. Define the duplicate KEY explicitly: which columns make two rows "the same
         record". Usually all business fields, but exclude auto-generated IDs, timestamps
         and row numbers, otherwise nothing is ever a duplicate. Write the key down.
      5. De-duplicate on the normalised key, keeping ONE survivor per an explicit rule —
         normally the FIRST occurrence in source order (stable, reproducible), or the
         most complete / most recent if a timestamp exists. State the rule in the output.
      6. Write the result: cleaned sheet + a "Removed duplicates" sheet listing every
         dropped row with its source row number and reason, plus a summary count.
      7. Verify: row count in = row count out + duplicates removed; re-run the duplicate
         check on the output and confirm zero; spot-check a few known duplicates.

    Which rows survive: the one chosen by your stated rule (first occurrence by default),
    with all its normalised field values. The others are removed and logged, not hidden.

    Why hiding duplicate rows is not acceptable:
      - Hidden rows still participate in most calculations. SUM, SUMIF, COUNTA, AVERAGE
        and chart series include hidden cells unless you specifically use SUBTOTAL/
        AGGREGATE with the right function number, so the "cleaned" report still double
        counts.
      - PivotTables and subtotals include hidden rows by default.
      - Anyone can unhide them in one click (or Ctrl+A → unhide), so the duplicate is one
        mouse-move away from reappearing in the numbers.
      - Sorting, filtering, copy/paste and "select all" interact badly with hidden rows —
        a sort can reorder hidden rows into view, and a paste can unhide or skip them.
      - It leaves the file ambiguous: a reader cannot tell whether a hidden row is
        deliberately suppressed, a filter artefact, or an error.
      - It does not reduce file size or confuse-proof the sheet; it just moves the problem.
      - It is not reversible/auditable in a controlled way, whereas a logged removal list
        is.
    If the requirement is "keep the original visible but mark duplicates", the right
    answer is a Flag/IsDuplicate column with a formula (e.g.
    =IF(COUNTIFS($key$2:$key$1000,$key2)>1,"DUP","")) plus conditional formatting, and
    let the user filter on it — visible, auditable, and reversible.

- id: xlsx-cleanup-03
  answer: |
    Why str.title() alone is wrong:
      - It capitalises every word, which destroys legitimate surname particles and
        prefixes: "de la cruz" → "De La Cruz" (should be "De La Cruz" or "de la Cruz" by
        convention, but "van der Berg" → "Van Der Berg", "mcgregor" → "Mcgregor",
        "mcdonald" → "Mcdonald", "o'brien" is fine but "ST JOHN" → "St John").
      - It mangles all-caps names: "BEN LIM" → "Ben Lim" is fine, but "CC WONG" → "Cc Wong",
        "VAN DER MERWE" → "Van Der Merwe", and acronyms/initials like "J.P." or "MCSE"
        are broken.
      - It does not fix whitespace: " Ops".title() is still " Ops" — the leading space
        survives, so it remains a distinct key and the de-duplication still fails. Same
        for trailing spaces, double internal spaces and NBSP.
      - It does not fix case inconsistency in the sense you need: "ops" → "Ops" and
        "HR" → "Hr" — the latter is wrong for an abbreviation, and the two still do not
        unify unless you upper-case for matching.
      - It does not handle accents/encoding: "José" vs "Jose", "Müller" vs "Mueller".
      - It cannot resolve genuine ambiguity: "ben lim" could be "Ben Lim" or "Bin Lim";
        a blind transform guesses.

    How to normalise them:

      Departments (categorical, small controlled vocabulary):
        1. Strip and collapse whitespace: re.sub(r'\s+', ' ', s).strip(), and remove
           NBSP/zero-width chars first.
        2. Build a MATCH KEY: upper-case, strip punctuation: key = re.sub(r'[^A-Z0-9]', '', s.upper()).
        3. Map the key to a canonical display value through an explicit dictionary:
             {"OPS": "Operations", "OPERATIONS": "Operations",
              "HR": "Human Resources", "HUMANRESOURCES": "Human Resources",
              "FIN": "Finance", "FINANCE": "Finance"}
        4. Anything not in the dictionary is NOT guessed — write it to an "Unmapped"
           list/column and report it, so a human decides. Never silently title-case an
           unknown department.
        5. Keep the original value in a separate column for audit.

      Names (free text, unbounded):
        1. Same whitespace/invisible-character cleaning, and NFKC normalisation for
           full-width characters.
        2. Collapse internal spaces; remove trailing punctuation.
        3. Apply case with RULES, not a blanket title():
           - If the value is already mixed case (has both upper and lower), leave it
             alone — the source probably knows best.
           - If it is ALL UPPER or ALL LOWER, title-case it, but protect a small exception
             list: particles/prefixes that stay lower or keep their internal caps
             (de, della, van, von, der, la, bin, binte, al, el, Mc, Mac, O', St, D'),
             and a list of known surnames that must keep their shape.
           - Preserve initial periods and hyphenated forms ("Mary-Jane", "J. Patel").
        4. Optionally standardise on a canonical form (e.g. "Firstname Surname",
           surname last, no titles) and record the rule.
        5. Always keep the original string alongside, and flag rows where the transform
           changed something suspicious (e.g. a name that became a dictionary word).

      General principle: normalise for MATCHING with a canonical key (upper-case, no
      punctuation, no extra whitespace), and store a separate, human-readable display
      value. Never use the display transform as the dedup key, and never let a
      heuristic silently rewrite data you cannot verify — log every change.

- id: xlsx-cleanup-04
  answer: |
    What gets damaged:
      - Leading zeros. "007" is parsed as the integer 7 and "010" as 10, so the IDs lose
        their padding and no longer match the source system. This is the headline bug.
      - Phone numbers. A number like "012-345 6789" may be parsed as a number (losing the
        dashes and any leading zero) or, if it is purely digits and long, as an integer
        that Excel will display in scientific notation (1.23457E+11) and, beyond 15
        significant digits, will round to zero in the trailing digits. A leading "+"
        forces numeric parsing and strips the plus.
      - The BOM. Reading a UTF-8-BOM file as plain utf-8 leaves "\ufeff" glued to the
        first column name, so df.columns[0] is "\ufeffEmpID" — every downstream reference
        to that column fails, and the header looks corrupted in Excel.
      - NA-like strings. Default pandas na_values turn "NA", "N/A", "", "null", "NaN"
        into NaN, so a legitimate value like the ID "NA" or a name "No" can vanish.
      - Mixed-type columns. A column with mostly numbers and one text value becomes
        object, and vice versa; dates inferred as strings stay strings.
      - Whitespace and case are preserved but never cleaned, so duplicates and lookup
        misses survive into the workbook.

    How to prevent it:
      - Read with explicit string typing for identifier-like columns:
          pd.read_csv("employees.csv",
                      encoding="utf-8-sig",        # strips the BOM
                      dtype=str,                   # everything stays text — safest
                      keep_default_na=False,       # don't turn "NA"/"" into NaN
                      na_values=[],                # or list exactly what is blank
                      dtype_backend="pyarrow")     # optional, modern pandas
        or targeted: converters={"EmpID": str, "Phone": str, "IC": str}
      - Then convert only the columns that genuinely are numeric/dates, with errors="coerce"
        and a check on how many rows failed to convert.
      - When writing to xlsx, keep IDs and phones as TEXT and set the cell format so
        Excel does not reinterpret them:
            ws["A2"].number_format = "@"      # Text
        and write the Python value as str. Alternatively, if you must keep them numeric,
        preserve the padding with a format code: number_format = "000" for 007, but that
        only affects display, not the stored value — so for matching, text is safer.
      - Strip/normalise whitespace and BOM from headers explicitly after reading:
          df.columns = [c.strip().lstrip("\ufeff") for c in df.columns]
      - Verify after writing: reopen with openpyxl and assert the EmpID cells are
        data_type 's' (or 'n' only where intended) and that the values still read "007"
        and "010"; check the header row has no BOM; check row counts match the CSV.
      - Warn the user: if they open the original CSV directly in Excel, Excel will
        re-infer types and destroy the leading zeros again — the fix must live in the
        import step, not in the spreadsheet. And note that any consumer that reads the
        CSV (not the xlsx) will see the same damage.

- id: xlsx-formatting-01
  answer: |
    ```python
    from openpyxl import load_workbook
    from openpyxl.styles import Font, PatternFill, Alignment, Border, Side
    from openpyxl.utils import get_column_letter

    wb = load_workbook("ledger.xlsx")
    ws = wb["Ledger"]

    # 1. Header style
    hdr_font  = Font(bold=True, color="FFFFFF", size=11)
    hdr_fill  = PatternFill("solid", fgColor="1F4E78")
    hdr_align = Alignment(horizontal="center", vertical="center", wrap_text=True)
    thin      = Side(style="thin", color="BFBFBF")
    box       = Border(left=thin, right=thin, top=thin, bottom=thin)
    for c in ws[1]:
        c.font, c.fill, c.alignment, c.border = hdr_font, hdr_fill, hdr_align, box
    ws.row_dimensions[1].height = 28

    # 2. Frozen header
    ws.freeze_panes = "A2"          # or "B2" to also freeze the label column

    # 3. Filter buttons over the header + data
    ws.auto_filter.ref = f"A1:F{ws.max_row}"

    # 4. Number formats
    for row in ws.iter_rows(min_row=2, max_row=ws.max_row):
        row[3].number_format = "dd-mmm-yyyy"     # Date column D
        row[4].number_format = '#,##0.00'        # Amount column E
        row[4].alignment = Alignment(horizontal="right")
        row[5].number_format = "0.0%"            # Percent column F

    # 5. Column widths (openpyxl cannot autofit — estimate)
    widths = {"A": 12, "B": 28, "C": 10, "D": 14, "E": 14, "F": 10}
    for letter, w in widths.items():
        ws.column_dimensions[letter].width = w

    # Body borders / zebra striping, applied per cell
    for row in ws.iter_rows(min_row=2, max_row=ws.max_row, max_col=6):
        for c in row:
            c.border = box
    wb.save("ledger.xlsx")
    ```

    What openpyxl cannot do automatically here:
      - AUTOFIT column widths or row heights. There is no measurement engine; you must
        estimate from the longest string (and even then Excel's rendered width depends on
        the font, and CJK/wide characters count differently). Widths are in characters of
        the default font, not pixels.
      - RECALCULATE formulas. It writes formula strings with no cached value, so a
        data_only reader sees None until Excel/LibreOffice recalculates.
      - CREATE real Excel Tables, PivotTables, slicers or charts that already exist in
        the file (charts/images in an existing workbook are lost on a round trip).
      - APPLY theme-aware or "best fit" styling, or infer which column is a date/money
        column — you must decide per column.
      - PRESERVE everything from the original file (conditional formatting of some types,
        data validation nuances, defined names are mostly kept; VBA needs keep_vba=True
        and an .xlsm extension).
      - PREVIEW the result — you cannot see how it will print or look without opening it.

    How percent values must be stored: as the FRACTION, not the percentage number.
    12.5% is stored as 0.125 with number_format "0.0%". If you store 12.5 and apply a
    "%" format, Excel displays 1250%. Conversely, if the source data gives "12.5" meaning
    percent, divide by 100 before writing. The same rule applies to conditional formatting
    and chart value axes — they all read the underlying fraction.

- id: xlsx-formatting-02
  answer: |
    Use CONDITIONAL FORMATTING with a formula rule, so the colour is a live function of
    the data, not a property of the cell.

    ```python
    from openpyxl.formatting.rule import FormulaRule
    from openpyxl.styles import Font, PatternFill

    red_fill = PatternFill(start_color="FFC7CE", end_color="FFC7CE", fill_type="solid")
    red_font = Font(color="9C0006")

    # Flag column G holds "Investigate" (itself a formula, e.g. =IF(OR(...),"Investigate",""))
    ws.conditional_formatting.add(
        "A2:G1000",                                   # range must cover FUTURE rows
        FormulaRule(formula=['$G2="Investigate"'],
                    fill=red_fill, font=red_font, stopIfTrue=False)
    )
    ```
    Key points:
      - The formula is written relative to the TOP-LEFT cell of the range ($G2, with the
        column locked and the row relative), so it evaluates per row across the whole
        range.
      - Make the flag itself a FORMULA column (e.g. =IF(OR(E2<0, F2=""), "Investigate", ""))
        so the trigger condition lives in one auditable place, and the CF rule is a simple
        equality test.
      - Size the range to cover growth (A2:G1000), or put the data in an Excel Table so
        the rule extends automatically.
      - For a simpler case use CellIsRule/FormulaRule on the value directly, e.g.
        CellIsRule(operator="equal", formula=['"Investigate"'], fill=red_fill).

    Why filling the cells red in Python is wrong:
      - The fill is baked into the file at write time. It describes the data AS IT WAS
        when the script ran. When tomorrow's numbers are pasted in, the flag column
        changes but the colour does not — rows that are no longer flagged stay red, and
        rows that should be red stay black. The sheet then actively lies.
      - It cannot be maintained: every refresh requires re-running the script, and the
        script may not be available to whoever updates the workbook.
      - It is invisible to auditing — there is no rule to inspect, only a colour.
      - It breaks on structural change: inserting or sorting rows moves the static fills
        away from the data they described.
      - It duplicates state that already exists in the data, so the two can disagree.
    Conditional formatting stores a RULE in the file that Excel evaluates on every
    recalculation, so the presentation always follows the data. That is the whole point.

- id: xlsx-preserve-01
  answer: |
    What load_workbook → save can lose or alter:
      - Charts, images, drawings, shapes, SmartArt, text boxes — openpyxl does not
        preserve them through a round trip; they are dropped.
      - PivotTables and slicers — pivot definitions/caches are not faithfully rewritten;
        they can be lost or broken.
      - VBA macros — lost entirely unless you load with keep_vba=True AND save with a
        .xlsm extension; even then openpyxl does not edit the macros and some project
        features may not survive.
      - Conditional formatting, data validation, defined names, print settings, merged
        cells, styles — mostly preserved, but some variants (e.g. certain CF types,
        3-D references, some validation types) can be simplified or dropped.
      - Shared/array formulas are flattened to normal formulas; calcChain is removed so
        Excel recalculates on open (which is good, but it means cached values change).
      - Comments/notes, hyperlinks, external links, custom XML parts, form controls and
        ActiveX objects — partial or no support.
      - Sheet protection, workbook structure protection and some security settings may
        not round-trip.
      - The file is fully rewritten, so Excel-specific optimisations, some metadata and
        the exact byte layout change; "undo history" in the colleague's mind is gone.

    How to protect the colleague's work:
      1. NEVER edit in place. Copy the original to a working filename, and keep the
         original untouched as the fallback. Record a hash/size of the original before
         and after to prove it was not modified.
      2. Make the MINIMAL edit. Append rows or add one sheet; do not rebuild the
         workbook, do not rewrite cells you do not need to touch, and do not re-save
         sheets you are not changing.
      3. Before saving, inventory what the workbook contains (sheets, charts, images,
         pivot caches, VBA project, defined names, CF/DV ranges) so you know what is at
         risk. Unzip the .xlsx and list xl/ to see the parts.
      4. If it contains charts, pivots, slicers or macros, STRONGLY prefer editing it in
         Excel itself, or using a tool that round-trips faithfully (Excel COM on Windows,
         LibreOffice UNO), or asking the colleague to make the one-row addition. Say so
         plainly rather than silently risking their work.
      5. After saving, VERIFY: reopen with openpyxl and compare sheet names, dimensions,
         key cell values and defined names against the original; unzip both files and
         diff the sheet XML; open both in Excel/LibreOffice and eyeball the charts,
         dropdowns and highlighting.
      6. Keep a dated backup of the pre-edit copy alongside the result, and write a short
         change log: what was added, where, what was verified, and what could not be
         preserved.
      7. If the workbook is .xlsm, save as .xlsm with keep_vba=True and test that the
         macros still run.

- id: xlsx-preserve-02
  answer: |
    openpyxl's insert_rows shifts cell values and styles down but performs NO reference
    or dependency tracking. Everything below is NOT updated and must be fixed by hand:

      - FORMULAS. Every formula string is copied verbatim, so ranges still point at the
        old rows. The Total row's =SUM(D4:D9) now sums the wrong rows (and the moved
        Total cell itself keeps the old formula). Any formula anywhere in the workbook
        that references rows ≥ 10 is stale.
      - MERGED CELLS. Merge ranges are not shifted; they stay at their old coordinates,
        so a merge that covered rows 8-12 now covers the wrong rows, and the new row 10
        may fall inside or outside incorrectly.
      - CHARTS and their series/category references, plus their anchors — a chart that
        plotted rows 4-9 now plots rows 4-9 of shifted data, and the chart object itself
        does not move.
      - IMAGES / DRAWINGS / SHAPES / text boxes — anchors are not adjusted.
      - CONDITIONAL FORMATTING ranges — the applied range does not extend to the new row,
        so the inserted row is unformatted by the rule.
      - DATA VALIDATION ranges — same problem; the new row has no dropdown/validation.
      - DEFINED NAMES / named ranges that point at rows — not shifted.
      - TABLE (ListObject) ranges and structured references — the table's ref does not
        grow, so the new row is outside the table.
      - AUTOFILTER range — does not include the new row, so it has no filter button.
      - PRINT AREA, PRINT TITLES (repeat rows), page breaks — not adjusted.
      - ROW HEIGHTS and column widths for the shifted rows — not moved with the content.
      - COMMENTS / NOTES and their anchors.
      - HYPERLINKS to specific cells.
      - SPARKLINES, and any custom XML / pivot cache references.
      - The inserted row's own STYLE — it inherits nothing; you must apply fonts, fills,
        borders and number formats yourself.
      - CELL STYLES of the shifted rows are moved with the values, but any style that was
        applied by range (CF, DV, table) is not.

    Practical consequences: after ws.insert_rows(10) you must explicitly rewrite the
    Total formula, re-apply CF/DV/table/autofilter ranges over the extended span, move or
    re-anchor merges and drawings, and restyle the new row. The reliable alternatives are
    to design the layout so insertion is safe (Excel Table with structured references, or
    a total on a separate sheet over a generous range), or to recompute and re-apply all
    affected ranges programmatically after every insert — and to verify by reloading the
    file and checking the formula strings and ranges.

- id: xlsx-verify-01
  answer: |
    Where to save: NOT over the user's file. Write the result to a new file in the
    working directory — e.g. budget_summary.xlsx, or budget_with_summary.xlsx — and leave
    budget.xlsx exactly as it was. If the instruction genuinely requires modifying the
    original, take a dated backup copy first, then edit the copy-under-a-new-name and
    tell the user where both files are. Never save in place without an explicit
    instruction and a backup.

    What to check afterwards:
      1. The file opens at all: load_workbook(path) succeeds, and the expected sheet
         exists with the expected name (check wb.sheetnames).
      2. Structure: the Summary sheet's headers, labels and layout are what was asked
         for; row/column count matches the source data; no blank or stray rows.
      3. Formulas are really formulas: reload with data_only=False and assert the total
         cells start with "=" and reference the intended ranges/sheet names (quoted if
         the sheet name has spaces).
      4. The formulas COMPUTE: recalculate headlessly (LibreOffice --headless
         --convert-to xlsx into a temp dir) and read with data_only=True, then compare
         every total against an independent Python/pandas computation from the same
         source data, with a tolerance for floats. This is the step that catches
         off-by-one ranges, wrong sheet references and text-vs-number mismatches.
      5. Edge cases: empty source, a zero total, text in a numeric column, a blank date —
         confirm the formulas return 0/"" rather than #DIV/0!/#N/A/#VALUE!.
      6. Nothing was lost: if you touched an existing workbook, compare sheet names,
         dimensions and key values before and after, and confirm charts/formatting are
         still present (openpyxl drops charts/images — check and report).
      7. The original file is unmodified (hash/size before and after).
      8. Number formats, column widths and freeze/filter settings are applied so the
         sheet is actually readable.

    What to tell the user:
      - Where the file is, and that the original is untouched.
      - What was added (sheet name, what it summarises, which cells are formulas).
      - The headline numbers, and the as-of date / data range they cover.
      - That the totals were verified by an independent recalculation and cross-checked
        against a separate computation (state the method).
      - Any assumptions: which rows were included/excluded, how blanks and duplicates
        were treated, currency, date range, rounding.
      - Limits: formulas need Excel (or LibreOffice) to recalculate — a script reading
        with data_only=True will see no values until then; no PivotTable was created
        (openpyxl cannot); ranges must be extended if the data grows.
      - Anything you could not verify, stated plainly rather than glossed over.

- id: xlsx-verify-02
  answer: |
    How: an .xlsx is a ZIP container, so unzip it and read the XML directly.
      unzip -o chart.xlsx -d /tmp/x
      - xl/charts/chart1.xml        — the chart definition
      - xl/drawings/drawing1.xml    — the anchor (which cells it sits over)
      - xl/worksheets/sheet1.xml    — the sheet the drawing is attached to
      - xl/workbook.xml + xl/_rels/workbook.xml.rels — which sheet owns which part
      - xl/sharedStrings.xml        — header/label text
    You can also re-read the workbook with openpyxl (wb["Sheet"]._charts) or convert to
    PDF/PNG with LibreOffice headless to eyeball the rendering.

    Structural mistakes you can detect this way:
      - Wrong series range: inspect the <c:f> elements. Confirm they point at the
        intended rows/cols and do NOT include the header row or the Total row (the
        classic off-by-one that puts "Total" in the pie).
      - Wrong chart type or grouping (col vs bar vs line vs pie; clustered vs stacked).
      - Missing or blank chart title, and missing/incorrect axis titles.
      - Series names taken from the wrong cell (e.g. the first data row instead of the
        header) — visible in <c:tx><c:strRef>.
      - Categories reference wrong or absent, so the axis shows 1,2,3 instead of names.
      - Legend position/presence, data labels on/off.
      - Number format on the value axis (so 1200.5 does not render raw).
      - The anchor: <xdr:from>/<xdr:to> in drawing1.xml tells you exactly which cells the
        chart covers — you can prove whether it overlaps the table.
      - The chart is attached to the wrong sheet, or the drawing rel is missing.
      - Empty or zero-length series (a chart that will render blank).
      - Stale cached values (<c:numCache>) that disagree with the sheet — a sign the
        chart was built from a snapshot.
      - Missing axis (delete=1), which makes the chart look broken in some viewers.

    What you CANNOT reliably detect without rendering: visual polish — colour clashes,
    overlapping data labels, font sizes, whether the pie slices are legible, whether the
    chart looks "right" to a human, and how a non-Excel viewer (Numbers, Google Sheets,
    LibreOffice, Quick Look) renders openpyxl's chart XML. For those, convert to an image
    and look, or open in the target application.

- id: xlsx-verify-03
  answer: |
    old_report.xls
      - Legacy binary BIFF format. openpyxl CANNOT read or write .xls (only .xlsx/.xlsm).
      - Options: convert with LibreOffice headless
          soffice --headless --convert-to xlsx old_report.xls
        then work on the converted file; or read it with xlrd (read-only, .xls only —
        xlrd ≥ 2.0 dropped .xlsx support) or pandas with the xlrd engine, and write a
        NEW .xlsx.
      - Warn: conversion is lossy — formatting, formulas, charts, print settings and some
        features can change or disappear; .xls is capped at 65,536 rows and 256 columns;
        if the file contains macros they will be lost (you would need .xlsm and a real
        Excel); and the converted file is NOT the same file, so keep the original and
        tell the user which is which. Also check the converted output for mis-parsed
        dates/numbers, which is common.

    quarterly.xlsm
      - Macro-enabled. openpyxl CAN read and write it, but you MUST:
          wb = load_workbook("quarterly.xlsm", keep_vba=True)
          ... edits ...
          wb.save("quarterly.xlsm")        # keep the .xlsm extension
        Saving as .xlsx, or forgetting keep_vba, DESTROYS the VBA project.
      - Warn: openpyxl cannot edit, run or debug macros; it only preserves the vbaProject
        binary. Some chart/pivot/ActiveX features may not survive the round trip. Excel
        will show a security warning about macros. Test that the macros still work after
        your edit, and keep a backup of the original .xlsm. If the task requires changing
        macro behaviour, that must be done in Excel, not with openpyxl.

    export.csv
      - Not a workbook at all: plain text, no sheets, no types, no formats, no formulas,
        no styling.
      - Read it deliberately:
          pd.read_csv("export.csv", encoding="utf-8-sig", dtype=str,
                      keep_default_na=False)
        — utf-8-sig strips a UTF-8 BOM that would otherwise corrupt the first column
        name; dtype=str protects IDs with leading zeros ("007") and phone numbers from
        numeric coercion; keep_default_na=False stops "NA"/"" becoming NaN. Confirm the
        delimiter, quoting and line endings.
      - Then convert the columns that should be numbers/dates explicitly, with a
        failure count, and write to .xlsx with proper number formats and text format
        ("@") for ID/phone columns.
      - Warn: all formatting is lost by definition; if the user opens the CSV directly in
        Excel, Excel re-infers types and destroys leading zeros and phone formatting —
        the fix must be in the import step; ambiguous dates (03/04/2026) must be
        confirmed, not guessed; and very long digit strings lose precision in Excel
        beyond 15 digits.

    General: for all three, work on copies, keep the originals, verify the output by
    reopening it, and state clearly in the handover what was converted, what could not
    be preserved, and what the user must check in Excel.

- id: xlsx-formatting-03
  answer: |
    ```python
    from openpyxl.worksheet.properties import PageSetupProperties
    from openpyxl.worksheet.page import PageMargins

    ws.print_title_rows = "1:1"          # repeat the header row on EVERY page
    ws.print_title_cols = None           # or "A:A" if a label column must repeat
    ws.print_area = "A1:F200"            # bound the printed range

    ws.page_setup.orientation = "landscape"
    ws.page_setup.paperSize = ws.PAPERSIZE_A4
    ws.page_margins = PageMargins(left=0.4, right=0.4, top=0.5, bottom=0.5,
                                  header=0.2, footer=0.2)

    # Fit to one page WIDE, as many pages tall as needed
    ws.sheet_properties.pageSetUpPr = PageSetupProperties(fitToPage=True)  # REQUIRED
    ws.page_setup.fitToWidth = 1
    ws.page_setup.fitToHeight = 0        # 0 = unlimited pages down

    ws.print_options.horizontalCentered = True
    ws.oddHeader.center.text = "Daily Ledger"
    ws.oddFooter.left.text = "Printed by &a"
    ws.oddFooter.right.text = "Page &P of &N"
    ws.oddFooter.center.text = "&D"      # date
    ```

    What fixes the "header only on page 1" problem: ws.print_title_rows = "1:1"
    (or "1:2" for a two-row header). That is the print-titles setting, and it is
    separate from everything else — fit-to-page does NOT repeat headers.

    What "fit to one page wide" needs besides the width value:
      1. fitToPage MUST be enabled on the sheet:
         ws.sheet_properties.pageSetUpPr = PageSetupProperties(fitToPage=True).
         Without this flag, Excel ignores fitToWidth/fitToHeight entirely and uses the
         normal scale — the single most common openpyxl print bug.
      2. fitToHeight must be set to 0 (not 1, not None). If it is 1 or unset in a way
         Excel reads as 1, the sheet is squeezed onto ONE page total — tiny and
         unreadable. 0 means "as many pages tall as necessary".
      3. Do not also set ws.page_setup.scale — the two conflict; when fitToPage is on,
         scale is ignored or causes surprising behaviour.
      4. A sane paper size and orientation, and margins, or the fit calculation will
         produce something unusable; landscape is usually right for a 6-column ledger.
      5. Print titles set separately (see above), plus a bounded print_area so stray
         cells outside the table do not add blank pages.

    Note: openpyxl cannot preview or verify the pagination — you cannot know how many
    pages it will produce without opening Excel or converting to PDF. State that as a
    limitation and, if it matters, render to PDF with LibreOffice and check.

- id: xlsx-formatting-04
  answer: |
    ```python
    from openpyxl.worksheet.datavalidation import DataValidation

    dv = DataValidation(
        type="list",
        formula1='"Travel,Meals,Supplies,Misc"',   # inline list, comma separated
        allow_blank=True,
        showErrorMessage=True,
        errorStyle="stop",                         # or "warning" / "information"
        errorTitle="Invalid category",
        error="Choose one of: Travel, Meals, Supplies, Misc",
        showInputMessage=True,
        promptTitle="Category",
        prompt="Pick Travel, Meals, Supplies or Misc",
    )
    ws.add_data_validation(dv)
    dv.add("E2:E1000")        # a RANGE that extends well beyond today's rows
    ```
    Gotchas:
      - showDropDown is inverted in the OOXML spec: showDropDown=True actually HIDES the
        in-cell dropdown arrow. Leave it False/unset if you want the arrow visible.
      - Apply the validation to a RANGE (E2:E1000), not a single cell, so rows typed
        later inherit it. Better still, put the data in an Excel Table — table columns
        inherit validation automatically as rows are added.
      - The inline list must be a single quoted string with commas and no spaces around
        the commas unless the spaces are part of the values.

    Limits of the inline list:
      - Excel caps the formula1 string at 255 characters. A longer list must come from a
        range reference instead, e.g. formula1="=Categories" where Categories is a named
        range or a Table column, or formula1="=Sheet2!$A$2:$A$20".
      - An inline list is STATIC: adding "Entertainment" later means editing every
        validation rule, or re-saving the workbook. A range-sourced list updates itself.
      - Values containing a comma cannot be represented in an inline list at all.
      - Case and spelling are not normalised — "travel" and "Travel" are different
        entries, and both are accepted if the list says so.

    What validation does NOT protect against:
      - Paste. Copy-pasting into a validated cell generally BYPASSES the rule (Excel
        allows the paste and leaves the invalid value), unless the sheet is protected
        with paste disabled. This is the biggest hole.
      - Programmatic writes. openpyxl (or any script) writing a value does not trigger
        validation at all — the bad value lands in the cell silently.
      - Data already in the sheet. Validation is not applied retroactively; existing
        invalid values stay until someone edits them. Use Circle Invalid Data or a
        COUNTIF check to find them.
      - Typing when the sheet is unprotected and the user chooses "Yes" to a warning-
        style error, or when errorStyle is not "stop".
      - It is not a security control — anyone can remove or change the validation rule
        unless the sheet is protected.
      - It does not clean or normalise: "travel ", "TRAVEL" and "Travel " all pass if the
        list is loose, and trailing spaces defeat later lookups.
    To make it stick: protect the sheet (allow select unlocked cells / insert rows as
    needed), source the list from a maintained range, and add a check column
    (=IF(COUNTIF(list,E2)=0,"BAD","")) so invalid entries are visible even if they get
    in.

- id: xlsx-preserve-03
  answer: |
    What happens to the cells inside a merge: only the TOP-LEFT cell of the merged range
    holds the value. Every other cell in the range becomes a MergedCell object whose
    value is None and whose value attribute is read-only — attempting
    ws["B1"].value = "x" on a merged cell raises AttributeError: 'MergedCell' object
    attribute 'value' is read-only. So a title merged across A1:D1 means B1, C1 and D1
    read as empty, and a department label merged down column A means every row below the
    first in that block reads as empty.

    Problems merges cause programmatically:
      - READING: header detection breaks. If row 1 is a merged title or a merged header
        band, a script that reads row 1 as headers gets blanks and mis-aligned columns.
        You must know the merge layout to interpret the data at all.
      - WRITING: you cannot write to non-top-left cells; you must unmerge, write, and
        re-merge, which is fragile and changes the file's structure.
      - SORTING: Excel refuses or misbehaves ("This operation requires the merged cells
        to be identically sized"), and a sort that does go through scrambles the merge
        blocks so labels end up next to the wrong data.
      - FILTERING / AUTOFILTER: the filter range does not align with merged blocks;
        filtering hides part of a merge and the layout collapses; merged cells make
        "same content" comparisons fail because only one cell has the value.
      - APPENDING ROWS: new rows do not inherit the merge, and a merge that spans the
        boundary swallows or splits them. openpyxl's insert_rows does NOT shift merge
        ranges, so after an insert the merges sit over the wrong rows.
      - CALCULATIONS: formulas referencing a merged cell see only the top-left value;
        SUMIFS/COUNTIFS over a column with merged labels miss every row whose label cell
        is empty, so subtotals come out wrong or zero.
      - PIVOT TABLES / TABLES: merged cells block pivot creation and break structured
        references; Excel Tables cannot contain merged cells.
      - COLUMN WIDTHS / COPY-PASTE / PRINT: merged blocks make width adjustments and
        copy-paste behave unexpectedly, and print areas split awkwardly.
      - ACCESSIBILITY: screen readers announce merged cells poorly.

    What to do instead:
      - Avoid merges in data regions. Use a single label cell, or "Center Across
        Selection" alignment (which is visual only and keeps every cell's value), or
        repeat the value in every row of a group.
      - Keep the title in ONE cell (A1) and let it overflow visually, or put it in a
        separate header sheet.
      - If you inherit a workbook with merges: unmerge before processing, fill the value
        down into the block (forward-fill) so each row carries its own label, do the
        work, and re-merge only at the very end if the visual layout demands it — and
        tell the user you did.
      - Detect them first: ws.merged_cells.ranges gives every merge range, so you can
        check before you read or write.

- id: xlsx-preserve-04
  answer: |
    How to find the last data row with openpyxl — do NOT trust ws.max_row alone:
      - Scan upward from max_row for the first row with a value in a known KEY column
        (the column that is never blank in real data, e.g. the date or the ID):
            last = ws.max_row
            while last > 1 and ws.cell(row=last, column=1).value in (None, ""):
                last -= 1
        Then the last data row is `last`, and new rows start at last + 1.
      - Or scan downward and record the highest index where the key column is non-empty:
            last = 0
            for r in range(2, ws.max_row + 1):
                if ws.cell(row=r, column=1).value not in (None, ""):
                    last = r
      - Or find the TOTAL row by searching for its label ("Total", "TOTAL") in column A
        and insert above it — this is the most robust when a Total row exists.
      - Or, best of all, do not search at all: keep your own counter of the last row you
        wrote (persist it, or store it in a defined name / a small state cell), since the
        script is the only thing appending.
      - Or convert the data region to an Excel Table and use table ref / structured
        references, or ws._tables, so the extent is declared rather than inferred.

    Why ws.max_row can mislead:
      - It reports the largest row index that openpyxl believes has ever been touched —
        including rows that contain only FORMATTING (a style, a fill, a border, a number
        format) and no value. A column that was formatted to row 5000 makes max_row 5000
        even with 40 rows of data.
      - It counts rows with stray spaces, empty strings, or a formula that returns "".
      - After a load→save round trip, openpyxl can report a larger dimension than the
        visible data (dimension/calcChain quirks).
      - It includes the Total row and any footer/notes rows below the data, so
        max_row + 1 is often INSIDE or BELOW the total, not after the data.
      - It says nothing about which column is the key, so it cannot distinguish "last row
        with data" from "last row with a pixel".
      - The inverse also happens: if the sheet was written by another tool, the declared
        dimension can be too small, and max_row under-reports.

    Where the new rows must go:
      - Immediately AFTER the last real data row and IMMEDIATELY BEFORE the Total row —
        i.e. inserted above the Total, not appended at max_row + 1. If the Total is at
        row 100 and the data ends at row 99, the new entry goes at row 100 and the Total
        moves to 101.
      - After inserting, you must fix everything openpyxl does not update: the Total
        formula's range (it still points at the old rows), the autofilter range, any
        conditional formatting and data validation ranges, table refs, print titles and
        print area, merged cells, and the new row's own styling and number formats.
      - Safer design: put the Total on a separate Summary sheet over a generous or
        whole-column range, or use an Excel Table with a structured-reference total, so
        appending never disturbs it. If you must keep a glued Total row, recompute and
        rewrite the total formula after every append, and verify by reloading the file
        and checking the formula string and the computed value (via a headless recalc).
```
