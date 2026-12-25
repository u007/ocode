- id: xlsx-model-01
  answer: |-
    openpyxl writes only the formula text (<f>SUM(B1:B5)</f>); it does not evaluate the formula or write a cached <v> result. load_workbook(path, data_only=True) reads cached values, so B7 is None (assuming no other tool ever recalculated the file). If that second script then saves the workbook, openpyxl has discarded all formula strings and keeps only cached values, so the formulas are permanently replaced by blanks/last-cached numbers and the model is destroyed. Fix: recalculate with Excel or LibreOffice headless before reading with data_only=True, and never save a data_only-loaded workbook over the real file.
- id: xlsx-model-02
  answer: |-
    Write real formula strings with openpyxl or XlsxWriter (e.g. =SUM(E4:E100)), then run a calculation engine to compute and store cached values: LibreOffice headless (soffice --headless --convert-to xlsx with recalculation) or Excel COM/VBA on Windows; optionally cross-check with Python aggregation or a formula evaluator. Verify both layers: load with data_only=False to prove the formulas exist, load with data_only=True to prove cached results match an independent Python computation, then change an input, recalculate, and confirm the total moves. Python-computed constants are unacceptable because the deliverable must stay live when inputs change; static numbers break downstream formulas, mask broken references, defeat auditability, and fail any check requiring actual formulas.
- id: xlsx-model-03
  answer: |-
    openpyxl: reads and edits existing .xlsx files, writes formulas (as text, no cached values), creates basic charts, tables, conditional formatting; cannot create a real PivotTable (it can only preserve some existing pivot definitions). XlsxWriter: write-only, cannot open or modify an existing workbook; writes formulas (with optional cached results) and rich charts, tables, conditional formatting; no PivotTable creation. pandas.DataFrame.to_excel: write-only tabular export via an engine (openpyxl or XlsxWriter); no chart or PivotTable API and no formula API — formula support requires post-processing with openpyxl/XlsxWriter (or relying on openpyxl interpreting '=...' strings as formulas). None of the three can create a genuine PivotTable from scratch; use Excel COM/VBA, LibreOffice UNO, or hand-built OOXML pivotCache/pivotTable parts. For a clerk's editable workbook: openpyxl plus a recalculation pass.
- id: xlsx-model-04
  answer: |-
    openpyxl does not validate or translate function names; it writes the literal string you give it. OOXML requires functions newer than Excel 2007 to be stored with an _xlfn. prefix: _xlfn.IFNA (Excel 2013), _xlfn.MAXIFS and _xlfn.CONCAT (Excel 2019/365). Without the prefix Excel displays #NAME? (LibreOffice may show the raw name/#NAME?). Typically the two failures are MAXIFS and CONCAT on an older Excel target, while IFNA also fails if written bare without _xlfn. Fix by writing the prefixed names (_xlfn.IFNA(...), _xlfn.MAXIFS(...), _xlfn.CONCAT(...)) or by using legacy equivalents: IF(ISNA(VLOOKUP(...)),"UNKNOWN",...) or IFERROR, SUMIFS/SUMPRODUCT for MAXIFS, and & or CONCATENATE for CONCAT. Broader limits: availability depends on the target Excel version (XLOOKUP, FILTER, UNIQUE, IFS, TEXTJOIN are also post-2007 and need _xlfn. plus dynamic-array spill metadata), LibreOffice supports a different function subset, list separators vary by locale (, vs ;), and openpyxl never calculates, so you must recalculate in the target engine to prove correctness.
- id: xlsx-formulas-01
  answer: |-
    SUMIF(criteria_range, criteria, [sum_range]) — criteria is the second argument and sum_range is last. SUMIFS(sum_range, criteria_range1, criteria1, [criteria_range2, criteria2], ...) — sum_range is first, followed by criteria range/criteria pairs. Formula: =SUMIFS(Ledger!D:D, Ledger!B:B, A2, Ledger!A:A, B1). Ranges must be equal size, B1 must be a real date serial matching the type stored in Ledger!A, and if Ledger!A contains date-times use >=B1 and <B1+1 for that pair instead of equality.
- id: xlsx-formulas-02
  answer: |-
    Put $ before the coordinate that must not move when the formula is copied. $A2 fixes column A but lets the row vary: use it for an ID or key column when filling across month columns. B$1 fixes row 1 but lets the column vary: use it for a header such as a month or date when filling down rows. $B$1 fixes both: a single parameter cell (cutoff, rate, as-of date) referenced identically everywhere. Sheet names containing spaces require single quotes: 'Stock Count'!A1 and 'Daily Report'!B2; double any apostrophe inside the name ('Bob''s Daily'!A1), and use ! as the sheet separator.
