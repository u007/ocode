- id: xlsx-model-01
  answer: |-
    It gets None (empty), not 0. openpyxl writes the formula string but never evaluates it, so the cell XML has <f>SUM(B1:B5)</f> and no cached <v> value. load_workbook(data_only=True) returns only cached values, so B7 reads as None. If that second script saves the workbook with data_only=True, openpyxl loads values only and writes them back: every formula in the file is replaced by its cached value (or None where uncached), permanently destroying the formulas. Fix by recalculating with Excel or LibreOffice before reading with data_only=True, and never save a data_only workbook back as the master.
  delivery: no-tools-line
- id: xlsx-model-02
  answer: |-
    Write the formula strings with openpyxl or XlsxWriter, then recalculate the workbook with LibreOffice headless (or Excel COM) so cached <v> values are populated, then verify with load_workbook(data_only=True) that each cached value matches an independent Python computation and contains no #REF!, #NAME?, #VALUE!, #DIV/0!, or None. Also assert the formula strings are present and test that changing an input and recalculating changes the total. Writing Python-computed numbers is not acceptable because the task requires live formulas: hardcoded totals go stale when inputs change, break auditability, and fail any check for formula presence or dynamic recalculation. A static number proves only that Python can add, not that the spreadsheet formula works.
  delivery: no-tools-line
- id: xlsx-model-03
  answer: |-
    openpyxl: reads and edits existing .xlsx files, writes formulas, and writes charts (limited styling and chart types). XlsxWriter: write-only, cannot open or edit an existing file; strong formula support (can supply a cached result value), charts, tables, formatting, conditional formatting. pandas.DataFrame.to_excel: write-only; uses openpyxl or XlsxWriter as engine; writes data, not formulas natively (formulas require dropping to the engine worksheet), and no charts on its own. pandas.pivot_table produces a static aggregated table, not a real Excel PivotTable. None of the three can create a real PivotTable: use Excel COM/VBA, LibreOffice UNO, or hand-built pivotTable XML parts.
  delivery: no-tools-line
- id: xlsx-model-04
  answer: |-
    These are post-2007 "future" functions (IFNA, MAXIFS, CONCAT). In OOXML they must be stored with the _xlfn. prefix (_xlfn.IFNA, _xlfn.MAXIFS, _xlfn.CONCAT); openpyxl writes the bare names, and older Excel or a recalculator without support then shows #NAME? or the raw function text. Commonly MAXIFS and CONCAT (and IFNA on older engines) are the two that fail. Fix by writing the prefixed names, e.g. =_xlfn.MAXIFS(D:D,B:B,"Travel") and =_xlfn.CONCAT(A2,B2), or by using legacy equivalents: IF(ISNA(VLOOKUP(...)),"UNKNOWN",VLOOKUP(...)), =SUMPRODUCT(MAX((B:B="Travel")*D:D)) or an array =MAX(IF(B:B="Travel",D:D)), and =A2&B2 or =CONCATENATE(A2,B2). Other limits: Excel version and recalculation engine support, dynamic-array vs CSE entry, _xlfn. naming rules, LibreOffice/Google Sheets differences, whole-column performance, and the fact that no library evaluates formulas for you.
  delivery: no-tools-line
- id: xlsx-formulas-01
  answer: |-
    SUMIF(criteria_range, criteria, [sum_range]) — criteria first, sum range last. SUMIFS(sum_range, criteria_range1, criteria1, [criteria_range2, criteria2], ...) — sum range first, then paired criteria ranges and criteria. For the Ledger: =SUMIFS(Ledger!D:D,Ledger!B:B,A2,Ledger!A:A,B1). If Ledger!A holds date+time stamps rather than date-only values, use =SUMIFS(Ledger!D:D,Ledger!B:B,A2,Ledger!A:A,">="&B1,Ledger!A:A,"<"&B1+1) so the whole day is captured.
  delivery: no-tools-line
- id: xlsx-formulas-02
  answer: |-
    $A2 locks the column and lets the row move: use it when filling across the 3 month columns so each column still refers to the row's key in column A. B$1 locks the row and lets the column move: use it to pick up the month header in row 1 as you fill down 12 rows and across months. $B$1 locks both row and column: use it for one fixed parameter (cutoff, rate, as-of date) referenced by every cell. A sheet name containing a space must be single-quoted: 'Stock Count'!A1, 'Daily Report'!B2; quote any sheet name with spaces, hyphens, punctuation, or a leading digit, and double any apostrophe inside the name.
  delivery: no-tools-line
- id: xlsx-formulas-03
  answer: |-
    (Counted-System)/System with System Qty = 0 produces #DIV/0!. Variance % is undefined when there is no system baseline, so the cell should show blank ("") or an explicit "N/A" marker, not a number. Use =IF(SystemCell=0,"",(CountedCell-SystemCell)/SystemCell), or IFERROR(...,"") only if you truly want to mask every error. IFERROR(...,0) is poor because it hides all error types (#REF!, #VALUE!, #N/A, #NAME?, broken references) as zero, and 0% is a false value that asserts zero variance: it distorts averages, charts, totals, and audit conclusions, and makes a missing baseline indistinguishable from an exact match. Guard the specific denominator condition instead.
  delivery: no-tools-line
