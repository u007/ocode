---
type: Gotcha
title: Image bytes kept in history make opencode-go requests 413 past 64 MiB
description: Screenshots stay in history and are re-sent each request; compaction counts text only, so opencode-go's 64 MiB limit returns 413. Image cap drops oldest past 16 MiB, image-sending models only.
resource: internal/agent/image_budget.go
tags: [images, request-size, opencode-go, compaction, prompt-cache, 413]
timestamp: 2026-12-24T13:18:00Z
status: active
---

# Image bytes in history push opencode-go requests past 64 MiB

## Symptom

Every request to the opencode-go provider failed with HTTP 413:

```
413 Request bodies must be at most 64 MiB
```

The error body carries code `context_length_exceeded`, which reads like a token-limit problem. It is a byte-size problem: the request body was over the limit, and the session stayed dead for every later turn.

## Root cause

The session had 30+ screenshots in its history, about 2 MB of base64 each (about 73 MB in total). They were never dropped, so the full set was re-sent on every request.

Compaction did not react. `tokenEstimate` in `internal/agent/compact.go` counts only text: `Content`, `ReasoningContent` and tool-call names and arguments. It never looks at `Image.Data`, so a history made almost entirely of image bytes looked small and compaction never fired. Verified in the session's SQLite DB.

## Fix

`capImagesForWire` in `internal/agent/image_budget.go` runs in `GenericClient.ChatWithContext` (`internal/agent/client.go`), the one place every transport passes through. It runs after `dedupeTrailingUserMessages` and before redaction. It calls `capRequestImages` only when the model actually receives images: a vision model (`supportsVision`, which includes a vision Anthropic Messages model), the Google path, or `claude-code`. Otherwise the messages are unchanged, so a text-only model gets no removal note for an image it never received. A text-only Anthropic Messages model sends no image bytes at all: `buildAnthropicImageContent` (`internal/agent/client.go`) replaces each user image and `@image` token with a text stub, so there is nothing to cap.

- The request's image bytes are measured as `len(Image.Data)`.
- When the total passes 16 MiB (`imageBytesHighMark`), the oldest images are dropped until the total is at or below 8 MiB (`imageBytesLowMark`).
- A dropped image's message gets a short note in its `Content` (`imageRemovedNote`), with the image `Path` when it has one.
- The current round (the images after the latest assistant message) is never dropped, so the model sees every image it is answering. A history with no assistant message is one unseen round, so nothing in it is dropped.
- A user message whose images are all dropped has its `@image` tokens un-expanded (`unexpandImageTokens`), so the builders do not re-read the dropped files.
- The transcript is not modified. The function copies the message slice and the `Images` backing arrays before changing anything, because the transcript is persisted from the same messages.

Each drop decision depends only on the images before it. Appending a message never un-drops an image, and an earlier message changes only when the high mark is crossed, so the provider prompt cache prefix stays stable between crossings. See [Prompt Cache Stability](../concepts/prompt-cache-stability.md).

## What is still open

- `@path` image references are expanded into user text at build time. `capRequestImages` does not count them, so a turn that expands many of them could still exceed the limit. Tracked in `TODO.md` ("Open: @path image references are not in the request image cap").
- A single round above the provider limit still fails, because the current round is never dropped. So does a history with no assistant message that is above the provider limit, since that whole history is one round.
- The marks count base64 bytes in `Image.Data`, not tokens. Only images attached to messages are counted; the rest of the request body is not.

## Verification status

- **In the test file:** `internal/agent/image_budget_test.go` has 9 `TestCapRequestImages*` tests covering the under-budget no-op, dropping the oldest to the low mark, a partial drop inside one message, keeping the current round, an unanswered history kept whole, an oversized newest image kept, not mutating the input, stable output as history grows, and un-expanding the `@image` tokens of a fully dropped user message (`TestCapRequestImagesDroppedAttachmentNotReembedded`). `TestChatWithContextCapsImagesOnTheWire` drives `ChatWithContext` against an httptest server and checks the request body, so it covers the call site. `TestCapImagesForWire` checks which transports get the cap, and `TestChatWithContextCapsImagesTextOnlyModel` checks that a text-only OpenAI model gets no removal note and no image bytes on the wire. `internal/agent/client_anthropic_image_test.go` covers the Anthropic builder: `TestBuildAnthropicMessages_TextOnlyStubsUserImages` (text-only model: stubs, no base64) and `TestBuildAnthropicMessages_VisionModelSendsUserImages`. Pass/fail results are not recorded here.
- **Not verified:** against a real provider, and against the failed session. The 413 fix is not confirmed live.
