- id: xlsx-model-01
  answer: |
    B7 reads as None/blank. openpyxl only writes the formula text; it does not calculate it and writes no cached result. load_workbook(data_only=True) reads the cached last-calculated value from the file, which is empty because Excel never calculated it. If that second script saves, the formulas are permanently lost: data_only mode discards formulas and keeps only (here, empty) cached values, so saving overwrites B7 with a blank.
- id: xlsx-model-02
  answer: |
    Write the file with openpyxl or XlsxWriter containing real formulas (=SUM(...), SUMIF/SUMIFS etc). Then recalculate headlessly, e.g. with LibreOffice: soffice --headless --convert-to xlsx (recalculate on load) into a separate output, and read the recalculated file with openpyxl data_only=True to prove each value matches an independent Python calculation. Computing totals in Python and writing numbers fails the task because the cells are dead values: when a clerk changes an input, the "Total" does not update, there is nothing to audit in the formula bar, and the requirement "using formulas" is not met.
- id: xlsx-model-03
  answer: |
    openpyxl: can edit an existing .xlsx, can write formulas and charts, cannot create a real PivotTable. XlsxWriter: cannot edit an existing file (writes new files only), can write formulas and charts, cannot create a PivotTable. pandas.DataFrame.to_excel: cannot edit an existing file, writes values (formulas only awkwardly via an engine), cannot write charts itself (the engine might), and pivot_table() produces a static table of values, not an Excel PivotTable object with cache/refresh. None of the three creates a genuine, refreshable PivotTable; that needs Excel/LibreOffice automation (e.g. xlwings/COM) or a SUMIFS formula grid.
- id: xlsx-model-04
  answer: |
    The functions are newer than the file format / target Excel assumes, and openpyxl
    writes the formula text without calculating it.

    IFNA was added in Excel 2013, CONCAT in Excel 2016/Office 365, and MAXIFS in
    Excel 2019/Office 365. In the OOXML file format, functions introduced after
    Excel 2007 must be stored with the `_xlfn.` prefix (e.g. `_xlfn.MAXIFS`,
    `_xlfn.IFNA`, `_xlfn.CONCAT`). openpyxl does not add that prefix for you, and
    older Excel, older LibreOffice, and some viewers simply do not implement
    MAXIFS/CONCAT at all, so the cell shows #NAME? (or a raw stored error when a
    viewer recalculates). Two of the three commonly fail this way; IFNA may
    survive on modern Excel while MAXIFS/CONCAT do not.

    Fix options, in order of safety:
    1. Target the oldest Excel/LibreOffice you must support and use long-established
       equivalents: `=IF(ISNA(VLOOKUP(...)),"UNKNOWN",VLOOKUP(...))` instead of IFNA
       (or INDEX/MATCH wrapped in ISNA); `=CONCATENATE(A2,B2)` or simply `=A2&B2`
       instead of CONCAT; for MAXIFS use an array/AGGREGATE form such as
       `=AGGREGATE(14,6,D:D/(B:B="Travel"),1)` or `=MAX(IF(B:B="Travel",D:D))`
       confirmed as an array formula, or a helper column.
    2. If you must use the new functions, write them as openpyxl expects for
       post-2007 functions, e.g. `ws["A1"] = "=_xlfn.MAXIFS(D:D,B:B,\"Travel\")"`,
       and verify the file in the actual target application.
    3. Confirm the recipient's Excel version supports them before shipping.

    Other limits on function choice: openpyxl never evaluates formulas, so cells
    have no cached values until a real spreadsheet app recalculates - tools reading
    with data_only, previews, and non-Excel engines may show blanks/errors.
    Availability differs across Excel versions, LibreOffice, and Google Sheets;
    whole-column references (D:D) are also slow and can behave differently across
    engines. Choose the most compatible function that does the job, not the newest.
- id: xlsx-formulas-01
  answer: |
    SUMIF argument order: SUMIF(range, criteria, [sum_range])
    - range: the cells tested against criteria
    - criteria: value/condition to match
    - sum_range: cells to actually sum (optional; defaults to range)

    SUMIFS argument order: SUMIFS(sum_range, criteria_range1, criteria1,
    criteria_range2, criteria2, ...)
    - sum_range comes FIRST, then repeating range/criteria pairs. All criteria
      must be true (AND).

    Total of Ledger!D by category in Ledger!B for the category in A2 on the
    specific date in B1 (Ledger!A):

    =SUMIFS(Ledger!$D:$D,Ledger!$B:$B,$A2,Ledger!$A:$A,$B1)

    $A2 locks the category column (it lives on the summary sheet) and $B1 locks
    both, so the formula can be filled down/across. SUMIFS treats $B1 as an exact
    match on the date serial, provided Ledger!A and B1 are real dates, not text.
    In production prefer bounded ranges (e.g. Ledger!$D$2:$D$5000) over whole
    columns for performance. Note: SUMIF's single-criteria form puts the range
    first, which is the classic source of swapped-argument bugs when switching
    between SUMIF and SUMIFS.
- id: xlsx-formulas-02
  answer: |
    $ locks the part after it when the formula is filled/copied:

    - $A2 - column A is locked, row 2 is relative. Use when copying ACROSS
      columns (e.g. 3 month columns) but DOWN rows: the category/key stays in
      column A while the row follows the row you are on. Without $, copying one
      column right would silently point at B2, C2, ...
    - B$1 - row 1 is locked, column B is relative. Use when copying DOWN many
      rows but ACROSS columns: the month/date header in row 1 stays put while
      the column follows the month column you are copying into.
    - $B$1 - both locked. Use for a single fixed parameter (a cutoff date, a
      rate, a lookup key) that must not move in either direction when filled
      down 12 rows and across 3 month columns.

    Rule: lock whatever must NOT change for that copy direction; leave relative
    whatever must travel with the copy. If the reference should never move at
    all, lock both coordinates.

    Sheet names containing spaces (or punctuation, or starting with a digit)
    must be wrapped in single quotes in the reference:
    ='Stock Count'!A1
    ='Daily Report'!$B$2
    A name without spaces needs no quotes (Sheet1!A1). If a sheet name itself
    contains an apostrophe, double it inside the quotes, e.g. 'O''Brien Data'!A1.