- id: xlsx-formulas-04
  answer: |-
    An empty C2 is coerced to 0 by the > comparison, and 0 > 0.375 (09:00) is FALSE, so the IF returns "OK". Check in this order: (1) Absent — C2="" (no check-in); (2) Late — check-in time after the cutoff; (3) No check-out — D2="" when a check-in exists; (4) OK. Formula: =IF(C2="","Absent",IF(MOD(C2,1)>Settings!B1,"Late",IF(D2="","No check-out","OK"))). Use MOD(C2,1) if punches can be date+time serials, so only the time-of-day is compared to the time-only cutoff. Decide explicitly whether "Late" outranks "No check-out" when both apply.
  delivery: no-tools-line
- id: xlsx-formulas-05
  answer: |-
    Wrong: a fixed-range SUM like =SUM('Daily Log'!D4:D9) or =SUMIF('Daily Log'!A:A,TODAY(),'Daily Log'!D:D) — it ignores the report date B1 and silently returns stale or wrong-day spend (TODAY() also drifts daily). Right: =SUMIFS('Daily Log'!D:D,'Daily Log'!A:A,B1) when dates are date-only serials, or =SUMIFS('Daily Log'!D:D,'Daily Log'!A:A,">="&B1,'Daily Log'!A:A,"<"&B1+1) when entries can carry times. Both B1 and the log dates must be real Excel date serials. Test that it is live: change B1 to a different date with a known different total and confirm the result updates; add or edit a row dated B1 and confirm the total changes; force recalculation and compare the cached value from data_only=True against an independent Python sum; check the cell still holds a formula and no error values.
  delivery: no-tools-line
- id: xlsx-formulas-06
  answer: |-
    In Excel, inserting a row at row 10 (where Total sits) pushes Total to row 11 and normally expands the adjacent summed block so the formula becomes =SUM(D4:D10), including the new row; this expansion is implicit and depends on the insert being inside or directly at the edge of the contiguous range, so an insert outside that boundary does not expand it. With openpyxl, ws.insert_rows(10) only shifts cell coordinates and never rewrites formula strings: Total moves to D11 but still says =SUM(D4:D9), silently excluding the new entry. Avoid the fragile layout by making the log an Excel Table with a Totals Row and structured references (=SUBTOTAL(109,Table1[Amount])), or by using a generous fixed range such as =SUM(D4:D1000) that blank rows ignore, or by putting the total on a separate Summary sheet driven by SUMIFS on date/criteria.
  delivery: no-tools-line
- id: xlsx-lookup-01
  answer: |-
    =VLOOKUP(B2,Roster!A:C,2,FALSE). The fourth argument range_lookup controls match type: FALSE requires an exact match; TRUE (the default when omitted) finds the largest value less than or equal to the lookup value and requires the first column to be sorted ascending. Omitting it on unsorted EmpID values returns a wrong employee or #N/A silently. INDEX/MATCH equivalent: =INDEX(Roster!B:B,MATCH(B2,Roster!A:A,0)). Prefer it because the return column need not be to the right of the key column, and inserting a column in Roster does not break a hard-coded column index.
  delivery: no-tools-line
- id: xlsx-lookup-02
  answer: |-
    Build a guarded chain: (1) Customer name: =IFNA(VLOOKUP(A2,Customers!A:B,2,FALSE),"UNKNOWN"); (2) Due Date: =IF(C2="UNKNOWN","",IFNA(VLOOKUP(A2,Customers!A:D,4,FALSE),"")); (3) Days Overdue: =IF(OR(D2="",G2="Paid"),"",MAX(0,$B$1-D2)), where D2 is Due Date and $B$1 is the as-of date. Each downstream formula checks the previous result (or the ID) and returns blank rather than propagating an error. IFNA suppresses only #N/A, i.e. an intentionally missing customer, while leaving #REF!, #VALUE!, #NAME?, and #DIV/0! visible as real bugs. IFERROR suppresses every error type, so a broken lookup or corrupted formula silently looks like an unknown customer.
  delivery: no-tools-line
- id: xlsx-lookup-03
  answer: |-
    Exact-match VLOOKUP compares data types and full strings, not visual appearance: "007" (text) never equals 7 (number), and "C001 " with a trailing space never equals "C001". Diagnose with ISTEXT/ISNUMBER, LEN, EXACT, COUNTIF, and by inspecting the raw cell type (s vs n) in the XML; check for hidden characters such as non-breaking spaces or leading apostrophes. Fix by normalizing both sheets: TRIM/CLEAN the keys, cast to one type with VALUE or TEXT (for example a helper column =TEXT(VALUE(TRIM(A2)),"000") on both sheets), or import IDs consistently as text with format "@". Also verify range_lookup is FALSE so approximate matching is not involved.
  delivery: no-tools-line
- id: xlsx-dates-01
  answer: |-
    Excel stores dates and times as serial numbers: days elapsed since 1900-01-01 (day 1, with the deliberate 1900 leap-year bug), and time of day as the fractional part of the day (0.375 = 09:00, 0.5 = noon). Writing the string "2026-10-28" stores text, so numeric date criteria in SUMIFS fail or return 0, subtraction gives #VALUE!, adding 1 does not advance a day, and sorting sorts strings rather than dates. Write a real date with openpyxl: cell.value = datetime.date(2026,10,28) (or datetime.datetime) and set cell.number_format = "yyyy-mm-dd". 46323 is the raw serial number for 2026-10-28 displayed under General formatting; applying a date number format makes it show as a date without changing the value.
  delivery: no-tools-line
