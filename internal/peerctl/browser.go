package peerctl

import "github.com/u007/ocode/internal/browsertabs"

// StripTabs maps one project's browser strip onto the peer view. The surface
// URL comes from the tab's surface; a manual rename wins over the page-derived
// title. An empty strip returns a note rather than a nil list alone, so a peer
// can tell "no tabs open" from "not read".
func StripTabs(pb browsertabs.ProjectBrowsers) ([]BrowserTab, string) {
	if len(pb.Tabs) == 0 {
		return nil, "no_tabs: the project's browser has no tabs open"
	}
	out := make([]BrowserTab, 0, len(pb.Tabs))
	for _, t := range pb.Tabs {
		title := t.Title
		if t.ManualTitle != "" {
			title = t.ManualTitle
		}
		out = append(out, BrowserTab{
			ID:     t.ID,
			Title:  title,
			URL:    pb.Surfaces[t.ID].URL,
			Active: t.ID == pb.ActiveID,
		})
	}
	return out, ""
}

// BrowserUnavailable is the browser_note for a session whose strip could not be
// read; why says what was missing.
func BrowserUnavailable(why string) string {
	return "browser_unavailable: " + why
}