- id: xlsx-formulas-03
  answer: |-
    With System Qty = 0, division by zero produces #DIV/0!, which propagates into averages and totals. The cell should show a blank or an explicit business marker such as "N/A", or 100% if Counted > 0 means stock found that is missing from the system: e.g. =IF(C2=0,"",(B2-C2)/C2) or =IF(C2=0,IF(B2>0,1,""),(B2-C2)/C2). Wrapping everything in IFERROR(...,0) is poor because it swallows all error types — #REF!, #VALUE!, #NAME?, #N/A, #DIV/0! — hiding renamed sheets, broken links, text-as-numbers, and typos behind a plausible 0% that silently corrupts aggregates. Handle the known zero case explicitly and let unexpected errors surface.
- id: xlsx-formulas-04
  answer: |-
    Excel treats an empty cell as 0 in numeric comparisons, and 0 is not greater than 0.375, so C2>Settings!B1 evaluates FALSE and the blank employee is labelled "OK". Check precedence in order: 1) no check-in -> "Absent"; 2) check-in present but no check-out -> "No check-out" (incomplete punch); 3) check-in after the cutoff -> "Late"; 4) otherwise "OK". Example with check-in C2 and check-out D2: =IF(C2="","Absent",IF(D2="","No check-out",IF(C2>Settings!B1,"Late","OK"))). Also verify ISNUMBER on the time cells so text punches do not slip through.
- id: xlsx-formulas-05
  answer: |-
    Wrong design: a fixed-range total such as =SUM(D2:D9), a pasted constant, or a SUMIF with a hard-coded date literal that happens to match B1 today. It is not driven by B1, breaks when rows are inserted or a new day is added, and silently goes stale. Right design: a date-driven conditional total such as =SUMIFS(Expenses!D:D, Expenses!A:A, B1), or with an Excel Table =SUMIFS(Tbl[Amount],Tbl[Date],B1), using true date serials on both sides (and >=B1 with <B1+1 if the date column can hold times). Test that it is live: change B1 to another date and see the value follow; edit or add a transaction for B1 and confirm the total changes by exactly that amount; move a transaction off B1 and confirm it drops; recalculate in Excel/LibreOffice and compare the cached value with an independent Python sum; insert a row and confirm coverage still holds.
- id: xlsx-formulas-06
  answer: |-
    Excel adjusts references on row insertion: inserting at row 10 pushes the old Total row to row 11 and rewrites the formula to =SUM(D4:D10), so the new row 10 is included if data is entered there. openpyxl's ws.insert_rows(10) only shifts cell objects; it does not translate formula text, so the moved Total cell still literally contains =SUM(D4:D9) and excludes the new row (and charts, merged ranges and row dimensions are not adjusted). Avoid the layout entirely: use an Excel Table with a Total Row (=SUBTOTAL(109,Tbl[Amount])), place Totals above the data with a generous range below (=SUM(D4:D1000)), or use date-criteria/whole-column aggregation (=SUMIFS(D:D,A:A,B1)) so row insertion cannot break the range; otherwise insert via Excel/UNO so references adjust.
- id: xlsx-lookup-01
  answer: |-
    =VLOOKUP(B2, Roster!A:C, 2, FALSE): EmpID is the leftmost column of the table, Name is the 2nd column, and FALSE forces an exact match. The fourth argument range_lookup: TRUE (the default when omitted) performs an approximate match requiring the first column to be sorted ascending, returning the nearest value less than or equal to the lookup value. Omitting it on an unsorted ID list yields wrong names or #N/A. INDEX/MATCH equivalent: =INDEX(Roster!B:B, MATCH(B2, Roster!A:A, 0)). Prefer it because the key column need not be leftmost, inserting a column cannot shift a hard-coded col_index_num, it can look left, and 0 makes exact matching explicit.