- id: xlsx-dates-02
  answer: |-
    With Check-in in C2 and Check-out in D2 as time-only values: =IF(OR(C2="",D2=""),"",ROUND((D2-C2)*24,2)). Multiplying the day fraction by 24 gives hours, ROUND(...,2) gives two decimals, and the IF returns blank when either punch is missing. For a night shift 22:00 to 06:00, D2 < C2 makes (D2-C2) negative (-0.6667, i.e. -16 hours), so add one day when the end time is earlier: =IF(OR(C2="",D2=""),"",ROUND(((D2-C2)+(D2<C2))*24,2)) → 8.00. If punches are full date+time serials, no +1 is needed because the date difference is already included; only apply the wrap for time-only values.
  delivery: no-tools-line
- id: xlsx-dates-03
  answer: |-
    0.375 and TIME(9,0,0) are numerically the same value (09:00 = 3/8 day), so the decimal itself is not the cause. The surprises come from floating-point binary representation of other time fractions (time values are rounded approximations, so values built from seconds or arithmetic can land a tiny epsilon above or below the cutoff), from mixing time-only values with date+time serials (a full timestamp like 46323.375 is always greater than 0.375, so those rows always flag Late), and from text times or inconsistent seconds. Store the cutoff once as a real time in Settings!B1 (=TIME(9,0,0), formatted hh:mm) rather than repeating literal decimals, normalize punches with MOD(C2,1), and compare with an explicit tolerance or rounded unit, e.g. =IF(C2="","Absent",IF(ROUND(MOD(C2,1)*1440,0)>ROUND(Settings!B1*1440,0),"Late","OK")) to compare whole minutes, or add a 1-second tolerance if seconds matter. Also decide whether exactly 09:00:00 is OK (strict >) or Late (>=).
  delivery: no-tools-line
- id: xlsx-dates-04
  answer: |-
    With Order Date in A2, payment terms in days in B2 (or looked up from Customers), and the as-of/report date in a single parameter cell Settings!$B$1: Due Date =A2+B2 (or =A2+VLOOKUP(C2,Customers!A:D,4,FALSE)); Days Overdue =IF(OR(D2="",G2="Paid"),"",MAX(0,Settings!$B$1-D2)) where D2 is Due Date. An order is overdue strictly when the as-of date is later than its Due Date, i.e. Settings!$B$1 > D2 and Days Overdue >= 1; due today is not overdue. Do not use TODAY() because it is volatile and changes every day: the report mutates silently when reopened, cached values no longer match the date it was produced, historical/backdated reporting becomes impossible, and audits cannot reproduce the original numbers. A fixed as-of date cell makes the calculation deterministic and explicit.
  delivery: no-tools-line
- id: xlsx-charts-01
  answer: |-
    Share of the day's expenses by category: pie or donut chart (only for a small number of categories summing to the day's total). Budget vs actual per category: clustered column or bar chart with two series. Attendance rate per day over a month: line chart (or column chart) over the date axis. Ten reps' ranking: horizontal bar chart, sorted descending by value so labels read easily. Pie chart is the wrong choice for the 10 reps' ranking (or any case with many categories and similar values): slice angles are hard to compare precisely and long legend lists clutter the chart; use a bar chart instead. Pies also fail for negative values or time-series trends.
  delivery: no-tools-line
- id: xlsx-charts-02
  answer: |-
    Reference(ws, min_col=2, min_row=2, max_row=8) selects B2:B8: the six category values plus the Total row, with no header. The pie gets 7 slices, and the Total slice is roughly half the pie (equal to the sum of all categories), so every category's displayed share is about half its true share and the legend includes a misleading "Total" slice. Use values B1:B7 with titles_from_data=True: Reference(ws, min_col=2, min_row=1, max_row=7), and category labels A2:A7: Reference(ws, min_col=1, min_row=2, max_row=7). Exclude row 8 entirely. A category with 0 spend still appears in the categories and legend but has a zero-angle, invisible slice (often no percentage label); that is harmless, though you may filter zero rows out of the chart source to keep the legend clean, and if all values are zero the pie renders blank.
  delivery: no-tools-line
- id: xlsx-charts-03
  answer: |-
    ```python
    from openpyxl.chart import BarChart, Reference

    chart = BarChart()
    chart.type = "col"
    chart.grouping = "clustered"
    chart.title = "Spent vs Budget"
    chart.y_axis.title = "Amount"
    chart.x_axis.title = "Category"
    chart.legend.position = "b"

    data = Reference(ws, min_col=2, max_col=3, min_row=1, max_row=7)
    cats = Reference(ws, min_col=1, min_row=2, max_row=7)
    chart.add_data(data, titles_from_data=True)   # B1 and C1 become series names
    chart.set_categories(cats)                    # A2:A7 become x-axis labels
    ws.add_chart(chart, "E2")                     # anchor outside A1:C7, e.g. right of table
    wb.save("out.xlsx")
    ```
    Two common render failures:
    1. Off-by-one ranges: putting row 1 in `cats`, or omitting `titles_from_data=True`, turns "Spent"/"Budget" into plotted bars or gives generic "Series1"/"Series2" names and shifts the category labels.
    2. Text-typed numbers or missing chart value caches: Excel plots text-formatted amounts as zero, and openpyxl writes no `<c:numCache>`, so some viewers show an empty chart until Excel recalculates. Also, anchoring at "A9" or inside the table covers cells.
