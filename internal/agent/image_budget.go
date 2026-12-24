package agent

import (
	"strings"
	"unicode"
)

// imageBytesHighMark and imageBytesLowMark bound the image bytes kept in one
// request, measured as len(Image.Data). Once the total passes the high mark, the
// oldest images are dropped until the total is at or below the low mark.
const (
	imageBytesHighMark = 16 << 20
	imageBytesLowMark  = 8 << 20
)

// imageRemovedNote is appended to the Content of a message whose image was
// dropped from the request.
const imageRemovedNote = "[earlier image removed from this request to stay under the size limit; read it again if needed]"

// capImagesForWire applies capRequestImages only when this client's transport
// puts images on the wire, so a text-only request never gets a removal note for an image it never sent.
// The Anthropic Messages builders (user images and @image tokens, and tool
// results) send images only on a vision model, so a text-only Anthropic-protocol
// client is not capped here; a vision one is.
func (c *GenericClient) capImagesForWire(messages []Message) []Message {
	if !c.supportsVision() && !c.isGoogleProvider() && c.Provider != "claude-code" {
		return messages
	}
	return capRequestImages(messages)
}

// capRequestImages returns the messages to send, with the oldest images dropped
// once the request's images pass the high mark. The input is never modified: not
// the slice, not the Message elements, not the Images backing arrays, because the
// transcript is persisted from them. The input is returned as-is when nothing is
// dropped.
//
// The current round (the images after the latest assistant message) is never
// dropped, so the model still sees every image it is answering. A history with
// no assistant message is one unseen round, so nothing in it is dropped.
//
// Each drop decision depends only on the images before it, so appending messages
// never un-drops an image, and an earlier message changes only when the high mark
// is crossed. That keeps the provider prompt cache stable between crossings.
//
// A user message whose images are all dropped has its @image tokens un-expanded
// (see unexpandImageTokens), so the builders do not re-read the dropped files.
//
// shortcut: @path image references expanded from user text at build time are not counted, count them if they ever hit the limit. A single round above the provider limit still fails, because the current round is never dropped.
func capRequestImages(messages []Message) []Message {
	type slot struct{ msg, img int }
	type queued struct {
		s    slot
		size int
	}
	var fifo []queued // kept images, oldest first; fifo[head:] is live
	head, total := 0, 0
	dropped := map[slot]bool{}
	roundStart := 0 // fifo index where the current round begins
	for mi := range messages {
		if messages[mi].Role == "assistant" {
			roundStart = len(fifo)
		}
		for ii := range messages[mi].Images {
			q := queued{s: slot{mi, ii}, size: len(messages[mi].Images[ii].Data)}
			fifo = append(fifo, q)
			total += q.size
			if total <= imageBytesHighMark {
				continue
			}
			// Only entries before the current round may go. The image just added
			// is at or after roundStart, so it is never dropped.
			for total > imageBytesLowMark && head < roundStart {
				old := fifo[head]
				head++
				total -= old.size
				dropped[old.s] = true
			}
		}
	}
	if len(dropped) == 0 {
		return messages
	}

	out := make([]Message, len(messages))
	copy(out, messages)
	for mi, m := range messages {
		n := 0
		for ii := range m.Images {
			if dropped[slot{mi, ii}] {
				n++
			}
		}
		if n == 0 {
			continue
		}
		nm := m
		nm.Images = nil // fresh backing array; m.Images is left alone
		var notes []string
		for ii, img := range m.Images {
			if !dropped[slot{mi, ii}] {
				nm.Images = append(nm.Images, img)
				continue
			}
			line := imageRemovedNote
			if img.Path != "" {
				line += " Path: " + img.Path
			}
			notes = append(notes, line)
		}
		// The builders expand @image tokens only when a user message has no
		// Images left. With images still attached they send the text as is, so
		// only a fully dropped user message needs its tokens un-expanded.
		content := m.Content
		if m.Role == "user" && len(nm.Images) == 0 {
			content = unexpandImageTokens(content)
		}
		if content != "" {
			notes = append([]string{content}, notes...)
		}
		nm.Content = strings.Join(notes, "\n")
		out[mi] = nm
	}
	return out
}

// unexpandImageTokens removes the leading "@" from each whitespace-separated
// token whose path IsImageFile, so the builders no longer treat it as an image
// reference. Other tokens and all whitespace are kept byte for byte. Tokens are
// split the same way strings.Fields splits them, so this matches the builders.
func unexpandImageTokens(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	start := -1 // byte offset of the token being read, or -1 between tokens
	flush := func(end int) {
		tok := s[start:end]
		if strings.HasPrefix(tok, "@") && IsImageFile(tok[1:]) {
			tok = tok[1:]
		}
		b.WriteString(tok)
	}
	for i, r := range s {
		if unicode.IsSpace(r) {
			if start >= 0 {
				flush(i)
				start = -1
			}
			b.WriteRune(r)
			continue
		}
		if start < 0 {
			start = i
		}
	}
	if start >= 0 {
		flush(len(s))
	}
	return b.String()
}