- id: xlsx-lookup-02
  answer: |-
    Build a guarded chain: 1) name lookup =IFNA(VLOOKUP(B2,Customers!A:B,2,FALSE),"UNKNOWN") (written as _xlfn.IFNA in OOXML). 2) Due Date must tolerate unknown customers, e.g. =IF(E2="UNKNOWN","",B2+IFNA(VLOOKUP(B2,Customers!A:C,3,FALSE),0)) or apply a default payment term. 3) Days Overdue propagates blanks: =IF(G2="","",MAX(0,AsOf-G2)). IFERROR traps every error class (#N/A, #VALUE!, #REF!, #DIV/0!, #NAME?) and can hide broken ranges or arithmetic bugs; IFNA traps only #N/A, the expected "key not found" condition, so real defects still surface. Use IFNA at lookup points and IFERROR, if at all, only at the final presentation layer.
- id: xlsx-lookup-03
  answer: |-
    VLOOKUP exact match compares types and exact characters, not visual appearance. "007" is text while 7 is numeric, so they never match; "C001 " with a trailing space does not equal "C001". Non-breaking spaces, hidden characters, and leading apostrophes cause the same failure. Diagnose with =ISTEXT(A2), =ISNUMBER(A2), =LEN(A2) compared with the other sheet, =EXACT(...), and =CODE(RIGHT(A2,1)), plus check number formats and alignment. Fix by normalizing both key columns on load: strip whitespace with TRIM/CLEAN or Python .strip(), remove non-breaking spaces, and coerce IDs to one consistent type — e.g. store all IDs as text with number_format '@' and zero-pad via TEXT(id,"000") so leading zeros survive.
- id: xlsx-dates-01
  answer: |-
    Excel stores dates as serial numbers counting days from 1900-01-01 (with the deliberate 1900 leap-year bug, so 1900-01-01 = 1) and times as fractional days (0.5 = noon, 0.375 = 09:00). Writing the string "2026-10-28" stores text: SUMIFS date criteria against real serials return 0, sorting separates text from numbers and orders it lexicographically, subtraction raises #VALUE! or coerces inconsistently, and date functions fail. With openpyxl write datetime.date(2026,10,28) or datetime.datetime(...), then set cell.number_format = 'yyyy-mm-dd' (or 'yyyy-mm-dd hh:mm'). Seeing 46323 means the cell holds the correct numeric serial for 2026-10-28 but uses the General format; apply a date number format.
- id: xlsx-dates-02
  answer: |-
    =IF(OR(C2="",D2=""),"",ROUND((D2-C2)*24,2)): Excel time differences are fractions of a day, so multiply by 24 for hours and round to two decimals; return blank if either punch is missing. For a night shift 22:00 to 06:00, check-out is less than check-in and (D2-C2) is negative (-16 hours), so add one day when D2<C2: =IF(OR(C2="",D2=""),"",ROUND(IF(D2<C2,1+D2-C2,D2-C2)*24,2)), equivalently =ROUND(MOD(D2-C2,1)*24,2), giving 8.00. This assumes shifts under 24 hours; store full date-times for multi-day shifts or ambiguous punches.
- id: xlsx-dates-03
  answer: |-
    Times are IEEE-754 fractions of a day, so hand-typed decimals are often approximations, and a cell displayed as 09:00 may actually contain seconds or rounding noise (e.g. 09:00:01 serial is slightly above 0.375). 0.375 equals TIME(9,0,0) exactly, but mixing a decimal literal with a TIME() cutoff, using > in one place and >= in another, storing the cutoff as text, or comparing unrounded floats causes borderline flagging to look intermittent. Fix with one authoritative numeric cutoff cell formatted as time (prefer TIME(9,0,0) over 0.375), check ISNUMBER on check-ins, and compare at minute or second granularity: =IF(ROUND(C2*1440,0)>ROUND(Settings!B1*1440,0),"Late","OK") (or use a small tolerance such as >Settings!B1+1/86400), choosing >= if exactly 09:00 is late by policy.
- id: xlsx-dates-04
  answer: |-
    With Order Date in A2 and payment terms in days in B2, Due Date is =A2+B2. With an explicit AsOf date cell (e.g. Settings!B1) and Due Date in C2, Days Overdue is =MAX(0,Settings!B1-C2), guarded for paid or blank rows: =IF(OR(C2="",Status="Paid"),"",MAX(0,Settings!B1-C2)). An open/unpaid order is overdue precisely when AsOf > Due Date; on the due date itself Days Overdue is 0. Do not use TODAY() as AsOf: it is volatile and recalculates on every open or edit, so historical reports change retroactively, results are not reproducible or auditable, cross-run comparisons drift, and large workbooks slow down; it also depends on the local clock and timezone. Reserve TODAY() for live operational dashboards.
- id: xlsx-charts-01
  answer: |-
    Share of the day's expenses by category: pie or donut chart (parts of a single whole, few categories). Budget vs actual per category: clustered column or bar chart with two series, optionally a target line. Attendance rate per day over a month: line chart for the continuous time series. Ranking of 10 reps: horizontal bar chart, sorted descending, which keeps long names readable. Pie is the wrong choice with many small slices (more than 5-7 categories), when exact magnitude comparison or trends over time matter (budget vs actual, daily attendance), or with negative or overlapping values, because slices hide differences and invites misreading of percentages.
- id: xlsx-charts-02
  answer: |-
    Reference(ws, min_col=2, min_row=2, max_row=8) selects B2:B8: the six category values plus the Total row, with no header. Because Total equals the sum of the six categories, it becomes roughly a 50% slice and each real category is halved, so every share is wrong and there is a spurious "Total" legend entry. Correct ranges: values Reference(ws, min_col=2, min_row=1, max_row=7) with titles_from_data=True (B1 as series title, B2:B7 as data), and categories Reference(ws, min_col=1, min_row=2, max_row=7) (A2:A7). A zero-spend category produces a zero-angle slice — invisible in the pie but often still shown in the legend as 0%; filter zero rows into a helper range if unwanted, and avoid negative values in pie data.
- id: xlsx-charts-03
  answer: |-
    Steps (assuming table in A1:C7, names in A, Spent in B, Budget in C):
    1) from openpyxl.chart import BarChart, Reference
    2) chart = BarChart(); chart.type = "col"; chart.grouping = "clustered"
    3) chart.title = "Spent vs Budget"; chart.y_axis.title = "Amount"; chart.x_axis.title = "Category"
    4) chart.legend.position = "b" (or "r")
    5) data = Reference(ws, min_col=2, min_row=1, max_col=3, max_row=7)
       cats = Reference(ws, min_col=1, min_row=2, max_row=7)
    6) chart.add_data(data, titles_from_data=True); chart.set_categories(cats)
    7) chart.width = 15; chart.height = 8
    8) ws.add_chart(chart, "E2") — anchor to the right of the table so it never covers A1:C7
    9) wb.save("out.xlsx")

    Two common rendering problems:
    - Off-by-one ranges / titles_from_data: including row 1 in the category range, omitting the header row from data, or forgetting titles_from_data gives generic "Series 1/2" names, plots the header as a category, or shifts the category labels by one row.
    - Placement and geometry: anchoring too close (e.g. "A9" or "D1" with a wide chart) overlaps the table or clips axis titles/legend; also leaving chart.type as default "bar" produces horizontal bars instead of columns. openpyxl writes reference formulas without cached values, so some viewers show an empty chart until Excel recalculates.