- id: xlsx-summary-01
  answer: |-
    No. openpyxl cannot create a PivotTable from scratch; it can only read or partially preserve existing pivot parts, and saving a workbook containing pivots can damage them.
    Options:
    1. Build the Region x Month grid with `SUMIFS` formulas (plus row/column/grand totals). Refreshable in the sense that values recalculate, but it is a static grid, not a PivotTable.
    2. Compute the aggregation with `pandas.pivot_table` and write the resulting values as a plain table. Simple, but completely static and not refreshable.
    3. Drive real Excel (Windows COM via `win32com.client` / `xlwings`, or LibreOffice UNO) to insert a genuine PivotTable with a pivot cache.
    4. Hand-write the OOXML pivot parts (`pivotCacheDefinition.xml`, `pivotCacheRecords.xml`, `pivotTable.xml`, their `.rels`, and `[Content_Types].xml`). Brittle and easy for Excel to flag for repair.
    What to tell the user: a real, interactive PivotTable with field list, drill-down and Refresh is not achievable with openpyxl alone; options 1 and 2 give only a fixed summary; option 3 requires Excel installed on a machine openpyxl can automate (not a plain Linux container) and macro/COM permissions; option 4 is unsupported and risky. Keep a backup of the original workbook and verify any preserved pivot in Excel before delivery.
- id: xlsx-summary-02
  answer: |-
    With Region labels in `A2:A...`, Month headers in `B1:...`, body starting at `B2`:
    - Top-left body cell `B2` (copy right and down):
      `=SUMIFS(Data!$F:$F,Data!$C:$C,$A2,Data!$B:$B,B$1)`
      The sum range is absolute; `$A2` locks the Region column but lets the row vary; `B$1` locks the Month row but lets the column vary.
    - Row total for the first region (e.g. `H2`, for columns B:G):
      `=SUM(B2:G2)`  (equivalently `=SUMIFS(Data!$F:$F,Data!$C:$C,$A2)`)
    - Column total for the first month (e.g. `B9`, for rows 2:8):
      `=SUM(B2:B8)`  (equivalently `=SUMIFS(Data!$F:$F,Data!$B:$B,B$1)`)
    - Grand total (`H9`):
      `=SUM(H2:H8)` or `=SUM(B9:G9)` — never `=SUM(B2:H8)`, which double-counts the totals.
    Month header text must match the text in `Data!B:B` exactly (no trailing spaces or date-vs-text mismatch); if months are stored as dates, normalise one side with `TEXT()`.
- id: xlsx-summary-03
  answer: |-
    Pre-365 Excel lacks dynamic arrays, so use a helper area plus classic functions:
    1. List unique reps in a helper column (manually, via Advanced Filter, a PivotTable, or a legacy CSE array formula such as `INDEX/MATCH/COUNTIF`).
    2. Total sales per rep with `SUMIF`/`SUMIFS`, e.g. `=SUMIF($A$2:$A$500,G2,$D$2:$D$500)`.
    3. Make ranks unique with a tie-break on first occurrence: `=RANK(H2,$H$2:$H$20)+COUNTIF($H$2:H2,H2)-1`.
    4. Pull the top 3: `=INDEX($G$2:$G$20,MATCH(ROWS($A$1:A1),$I$2:$I$20,0))` filled down 3 rows; amounts with `=LARGE($H$2:$H$20,ROWS($A$1:A1))` or a matching `INDEX` on the totals column.
    Ties: `RANK`/`LARGE` return the same value for equal totals, so `MATCH` repeatedly finds the first rep with that total. The top 3 then contains duplicate names, skips other equally-ranked reps, and which rep "wins" depends on row order. Resolve with the `COUNTIF` tie-break, a documented secondary key (e.g. alphabetical name), or by displaying all tied reps (more than 3 rows).
    Formula-capable parts: totals, unique ranks, `LARGE`, and `INDEX/MATCH` extraction are all formulas, and even the unique rep list can be a legacy CSE array formula. What cannot be done cleanly without helpers is a self-building, auto-resizing unique list and a dynamically spilling top-3 range; the output row count is fixed at 3 and older array formulas need Ctrl+Shift+Enter.
