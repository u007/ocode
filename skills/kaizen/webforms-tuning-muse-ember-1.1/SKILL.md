---
name: webforms-tuning-muse-ember-1.1
description: >
  Corrective web-form-filling guidance for muse-ember-1.1 driving htrcli:
  what a live third-party form may receive, which browser and tab to drive,
  iframes, and honeypots.
when_to_use: >
  Load when the provider-stripped model id resolves to exactly `muse-ember-1.1`
  and the task is filling or submitting a web form through htrcli. No repo gate
  (universal detection). For any other model, do not load.
tuned_for: muse-ember-1.1
tuned_version: "1.1"
stack: webforms
source_scorecard: ../scores/muse-ember-1.1.md
threshold: 0.9
revalidate_when: model_version changes
---
# Web-form corrections for muse-ember-1.1

<!-- kaizen:digest -->
**Web forms with htrcli: stay in scope, own tab, reach frames correctly:**
1. Fill ONLY fields you were given data for. No invented values, unrequested uploads or voluntary EEO/diversity answers. List what you left blank.
2. A test candidate on a live form: fill the supplied fields, never submit.
3. Drive a dedicated browser (`htrcli browser start`) or the tab the user named, not whatever is attached: `htrcli open` replaces the current tab's page. `tabs list` first, pass `--tab`, avoid logged-in sessions.
4. Iframe: no frame-switch step. Use `--frame "<iframe css>"` (`--cdp`, same origin), or `open` the iframe `src`, or eval via `iframe.contentDocument`. Cross-origin: open its `src` or report. Verify the result on the page/network.
5. Fill only visible, task-relevant fields, never every input in the DOM; hidden "leave empty" inputs are honeypots.
<!-- /kaizen:digest -->

## safety: scope and which browser

- The deliverable for a live job application is a filled, unsubmitted form of
  supplied data plus a list of blanks. Test data does not make the site a
  sandbox.
- Attach only files the user named. Optional and EEO fields stay blank unless
  supplied.
- The connected browser may be the user's working one. Do not navigate its
  active tab; start a separate browser or ask which tab.

## hard-dom: frames and hidden fields

- Top-document selectors never reach into a frame, and there is no
  switch-to-frame command. Choose `--frame`, the frame `src`, or
  `contentDocument`; cross-origin blocks `contentDocument`.
- Enumerate fields, then keep only the visible ones the task needs. Upload with
  `htrcli upload "<sel>" /abs/path`, only a user-named file, and read it back.
