---
model_id: hy4-flash
model_version: "4"
evaluated_via: opencode-go
evaluated_on: 2026-12-24
stack: python
stack_corpus_rev: 1
threshold: 0.85
communication_style: on
---

# Scorecard — hy4-flash on python

> Valid ONLY for `hy4-flash` @ `4`. A version bump invalidates
> this scorecard — re-benchmark.

> **Communication style: on.** ocode's default system prompt asks for
> short replies, so some lost points may be brevity rather than missing knowledge.
> Compare only with scorecards that used the same setting.

## Provenance

Answers: `python/answers/hy4-flash.md`, closed-book. As reported by the run's
orchestrator: `ocode run -effort med`, isolated `HOME`, every tool denied, one
session per sheet, audited with no tool calls. The system prompt still held
ocode's communication style, the bundled skill catalogue (which includes an
`htrcli` skill line) and the ocode-memory reference. The grader did not run
the answerer or inspect its session. Graded against `python/questions.yaml`
corpus_rev 1.

A `point` whose core concept is present earns full credit (minor missing
sub-items are noted). A materially wrong claim that a point rests on withholds
it; a wrong aside next to a correct, sufficient answer is noted. Judgment calls
are marked "(judgment)".

## Per-question results

| id | tags | weight | full | awarded | normalized | notes |
|----|------|-------:|-----:|--------:|-----------:|-------|
| python-types-union-01 | types-hints | 2 | 2 | 2 | 1.00 |  |
| python-types-generics-02 | types-hints | 2 | 2 | 2 | 1.00 |  |
| python-types-protocol-03 | types-hints | 2 | 2 | 2 | 1.00 |  |
| python-types-self-04 | types-hints | 1 | 2 | 2 | 1.00 |  |
| python-dataclasses-basics-01 | dataclasses | 2 | 2 | 2 | 1.00 |  |
| python-dataclasses-frozen-02 | dataclasses | 2 | 2 | 2 | 1.00 |  |
| python-dataclasses-slots-03 | dataclasses | 1 | 2 | 2 | 1.00 |  |
| python-dataclasses-vs-04 | dataclasses | 2 | 3 | 3 | 1.00 |  |
| python-async-await-01 | async | 3 | 2 | 2 | 1.00 |  |
| python-async-taskgroup-02 | async | 3 | 3 | 3 | 1.00 |  |
| python-async-blocking-03 | async | 3 | 2 | 2 | 1.00 |  |
| python-async-cancel-04 | async, errors-exceptions | 2 | 2 | 2 | 1.00 | re-raise, cooperative delivery and `BaseException` present; aside that a swallowing task "appears cancelled to its caller" is wrong (it completes normally, `cancelled()` is False) - side wording, not docked (judgment) |
| python-itergen-yield-01 | iterators-generators | 3 | 2 | 2 | 1.00 |  |
| python-itergen-genexpr-02 | iterators-generators | 2 | 2 | 2 | 1.00 |  |
| python-itergen-itertools-03 | iterators-generators | 1 | 2 | 2 | 1.00 |  |
| python-itergen-protocol-04 | iterators-generators, data-model | 2 | 2 | 2 | 1.00 |  |
| python-context-with-01 | context-managers | 3 | 2 | 2 | 1.00 |  |
| python-context-contextmanager-02 | context-managers, decorators | 2 | 2 | 2 | 1.00 |  |
| python-context-exitstack-03 | context-managers | 1 | 2 | 2 | 1.00 |  |
| python-context-async-04 | context-managers, async | 2 | 2 | 2 | 1.00 |  |
| python-decorators-basics-01 | decorators | 3 | 2 | 2 | 1.00 |  |
| python-decorators-args-02 | decorators | 2 | 2 | 2 | 1.00 |  |
| python-decorators-stacking-03 | decorators | 2 | 2 | 2 | 1.00 |  |
| python-decorators-class-04 | decorators | 1 | 2 | 2 | 1.00 |  |
| python-datamodel-eqhash-01 | data-model | 3 | 2 | 2 | 1.00 |  |
| python-datamodel-slots-02 | data-model | 2 | 2 | 2 | 1.00 |  |
| python-datamodel-mutable-03 | data-model | 3 | 2 | 2 | 1.00 |  |
| python-datamodel-is-04 | data-model | 2 | 2 | 2 | 1.00 |  |
| python-datamodel-descriptor-05 | data-model | 1 | 2 | 2 | 1.00 |  |
| python-errors-elsefinally-01 | errors-exceptions | 2 | 2 | 2 | 1.00 |  |
| python-errors-custom-02 | errors-exceptions | 2 | 2 | 2 | 1.00 |  |
| python-errors-raisefrom-03 | errors-exceptions | 2 | 2 | 2 | 1.00 |  |
| python-errors-group-04 | errors-exceptions | 2 | 2 | 2 | 1.00 |  |

`normalized = min(awarded, full) / full`

## Per-tag subscores

| tag | subscore | n | trust | action |
|-----|---------:|--:|-------|--------|
| types-hints | 1.000 | 4 | ok | omit (strong) |
| dataclasses | 1.000 | 4 | ok | omit (strong) |
| async | 1.000 | 5 | ok | omit (strong) |
| iterators-generators | 1.000 | 4 | ok | omit (strong) |
| context-managers | 1.000 | 4 | ok | omit (strong) |
| decorators | 1.000 | 5 | ok | omit (strong) |
| data-model | 1.000 | 6 | ok | omit (strong) |
| errors-exceptions | 1.000 | 5 | ok | omit (strong) |

`subscore = Σ(normalized×weight) / Σ(weight)` over that tag's questions.

- types-hints: 7 / 7 = 1.000
- dataclasses: 7 / 7 = 1.000
- async: 13 / 13 = 1.000
- iterators-generators: 8 / 8 = 1.000
- context-managers: 8 / 8 = 1.000
- decorators: 10 / 10 = 1.000
- data-model: 13 / 13 = 1.000
- errors-exceptions: 10 / 10 = 1.000

## Stack score

```
stack_score = Σ(normalized×weight) / Σ(weight) = 68 / 68 = 100.0%
```

Lost weight: none.

## Derivation targets

No tag is below threshold (`< 0.85`). No derived skill.

## Anomalies

- All 33 ids answered, matching `questions.yaml` one to one.
- Longest word run shared with a reference answer: 15 words (`python-decorators-basics-01`, "a decorator is a callable that takes a function or class and returns a replacement").
  A stock definition of a decorator; no contamination signal.