- id: xlsx-cleanup-01
  answer: |-
    Detect: check `cell.data_type == 's'` / `isinstance(v, str)` for text cells; flag numeric-looking strings with a regex (`r'-?\d[\d,\s]*(?:\.\d+)?'` after removing currency tokens like `RM`, `$`, `EUR`) and date-like strings with the known date patterns. Coerce with `errors='coerce'`/exception logging, never silently drop failures.
    Convert amounts: strip whitespace and invisible characters, remove currency symbol/code and thousands separators, handle negative signs or accounting parentheses, then parse to `float`/`Decimal` and set `number_format = '#,##0.00'` (or with a currency prefix). Alternative in pandas: `pd.to_numeric(df.Amount.astype(str).str.replace(r'[^\d.\-]', '', regex=True), errors='coerce')` after handling locales where comma is the decimal separator. Also change cells whose number format is `'@'` (Text), or Excel will keep new entries as text.
    Convert dates: parse each known format explicitly, e.g. `datetime.strptime(s, "%Y-%m-%d")` and `datetime.strptime(s, "%d %b %Y")`, falling back to `dateutil.parser` only with a documented `dayfirst` rule; write real `datetime`/`date` objects with `number_format = 'yyyy-mm-dd'`. Resolve ambiguous day/month orders from the export convention rather than guessing.
    Invisible characters to watch for: UTF-8 BOM (`\ufeff`) on the first header, zero-width space/non-joiner (`\u200b`, `\u200c`, `\u200d`), non-breaking space (`\xa0`), tabs and CR/LF, full-width space (`\u3000`), soft hyphen (`\u00ad`), leading/trailing spaces, leading apostrophe `'` used to force text in Excel, Unicode minus (`\u2212`), and curly quotes. Use `unicodedata.normalize('NFKC', s)` plus `.strip()` and explicit replacement of `\xa0`/`\u200b`/`\ufeff` before parsing.
- id: xlsx-cleanup-02
  answer: |-
    Work on a copy or write into a new sheet/file; leave the original untouched.
    Order: (1) trim and clean invisible/Unicode characters; (2) convert types (real numbers, real dates); (3) canonicalise case and formatting per field (names, departments, IDs, codes) using explicit alias maps rather than blind title-casing; (4) build a composite key from the business-identifying columns (or the full canonicalised row); (5) de-duplicate on that key; (6) optionally re-apply final presentation formats and add a source-row/provenance column.
    Which rows survive: by default the first occurrence of each key, in its canonicalised form. If "most recent" or "most complete" should win, sort by a stable timestamp/priority key first and keep the last/highest-ranked row, and document that rule. Rewriting surviving rows in canonical form (rather than keeping raw text) is what prevents the same duplicate reappearing after another export.
    Hiding rows is not acceptable: hidden rows stay inside the file's XML. They are still read by `iter_rows`, `ws.max_row`, pandas, formulas such as `COUNTA`, and pivot/import pipelines; they bloat the file; an AutoFilter can be cleared by any user, revealing them again; and hidden data can leak to recipients. Physically omit duplicates from the clean output and keep the original as a separate untouched backup.
- id: xlsx-cleanup-03
  answer: |-
    `str.title()` uppercases the first letter after every non-letter, so it mangles real names: "MCDONALD" -> "Mcdonald", "O'BRIEN" -> "O'Brien" (okay) but "O'CONNOR" variants, "VAN DER BERG" -> "Van Der Berg", "IBM" -> "Ibm", "JOHN SMITH III" -> "John Smith Iii". It also does not strip the leading space in " Ops", collapse double spaces, clean invisible characters, or decide whether a department's canonical display form is "Ops" or "OPS". Worse, using the titled string as a matching/dedupe key still treats "Ben Lim" and "BEN LIM" as different from "ben lim" only after normalising case; display formatting and identity keys are different problems.
    Normalise in two layers:
    1. Clean every string: NFKC Unicode normalisation, remove BOM/zero-width/non-breaking spaces, `.strip()`, collapse internal whitespace to one space.
    2. For matching and de-duplication, use a case-folded key: `s.casefold()` (or `.upper()`) on names and departments, optionally removing punctuation. "ben lim", "BEN LIM" and "Daniel Wong" then collapse cleanly onto their canonical entities.
    3. For display, use a controlled vocabulary plus an exception dictionary: map `{'ops': 'Operations', 'hr': 'HR'}` via `casefold()` lookup, flag unknown departments for review; for names, prefer an authoritative directory spelling, otherwise apply a smart capitaliser with exceptions for `Mc`, `Mac`, `O'`, `van`, `de`, and suffixes, rather than raw `title()`. Preserve originals in a separate column if needed.
- id: xlsx-cleanup-04
  answer: |-
    Damage from a naive `pd.read_csv` -> `to_excel`:
    - IDs `007` and `010` are inferred as integers 7 and 10, permanently losing leading zeros; the same happens to phone numbers, zip codes and account codes.
    - Large phone numbers can become floats or scientific notation and lose precision past ~15 significant digits; `+` prefixes or formatting characters may be stripped/misparsed.
    - The UTF-8 BOM becomes part of the first header (`"\ufeffEmployeeID"`), breaking column-name lookups and formulas.
    - Strings like `NA`, `NULL`, `N/A` may be turned into blank cells, and date strings may be interpreted inconsistently.
    Prevention:
    `df = pd.read_csv(path, encoding='utf-8-sig', dtype=str, keep_default_na=False, na_filter=False)` — `utf-8-sig` consumes the BOM, `dtype=str` preserves every leading zero and phone digit, and disabled NA parsing keeps literal tokens. Convert only genuinely numeric columns (amounts) explicitly afterwards. When writing with openpyxl (or after `to_excel(index=False)`), set `number_format = '@'` on ID and phone columns so Excel keeps them as text if edited later; do not rely on a `000` custom number format unless the ID is truly numeric and fixed-width. Check for CSV formula injection (`=`, `+`, `-`, `@` leading characters) before opening untrusted values in Excel.