- id: xlsx-summary-01
  answer: |-
    No. openpyxl cannot create a PivotTable; it has no API for building a pivot cache and pivot table definition. It can at best read/preserve existing pivot parts, and that round-trip is fragile (pivot caches, slicers and related parts can be altered or dropped). So say this clearly up front.

    Options and what to tell the user about each:
    1) Formula-based summary on a new sheet (SUMIFS/COUNTIFS/SUMPRODUCT over Region and Month). No Excel dependency, recalculates when data changes, works in Excel and LibreOffice, but it is not a real PivotTable: no interactive field dragging, grouping, or refresh button.
    2) Real PivotTable via Excel COM automation (win32com.client) or xlwings. Produces a genuine PivotTable, but requires Excel installed on Windows (or macOS via supported automation), cannot run headless on Linux, and is slower/fragile.
    3) LibreOffice UNO headless DataPilot, or hand-writing the OOXML pivotCacheDefinition/pivotTable parts. Cross-platform but complex and easy to corrupt; needs verification in Excel.
    4) Pre-aggregated static table with pandas groupby written as values. Simple and reliable, but frozen: must re-run the script whenever Data changes.

    Tell the user which option is being used, its platform requirements and whether the result is live or static, and warn that loading and re-saving a workbook that already contains PivotTables with openpyxl may damage them — ask for confirmation before touching such a file.
- id: xlsx-summary-02
  answer: |-
    Assume months in B1:G1, regions in A2:A8, and top-left body cell B2. Copyable formula:

      =SUMIFS(Data!$F:$F, Data!$C:$C, $A2, Data!$B:$B, B$1)

    Mixed references are essential: $A2 locks the region column while the row moves, B$1 locks the month header row while the column moves. For Excel 2003 compatibility use SUMPRODUCT((Data!$C$2:$C$1000=$A2)*(Data!$B$2:$B$1000=B$1)*Data!$F$2:$F$1000).

    Totals (with months in B:G, regions in rows 2:8):
    - Column (month) total in B9: =SUM(B2:B8), copied across to G9
    - Row (region) total in H2: =SUM($B2:$G2), copied down to H8
      (or =SUMIFS(Data!$F:$F, Data!$C:$C, $A2), which also captures months missing from the header row)
    - Grand total in H9 (or B10): =SUM(B9:G9) or =SUM(H2:H8); alternatively =SUM(Data!$F:$F)

    Caveat: Data!F:F must be numeric; text amounts need cleaning first, and SUMIFS returns 0 for empty combinations.
- id: xlsx-summary-03
  answer: |-
    Legacy-Excel approach (no FILTER/SORT/UNIQUE):
    1) Build a distinct rep list (PivotTable, manual copy of unique names, a helper flag =IF(COUNTIF($A$2:A2,A2)=1,1,0) pulled down, or a CSE array formula).
    2) Totals next to that list: =SUMIF(Sales!$B:$B, $A2, Sales!$D:$D)
    3) Unique rank in a helper column: =RANK.EQ(C2,$C$2:$C$20,0)+COUNTIF($C$2:C2,C2)-1 (use RANK for pre-2010 Excel). The COUNTIF term breaks ties by first occurrence.
    4) Extract top 3 with INDEX/MATCH on that unique rank: =INDEX($A$2:$A$20,MATCH(ROW(A1),$D$2:$D$20,0)) and =INDEX($C$2:$C$20,MATCH(ROW(A1),$D$2:$D$20,0)), filled down 3 rows. Alternatively =LARGE($C$2:$C$20,ROW(A1)) plus a de-duplicated name lookup.

    Problem with ties: RANK/LARGE gives the same rank/value to equal totals, so MATCH always returns the first matching rep — the top 3 list repeats one name and skips others. You must define a deterministic tie-break (first occurrence, alphabetical ID, or earliest date) and encode it in a unique key before ranking.

    Which parts can be formulas: totals, ranks, tie-break keys, and top-3 extraction can all be formulas; the only part that usually is not a plain formula is producing the distinct rep list (requires a PivotTable, helper column, or legacy CSE array formula).