- id: xlsx-formulas-03
  answer: |
   =(Counted-System)/System divides by System. When System Qty = 0 Excel returns
    #DIV/0! in that cell, and anything downstream (averages, charts, conditional
    formatting counts) inherits the error or breaks. Semantically the variance
    percentage is also undefined there: you cannot express a change relative to
    a zero baseline - it is not 0% and not infinity in any usable reporting sense.

    The cell should show an explicit "not applicable" state - blank, "-", or
    "n/a" - produced by a targeted guard on the divisor only:
    =IF(System=0,"",(Counted-System)/System)
    (If Counted=0 and System=0 some auditors prefer 0/absent, but that choice
    should be deliberate and documented, not accidental.)

    Wrapping everything in IFERROR(...,0) is a poor fix because:
    - It masks every error type, not just #DIV/0!: #REF! from a deleted row,
      #VALUE! from text in a source cell, #NAME? from a typo, and broken
      references all silently become 0.
    - 0 is a meaningful, plausible value here (zero variance, or zero quantity),
      so real faults become indistinguishable from correct zero results.
    - It corrupts downstream maths: averages and totals quietly include fake
      zeros instead of excluding/flagging the missing cases.
    - It destroys auditability - nobody can tell a guarded zero-baseline row
      from a broken formula.
    Guard the specific known condition (divisor = 0, or lookup = #N/A) with IF/
    IFNA so unexpected errors still surface loudly.
- id: xlsx-formulas-04
  answer: |
    An empty cell is treated as 0 in a numeric comparison. C2 empty is effectively
    time 0 (midnight), and midnight is not > 09:00, so the IF falls through to
    "OK". Excel does not distinguish "blank" from "00:00" in a plain > test.

    Correct precedence - test emptiness before testing the time, most severe/
    earliest condition first:

    =IF(C2="","Absent",IF(C2>Settings!$B$1,"Late",IF(D2="","No check-out","OK")))

    1. Absent: no check-in at all (C2 blank). This must come first, otherwise a
       blank is misread as an on-time midnight punch-in.
    2. Late: check-in exists and is after the Settings!B1 cutoff (09:00).
    3. No check-out: punched in (and on time) but check-out D2 is blank.
    4. OK: punched in on time and punched out.

    Note this cascade means a person who is both Late and missing check-out
    reports only "Late" - if both facts matter, use two status columns rather
    than overloading one. Lock the cutoff reference (Settings!$B$1) so filling
    the formula down does not move it.
- id: xlsx-formulas-05
  answer: |
    WRONG design - hardcode today's rows/date into the formula or paste a value:
      Daily!$B$4 = 1250.50   (typed constant, or =SUM(Expenses!D10:D17) fitted to
                              today's block of rows, or criteria "2026-10-28"
                              baked into the formula)
    It is correct only by coincidence today. Tomorrow the rows move, the date
    changes, and the cell still shows yesterday's total (or sums the wrong rows)
    with no warning. A variant of the same bug: =SUMIF(Expenses!A:A,TODAY(),...)
    which quietly changes meaning every day and cannot report a chosen past date.

    RIGHT design - drive the total off the B1 date cell referencing the log:
      =SUMIF(Expenses!$A:$A,$B$1,Expenses!$D:$D)
    (or SUMIFS if more criteria are needed). B1 is an input; change B1 and the
    total follows. The ranges cover the whole log, so new rows are included
    automatically and no row positions are assumed.

    How to test the right one is really live:
    1. Pick a different date whose total you can compute by hand/filter, put it
       in B1, and check the cell changes to that date's known total.
    2. Add a distinctive test expense (e.g. 999) on the B1 date in the log and
       confirm the total rises by exactly 999; change it to 1 and confirm again.
    3. Edit a non-matching row and confirm the total does NOT move.
    4. Inspect the formula bar / Trace Precedents: it must reference B1 and the
       log ranges, contain no typed constant total and no embedded literal date.
    If changing B1 or the log leaves the displayed number unchanged, it is a
    pasted constant or a hardcoded range, not a live formula.
- id: xlsx-formulas-06
  answer: |
    In Excel, inserting a row at row 10 - directly above the Total in D10,
    i.e. at the bottom edge of SUM(D4:D9) - expands the range. Excel's reference
    adjustment moves the Total to D11 and rewrites it to =SUM(D4:D10), so the
    new row is included. Excel maintains references intelligently on insert.

    With openpyxl, ws.insert_rows(10) is a purely structural operation: it shifts
    cell objects down (the Total cell physically moves to row 11) but it does
    NOT reliably rewrite formula text - the moved formula typically still reads
    =SUM(D4:D9), other sheets' references are untouched, and there is no
    recalculation engine at all (the stored cached value is gone/stale). The new
    row 10 is therefore silently EXCLUDED from the total even though it sits
    inside the visible block. The file looks right and sums wrong.

    Avoid the layout entirely:
    - Do not put a Total immediately below data with a range ending one row
      above it. Put totals ABOVE the data or on a separate Summary sheet driven
      by whole-range criteria: =SUM(Expenses!D:D) style formulas, or better
      =SUMIF/SUMIFS over the entire amount column, so inserting rows anywhere
      is harmless.
    - Or use a real Excel Table (ListObject) whose structured references and
      total row expand automatically when rows are added inside the table -
      but note openpyxl-created tables in a script still need the same care.
    - Leave no adjacency assumption: if a script must insert rows, have the
      script rewrite/extend the SUM range explicitly and verify by reading the
      formula back after the insert.
- id: xlsx-lookup-01
  answer: |
    Name for the EmpID in B2 from Roster!A:C (EmpID, Name, Dept):

    =VLOOKUP($B$2,Roster!$A:$C,2,FALSE)

    The fourth argument is range_lookup:
    - FALSE (or 0) = exact match: VLOOKUP scans for an exact equal key and
      returns #N/A if none exists.
    - TRUE (or 1) = approximate match: VLOOKUP assumes the first column is
      sorted ascending and returns the largest value <= the lookup key (used
      for tax-band/threshold tables).

    If omitted, range_lookup defaults to TRUE. On an unsorted ID list that
    silently returns the WRONG employee's name (or #N/A) instead of an exact
    match or an honest #N/A - the most dangerous kind of error because the
    sheet looks plausible.

    INDEX/MATCH equivalent:
    =INDEX(Roster!$B:$B,MATCH($B$2,Roster!$A:$A,0))

    Reasons to prefer INDEX/MATCH: it can return a column to the LEFT of the
    key column (VLOOKUP cannot); it does not depend on a fragile column index
    (inserting a column in Roster does not silently fetch the wrong field);
    and MATCH(key,range,0) makes the exact-match requirement explicit.
- id: xlsx-lookup-02
  answer: |
    Build the chain so each dependent column first asks "did the lookup succeed?"
    and degrades to blank, never to arithmetic on text or an error:

    1. Terms lookup column (helper or embedded): pull payment terms from
       Customers, mapped to UNKNOWN when missing:
       =IFNA(INDEX(Customers!$C:$C,MATCH($A2,Customers!$A:$A,0)),"UNKNOWN")
    2. Due Date must not compute OrderDate + "UNKNOWN" (that is #VALUE!):
       =IF($Terms2="UNKNOWN","",$OrderDate2+$Terms2)
       (Form textbook form: wrap the whole lookup+date expression in IFNA and
       return "" on failure.)
    3. Days Overdue must not subtract from a blank/text due date:
       =IF($Due2="","",MAX(0,$AsOf-$Due2))

    Result: missing customers show UNKNOWN in the lookup column, blank Due Date
    and blank Days Overdue, and no errors propagate or poison column totals.

    IFNA vs IFERROR:
    - IFNA(value_if_na) catches ONLY #N/A - exactly the "not found" error a
      lookup produces - and lets every other error (#VALUE!, #REF!, #DIV/0!)
      show through loudly. Use it when you specifically mean "not found".
    - IFERROR(value_if_error) catches ALL errors indiscriminately. It would
      also convert a broken date, a deleted column, or a typo into ""/UNKNOWN,
      hiding real defects. IFERROR is appropriate only for a final display
      cell where any failure should be blank; for lookup chains IFNA is the
      precise, auditable choice.
- id: xlsx-lookup-03
  answer: |
    VLOOKUP/MATCH exact match compares both value AND type/identity. These pairs
    are not equal in Excel even though they look identical on screen:
    - "007" (text) vs 7 (number): the text value "007" does not equal numeric 7,
      and numeric 7 does not equal text "7". Leading zeros usually mean one side
      was stored as text.
    - "C001 " (trailing space) vs "C001": the trailing space is part of the
      string, LENGTH is 5 vs 4, so no exact match. Same class of problem:
      non-breaking spaces (CHAR(160)), invisible characters from copy/paste,
      and case/format quirks in some engines.

    Diagnose:
    - =TYPE(cell) (16 = text, 1 = number), =LEN(cell), =ISTEXT(cell) on both
      sheets' key cells; compare with =EXACT(a,b).
    - Look at alignment: numbers right-align by default, text left-aligns - a
      quick visual tell that one side is text.
    - Helper check: =LEN(TRIM(A2)) vs =LEN(A2) reveals hidden spaces.

    Fix - normalise BOTH sides to a common key, ideally in helper columns so
    source data is untouched:
    - Text IDs: =TRIM(CLEAN(SUBSTITUTE(A2,CHAR(160)," "))) for stray spaces.
    - Numeric IDs stored as text: =VALUE(A2) or =--A2; conversely force numbers
      to a canonical text form: =TEXT(A2,"000") to restore "007".
    - Then VLOOKUP/INDEX+MATCH on the normalised key columns.
    Best practice is to fix the source (store IDs consistently typed, trimmed,
    no padding) rather than papering over it in every formula.
- id: xlsx-dates-01
  answer: |
    Excel stores dates as serial numbers: days since the epoch (30 Dec 1899 in
    the modern 1900 system, which carries the historic fictitious 29 Feb 1900),
    and time-of-day as the fractional part of the day. So 1 = 1 Jan 1900-ish,
    0.5 = noon, 0.375 = 09:00. A cell displays a date only because its number
    format says so; underneath it is just a number you can add/subtract.

    Writing the STRING "2026-10-28" with openpyxl stores text, not a serial.
    Later breakage:
    - SUMIFS/COUNTIF with a real date-cell criterion will not match the text
      (text "2026-10-28" <> serial 46323), so totals by date come back 0.
    - Sorting becomes lexicographic text order rather than chronological
      (mostly coinciding for ISO strings, but mixed strings/dates interleave
      wrongly, and text sorts after numbers).
    - Subtracting dates ("days between") or adding terms errors with #VALUE!
      or silently ignores the text in SUM/AVERAGE.
    - Functions like EOMONTH, WEEKDAY, DATEDIF may coerce inconsistently
      across engines.
    Fix with a real date object and an explicit format:
      from datetime import date
      ws["A2"] = date(2026,10,28)
      ws["A2"].number_format = "yyyy-mm-dd"
    (datetime.datetime works too, and preserves a time-of-day fraction.)
    Never write the ISO string when you mean a date; if you write the raw
    serial 46323 as a number, you must also set a date number_format.

    A date column shows 46323 because the underlying serial is correct but the
    cell's number_format is General/Number instead of a date format - Excel is
    showing the raw days-since-epoch value. 46323 is 2026-10-28. Reformatting
    the cell as yyyy-mm-dd fixes the display without changing the value.
- id: xlsx-dates-02
  answer: |
    Hours = (Check-out - Check-in) expressed in hours (fraction of a day x 24),
    two decimals, blank if either punch is missing:

    =IF(OR($C2="",$D2=""),"",ROUND(($D2-$C2)*24,2))

    Set the cell number format to 0.00 (ROUND gives the stored value, the
    format gives the display). The OR blank check must come first so a missing
    punch yields blank, not a bogus negative/zero duration.

    Night shift 22:00 -> 06:00: naively (06:00 - 22:00) is negative
    (-0.6667 day = -16 hours) because the check-out clock time is earlier than
    check-in. The shift crosses midnight, so add one day when check-out is
    before check-in:

    =IF(OR($C2="",$D2=""),"",ROUND(($D2-$C2+IF($D2<$C2,1,0))*24,2))

    That yields 8.00 hours. Equivalent: =MOD($D2-$C2,1)*24, but MOD silently
    wraps shifts longer than 24h, so the explicit IF is safer and clearer.
    If check-in/check-out are full datetimes (with dates) rather than pure
    times, no adjustment is needed - the date parts carry the crossing.
- id: xlsx-dates-03
  answer: |
    Times are stored as binary fractions of a day (09:00 = 0.375). Binary
    floating point cannot represent most decimal times exactly, and check-in
    values produced by import, arithmetic, or datetime subtraction routinely
    carry tiny errors like 08:59:59.999999 or 09:00:00.000001. Excel displays
    times rounded to the second/minute, so the error is invisible, but a raw
    > comparison uses the unrounded value: an employee at "09:00" can compare
    greater than TIME(9,0,0) on one row and not another, hence "flagged only
    sometimes". Duplicating the cutoff as both a typed 0.375 and TIME(9,0,0)
    makes it worse - two sources that can drift, and other rows may contain
    a datetime (date + time) rather than a pure time, which is always > a
    bare time-of-day cutoff.

    Make the comparison robust:
    1. Single source of truth: put the cutoff in ONE settings cell (e.g.
       Settings!$B$1) and reference it locked everywhere. Never retype 0.375
       or TIME(9,0,0) per formula.
    2. Round to the precision the business means before comparing, e.g. to
       the nearest minute:
       =ROUND($C2*1440,0) > ROUND(Settings!$B$1*1440,0)
       or compare with a small tolerance:
       $C2 > Settings!$B$1 + TIME(0,0,1)   (1-second grace)
       or =ROUND($C2-Settings!$B$1,5) > 0.
    3. Define the boundary explicitly: "after 09:00" means strictly greater,
       so exactly 09:00:00 (after rounding) is NOT late. State that in the
       sheet documentation so the boundary is a decision, not an accident.
- id: xlsx-dates-04
  answer: |
    Due Date = Order Date + payment term in days:
    =IF(OR($OrderDate2="",$Terms2=""),"",$OrderDate2+$Terms2)
    Dates are serials, so adding days is plain addition; format as a date.
    (If the term comes from a customer lookup, guard it as in the lookup-chain
    pattern so a missing customer yields blank, not an error.)

    Days Overdue, as of a reference date in e.g. $B$1, for unpaid orders:
    =IF($Due2="","",MAX(0,$B$1-$Due2))

    Precisely when an order is overdue: when it is still unpaid AND the
    as-of date is strictly after the due date ($B$1 > Due). On the due date
    itself it is not yet overdue (0 days); the first overdue day is due+1
    (1 day overdue). If a Paid Date exists, an order paid on or before its
    due date is never overdue, and one paid late is overdue only up to its
    payment date - so use MIN(as-of, paid-date) as the effective end date
    where payment data exists.

    Why not TODAY(): TODAY() is volatile - the workbook changes its answers
    every time it is opened/recalculated. A month-end report reopened next
    week would silently show different overdue figures, making audit,
    reruns, and dispute resolution irreproducible, and tests non-deterministic.
    Use an explicit, labelled "As of" input cell ($B$1) that the preparer sets
    (defaulting it from TODAY() at preparation time is fine if it is then a
    fixed value). Overhead dashboards that are meant to be live may use
    TODAY(), but a report of record must carry its as-of date as data.
- id: xlsx-charts-01
  answer: |
    - Share of the day's expenses by category: pie (or doughnut) chart. A pie
      is acceptable here because it is a single whole split into a handful of
      categories totalling 100% - exactly what a pie shows. For many categories
      a 100% stacked bar is clearer.
    - Budget vs actual per category: clustered column (or bar) chart, two
      series (Budget, Actual) grouped by category. You need to compare pairs
      of magnitudes per category, which a pie cannot represent.
    - Attendance rate per day over a month: line chart (points connected in
      date order). The x-axis is continuous time and the story is trend/movement,
      which is what lines emphasise. (Columns also work; a line reads better
      for a daily rate over 30 points.)
    - Ranking of 10 reps: sorted horizontal bar chart, descending, longest bar
      on top. Horizontal bars accommodate long rep names and make rank/order
      instantly readable.

    Pie is the wrong choice when there are many categories, values are similar
    in size (angles are hard to distinguish), values can be negative, there are
    two measures to compare (budget vs actual), or the message is ranking or
    trend - e.g. never pie-chart the 10 reps' ranking or budget vs actual.
- id: xlsx-charts-02
  answer: |
    Reference(ws, min_col=2, min_row=2, max_row=8) includes row 8 - the Total
    row - as if it were a seventh category. The Total equals the sum of rows
    2-7, so it claims roughly 50% of the pie (total / (categories + total)),
    a giant bogus slice labelled "Total", while every real category is squeezed
    into the remaining half at half its true share. The slices still sum to
    100% of the chart because Excel normalises, so the chart looks finished
    and is completely wrong.

    Correct range: only the category rows:
    Reference(ws, min_col=2, min_row=2, max_row=7)
    with categories from A2:A7, and the header used via titles_from_data
    starting at row 1 if you want the series title.

    A category with 0 spend contributes a 0-degree slice: no visible wedge,
    but (in Excel) its legend entry/label may still appear with 0 or 0%.
    Keep the row in the table for completeness (the chart data and the table
    stay aligned) but expect no slice; if the zero category is noise, exclude
    it from the chart range deliberately rather than letting it sit in the
    legend unexplained. Never "fix" a zero by including the Total row.
- id: xlsx-charts-03
  answer: |
    Steps (Summary sheet, header row 1, categories A2:A7, Spent in col B,
    Budget in col C), clustered columns placed clear of the table:

      from openpyxl.chart import BarChart, Reference

      chart = BarChart()
      chart.type = "col"
      chart.grouping = "clustered"
      chart.style = 10
      chart.title = "Budget vs Actual by Category"
      chart.y_axis.title = "Amount"
      chart.x_axis.title = "Category"

      data = Reference(ws, min_col=2, min_row=1, max_col=3, max_row=7)
      cats = Reference(ws, min_col=1, min_row=2, max_row=7)
      chart.add_data(data, titles_from_data=True)  # series titles from B1, C1
      chart.set_categories(cats)
      chart.shape = 4
      chart.legend.position = "b"
      chart.height = 8
      chart.width = 15

      ws.add_chart(chart, "A10")   # below the table (rows 1-8), not covering it

    titles_from_data=True makes row 1 the series names ("Spent"/"Budget") so
    the legend labels come from the sheet, not Series1/Series2. Anchor "A10"
    (or E2 with a suitable width) places the chart beside/below the data
    instead of over cells A1:C8; set height/width deliberately because the
    default size frequently covers the table.

    Two things that commonly go wrong in the rendered file:
    1. Wrong data orientation / categories treated as a series: if titles or
       from_rows are mishandled, categories appear as data series, the legend
       shows dates/names, or every category gets its own series. This happens
       when min_col/min_row/max boundaries or titles_from_data are wrong, or
       when the Total row is swept into the range.
    2. Chart exists but renders blank/mislabelled in some viewers: openpyxl
       writes chart definitions without cached computed values, so Excel
       builds the chart on open but LibreOffice/Google viewers and previewers
       may show an empty chart, missing axis titles, or default Series1 names
       until recalculated. Always open the saved file in the target app to
       verify, and check nothing covers the source table.
- id: xlsx-summary-01
  answer: |
    openpyxl does not provide a reliable, fully supported way to create a genuine Excel PivotTable with pivot cache, fields, grouping, refresh behaviour, and cache records from scratch. Its pivot classes are mainly for reading or preserving existing pivot definitions, and building a valid cache by hand is complex and error-prone.

    Options to offer the user:
    1. Formula-based summary (recommended with openpyxl): build a Region x Month grid using SUMIFS formulas referencing Data. It updates when Data values change, is portable to older Excel, and the formulas are inspectable. It is not a PivotTable: users cannot drag fields, refresh, drill down, or change layout interactively.
    2. Static values written by Python (e.g. computed with pandas pivot_table and written as values): looks like the requested pivot and is simple, but it is a snapshot. It will NOT update when Data changes unless regenerated. Tell the user this clearly.
    3. Create a real PivotTable outside openpyxl: in Excel manually, via Excel/VBA automation (COM on Windows), or sometimes via LibreOffice automation. openpyxl can then pass the file through, but round-tripping may still damage pivot caches/features. Tell the user this needs Excel/LibreOffice and verification.
    4. Attempt openpyxl pivot-cache objects: warn that Excel may reject, ignore, or require refresh/repair, and cache records must exactly match Data. Not recommended for an unseen workbook.

    In every case, state whether the result is live formulas, static snapshot, or a native PivotTable, and whether it refreshes automatically.
- id: xlsx-summary-02
  answer: |
    Assume the summary grid has the corner in A1, months across row 1 (B1, C1, ...), regions down column A (A2, A3, ...), and the first body cell is B2.

    Top-left body cell B2 (copy across and down):
    =SUMIFS(Data!$F:$F,Data!$C:$C,$A2,Data!$B:$B,B$1)

    Row total for a region, e.g. in the totals column after the last month (say E2):
    =SUM(B2:D2)
    or directly from Data: =SUMIF(Data!$C:$C,$A2,Data!$F:$F)

    Column total for a month, e.g. B6 under the last region (say regions end at row 5):
    =SUM(B2:B5)
    or directly from Data: =SUMIF(Data!$B:$B,B$1,Data!$F:$F)

    Grand total at the intersection of the totals row/column, e.g. E6:
    =SUM(E2:E5)   (equals =SUM(B6:D6) and should equal =SUM(Data!$F:$F) if Amount is numeric throughout)

    Note: whole-column references work in modern and older Excel for SUMIFS/SUMIF, but the totals in the grid sum the already-computed body. Text-stored amounts in Data!F:F will be ignored by SUMIFS until cleaned to numbers.
- id: xlsx-summary-03
  answer: |
    Use a helper column per rep, then rank with a tie-breaker.

    1. Unique rep list (one row per rep; this list itself may be typed/pasted values, because without UNIQUE/Dedupe formulas you cannot reliably derive a unique list with plain old formulas).
    2. Total per rep in e.g. column B: =SUMIF(sales_rep_range, $A2, amount_range)
    3. Tie-broken rank in e.g. column C: =RANK($B2,$B:$B,0)+COUNTIF($B$2:$B2,$B2)-1
       This gives 1, 2, 3, ... uniquely even when totals tie: the first tied rep gets the rank, the next gets rank+1, etc.
    4. Top-3 table:
       Rank shown 1,2,3 (values, or =ROW()-1 etc.).
       Rep name formula: =INDEX($A:$A,MATCH($D2,$C:$C,0)) where D2 is 1/2/3.
       Total formula: =INDEX($B:$B,MATCH($D2,$C:$C,0)) or simply =LARGE($B:$B,$D2) for the amount.

    Tie problem without the tie-breaker: RANK gives tied reps the same rank and skips the next rank(s) (1,1,3), so MATCH(2,...) finds nobody and #2 either errors or repeats the first tied rep, while LARGE(...,2) returns the same tied total twice under possibly the wrong name. INDEX/MATCH on raw totals always returns the first match for a duplicated total. The COUNTIF expanding-range tie-breaker makes ranks unique so INDEX/MATCH returns each tied rep once, in list order.

    Formulas vs values: rep totals, ranks, top-3 names and top-3 totals can ALL be formulas as above. What usually must be values/typed is the initial unique rep list (unless you build it by tedious helper-column first-occurrence formulas) and any threshold choice.
- id: xlsx-cleanup-01
  answer: |
    Detect by type first, not by appearance: in Python check isinstance(cell.value, str) (or in Excel =ISTEXT(cell)); numeric cells are int/float/datetime, text cells are str even if they look numeric. Then inspect the raw string before converting.

    Amounts:
    - Strip whitespace, remove currency prefix/suffix such as "RM", remove thousands commas and currency symbols, then convert: Python float(cleaned) / pd.to_numeric(errors='coerce'); Excel VALUE(SUBSTITUTE(...)) / TEXT-to-Columns / --cell tricks. Decide a rule for negatives in brackets/parentheses if present and for blank/dash = missing, not zero, unless told otherwise.
    - Flag anything that still fails to parse instead of silently coercing to 0/NaN without reporting.

    Dates:
    - Try explicit formats: "%Y-%m-%d" for 2026-10-01 and "%d %b %Y" for 01 Oct 2026 (pd.to_datetime with format='mixed' / errors='coerce' in pandas). Excel DATEVALUE is locale-dependent and DMY/MDY ambiguous for e.g. 01/10/2026, so prefer explicit parsing.
    - Write back real datetime/date values with a date number format; convert amounts to real numbers with a money/number format. Do not leave converted values as text.

    Invisible/problem characters to watch for:
    - Non-breaking space U+00A0 (common in exports; plain strip()/trim may leave or behave unexpectedly), regular spaces inside the number.
    - Zero-width space U+200B, zero-width no-break/BOM U+FEFF at the start, soft hyphen.
    - Tab/carriage-return/newline padding, non-breaking hyphen, smart quotes, thin space U+2009, ideographic space U+3000.
    - Currency/letter prefixes ("RM "), trailing "%", commas as thousand vs decimal separators depending on locale.
    Clean by normalising such characters (e.g. replace \xa0 and other unicode spaces with a normal space, then strip; remove \ufeff/\u200b) before parsing, and report unparseable leftovers.
- id: xlsx-cleanup-02
  answer: |
    1. Work on a COPY: duplicate the sheet/workbook or save a copy first; never modify the original. Keep the original untouched for audit/undo.
    2. Normalise FIRST, on the copy: trim whitespace (including non-breaking spaces), standardise case consistently, convert text numbers/dates to real values, standardise category spellings — using the same normalisation for the key columns that define a duplicate. De-duplicating before normalising misses pairs like "BEN LIM" vs "ben lim ", "Ops" vs " ops", amount "75" (text) vs 75, or the same date in two text formats.
    3. Decide the duplicate key: which columns must match (exact ID if present, else the agreed combination of name/date/amount etc.). De-duplicate on that key.
    4. Which rows survive: keep the FIRST occurrence in original order (stable keep-first), unless a rule says keep the most complete/latest row. State the rule used. Quarantine/report removed rows and any conflicting values within a duplicate group rather than silently discarding differing data.
    5. Write the result to a new sheet/file and report rows before/after and how many were removed.

    Hiding duplicate rows (row hidden, or filtering them out) is not acceptable: the rows still exist, so they still feed SUM/COUNTA totals, exports, charts, downstream merges and audits; hidden rows reappear when filters are cleared; and a reader cannot tell what was removed. De-duplication must actually remove (on the copy) the duplicate rows. Also note Excel's Remove Duplicates keeps first occurrence and operates in place — another reason to copy first.
- id: xlsx-cleanup-03
  answer: |
    str.title() blindly capitalises the first letter after every non-letter and lowercases the rest, so it mangles real names: "McDonald" -> "Mcdonald", "O'BRIEN" -> "O'Brien" only by luck but "MACDONALD" -> "Macdonald", "van der Berg" -> "Van Der Berg", "AL-SAUD" -> "Al-Saud", hyphenated/apostrophe names, names with particles (bin, al-, van, de), and acronyms/initials ("J. R. SMITH" etc.). It also cannot know the correct casing that was never in the data.

    Departments: "ops", " Ops", "HR", "hr" must map to canonical labels, e.g. Ops and HR (all-caps acronym preserved). title() would turn "HR" into "Hr" — wrong.

    Normalise by canonical mapping, not by title():
    - Departments: build a dictionary keyed by stripped, casefolded value: {"ops": "Ops", "hr": "HR", "finance": "Finance", ...}; add unknown values to the report instead of guessing.
    - Names: strip/collapse whitespace, then look up casefolded full name in a known-name dictionary with the correct spelling/casing ({"ben lim": "Ben Lim", "daniel wong": "Daniel Wong"}). For names not in the dictionary, flag them for human confirmation; a cautious fallback (first letter of each token upper, rest lower) is acceptable only if reported as unverified. Never claim title() recovered the true casing of Mc-/O'/particles/acronyms.
    The rule: casefold/trim for MATCHING, dictionary for DISPLAY. Report unmapped values.
- id: xlsx-cleanup-04
  answer: |
    Damage on load-save:
    - IDs 007, 010: pd.read_csv infers integers, so 007 -> 7 and 010 -> 10; leading zeros are lost, and a later join/sort against systems expecting zero-padded IDs fails or collides.
    - Phone numbers: leading zero lost (012-... -> 12...), long numbers may be read as float and corrupted into scientific notation / lost precision, "+" country codes and formatting may break.
    - UTF-8 BOM: if read with default encoding, the BOM (U+FEFF) glues onto the first column name, giving "\ufeffid" instead of "id", breaking column references.
    - Other inferred damage: codes like "00123" becoming numbers, dates becoming datetime strings in unexpected formats, empty strings becoming NaN.

    Prevention:
    - Read identifiers as text: pd.read_csv(..., dtype=str, keep_default_na=False) for ID/phone/code columns (or dtype={'id': str, 'phone': str}), so leading zeros and "+" are preserved literally.
    - Read with encoding='utf-8-sig' to strip the BOM.
    - When writing with openpyxl, write those values as strings and set number_format='@' (text) on those cells so Excel does not re-numericise them; keep phone numbers as text, never as numbers.
    - Only convert columns that are truly quantities to numeric (pd.to_numeric) and dates to dates; verify a sample of IDs/phones round-trips unchanged after saving.
- id: xlsx-formatting-01
  answer: |
    In openpyxl:
    - Header style: Font(bold=True, color=...), PatternFill(solid fill colour), Alignment(horizontal='center', vertical='center', wrap_text=True), thin Border on header cells.
    - Frozen header: ws.freeze_panes = 'A2' (freeze row 1).
    - Filter buttons: ws.auto_filter.ref = ws.dimensions (exact header-to-data range).
    - Date format: cell.number_format = 'yyyy-mm-dd' (or chosen format) on real date values.
    - Money format: '#,##0.00' or accounting '_(* #,##0.00_);_(* (#,##0.00);_(* "-"??_);_(@_)' on real numeric values.
    - Column widths: ws.column_dimensions['A'].width = <approx characters>; set per column based on longest header/value.

    What openpyxl cannot do automatically here:
    - Auto-fit column width to content: there is no auto-fit; width must be estimated by you from string lengths (and font/rendering makes it approximate). It also does not auto-fit row heights reliably.
    - It styles stored values only; number formats do not convert text to numbers/dates — values must already be numeric/date typed.
    - Print preview fidelity, exact rendering of fonts, and automatic recalculation are Excel's job; openpyxl writes the format codes, Excel renders them.

    Percent values: store the fraction, not the displayed percent: 0.15 with number_format '0.0%' displays "15.0%". Storing 15 with a % format displays "1500%". Likewise money/dates must be stored as numbers/datetimes with a format, not as pre-formatted strings like "15%" or "RM 45.00".
- id: xlsx-formatting-02
  answer: |
    Use conditional formatting with a formula rule over the whole data range, e.g. for range A2:F100:
    from openpyxl.formatting.rule import FormulaRule
    ws.conditional_formatting.add('A2:F100', FormulaRule(formula=['$G2="Investigate"'], fill=PatternFill(...red...)))
    where column G is the flag column (adjust to the actual flag column; lock the column, leave the row relative so it applies per row). Use CellIsRule '= "Investigate"' if flagging single cells, or a formula rule for row-wise highlighting.

    Why static red fill in Python is wrong: a fill written by openpyxl is a permanent cell style. When tomorrow's numbers are pasted in — especially if the paste overwrites formatting, or the flag changes back to OK, or a new row is added — the cell stays red (false alarm) or a newly flagged row is not red (missed alarm). Conditional formatting is live: Excel re-evaluates the rule against the current flag value every time values change, so pasted-in new figures are flagged correctly automatically. Static fills also cannot respond to a user editing the flag cell.
- id: xlsx-preserve-01
  answer: |
    load_workbook -> edit -> save is a round-trip through openpyxl's object model, NOT a byte-preserving edit. Risks:
    - Macros: a .xlsm saved without keep_vba=True LOSES all VBA macros. Even with keep_vba=True, macros are preserved as a binary blob but are not executed/tested by openpyxl, and any VBA project changes are impossible.
    - Charts, images, pivot tables/caches, sparklines, slicers/timelines, data validations, conditional formatting, defined names: many are preserved imperfectly or dropped/altered depending on version; pivot caches in particular may become stale or be rebuilt incorrectly, charts may lose series formatting or become static. External links may break or be dropped; some formatting/features (e.g. certain conditional-format rules, threaded comments, newer Excel features) are lost silently.
    - Cached formula results: openpyxl-written formulas have no cached values until Excel recalculates, so other tools reading data_only see None.
    - Merged cells, print settings, panes and array formulas can shift or be normalised.

    Protection:
    1. Back up first; always edit a COPY and save to a new filename; never overwrite the colleague's original until verified.
    2. For .xlsm use load_workbook(..., keep_vba=True) and save as .xlsm; warn the user macros are carried, not run.
    3. Minimise edits; avoid touching sheets/objects you don't need to.
    4. After saving, verify: reopen, check sheets/names/charts/dropdowns/highlighting still present, open in Excel/LibreOffice to confirm no repair prompt, compare key totals.
    5. Tell the user plainly: "openpyxl rewrites the file; complex features — macros, pivots, some charts — may be lost or altered. If the workbook is macro/pivot-heavy, adding one row manually in Excel, or via Excel/LibreOffice automation, is safer." Offer that safer route for high-risk files.
- id: xlsx-preserve-02
  answer: |
    ws.insert_rows(10) shifts cells down in that worksheet and updates some merged ranges and formulas it moves, but openpyxl does NOT reliably update external/dependent references. You must check and fix by hand:
    - Formulas elsewhere that reference the shifted/inserted area: formulas on OTHER sheets pointing at rows >=10, formulas in cells that were not moved, 3D/chart references, and cross-workbook links — their row numbers are not rewritten.
    - The SUM/Total formula itself: if the Total row's =SUM(A2:A9) range does not automatically expand to include the inserted row (behaviour depends on where the formula sat and version), rewrite it to include the new row, e.g. =SUBTOTAL(109,A2:A10) or =SUM(A2:A10), and confirm the total is below the new entry.
    - Named ranges / defined names pointing at shifted rows (Print_Titles, print area, lookup ranges, dynamic OFFSET/COUNTA ranges).
    - Charts: series value/category references and anchored positions.
    - Tables (ListObject) ranges, structured references and their totals row.
    - Data validations and conditional formatting ranges (their sqref ranges are not reliably shifted/extended).
    - Auto-filter ref, freeze panes offset effect, merged-cell ranges spanning the insertion, hyperlinks, comments/notes anchors, data bars/icon sets, sparklines.
    - Pivot caches/tables based on the sheet (they will not know about the new row; refresh needed in Excel).
    - Any VBA/macro code or other-workbook references to those cells.
    Practical rule: after insert_rows, reload and inspect formulas, defined names, validations, CF, tables, charts and filter/print ranges; fix references manually, and verify the Total covers the new row. When in doubt, writing the new row into the row directly above Total and fixing the Total range by hand is safer than trusting insert_rows everywhere.
- id: xlsx-verify-01
  answer: |
    Where to save: do NOT overwrite budget.xlsx in place. Save the result as a NEW file (e.g. budget_with_summary.xlsx) in the same folder (or the path the user specified), leaving the original untouched, and tell the user the exact filename/path.

    Checks afterwards:
    - Reopen the saved file with load_workbook: confirm the Summary sheet exists with the expected name, expected cells/formulas are present, original sheets/data unchanged in row/column counts and sample values.
    - Recalculate/verify totals independently (compute expected sums in Python and compare to the formula logic; open in LibreOffice headless to force calculation and read back values if available, since openpyxl formulas have no cached values).
    - Check for errors: #REF!, #VALUE!, #NAME?, broken references, text-numbers ignored by SUM, and that ranges cover all data rows.
    - Check dimensions/print/freeze/filter if relevant, and that no original formatting/features were obviously stripped.

    What to tell the user: the new file's path/name; that the original was not overwritten; what was added to Summary (sheet name, ranges, whether values are formulas or static); any assumptions (e.g. which columns/rows, text amounts cleaned or not); verification performed and its result; and any caveat — e.g. "formulas will calculate when opened in Excel; values show after recalculation" or anything that could not be verified. If verification fails, say so rather than claiming success.
- id: xlsx-verify-02
  answer: |
    Without opening Excel:
    1. Reload the workbook with load_workbook and inspect the chart objects: ws._charts, each chart's type, title (chart.title), axis titles (x_axis.title/y_axis.title), and each series (series.val.numRef.f, series.cat.numRef/strRef.f, series.tx title reference).
    2. Unzip the .xlsx (it is a zip) and inspect xl/charts/chart1.xml directly for series formulas and titles; validate those references point at existing sheets/ranges with the right dimensions.
    3. Optionally render: use LibreOffice headless (soffice --headless --convert-to pdf/png) to produce an image/PDF and inspect it, or convert values with data_only after a LibreOffice recalc.
    4. Cross-check the referenced ranges in Python: do the cells exist, are they numeric for values and labels for categories, how many points?

    Structural mistakes detectable this way:
    - Wrong or swapped references: values range pointing at labels/text, categories pointing at the numeric column, series referencing a missing/renamed sheet (#REF!-style broken refs in the XML).
    - Off-by-one ranges: header row included as data or first data row excluded; range length != number of categories.
    - Title/axis titles missing, pointing at empty cells, or series titles wrong (Series1 instead of the header cell).
    - Chart added to the wrong sheet, anchored off-sheet/overlapping wrongly, zero or duplicate series, bar/line type mismatched to data.
    - Data range includes the Total row, blanks-as-zero, or text-stored numbers that plot as zero.
    It cannot fully prove visual rendering (colours, label overlap, axis scaling as Excel draws it) — that still needs a render or Excel.
- id: xlsx-verify-03
  answer: |
    old_report.xls (legacy BIFF, Excel 97-2003):
    - openpyxl CANNOT read or write .xls at all (xlsx/xlsm only). Convert first with LibreOffice (soffice --headless --convert-to xlsx) or xlrd for reading values only, then edit the .xlsx copy.
    - Warn: conversion can lose formatting, macros (xls may contain them and they will not survive), charts fidelity, and very old features; check the converted file before editing.

    quarterly.xlsm (macro-enabled):
    - Load with load_workbook(path, keep_vba=True) and save back as .xlsm, otherwise macros are silently deleted.
    - Warn: macros are preserved as-is but never executed or tested by openpyxl; macro-dependent cells may show stale/no cached values until opened in Excel with macros enabled; enabling macros is a security decision — do not enable unknown macros, and verify the file opens without repair prompts. If the task needs macro logic changed, that must be done in Excel/VBA editor, not openpyxl.

    export.csv (plain text):
    - No sheets, formulas, formatting, types or multiple tables. Read with the csv module/pandas specifying encoding (utf-8-sig for BOM), delimiter, and dtype=str for ID/phone-like columns to avoid leading-zero loss; infer dates/numbers deliberately, not by default.
    - Warn: converting to .xlsx creates a new workbook; original CSV formatting/formulas (none) and any quoting/encoding quirks must be checked; wide/long fields and leading zeros need text formatting in xlsx. Save edits to a .xlsx (or back to CSV if the user needs CSV) and state which.

    In all three: work on a copy, keep the original, and verify the output opens correctly.
- id: xlsx-formatting-03
  answer: |
    Set repeating rows and fit-to-page in openpyxl:
    - Repeat header on every page: ws.print_title_rows = '1:1' (or '1:2' for two header rows). This is the setting that puts the header on page 2+.
    - Fit width: ws.page_setup.fitToWidth = 1 and fitToHeight = 0 (0 = as many pages tall as needed), ws.page_setup.orientation = 'landscape' if needed, and paper size as appropriate.
    - CRITICAL companion setting: ws.sheet_properties.pageSetUpPr.fitToPage = True. Without fitToPage=True, fitToWidth/fitToHeight are ignored by Excel and the sheet still prints at 100% across multiple pages. "Fit to one page wide" needs fitToPage=True in addition to fitToWidth=1.
    - Optionally set ws.print_area to the ledger range, narrow margins (ws.page_margins), and check scaling: fit-to-width shrinks to fit, so also confirm the resulting scale is legible (very wide sheets can shrink unreadably — then reduce columns or accept small font).

    Verify by converting headlessly with LibreOffice to PDF and checking the header repeats and width fits one page.
- id: xlsx-formatting-04
  answer: |
    With openpyxl DataValidation:
    from openpyxl.worksheet.datavalidation import DataValidation
    dv = DataValidation(type="list", formula1='"Travel,Meals,Supplies,Misc"', allow_blank=True)
    dv.error = 'Please choose Travel, Meals, Supplies or Misc'; dv.errorTitle = 'Invalid category'
    dv.prompt = 'Choose a category'; dv.promptTitle = 'Category'; dv.showDropDown = False; dv.showErrorMessage = True
    ws.add_data_validation(dv)
    dv.add('B2:B1000')   # apply to a generous pre-extended range

    Why the wide range: validation in xlsx applies only to the cells/ranges you specify. Rows typed later get the dropdown only if they fall inside a validated range, so extend the range well beyond current data (e.g. to row 1000 or 10000) — or apply validation to whole-column style ranges supported by your target Excel — and re-apply when the log grows past it. There is no "auto-apply to future rows" in the file format beyond covering those cells.

    Inline-list limits: the list string in formula1 is limited to 255 characters total in Excel (including quotes/commas), and inline lists cannot contain commas inside items. For longer lists or lists needing commas, put the categories in cells on a (possibly hidden) Categories sheet, name the range (e.g. CategoryList), and use formula1='=CategoryList' / '=$Categories.$A$2:$A$5'.

    What validation does NOT protect against: pasting values over a cell (paste bypasses validation), importing/script-writing values, editing via another program, or typing invalid entries if showErrorMessage is off. It also does not stop blank entries unless allow_blank=False (and even then paste/import bypass). It is a UI guardrail, not data integrity — downstream checks (or formulas that flag invalid categories) are still needed for dirty input.
- id: xlsx-preserve-03
  answer: |
    Merged cells: only the TOP-LEFT cell of a merge holds the value and is writable. Every other cell in the merge becomes a MergedCell: reading it gives None/blank, and writing to it in openpyxl raises AttributeError ("MergedCell object attribute 'value' is read-only"). The value does not repeat across the merged range.

    Problems this causes programmatically:
    - Reading: a merged department label in column A shows the label only on the first row of each block and blanks below, so pandas/Excel reads see missing values for most rows; merged title A1:D1 leaves B1:D1 empty. This breaks joins/group-bys unless you forward-fill/unmerge first (on a copy).
    - Sorting/filtering: Excel sorts/filters merged blocks as units or refuses/garbles them; sorting can scramble which rows the label attaches to, filters return unpredictable blocks (a merged cell spanning rows included/excluded together), and sorting data under a merged title/header can move or corrupt the merge.
    - Appending/writing: writing into merged secondary cells errors; appending at ws.max_row can land inside/below a merge unexpectedly; inserting rows inside a merge stretches it and misaligns labels.
    - Formulas referencing secondary merged cells get 0/blank, not the label.

    Practice: detect ws.merged_cells ranges, unmerge on a COPY, copy the top-left value down/across to all cells that need it, then sort/filter/append; if merges must be preserved in the deliverable, re-merge after manipulation and keep the value in the top-left only. Warn the user merges are display formatting, hostile to data operations.
- id: xlsx-preserve-04
  answer: |
    Structure assumed: title row(s), header row, data rows, then a Total row. Find the last data row by anchoring on the Total label, not by max_row:

    1. Scan the label column (usually A) from the header downwards for the cell containing "Total" (case-insensitive, stripped) — its row is total_row. The last data row is total_row - 1. New entries go immediately above the Total row (insert at total_row, pushing Total down) or are written by inserting rows there and rewriting/shifting the Total formula.
    2. Alternatively scan the key column from the header down while cells are non-empty/contiguous and stop at the first blank/Total — the row before that is last data.

    Why ws.max_row misleads: max_row is the last row with ANY content or styling — formatted-but-empty cells below the data, borders/fills extended past the table, notes, merged title areas, stray formatting, or the Total row itself all inflate it. Blindly appending at max_row+1 can therefore put new entries BELOW the Total row (outside the table and outside SUM ranges), leave a blank gap, or write into a formatted empty region the user doesn't see as data.

    Correct procedure: locate the Total row (or the end of the contiguous data block in the key column), insert/write the new entries directly above Total, copy formats from the previous data row to the new rows, extend filters/validations if needed, and fix/verify the Total formula range so it includes the new rows. Also verify there is no second "Total" subtotal mid-table and no blank rows inside the data before trusting contiguity; if blanks are legitimate, rely on the Total-row anchor.
