---
name: ruby-tuning-hy4-flash
description: >
  Corrective Ruby knowledge for hy4-flash on argument passing: the Ruby 3.0
  keyword/positional Hash separation is not symmetrical.
when_to_use: >
  Load when the provider-stripped model id (see stack-detection.md) resolves to
  exactly `hy4-flash` AND the repository is a Ruby project (`Gemfile`, a `*.gemspec`, or Ruby source files). For any other model
  or repository, do not load.
tuned_for: hy4-flash
tuned_version: "4"
stack: ruby
source_scorecard: ../scores/hy4-flash.md
threshold: 0.85
revalidate_when: model_version changes
---
# Ruby corrections for hy4-flash

<!-- kaizen:digest -->
**Ruby 3 keyword separation is one-directional:** a positional Hash never becomes keywords (use `m(**hash)`), but keywords passed to a method that declares NO keyword parameters become a trailing positional Hash, which is accepted when a positional slot or `*args` can take it (otherwise an ordinary arity `ArgumentError`). Do not claim the reverse direction raises.
<!-- /kaizen:digest -->

## collections-idioms: keyword vs positional Hash

- Positional to keywords is not converted. `def m(a: 1)` or `def m(**opts)`
  called as `m({a: 2})` raises `ArgumentError`. Pass `m(**hash)`; collect with
  `def m(**opts)`.
- A positional Hash stays positional when there is a free positional slot:
  `def m(h = {}, k: 0); end; m({x: 1})` sets `h`.
- Keywords to a method with no keyword parameters are converted to a trailing
  positional Hash if a positional slot can take it: `def m(h) = h; m(a: 2)`
  returns `{a: 2}`, and `def m(*args)` receives `[{a: 2}]`.
- Keywords raise when the method declares keywords and does not accept that
  name, when it declares `**nil`, or when no positional slot is left for the
  converted Hash (`def m; end; m(a: 1)`; `def m(a); end; m(1, x: 2)`).