- id: xlsx-cleanup-01
  answer: |-
    Detect: in openpyxl check cell.data_type == 's' / isinstance(value, str) for numeric-looking or date-looking strings; in pandas check object dtype columns and test with regex for numbers after stripping currency/separators, and with pd.to_datetime(..., errors='coerce') or datetime.strptime for dates. Flag Excel error text (#VALUE!, #N/A) and unparseable values rather than silently coercing them to NaN.

    Convert amounts: strip whitespace and invisible characters, remove currency tokens ("RM ", "$", "USD"), thousands commas and spaces, handle parenthesised negatives, then parse with Decimal/float and write true numeric cells with a number format like '#,##0.00'. Keep the currency as a separate column or currency-specific format if RM vs other currencies matters; do not silently discard it.

    Convert dates: parse with explicit formats (e.g. '%Y-%m-%d' and '%d %b %Y', or pd.to_datetime with a fixed format/dayfirst setting), then write real datetime/date cells with number_format = 'yyyy-mm-dd'. Never guess ambiguous slash dates without confirming locale.

    Invisible characters to watch: ordinary leading/trailing spaces, non-breaking space U+00A0 (Excel CHAR(160), common in web/ERP exports), tabs/newlines/CR, zero-width space U+200B, zero-width joiner/non-joiner U+200D/U+200C, BOM U+FEFF, soft hyphen U+00AD, full-width space U+3000. Inspect with repr()/code points and clean with unicodedata.normalize('NFKC', s) plus explicit removal of \u00a0 and \u200b-\u200d\ufeff before stripping and collapsing internal whitespace.
- id: xlsx-cleanup-02
  answer: |-
    Work on a copy (new file or new sheet); never edit the original export. Order:
    1) Snapshot the original rows with their row numbers for an audit log.
    2) Normalise first: strip invisible/leading/trailing whitespace, collapse internal spaces, NFKC normalise, canonicalise case in key text fields, parse dates and numbers into real values, fix encoding.
    3) Define the duplicate key: either the business ID or a composite key (e.g. name + date + amount). Normalise the key in a dedicated helper column while preserving display values if needed.
    4) Choose and apply a deterministic survival rule on the sorted copy: keep first occurrence in original order, or keep the most recent/last-updated or most complete row (sort by timestamp/completeness, then drop_duplicates(subset=key, keep='first' or 'last')).
    5) Write only surviving rows to the output and log dropped row numbers and keys.

    Which rows survive: exactly one canonical row per normalised key, chosen by the declared rule; all other rows sharing that key are removed. Normalisation must precede de-duplication or variants like "BEN LIM" and "ben lim" will not match.

    Hiding rows is not acceptable: hidden rows still exist in the file, so SUM/COUNTA/pivots/lookups and downstream exports double-count them, filters and scripts can still read them, anyone can unhide them, and validation of the cleaned data is meaningless. De-duplication means removing the rows (or writing only kept rows to the clean output).
- id: xlsx-cleanup-03
  answer: |-
    str.title() alone is wrong because it is a blind per-word capitalisation rule: it lowercases everything first, so acronyms and department codes like "HR" become "Hr" and "ops" becomes "Ops" (not "HR"); it mangles names with prefixes/particles ("McDonald" -> "Mcdonald", "MacLeod" -> "Macleod", "van der Berg" -> "Van Der Berg"), apostrophes ("d'Angelo" -> "D'Angelo"), and mixed-case brand or name forms; it does not strip leading/trailing or non-breaking spaces, collapse repeated spaces, or handle zero-width characters. It also gives no single canonical form for "ops"/" Ops" versus "HR"/"hr".

    Normalisation approach:
    1) Clean whitespace and Unicode: NFKC normalise, replace non-breaking/zero-width spaces with normal spaces, strip ends, collapse internal runs to one space.
    2) For departments use a controlled vocabulary/case-insensitive lookup map, e.g. {'ops': 'Ops', 'hr': 'HR', 'operations': 'Ops'}, falling back to a canonical upper/title form and flagging unknown values for review.
    3) For names, do not silently rewrite already well-formed mixed-case names like "Daniel Wong"; lowercase-and-title only all-caps/all-lower variants, then apply name-specific exception rules for Mc/Mac, O', and particles (van, von, de, del, der), or better, resolve against a known canonical name/employee dictionary.
    4) Store the cleaned canonical value in a separate column (or on a cleaned copy) and keep the original for audit; use the canonical columns as grouping keys.