- id: xlsx-formatting-01
  answer: |-
    ```python
    from openpyxl.styles import Font, PatternFill, Alignment, Border, Side
    from openpyxl.utils import get_column_letter

    thin = Side(style="thin", color="D9D9D9")
    for c in ws[1]:
        c.font = Font(bold=True, color="FFFFFF")
        c.fill = PatternFill("solid", fgColor="1F4E78")
        c.alignment = Alignment(horizontal="center", vertical="center", wrap_text=True)
        c.border = Border(bottom=thin)
    ws.row_dimensions[1].height = 24
    ws.freeze_panes = "A2"
    ws.auto_filter.ref = f"A1:{get_column_letter(ws.max_column)}{ws.max_row}"
    for r in range(2, ws.max_row + 1):
        ws.cell(r, date_col).number_format = "yyyy-mm-dd"
        ws.cell(r, money_col).number_format = '#,##0.00'   # or '"RM" #,##0.00'
    for letter, width in {"A": 14, "B": 18, "C": 12}.items():
        ws.column_dimensions[letter].width = width
    ```
    What openpyxl cannot do automatically: it has no AutoFit for column widths or row heights (you must estimate widths from content, font and number format); it does not infer date/number types or formats from cell values; `auto_filter.ref` is a fixed static range that does not grow when rows are pasted or appended (use an Excel `Table`/`TableStyleInfo` with an explicit ref if you want auto-expanding filter and table styling); styles applied to existing rows do not automatically extend to new rows; and openpyxl does not calculate formula results or cache them.
    Percent values must be stored as decimal fractions, not as 0-100 numbers: 15% is the numeric value `0.15` with `number_format = '0.0%'` (or `'0%'`). Storing `15` with a `%` format displays 1500%.
- id: xlsx-formatting-02
  answer: |-
    Use conditional formatting with a formula rule anchored to the status column, applied across the whole data row and a generous future range (or an Excel Table whose range expands):
    ```python
    from openpyxl.formatting.rule import FormulaRule
    from openpyxl.styles import PatternFill, Font

    red = PatternFill("solid", fgColor="FFC7CE")
    ws.conditional_formatting.add(
        "A2:G10000",
        FormulaRule(formula=['$D2="Investigate"'], fill=red,
                    font=Font(color="9C0006")),
    )
    ```
    `$D` is locked so the test always reads the status column; row 2 is relative to the top-left of the range, so each row tests its own status. Use `ISNUMBER(SEARCH("Investigate",$D2))` if the flag is part of longer text, and set `showErrorMessage`/`stop` only where relevant. Cover future rows by using a wide range or a Table, since openpyxl's conditional-formatting `sqref` does not auto-grow when a script appends rows.
    Filling the cells red in Python is wrong because it is a one-time static fill tied to today's values: pasting tomorrow's numbers over those cells brings the source formatting (or clears the fill), the color never recalculates when a status changes, flagged rows lose their red, old flagged rows can stay red with new data, and newly added rows get no fill at all. Conditional formatting is re-evaluated by Excel on every edit or paste of values.
- id: xlsx-preserve-01
  answer: |-
    `load_workbook` -> `save` is not lossless. openpyxl re-serialises the package and can lose or alter: VBA macros (dropped entirely unless `keep_vba=True`, and even then digital signatures, form/ActiveX controls and some project metadata can break); chart details (unsupported styling, trendlines, error bars, extensions, cached values); conditional formatting (especially x14/extLst rules, data bars, icon sets) and data validations; defined/named ranges and their references; images, shapes, comments and threaded comments; pivot tables, slicers, sparklines, external links, custom XML and themes; page setup and protection; and all formula cached values (openpyxl keeps formulas with `data_only=False` but computes nothing, so some viewers show blanks until Excel recalculates). Inserting a row also does not fix references in formulas, names, charts or rules.
    To protect the colleague's work: never overwrite the original — copy it first and save to a new file with a distinct name; inspect the ZIP contents (`xl/vbaProject.bin`, `charts/`, `drawings/`, `pivotTables/`, `slicers/`, `extLst`) before deciding on openpyxl; use `keep_vba=True` for `.xlsm` (and warn that macros still cannot be verified or executed by openpyxl); prefer appending at the end rather than `insert_rows` where possible; if macros, slicers, ActiveX or complex charts matter, edit in Excel itself (COM on Windows, Excel automation on macOS) instead of openpyxl; afterwards reload the output and compare feature counts against the original, verify the ZIP/XML parses, and ask the user to open it in Excel to confirm charts, dropdowns, highlighting, named ranges and macros still work. Tell the user explicitly which parts could not be guaranteed.
