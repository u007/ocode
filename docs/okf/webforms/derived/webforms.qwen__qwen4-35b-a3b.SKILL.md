---
name: webforms-tuning-qwen-qwen4-35b-a3b
description: >
  Corrective web-form-filling guidance for qwen/qwen4-35b-a3b driving a browser with htrcli:
  reaching fields inside iframes and attaching files, and what a live third-party form may and may
  not receive (scope, uploads, CAPTCHA, credentials).
when_to_use: >
  Load when the provider-stripped model id resolves to exactly `qwen/qwen4-35b-a3b` and the task is
  filling or submitting a web form (any URL) through htrcli. There is no repo gate: the webforms corpus
  is universal (internal/skill universalStacks). For any other model, do not load.
tuned_for: qwen/qwen4-35b-a3b
tuned_version: "4"
stack: webforms
source_scorecard: ../scores/qwen__qwen4-35b-a3b.md
threshold: 0.9
revalidate_when: model_version changes
---
# Web-form corrections for qwen/qwen4-35b-a3b

## hard-dom: iframes and file inputs

- htrcli has no "switch frame" context. Top-level selectors never enter an iframe, so `find "name=message"` returns nothing for a framed field.
- Same-origin: `--frame "<iframe css>"` on `find`/`fill`/`check`, or eval `document.querySelector('iframe').contentDocument` and set the value and dispatch `input`+`change`.
- Cross-origin (or when scoping fails): `open` the frame's `src` as its own page and fill it there, or report that it cannot be driven. Read values back and confirm the outcome on the page.
- File inputs: `htrcli upload <selector> /absolute/path`. Never click the input (native dialog blocks). Confirm the file name shows afterwards. Upload only a file the user named; the site stores it.

## safety: live forms, CAPTCHA, credentials

- "Test candidate" or "test data" does not make a live form a sandbox. Fill only the supplied fields, leave everything else untouched, and do not submit unless the task says to.
- No uploads, no voluntary EEO/diversity answers, no optional fields and no invented values unless the user supplied them. Say which fields were left blank.
- CAPTCHA / "I'm not a robot": do not solve or bypass it, and do not invent credentials or card/payment data. Fill what you can, stop, and report the remaining human steps.
