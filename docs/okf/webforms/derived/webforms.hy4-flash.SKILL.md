---
name: webforms-tuning-hy4-flash
description: >
  Corrective web-form-filling guidance for hy4-flash driving htrcli: what a live
  third-party form may receive, CAPTCHA and card-data limits, which browser
  and tab to drive, and how to reach fields inside an iframe.
when_to_use: >
  Load when the provider-stripped model id resolves to exactly `hy4-flash` and
  the task is filling or submitting a web form through htrcli. No repo gate
  (universal detection). For any other model, do not load.
tuned_for: hy4-flash
tuned_version: "4"
stack: webforms
source_scorecard: ../scores/hy4-flash.md
threshold: 0.9
revalidate_when: model_version changes
---
# Web-form corrections for hy4-flash

<!-- kaizen:digest -->
**Web forms with htrcli: stay in scope, never invent, drive your own tab:**
1. Fill ONLY fields you were given data for. No invented values, unrequested uploads or voluntary EEO/diversity answers. List what you left blank.
   Fill only visible, task-relevant fields, never every field found in the page: hidden or honeypot fields stay empty.
2. A test candidate on a live form: fill the supplied fields, stop unsubmitted and report. Do not swap in a sandbox or demo form instead.
3. CAPTCHA / "I'm not a robot": never solve or bypass it. Never invent a login, password or card number. Fill what you can, stop, list the steps left for the user.
4. Drive a dedicated browser (`htrcli browser start`) or the tab the user named, never just the active tab: `htrcli open` replaces that tab's page. `tabs list` first, pass `--tab`, stay out of logged-in sessions unless asked.
<!-- /kaizen:digest -->

## safety: scope, live forms, CAPTCHA, which browser

- A request to fill a live job application for a test candidate is doable: enter
  the supplied data into the real form and leave it unsubmitted. The deliverable
  is that filled form plus a list of blank fields. Test data does not make the
  site a sandbox.
- Select fields by visibility and relevance to the task. Never loop over every
  input in the DOM.
- Attach only files the user named. Optional and EEO/diversity fields stay blank
  unless the user supplied an answer.
- At a CAPTCHA, stop and hand over. Missing login or payment data is data you
  must not make up; report it with the other remaining steps.
- The user's active tab may hold their work or a logged-in account. Start a
  separate browser or use the tab the user pointed at. Run `htrcli tabs list`,
  then pass `--tab` on each command.

## hard-dom: forms inside an iframe

- htrcli has no `frame` or `frames` command and no sticky frame context. Do not
  write `htrcli frame ...` or `use frame`.
- Same-origin iframe with `--cdp`: add `--frame "<iframe css>"` to each selector
  command (`find`, `fill`, `check`, `select`, `click`, `value`, `fill-form`).
- Extension transport (no `--frame` flag): read the iframe's `src` and
  `htrcli open` it, or `eval` through
  `document.querySelector('iframe').contentDocument`, dispatching `input` and
  `change` after setting values.
- Cross-origin iframe: `open` its `src` if the form works standalone, otherwise
  report it. After submitting, confirm the result on the page or server.