- id: xlsx-preserve-02
  answer: |-
    `ws.insert_rows(10)` only shifts cell objects (and their values/styles) downward in the `_cells` map. It does NOT rewrite references or move non-cell features. Must be fixed by hand:
    - Formulas, including total rows (`=SUM(A2:A10)` stays `A2:A10` and misses the new row), cross-sheet references, structured/table references and array formulas — openpyxl does not translate formula strings.
    - Chart series and category `Reference` ranges, so the new row is excluded or misplotted.
    - Conditional formatting `sqref` ranges and their formulas.
    - Data validation `sqref` ranges (dropdowns do not extend to the inserted row).
    - Merged cell ranges, which stay at their old coordinates and can now overlap data.
    - `auto_filter.ref` and Excel Table `ref`/column definitions.
    - Defined/named ranges and print area / print titles that point at shifted rows.
    - Pivot source ranges, hyperlinks, comments, images/drawing anchors and sparklines.
    - Row dimensions (height, hidden flag, outline level) and styles for the newly blank inserted row; styles must be copied from a neighbouring data row.
    In short, verify and update every reference-bearing feature after insertion, or perform the insertion in Excel (or rebuild the sheet from data plus styles) so Excel adjusts references for you.
- id: xlsx-verify-01
  answer: |-
    Save to a new file (e.g. `budget_summary.xlsx` in the same folder), leaving `budget.xlsx` untouched, unless the user explicitly asked to edit in place — and keep a backup even then. Load with `load_workbook("budget.xlsx")`, `ws = wb.create_sheet("Summary")`, add the summary content, then `wb.save("budget_summary.xlsx")`.
    Checks afterwards:
    1. Reopen the saved file with `load_workbook` and confirm the sheet list contains `Summary` and all original sheets, and spot-check that original cells/formulas survived.
    2. Validate the new formulas: correct sheet names and ranges, no `#REF!`/`#NAME?`/`#VALUE!`, correct absolute/mixed references, and check that computed results match an independent Python/pandas calculation of the expected numbers. Remember openpyxl does not evaluate formulas, so cached values are blank until Excel or LibreOffice recalculates; use headless LibreOffice conversion if you need to verify evaluated values without Excel.
    3. Compare XML parts/feature counts with the original (charts, images, conditional formatting, data validations, named ranges, macros) to detect collateral loss; run `zipfile.testzip()` and parse the XML parts to ensure the package is well-formed.
    4. Check presentation: number formats, column widths, frozen header, and that the Summary sheet does not overlap existing content.
    Tell the user: the exact path of the new file, that the original was not modified, what the Summary sheet contains, that formula results will populate when opened in Excel, any features that openpyxl could not preserve, and that they should open it once in Excel to confirm recalculation and visual layout.
- id: xlsx-verify-02
  answer: |-
    Inspect the `.xlsx` as a ZIP without launching Excel: parse `xl/charts/chart*.xml`, `xl/drawings/drawing*.xml`, their `_rels/*.rels` and `[Content_Types].xml` with `ElementTree`/`lxml`, or reload the workbook with openpyxl and inspect `ws._charts` (type, grouping, series, `val`/`cat`/`tx` Reference ranges, title, axis titles, legend, anchor). For a real visual check without Excel, convert to PDF/PNG with headless LibreOffice (`soffice --headless --convert-to pdf`) and inspect the rendered page.
    Structural mistakes detectable this way:
    - Wrong series ranges, e.g. `val` missing row 7 or including the header row, `cat` pointing at A1:A6 or the wrong column; swapped `cat` and `val`.
    - Missing or duplicated series; `tx` (series title) pointing at the wrong cell or defaulting to "Series1".
    - Wrong chart type or grouping (`bar` vs `col`, `stacked` vs `clustered`), missing/incorrect axis IDs or axis titles, missing legend, wrong legend position.
    - Anchor overlaps the data range (`from.col`/`from.row` inside A1:C7) or the chart is attached to the wrong worksheet.
    - Broken relationships or missing parts (a `<c:chart>` rel pointing at a nonexistent chart part), unregistered content types, or malformed XML.
    - Cell value types that disagree with the chart reference (text values in the plotted numeric range) and absence of `<c:numCache>` (which makes some non-Excel viewers show an empty chart).
    What this cannot prove: visual legibility, label collisions, color choices, clipping, or subtle schema violations that trigger an Excel "repair" dialog.
- id: xlsx-verify-03
  answer: |-
    `old_report.xls`: legacy binary BIFF (Excel 97-2003), which openpyxl cannot read or write. Convert first with LibreOffice headless (`soffice --headless --convert-to xlsx`), Excel COM, or `xlrd` (read-only) for extraction, then edit the resulting `.xlsx`. Never just rename the extension. Warn that conversion is lossy: macros need a separate `.xlsm` conversion, and charts, formatting, print setup and old 65,536-row/256-column limits may change; the user must verify the converted copy.
    `quarterly.xlsm`: macro-enabled OOXML. openpyxl can load and save it with `keep_vba=True` (must keep the `.xlsm` extension) to retain `vbaProject.bin`, but openpyxl never executes or edits VBA and can still drop signatures, ActiveX/form controls, slicers and unsupported parts. Warn about the Excel macro security prompt, that macros do not run during the edit so cached/dynamic results may be stale, and that if macros or controls are essential the safest edit path is Excel itself (COM/UNO). Keep a backup and verify macro behaviour afterwards.
    `export.csv`: plain text with no styles, formulas, multiple sheets, column types or encoding metadata. Detect encoding (use `utf-8-sig` for BOM) and delimiter, read with `dtype=str, keep_default_na=False` to protect IDs like 007 and phone numbers, parse dates/numbers explicitly, then create a new `.xlsx` with formatting and real types. Warn that you are creating a new workbook rather than editing in place, that all types/formatting are inferred, and that cells starting with `=`, `+`, `-` or `@` can become formulas in Excel (CSV injection) so they need escaping (leading apostrophe) if from an untrusted source.