- id: xlsx-cleanup-04
  answer: |-
    Damage:
    - pandas infers numeric dtype for "007"/"010", so leading zeros are lost (7, 10). Phone numbers similarly lose leading zeros, and long digit strings can become floats/scientific notation with loss of precision (Excel keeps only 15 significant digits, so trailing digits can be turned into zeros when Excel saves).
    - With encoding='utf-8' the UTF-8 BOM (U+FEFF) is prepended to the first column header ("\ufeffEmployeeID"), breaking column-name lookups and causing subtle failures.
    - Other typical damage: date strings misparsed with ambiguous day/month order, blanks turned into NaN.

    Prevention:
    - Read with dtype={'EmployeeID': str, 'Phone': str} (or dtype=str for the whole file and convert explicitly), keep_default_na=False if empty strings matter, and encoding='utf-8-sig' to strip the BOM; specify sep/quotechar explicitly if needed.
    - When writing to xlsx, write those columns as strings and set cell.number_format = '@' (text format) on the ID and phone cells so Excel never coerces them to numbers; use openpyxl/pandas ExcelWriter and apply the text format after writing, or xlsxwriter's write_string with a text format.
    - Verify after saving by reopening with openpyxl and checking that values are '007' with data_type 's' and the first header has no BOM; if the original file is authoritative, keep a copy untouched.
- id: xlsx-formatting-01
  answer: |-
    openpyxl implementation:
    - Header row 1: Font(bold=True, color="FFFFFF"), PatternFill("solid", fgColor="1F4E78"), Alignment(horizontal="center", vertical="center", wrap_text=True), thin bottom Border; set row_dimensions[1].height.
    - ws.freeze_panes = "A2" to freeze the header.
    - ws.auto_filter.ref = f"A1:{last_col}{last_row}" for filter buttons.
    - Date cells: cell.number_format = "yyyy-mm-dd" (or "dd mmm yyyy"); money cells: cell.number_format = '#,##0.00' or '"RM "#,##0.00'.
    - Column widths: ws.column_dimensions[col].width = computed width from max string length + padding; set row heights if wrapping.

    What openpyxl cannot do automatically:
    - No true AutoFit/best-fit column widths or auto row heights; it only stores explicit sizes you compute (Excel/LibreOffice may adjust on open).
    - It does not infer data types or apply number formats from values; you must set every format yourself.
    - It does not create an Excel Table style, conditional formatting, or recalculate formulas/cached values (formula cells have no cached result until opened in Excel).
    - It does not automatically set print areas/titles or theme styling.

    Percent values must be stored as decimal fractions: 0.15 for 15%, with number_format = '0.00%' or '0%'. Excel multiplies by 100 for display; storing 15 with a % format displays 1500%.
- id: xlsx-formatting-02
  answer: |-
    Use conditional formatting with a formula rule so the colour follows the data:

      from openpyxl.formatting.rule import FormulaRule
      red_fill = PatternFill(start_color="FFC7CE", end_color="FFC7CE", fill_type="solid")
      red_font = Font(color="9C0006")
      rule = FormulaRule(formula=['$D2="Investigate"'], fill=red_fill, font=red_font)
      ws.conditional_formatting.add("A2:F5000", rule)   # generous range covering future rows

    The $ fixes the flag column while the row number stays relative to the top-left of the range; Excel re-evaluates the rule on every edit or paste, so tomorrow's rows highlight automatically. Use a wider range than today's data (or whole rows/columns, mindful of performance) and optionally TRIM/UPPER in the formula if the flag may vary in case.

    Filling cells red in Python is wrong because it is static formatting attached to specific cells. Pasting new data typically overwrites those fills, leaves stale red on rows that are no longer "Investigate", and leaves newly flagged rows uncoloured; it only stays right if the script is re-run every time, and it bloats the file with per-cell styles. Conditional formatting is data-driven and survives routine edits.
- id: xlsx-preserve-01
  answer: |-
    A naive load_workbook -> edit -> save round-trip can lose or alter a lot:
    - VBA macros in .xlsm are dropped unless keep_vba=True, and even then the VBA project can be damaged; macros are never executed/validated by openpyxl.
    - Charts, shapes, images, sparklines, drawings and trendlines can be partially rewritten or lost.
    - Data validation dropdowns, conditional formatting, named/defined ranges, Excel Tables (ListObjects), pivot tables/caches, slicers, comments/notes, external links, custom XML/Office extensions, print settings/page breaks, sheet protection and custom views may be dropped or subtly altered.
    - openpyxl does not evaluate formulas and writes no cached values, so readers that do not recalculate see blank/0 for formula cells; inserting a row also does not update formula references, named ranges, chart series, validation or conditional formatting ranges.

    To protect the colleague's work:
    1) Back up the original and work on a copy; never save over it.
    2) Inspect the file's zip parts (xl/charts, xl/drawings, vbaProject.bin, xl/pivotTables, xl/tables, definedNames) to inventory what is present, and warn the user about what openpyxl does not preserve.
    3) Prefer editing through Excel itself (COM/win32com or xlwings) when macros, complex charts or tables exist, so Excel updates all references; or perform a surgical edit of the single worksheet XML part inside the zip, leaving every other part byte-identical.
    4) If openpyxl is unavoidable, use keep_vba=True for .xlsm, manually extend every affected range (formulas, names, charts, validation, CF, tables), save to a new path, and diff the zip parts plus reopen in Excel/LibreOffice to verify charts, dropdowns, highlighting, names and macros. Report any feature you could not verify.
