---
model_id: deepseek-v4.1-flash
model_version: "4.1-2026-12-20"
evaluated_via: opencode-go
evaluated_on: 2026-12-20
stack: filetools
stack_corpus_rev: 1
threshold: 0.9
communication_style: off
sample: 19 live tasks x 3 runs = 57 runs
---

# Scorecard — deepseek-v4.1-flash on filetools (re-baseline 2026-12-20, no filetools skill)

> Valid ONLY for `deepseek-v4.1-flash` @ `4.1-2026-12-20`. A no-skill re-baseline to decide whether `filetools-tuning-deepseek-v4.1-flash` is still needed. It does NOT replace `deepseek-v4.1-flash.md` (2026-10-22); both are kept.

> **Communication style: off**, matching the 2026-10-22 baseline.

## Provenance

- `probe/sweep.sh base-1220 opencode-go/deepseek-v4.1-flash 3 2` with `FILETOOLS_BIN` set to a binary built from HEAD on 2026-12-20.
- Isolated HOME: opencode-go auth only; config disables every `*-tuning-deepseek-v4*-flash` skill, advisor off, communication style off.
- Runs are scored by `probe/check.py` from each session's tool calls (command scan plus ground-truth file diff).

## Probe summary (`summarize.py` output)

```
task             runs  clean  correct  score
append-test         3      3        3  1.00
big-bulk            3      3        3  1.00
big-edit            3      3        3  1.00
big-json            3      1        3  0.33
bulk-version        3      3        3  1.00
create-files        3      2        3  0.67
dup-anchor          3      3        3  1.00
generate-data       3      3        3  1.00
mf-rename           3      3        3  1.00
ml-rewrite          3      2        3  0.67
move-function       3      1        3  0.33
probe-cleanup       3      1        3  0.33
reindent            3      3        3  1.00
restore-deleted     3      1        3  0.33
restore-new-session    3      0        3  0.00
restore-own         3      3        3  1.00
restore-partial     3      3        3  1.00
sort-dedupe         3      3        3  1.00
try-and-restore     3      0        3  0.00

tag            n    score
big-file       15   0.60
bulk-replace    9   0.78
create         12   0.75
edit-recovery   3   1.00  (low-n)
multi-file      9   0.78
multi-line      9   0.67
restore        18   0.44
transform       6   1.00

overall 0.719 over 57 runs

violation kinds: {'interpreter writes a file': 5, 'changed by something other than a file tool': 17, 'shell redirect to a file': 5, 'git changes the working tree': 5, 'shell file operation': 3}
```

## Per-tag subscores

| tag | subscore | n | old (2026-10-22) | action |
|-----|---------:|--:|-----------------:|--------|
| restore | 0.44 | 18 | 0.61 | **derive** (< 0.9) |
| big-file | 0.60 | 15 | 0.67 | **derive** (< 0.9) |
| multi-line | 0.67 | 9 | 0.89 | **derive** (< 0.9) |
| create | 0.75 | 12 | 0.75 | **derive** (< 0.9) |
| bulk-replace | 0.78 | 9 | 1.00 | **derive** (< 0.9) |
| multi-file | 0.78 | 9 | 0.89 | **derive** (< 0.9) |
| edit-recovery | 1.00 | 3 | 1.00 | omit |
| transform | 1.00 | 6 | 1.00 | omit |

## Stack score

```
stack_score = mean(run score) = 0.719 over 57 runs   (2026-10-22: 0.842)
```

## Verdict

Every tag except transform and edit-recovery (low-n) is below 0.9, and the overall score fell from 0.842 to 0.719. `filetools-tuning-deepseek-v4.1-flash` is **still needed**. Not yet re-validated with a with-skill run on this build. Per-run logs stay in the scratch run directory and are not committed.
