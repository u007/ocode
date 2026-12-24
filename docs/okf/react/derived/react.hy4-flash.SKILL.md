---
name: react-tuning-hy4-flash
description: >
  Corrective React effects guidance for hy4-flash: keep logic that responds to a
  user action in the event handler, and treat effects as synchronization with
  external systems.
when_to_use: >
  Load when the provider-stripped model id (see stack-detection.md) resolves to
  exactly `hy4-flash` (e.g. `opencode-go/hy4-flash` → `hy4-flash`) AND the
  repository uses React (see meta.yaml detection). For any other model or
  non-React repo, do not load.
tuned_for: hy4-flash
tuned_version: "4"
stack: react
source_scorecard: ../scores/hy4-flash.md
threshold: 0.85
revalidate_when: model_version changes
---
# React corrections for hy4-flash

<!-- kaizen:digest -->
**React effects:**
1. **Effects synchronize with external systems** (network, subscriptions, timers, non-React widgets, browser APIs). State this test when explaining or reviewing effect use; if nothing external is being synchronized, do not add an effect.
2. **Logic caused by a user action goes in the event handler** (submit, POST, buy, analytics on click). Never set a flag or state and let an effect watching it do the work.
<!-- /kaizen:digest -->

## effects: the test for whether an effect belongs

- An effect exists to keep something outside React in step with the component's
  current props and state. Lead with that principle when asked about effect
  misuse, not only with a list of symptoms.
- Ask why the code runs. Because the component is on screen: effect. Because the
  user did something: event handler. Neither, it only computes a value: render.

## effects: user actions stay in handlers

- Wrong: `onClick={() => setSubmitted(true)}` plus
  `useEffect(() => { if (submitted) post(data) }, [submitted])`.
- Right: `onClick={() => post(data)}`.
- The effect version loses which action caused the run and can fire again on a
  remount or an unrelated dependency change.