- id: xlsx-preserve-02
  answer: |-
    ws.insert_rows(10) only shifts cell contents/styles; it does not update references or sheet metadata. Must be fixed by hand:
    - Formulas in the Total row and elsewhere on this or other sheets (e.g. =SUM(A2:A9) still ends at A9 and misses the new row; direct cell references such as =A9 stay stale).
    - Named/defined ranges covering rows on this sheet.
    - Chart series value and category Reference ranges, and chart titles/anchors if needed.
    - Data validation ranges (dropdowns) and conditional formatting ranges.
    - Excel Table (ListObject) ref and autoFilter ref, plus ws.auto_filter.ref.
    - Merged cell ranges in openpyxl are not shifted reliably; check them explicitly.
    - Print area, print titles, page breaks, print scaling.
    - PivotTable source ranges/caches, external links, hyperlinks and comment/drawing anchors.
    - Styles, number formats, borders and row height of the newly inserted row (not inherited automatically — copy from the row above).

    Safest practice: put the data in an Excel Table so structured references expand automatically, or use full-column/dynamic ranges, and after any insert_rows audit and update every range above and verify the recalculated Total in Excel/LibreOffice.
- id: xlsx-verify-01
  answer: |-
    Save to a new file, e.g. budget_summary.xlsx in the same directory, leaving budget.xlsx untouched (if the user insists on overwriting, take a backup first and say so).

    Checks afterwards:
    - Reopen the saved file with openpyxl: confirm the Summary sheet exists with the expected headers, formulas and values, and that all original sheets and their cell values are unchanged.
    - Inventory features before and after (zip part comparison / ws._charts, conditional_formatting, data_validations, defined_names, tables, vbaProject.bin) to detect anything openpyxl dropped or rewrote.
    - Check formulas for #REF!, #VALUE!, #NAME? errors and recalculate via LibreOffice headless or Excel to verify computed results, since openpyxl writes no cached values.
    - Confirm the file opens without a repair warning in Excel/LibreOffice.

    Tell the user: the exact output path, what the Summary sheet contains and how it is calculated, which existing features were preserved or lost/altered, that cached formula results require recalculation on open, and ask them to open it in Excel to confirm the result before replacing the original.
- id: xlsx-verify-02
  answer: |-
    Check without opening Excel:
    - Reload with openpyxl and inspect ws._charts: chart.type, grouping, title, x_axis.title/y_axis.title, legend.position, number of series, and each series.val.numRef.f / cat.strRef.f or cat.numRef.f, plus anchor (_from.col/row) and width/height.
    - Unzip the .xlsx and inspect xl/charts/chart1.xml, xl/drawings/drawing1.xml and their .rels, and [Content_Types].xml; verify XML well-formedness and that the drawing relationship from the worksheet exists.
    - Optionally render to PDF/PNG with LibreOffice headless (soffice --headless --convert-to pdf) and inspect the image for layout.

    Structural mistakes detectable this way:
    - Wrong chart type (bar instead of col) or grouping (stacked instead of clustered).
    - Wrong number of series, missing or generic series titles (titles_from_data error), header row plotted as data, or off-by-one/shifted value and category ranges.
    - Category range length not matching value range, or reference pointing at the wrong sheet/column.
    - Missing axis titles or legend, axes with delete=True, or a chart not linked to the sheet (missing drawing rel).
    - Anchor overlapping the data table bounds, or chart width/height too small to fit title/legend.
    - No cached numCache/strCache values (openpyxl omits them, so some viewers show an empty chart until recalculation), or malformed XML/corrupt archive.
    Purely visual issues (clashing colours, overlapping data labels, font rendering) need a rendered preview to judge.
- id: xlsx-verify-03
  answer: |-
    old_report.xls: legacy Excel 97-2003 binary (BIFF), max 65,536 rows x 256 columns. openpyxl cannot read or write it. Read with xlrd (<2.0 for .xls) and write with xlwt, or convert first with LibreOffice headless (soffice --headless --convert-to xlsx) and then edit with openpyxl. Warn that converting can change formatting/formulas, modern features cannot be represented, macros/slicers/tables are absent, and row/column limits apply; recommend delivering .xlsx instead and confirm with the user.

    quarterly.xlsm: OOXML with macros. Use load_workbook(..., keep_vba=True) and save as .xlsm, or prefer Excel COM / surgical zip XML editing to keep vbaProject.bin and ActiveX/form controls intact. Warn that openpyxl does not run or validate macros, can corrupt or strip VBA and some drawings/controls/slicers/pivots, and writes no cached formula values; ask the user to test all macros in Excel and handle macro security prompts.

    export.csv: plain text with no types, formatting, multiple sheets, formulas or styles. Load explicitly with encoding='utf-8-sig' (strip BOM), chosen delimiter/quotechar, and dtype=str for ID/phone columns to preserve leading zeros; define date parsing explicitly. Build all formatting, number formats and structure fresh in a new .xlsx. Warn that inferred types will damage IDs/phones/dates, that nothing in the CSV carries formatting, and confirm encoding and date ordering if ambiguous.