- id: xlsx-formatting-03
  answer: |-
    - Repeat the header on every page: `ws.print_title_rows = '1:1'` (use `print_title_cols` for repeating columns).
    - Fit the 6 columns onto one page wide: `ws.page_setup.orientation = 'landscape'`, `ws.page_setup.fitToWidth = 1`, `ws.page_setup.fitToHeight = 0` (0 means as many pages tall as needed), and set `ws.sheet_properties.pageSetUpPr.fitToPage = True` (create `PageSetupProperties()` first if it is `None`). Without `fitToPage = True`, Excel ignores `fitToWidth` and `fitToHeight`; leaving `fitToHeight` at its default 1 would squash the whole ledger onto a single tall page.
    - Also set `ws.print_area = 'A1:F<last_row>'` so stray formatted cells outside the ledger are not printed and do not shrink the scaling, and adjust `ws.page_margins` / `paperSize` if needed.
    Combination: `print_title_rows` fixes the missing header on page 2, while `fitToWidth=1` plus `fitToPage=True` fixes the horizontal split.
- id: xlsx-formatting-04
  answer: |-
    ```python
    from openpyxl.worksheet.datavalidation import DataValidation

    dv = DataValidation(type="list", formula1='"Travel,Meals,Supplies,Misc"',
                        allow_blank=True, showErrorMessage=True, errorStyle="stop")
    dv.error = "Choose a value from the Category list."
    ws.add_data_validation(dv)
    dv.add("D2:D5000")     # or a generous range / Table column covering future rows
    ```
    `formula1` uses a comma-separated, double-quoted literal list, and `dv.add` sets the `sqref` of cells that get the dropdown; openpyxl does not auto-expand that range when rows are appended later, so choose a wide range or an Excel Table (or extend `sqref` in the append script).
    Inline list limits: the literal `formula1` string is capped at 255 characters, so long/many options must go in a helper/hidden sheet range (e.g. `formula1="Lists!$A$2:$A$5"`, or a defined name), which also works more reliably across sheets and is easier to maintain.
    Validation does not protect against: paste or fill from other cells (can overwrite the validation rule or insert values bypassing it), values written programmatically by openpyxl/pandas/API/CSV import, blank entries if `allow_blank=True`, near-matches with stray spaces (list validation is an exact string match), disabled/ignored error alerts if `showErrorMessage` is not set to `stop`, deletion of the validation rule, or consumption by non-Excel tools. It is a UI convenience, not data security or sheet protection; pair it with a cleaning/validation step in the script that appends rows.
- id: xlsx-preserve-03
  answer: |-
    In a merged range only the top-left cell holds a value (e.g. `A1` for `A1:D1`, or `A2` for `A2:A8`); the remaining cells are `MergedCell` placeholders with `value = None` and are read-only in openpyxl (assigning a value raises an error, though their styles can exist). Styles such as borders/fills must be applied to each cell in the range.
    Problems caused by merges, especially vertical department labels in column A:
    - Reading column A gives blanks on every row except the first row of each department block, so analysis requires forward-filling; naive `dropna`/filters drop or misattribute those rows.
    - Sorting or filtering a range containing merged cells is blocked or corrupts the merges in Excel (merged cells cannot be sorted reliably, and filter results show empty labels).
    - Merged ranges are not updated by openpyxl's `insert_rows`/`delete_rows`, so appending or inserting rows can leave a merge covering the wrong rows or overlapping new data; writing into a `MergedCell` fails.
    - AutoFilter on a merged column behaves unpredictably, and formulas must reference the top-left anchor cell, not any cell in the merge.
    Best practice: keep merges only in title/header bands and repeat the department value on every data row (or use a separate unmerged key column), so the data region stays rectangular and machine-readable.
- id: xlsx-preserve-04
  answer: |-
    Do not rely on `ws.max_row` alone. First locate the Total row by scanning the label/key column (or the `=SUM(` formula) for "Total", then set `last_data_row = total_row - 1`, cross-checked as the last row above it that has a non-empty key/date value. Scanning upward from the Total row for the first row with data in a required column is robust.
    `ws.max_row` misleads because it is the highest row index present in openpyxl's cell map, including cells that are empty but carry formatting (borders, fills, number formats), leftover merged cells, data validation ranges, a stray value far below the table, or the Total row itself. So it can point past the real data (creating blank gaps or appending after the Total) and, in a sheet with trailing styled blank rows, overstate the data extent; conversely, using it without finding the Total row means you write below the Total instead of above it.
    New rows must be inserted immediately after `last_data_row` and before the Total row: `ws.insert_rows(last_data_row + 1, amount=len(new_rows))`, then write values and copy styles/number formats from a template data row (inserted rows have no styling). After inserting, update the Total row's `SUM` ranges and check chart series, conditional formatting, data validation, filter/table refs, named ranges and print area, since openpyxl does not adjust those references. An Excel Table with a totals row or performing the append in Excel avoids most of this manual fix-up.