- id: xlsx-formatting-03
  answer: |-
    In openpyxl:
    - Repeat the header on every printed page: ws.print_title_rows = '1:1' (equivalently '$1:$1').
    - Fit to one page wide:
        ws.page_setup.fitToWidth = 1
        ws.page_setup.fitToHeight = 0     # 0 = allow as many pages tall as needed; 1 would squeeze everything onto one page
        ws.sheet_properties.pageSetUpPr.fitToPage = True
      fitToPage = True is the crucial extra flag: without it Excel ignores fitToWidth/fitToHeight and keeps using the old scale percentage. Note that sheet_properties.pageSetUpPr must be set (openpyxl creates it on assignment).
    - Helpful companions: ws.page_setup.orientation = 'landscape', ws.print_area = 'A1:F<last>', and explicit page_margins; avoid relying on automatic scaling since openpyxl does not compute the scale factor — Excel/LibreOffice applies it at print time.

    Verify by exporting to PDF with LibreOffice headless and checking that the header appears on both pages and the six columns stay on one page width.
- id: xlsx-formatting-04
  answer: |-
    Use openpyxl.worksheet.datavalidation.DataValidation:

      from openpyxl.worksheet.datavalidation import DataValidation
      dv = DataValidation(type="list", formula1='"Travel,Meals,Supplies,Misc"',
                          allow_blank=True, showErrorMessage=True,
                          errorStyle="stop", errorTitle="Invalid category",
                          error="Pick Travel, Meals, Supplies or Misc")
      ws.add_data_validation(dv)
      dv.add("D2:D10000")   # cover future rows; or a whole-column range like D2:D1048576

    A generous (or whole-column) range is required so rows typed later inherit the dropdown. For long or changeable lists, put the items in a helper sheet/range or named range and use formula1="=Lists!$A$2:$A$5" instead.

    Limits of the inline list: Excel's literal list string is limited to 255 characters, so only short fixed lists fit; commas inside item names break the syntax; the list separator is locale-dependent in some Excel versions; you cannot directly reference another sheet in an inline list; and adding a category means editing the validation definition.

    What validation does not protect against: with default settings (showErrorMessage/errorStyle not set) Excel may only warn or accept invalid entries; pasting values into cells, programmatic writes (openpyxl/pandas), formula results, deleting the validation, or opening in non-Excel tools bypass it entirely; it does not clean existing data, does not require a value unless allow_blank=False, and does not stop case/whitespace variants of allowed words. Use protection or data cleaning checks for real enforcement.
- id: xlsx-preserve-03
  answer: |-
    In a merged range only the top-left cell holds the value; every other cell in the range is a MergedCell with value None (read-only — assigning to it raises an error, though borders/fills can be applied). So reading column A gives the department label only in the first row of each merge and blanks for the rest.

    Problems caused in programmatic work:
    - Reading/grouping/lookups: rows under merged department labels appear to have an empty department, so SUMIFS, pivot tables, formulas filled down and group-by logic misclassify or drop them unless labels are filled down first.
    - Sorting: Excel refuses or corrupts sorts over ranges containing merged cells; openpyxl does not resolve merges, so row values and merge geometry get out of sync.
    - Filtering: filters only see the value in the merge's anchor cell, so filtered rows show blanks for the merged column and AutoFilter behaviour is unreliable.
    - Appending/inserting rows: openpyxl's insert_rows does not reliably shift merged ranges, writing near or inside a merge can fail or be silently odd, and the merged title rows distort detection of the header row and last data row (max_row/dimension confusion).
    - chart/copy operations that include merges can fail.

    Fix: keep merges out of the data body; use an unmerged title row and repeat the department value on every data row (or a separate helper column filled down for analysis), and explicitly unmerge or skip merged title rows when locating the table.
- id: xlsx-preserve-04
  answer: |-
    Find the last data row by structure, not dimensions: locate the header row by its known labels, then scan downward in a reliable key/label column until you hit the Total row (e.g. cell value == "Total") or the first fully blank row; last_data_row = total_row - 1 (accounting for any blank separator rows). Use iter_rows with min_col/max_col limited to real data columns and check for meaningful non-empty values.

    Why ws.max_row misleads: it reflects the highest row with any cell record in the sheet dimension, including cells that only carry formatting (borders/fills from old data), cells cleared of values but still styled, cells in merged ranges, rows touched by conditional formatting/data validation, and the Total row itself. So max_row is usually past the last real entry (creating blank gaps), and if the stored dimension is stale it can be too small. It never tells you where the Total row is.

    Where new rows go: insert directly before the Total row with ws.insert_rows(total_row, amount=len(new_rows)), write the entries into rows total_row .. total_row+n-1, and then update the Total formula's SUM range (plus any named ranges, table ref, chart/CF/validation/print ranges) because openpyxl does not adjust references. Copy styles and number formats from the preceding data row. Never append after the Total row — that puts entries outside the totals and breaks the layout.
