package tui

import (
	"fmt"
	"sort"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/u007/ocode/internal/agent"
	"github.com/u007/ocode/internal/config"
	"github.com/u007/ocode/internal/discovery"
	"github.com/u007/ocode/internal/session"
	"github.com/u007/ocode/internal/skill"
)

func (m *model) openAdvisorPicker() tea.Cmd {
	// Reuse the model picker listing with kind="advisor" so picker selection
	// saves the advisor model instead of switching the active model.
	cmd := m.openModelPicker()
	m.pickerKind = "advisor"
	m.prependClaudeCodeSection()
	return cmd
}

// prependClaudeCodeSection inserts the "Claude Code (Read-Only CLI)" section at
// the TOP of the model picker for the advisor kind. It is prepended (not
// appended) because the provider list holds thousands of models — appended, the
// section sits below all of them and is unreachable by scrolling. Called from
// openAdvisorPicker (initial open) and refreshModelPickerItems (refresh).
func (m *model) prependClaudeCodeSection() {
	items := []string{"› Claude Code (Read-Only CLI)"}
	values := []string{""}
	isHeader := []bool{true}
	for _, model := range agent.ClaudeCodeModelAliases {
		value := "claude-code/" + model
		items = append(items, "  › "+value)
		values = append(values, value)
		isHeader = append(isHeader, false)
	}
	items = append(items, "") // blank separator below the section
	values = append(values, "")
	isHeader = append(isHeader, true)

	m.pickerItems = append(items, m.pickerItems...)
	m.pickerValues = append(values, m.pickerValues...)
	m.pickerIsHeader = append(isHeader, m.pickerIsHeader...)
}

// openMainModelPicker opens the general chat model picker and adds the Claude
// Code CLI rows. The section is appended (not prepended) so a recent/favorite
// row stays the default selection and the huge provider list follows it.
func (m *model) openMainModelPicker() tea.Cmd {
	cmd := m.openModelPicker()
	m.appendClaudeCodeMainSection()
	return cmd
}

func (m *model) appendClaudeCodeMainSection() {
	m.appendExternalHarnessSection("Claude Code (external harness)", agent.ClaudeCodeMainModelIDs())
	m.appendExternalHarnessSection("Antigravity (Gemini CLI, ACP)", agent.AntigravityMainModelIDs())
}

// appendExternalHarnessSection lists an external CLI harness's model ids under
// its own header. Ids already in the picker are skipped, and an absent CLI
// passes an empty list, so no row is offered for a model that cannot run.
func (m *model) appendExternalHarnessSection(header string, ids []string) {
	if m.pickerKind != "model" || m.pickerImageOnly {
		return
	}
	shown := make(map[string]bool, len(m.pickerValues))
	for _, value := range m.pickerValues {
		shown[value] = true
	}
	missing := make([]string, 0, len(ids))
	for _, id := range ids {
		if !shown[id] {
			missing = append(missing, id)
		}
	}
	if len(missing) == 0 {
		return
	}
	hadItems := len(m.pickerItems) > 0
	m.pickerItems = append(m.pickerItems, header)
	m.pickerValues = append(m.pickerValues, "")
	m.pickerIsHeader = append(m.pickerIsHeader, true)
	for _, id := range missing {
		m.pickerItems = append(m.pickerItems, "  › "+id)
		m.pickerValues = append(m.pickerValues, id)
		m.pickerIsHeader = append(m.pickerIsHeader, false)
	}
	if !hadItems {
		m.pickerIndex = 1
	}
}

func (m *model) openPermissionModelPicker() tea.Cmd {
	// Reuse the model picker listing with kind="permission-model" so picker
	// selection saves the auto-permission model instead of switching the
	// active model.
	cmd := m.openModelPicker()
	m.pickerKind = "permission-model"
	// openModelPicker deliberately omits /localmodel entries (see its
	// comment) since general chat-model selection scopes local models to
	// /model. The permission-model picker is the opposite case: registered
	// local models (e.g. local/qwen3-4b-instruct-4bit) are the primary,
	// expected target for the auto-permission judge, so surface them here.
	m.appendPermissionModelLocalModels()
	m.prependPermissionModelClearOption()
	return cmd
}

// appendPermissionModelLocalModels adds an enabled-local-models section to
// the permission-model picker. Only enabled entries are listed — a
// registered-but-disabled model would be immediately rejected by
// handlePermissionModelCmd (it cannot serve permission decisions until
// enabled via /localmodel enable), so showing it as selectable would just be
// a dead end.
func (m *model) appendPermissionModelLocalModels() {
	if m.pickerKind != "permission-model" || m.config == nil {
		return
	}
	ids := make([]string, 0, len(m.config.Ocode.LocalModels))
	for id, lm := range m.config.Ocode.LocalModels {
		if lm.Enabled {
			ids = append(ids, id)
		}
	}
	if len(ids) == 0 {
		return
	}
	sort.Strings(ids)
	m.pickerItems = append(m.pickerItems, "Local Models")
	m.pickerValues = append(m.pickerValues, "")
	m.pickerIsHeader = append(m.pickerIsHeader, true)
	for _, id := range ids {
		m.pickerItems = append(m.pickerItems, "  "+id)
		m.pickerValues = append(m.pickerValues, id)
		m.pickerIsHeader = append(m.pickerIsHeader, false)
	}
}

func (m *model) prependPermissionModelClearOption() {
	if m.pickerKind != "permission-model" {
		return
	}
	m.pickerItems = append([]string{"(not set)"}, m.pickerItems...)
	m.pickerValues = append([]string{"auto"}, m.pickerValues...)
	m.pickerIsHeader = append([]bool{false}, m.pickerIsHeader...)
}

// appendChatModelLocalModels adds the enabled local models to the MAIN chat and
// advisor pickers. A stopped-but-enabled entry is listed on purpose: selecting
// one in the TUI warms it first (handleModelCmd -> warmLocalModelIfNeededCmd, or
// the advisor's own warm step), so hiding it would remove a working feature.
// Only enabled entries appear: a disabled model is not ocode's to start.
func (m *model) appendChatModelLocalModels() {
	if (m.pickerKind != "model" && m.pickerKind != "advisor") || m.config == nil {
		return
	}
	shown := make(map[string]bool, len(m.pickerValues))
	for _, v := range m.pickerValues {
		shown[v] = true
	}
	ids := make([]string, 0, len(m.config.Ocode.LocalModels))
	for id, lm := range m.config.Ocode.LocalModels {
		if lm.Enabled && !shown[id] {
			ids = append(ids, id)
		}
	}
	if len(ids) == 0 {
		return
	}
	sort.Strings(ids)
	m.pickerItems = append(m.pickerItems, "Local Models")
	m.pickerValues = append(m.pickerValues, "")
	m.pickerIsHeader = append(m.pickerIsHeader, true)
	for _, id := range ids {
		m.pickerItems = append(m.pickerItems, "  "+id)
		m.pickerValues = append(m.pickerValues, id)
		m.pickerIsHeader = append(m.pickerIsHeader, false)
	}
}

// appendRedactionModelLocalModels adds an enabled-local-models section to the
// redaction (tier-2 scanning) model picker. Only enabled entries are listed —
// a registered-but-disabled model cannot be started by the local-model
// lifecycle, so it could never serve a scan. Mirror of
// appendPermissionModelLocalModels for kind="redaction-model".
func (m *model) appendRedactionModelLocalModels() {
	if m.pickerKind != "redaction-model" || m.config == nil {
		return
	}
	ids := make([]string, 0, len(m.config.Ocode.LocalModels))
	for id, lm := range m.config.Ocode.LocalModels {
		if lm.Enabled {
			ids = append(ids, id)
		}
	}
	if len(ids) == 0 {
		return
	}
	sort.Strings(ids)
	m.pickerItems = append(m.pickerItems, "Local Models")
	m.pickerValues = append(m.pickerValues, "")
	m.pickerIsHeader = append(m.pickerIsHeader, true)
	for _, id := range ids {
		m.pickerItems = append(m.pickerItems, "  "+id)
		m.pickerValues = append(m.pickerValues, id)
		m.pickerIsHeader = append(m.pickerIsHeader, false)
	}
}

// refreshModelPickerItems repopulates the current model-family picker
// (kind = "model" | "advisor" | "permission-model" | "small-model" | "redaction-model") from the latest registry
// data, preserving the user's filter text, pending filter text, and selection
// index. Used after operations that may change the available models without
// closing the picker — e.g. toggling a favorite, or a force refresh of the
// models.dev cache.
func (m *model) refreshModelPickerItems() {
	kind := m.pickerKind
	filterPending := m.pickerFilterPending
	filter := m.pickerFilter
	idx := m.pickerIndex

	// Use synchronous full build — the cache was just refreshed so provider
	// data is in memory and won't block.
	m.buildFullModelPickerItems()
	m.pickerKind = kind
	m.pickerFilterPending = filterPending
	m.pickerFilter = filter
	m.pickerIndex = idx
	if kind == "permission-model" {
		m.appendPermissionModelLocalModels()
		m.prependPermissionModelClearOption()
	}
	if kind == "small-model" {
		m.prependSmallModelClearOption()
	}
	if kind == "recap-model" {
		m.prependRecapModelClearOption()
	}
	if kind == "explorer-model" {
		m.prependExplorerModelClearOption()
	}
	if kind == "context-model" {
		m.prependContextModelClearOption()
	}
	if kind == "autocontinue-model" {
		m.appendAutoContinueModelLocalModels()
		m.prependAutoContinueModelClearOption()
	}
	if kind == "redaction-model" {
		m.appendRedactionModelLocalModels()
	}
	if kind == "advisor" {
		m.prependClaudeCodeSection()
	}
	if kind == "model" {
		m.appendClaudeCodeMainSection()
	}
}

// refreshModelsCacheCmd returns a tea.Cmd that force-refreshes the
// models.dev registry (and the local LM Studio live list) on a background
// goroutine, then sends a modelsRefreshedMsg back to the Update loop. The
// blocking HTTP calls are deliberately off the UI goroutine; the result is
// reported asynchronously. The caller should set m.pickerRefreshing = true
// before returning this cmd and reset it in the message handler.
func refreshModelsCacheCmd() tea.Cmd {
	return func() tea.Msg {
		_, err := agent.ForceRefreshRegistry()
		// Always re-fetch LM Studio's live list too — the picker combines
		// the static registry with the local API, and the user pressing
		// "refresh" expects both to be re-checked.
		_ = agent.FetchLMStudioModels()
		return modelsRefreshedMsg{err: err}
	}
}

// openModelPicker opens the model picker showing recently used and favorites
// models immediately, then loads the full provider model list in the background.
// Returns a tea.Cmd for the async load so the caller can return it from Update.
func (m *model) openModelPicker() tea.Cmd {
	m.input.Blur()
	favorites := config.LoadFavorites()
	recents := config.LoadRecentModels()

	// When opened as an image-model picker, restrict the favorites and
	// recently-used sections to image-generating models only.
	imageOnly := m.pickerImageOnly
	if imageOnly {
		favs := favorites[:0]
		for _, f := range favorites {
			if agent.ModelGeneratesImages(f) {
				favs = append(favs, f)
			}
		}
		favorites = favs
		recs := recents[:0]
		for _, r := range recents {
			if agent.ModelGeneratesImages(r) {
				recs = append(recs, r)
			}
		}
		recents = recs
	}

	shown := make(map[string]bool)
	var items, values []string
	var isHeader []bool

	appendHeader := func(label string) {
		items = append(items, label)
		values = append(values, "")
		isHeader = append(isHeader, true)
	}
	appendModel := func(label, value string) {
		items = append(items, label)
		values = append(values, value)
		isHeader = append(isHeader, false)
		shown[value] = true
	}

	var recentModels []string
	for _, r := range recents {
		if !shown[r] {
			recentModels = append(recentModels, r)
		}
	}
	if len(recentModels) > 0 {
		appendHeader("Recently Used")
		for _, r := range recentModels {
			appendModel("  "+modelPickerLabel(r), r)
		}
		appendHeader("")
	}

	var favModels []string
	for _, f := range favorites {
		if !shown[f] {
			favModels = append(favModels, f)
		}
	}
	if len(favModels) > 0 {
		appendHeader("★ Favorites")
		for _, f := range favModels {
			appendModel("  ★ "+modelPickerLabel(f), f)
		}
		appendHeader("")
	}

	// Enabled /localmodel entries are listed by appendChatModelLocalModels
	// (called when the async full list arrives, and on refresh): selecting one
	// warms its server first, exactly as typing "/model local/<id>" does.
	m.pickerKind = "model"
	m.pickerItems = items
	m.pickerValues = values
	m.pickerIsHeader = isHeader
	m.pickerIndex = 0
	m.pickerFilter = ""
	m.pickerFilterPending = ""
	m.pickerFilterSeq++
	m.showPicker = true
	m.pushPickerModal()

	// Start async load of the full provider model list.
	m.pickerLoadingAll = true
	return loadFullModelPickerCmd(shown, imageOnly)
}

// openImageModelPicker opens the model picker restricted to image-generating
// models, so the user can pick the /image provider/model from a filtered list
// instead of typing a provider/model spec by hand. Selecting an entry runs
// "/image model <provider/model>", identical to typing it manually.
func (m *model) openImageModelPicker() tea.Cmd {
	m.pickerImageOnly = true
	cmd := m.openModelPicker()
	m.pickerKind = "image-model"
	m.pickerImageOnly = true // keep set for the async load + refresh paths
	return cmd
}

// loadFullModelPickerCmd returns a tea.Cmd that loads all provider models in a
// background goroutine and sends a modelPickerFullModelsLoadedMsg with the
// provider sections (excluding models already shown in favorites/recents).
// When imageOnly is true, only image-generating models are included.
func loadFullModelPickerCmd(shown map[string]bool, imageOnly bool) tea.Cmd {
	return func() tea.Msg {
		allModels := agent.AllProviderModels()
		lmsResult := agent.FetchLMStudioModels()

		var items, values []string
		var isHeader []bool

		appendHeader := func(label string) {
			items = append(items, label)
			values = append(values, "")
			isHeader = append(isHeader, true)
		}
		appendModel := func(label, value string) {
			items = append(items, label)
			values = append(values, value)
			isHeader = append(isHeader, false)
		}

		providerMap := make(map[string][]string)
		for _, modelID := range allModels {
			if shown[modelID] {
				continue
			}
			if imageOnly && !agent.ModelGeneratesImages(modelID) {
				continue
			}
			provider, model := splitPickerModel(modelID)
			providerMap[provider] = append(providerMap[provider], model)
		}
		providers := make([]string, 0, len(providerMap))
		for provider := range providerMap {
			providers = append(providers, provider)
		}
		sort.Strings(providers)
		for _, provider := range providers {
			appendHeader(provider)
			models := providerMap[provider]
			sort.Strings(models)
			for _, model := range models {
				id := provider + "/" + model
				appendModel("  "+modelPickerLabel(id), id)
			}
		}
		if lmsResult.NeedsAPIKey && len(providerMap["lmstudio"]) == 0 {
			appendHeader("lmstudio")
			items = append(items, "  ⚠ API key required — set LMSTUDIO_API_KEY")
			values = append(values, "")
			isHeader = append(isHeader, true)
		}

		return modelPickerFullModelsLoadedMsg{items: items, values: values, isHeader: isHeader}
	}
}

// buildFullModelPickerItems rebuilds the model picker items synchronously with
// the full model list (recents + favorites + all provider sections). Used by
// refreshModelPickerItems when the cache has just been refreshed and data is
// already in memory.
func (m *model) buildFullModelPickerItems() {
	m.input.Blur()
	lmsResult := agent.FetchLMStudioModels()
	allModels := agent.AllProviderModelsCached()
	favorites := config.LoadFavorites()
	recents := config.LoadRecentModels()

	// When refreshing an image-model picker, restrict every section to
	// image-generating models only.
	imageOnly := m.pickerImageOnly
	if imageOnly {
		favs := favorites[:0]
		for _, f := range favorites {
			if agent.ModelGeneratesImages(f) {
				favs = append(favs, f)
			}
		}
		favorites = favs
		recs := recents[:0]
		for _, r := range recents {
			if agent.ModelGeneratesImages(r) {
				recs = append(recs, r)
			}
		}
		recents = recs
	}

	shown := make(map[string]bool)
	var items, values []string
	var isHeader []bool

	appendHeader := func(label string) {
		items = append(items, label)
		values = append(values, "")
		isHeader = append(isHeader, true)
	}
	appendModel := func(label, value string) {
		items = append(items, label)
		values = append(values, value)
		isHeader = append(isHeader, false)
		shown[value] = true
	}

	var recentModels []string
	for _, r := range recents {
		if !shown[r] {
			recentModels = append(recentModels, r)
		}
	}
	if len(recentModels) > 0 {
		appendHeader("Recently Used")
		for _, r := range recentModels {
			appendModel("  "+modelPickerLabel(r), r)
		}
		appendHeader("")
	}

	var favModels []string
	for _, f := range favorites {
		if !shown[f] {
			favModels = append(favModels, f)
		}
	}
	if len(favModels) > 0 {
		appendHeader("★ Favorites")
		for _, f := range favModels {
			appendModel("  ★ "+modelPickerLabel(f), f)
		}
		appendHeader("")
	}

	providerMap := make(map[string][]string)
	for _, modelID := range allModels {
		if shown[modelID] {
			continue
		}
		if imageOnly && !agent.ModelGeneratesImages(modelID) {
			continue
		}
		provider, model := splitPickerModel(modelID)
		providerMap[provider] = append(providerMap[provider], model)
	}
	providers := make([]string, 0, len(providerMap))
	for provider := range providerMap {
		providers = append(providers, provider)
	}
	sort.Strings(providers)
	for _, provider := range providers {
		appendHeader(provider)
		models := providerMap[provider]
		sort.Strings(models)
		for _, model := range models {
			id := provider + "/" + model
			appendModel("  "+modelPickerLabel(id), id)
		}
	}
	if lmsResult.NeedsAPIKey && len(providerMap["lmstudio"]) == 0 {
		appendHeader("lmstudio")
		items = append(items, "  ⚠ API key required — set LMSTUDIO_API_KEY")
		values = append(values, "")
		isHeader = append(isHeader, true)
	}

	m.pickerItems = items
	m.pickerValues = values
	m.pickerIsHeader = isHeader
	m.appendChatModelLocalModels()
}

func splitPickerModel(s string) (string, string) {
	for i := 0; i < len(s); i++ {
		if s[i] == '/' {
			return s[:i], s[i+1:]
		}
	}
	return "", s
}

// previewPickerTheme applies the currently-highlighted theme in the picker
// as a live preview. Called on up/down navigation and filter changes.
func (m *model) previewPickerTheme() {
	if m.config == nil {
		return
	}
	_, values := m.pickerVisibleItems()
	if m.pickerIndex >= 0 && m.pickerIndex < len(values) {
		name := values[m.pickerIndex]
		if name != "" {
			if _, ok := GetTheme(name); ok {
				m.config.Ocode.TUI.Theme = name
				m.applyTheme()
			}
		}
	}
}

func (m *model) openThemePicker() {
	// Save current theme so we can revert if the user cancels
	if m.config != nil && m.config.Ocode.TUI.Theme != "" {
		m.pickerSavedTheme = m.config.Ocode.TUI.Theme
	} else {
		m.pickerSavedTheme = "tokyonight"
	}
	m.input.Blur()
	items := AvailableThemes()
	m.pickerKind = "theme"
	displayItems := make([]string, len(items))
	for i, name := range items {
		displayItems[i] = ThemeDisplayName(name)
	}
	m.pickerItems = displayItems
	m.pickerValues = items
	m.pickerIsHeader = nil
	m.pickerIndex = 0
	m.pickerFilter = ""
	m.showPicker = true
	m.pushPickerModal()
	// Preview the first theme immediately
	if len(items) > 0 && m.config != nil {
		m.config.Ocode.TUI.Theme = items[0]
		m.applyTheme()
	}
}

const sessionPickerPageSize = 20

// formatPickerSession builds the display string for a session ref.
func formatPickerSession(s session.Ref) string {
	title := s.Title
	if title == "" {
		title = "(no title)"
	}
	marker := "[ocode]"
	if s.Source == session.SourceClaude {
		marker = "[claude]"
	}
	return fmt.Sprintf("%s %s  %s", marker, s.ID, title)
}

// rebuildSessionPickerItems rebuilds pickerItems/pickerValues from pickerSessionRefs
// up to the current page.
func (m *model) rebuildSessionPickerItems() {
	total := len(m.pickerSessionRefs)
	pageEnd := m.pickerSessionPage * sessionPickerPageSize
	if pageEnd > total {
		pageEnd = total
	}
	items := make([]string, 0, pageEnd)
	values := make([]string, 0, pageEnd)
	for i := 0; i < pageEnd; i++ {
		items = append(items, formatPickerSession(m.pickerSessionRefs[i]))
		values = append(values, m.pickerSessionRefs[i].ID)
	}
	m.pickerItems = items
	m.pickerValues = values
}

func loadSessionRefsCmd(workDir string, seq int, limit, offset int) tea.Cmd {
	return func() tea.Msg {
		refs, total, err := session.ListRefsPaginatedWithClaudeForDir(workDir, limit, offset)
		return sessionRefsLoadedMsg{seq: seq, refs: refs, total: total, err: err}
	}
}

func (m *model) openSessionPicker() tea.Cmd {
	m.input.Blur()
	m.pickerSessionLoadSeq++
	seq := m.pickerSessionLoadSeq
	m.pickerSessionLoading = true
	m.pickerSessionLoadErr = ""
	m.pickerSessionRefs = nil
	m.pickerSessionPage = 0
	m.pickerSessionTotal = 0
	m.pickerSessionMore = false
	m.pickerItems = nil
	m.pickerValues = nil
	m.pickerIsHeader = nil
	m.pickerIndex = 0

	m.pickerKind = "session"
	m.pickerFilter = ""
	m.pickerFilterPending = ""
	m.showPicker = true
	m.pushPickerModal()

	// Load first page of sessions (progressive loading)
	return loadSessionRefsCmd(m.workDir, seq, sessionPickerPageSize, 0)
}

// loadMoreSessions loads the next page of sessions from disk and appends to the picker.
func (m *model) loadMoreSessions() tea.Cmd {
	if !m.pickerSessionMore {
		return nil
	}
	m.pickerSessionLoading = true
	m.pickerSessionLoadSeq++
	seq := m.pickerSessionLoadSeq
	offset := m.pickerSessionPage * sessionPickerPageSize
	return loadSessionRefsCmd(m.workDir, seq, sessionPickerPageSize, offset)
}

// appendSessionRefs appends newly loaded session refs and rebuilds picker items.
func (m *model) appendSessionRefs(newRefs []session.Ref, total int) {
	m.pickerSessionRefs = append(m.pickerSessionRefs, newRefs...)
	m.pickerSessionTotal = total
	m.pickerSessionPage++
	m.rebuildSessionPickerItems()
	m.pickerSessionMore = len(m.pickerSessionRefs) < m.pickerSessionTotal
}

// loadAllSessions loads all sessions into the picker (used when filtering).
// Returns a tea.Cmd to fetch all remaining sessions from disk.
func (m *model) loadAllSessions() tea.Cmd {
	if !m.pickerSessionMore {
		return nil
	}
	m.pickerSessionLoading = true
	m.pickerSessionLoadSeq++
	seq := m.pickerSessionLoadSeq
	offset := len(m.pickerSessionRefs)
	// Load all remaining sessions in one batch
	remaining := m.pickerSessionTotal - offset
	return loadSessionRefsCmd(m.workDir, seq, remaining, offset)
}

// pickerScrollPercent returns how far through the items the cursor is (0.0 - 1.0).
func (m model) pickerScrollPercent() float64 {
	items, _ := m.pickerVisibleItems()
	if len(items) <= 1 {
		return 1.0
	}
	return float64(m.pickerIndex) / float64(len(items)-1)
}

func (m *model) openEditorPicker() {
	m.input.Blur()
	items := []string{"nvim", "vim", "nano", "code --wait", "cursor --wait"}
	m.pickerKind = "editor"
	m.pickerItems = items
	m.pickerValues = items
	m.pickerIsHeader = nil
	m.pickerIndex = 0
	m.pickerFilter = ""
	m.showPicker = true
	m.pushPickerModal()
}

func (m *model) openEditorModePicker() {
	m.input.Blur()
	items := []string{config.EditorModeExternal, config.EditorModeTmuxSplit, config.EditorModeTmuxWindow}
	m.pickerKind = "editor-mode"
	m.pickerItems = items
	m.pickerValues = items
	m.pickerIsHeader = nil
	m.pickerIndex = 0
	m.pickerFilter = ""
	m.showPicker = true
	m.pushPickerModal()
}

func (m *model) openMessagePicker() {
	m.input.Blur()
	items := make([]string, 0, len(m.messages))
	values := make([]string, 0, len(m.messages))
	for i, msg := range m.messages {
		if !isRevertibleUserMessage(msg) {
			continue
		}
		preview := strings.TrimSpace(msg.text)
		if len(preview) > 80 {
			preview = preview[:77] + "..."
		}
		items = append(items, fmt.Sprintf("[%d] %s", i, preview))
		values = append(values, fmt.Sprintf("%d", i))
	}
	m.pickerKind = "message"
	m.pickerItems = items
	m.pickerValues = values
	m.pickerIsHeader = nil
	m.pickerIndex = len(items) - 1
	if m.pickerIndex < 0 {
		m.pickerIndex = 0
	}
	m.pickerFilter = ""
	m.showPicker = true
	m.pushPickerModal()
}

func isRevertibleUserMessage(msg message) bool {
	if msg.role != roleUser {
		return false
	}
	if msg.raw != nil && msg.raw.Role != "user" {
		return false
	}
	return strings.TrimSpace(msg.text) != ""
}

func (m *model) closePicker() {
	// If the theme picker is cancelled (Esc/click outside, not Enter), revert
	// to the theme that was active when the picker was opened. On Enter,
	// selectPickerIndex closes the picker first, then /themes sets the new
	// theme permanently — the revert is immediately overwritten.
	if m.pickerKind == "theme" && m.pickerSavedTheme != "" && m.config != nil {
		m.config.Ocode.TUI.Theme = m.pickerSavedTheme
		m.applyTheme()
	}
	m.pickerSavedTheme = ""
	m.showPicker = false
	m.popPickerModal()
	m.pickerKind = ""
	m.pickerImageOnly = false
	m.pickerItems = nil
	m.pickerValues = nil
	m.pickerIsHeader = nil
	m.pickerIndex = 0
	m.pickerFilter = ""
	m.pickerFilterPending = ""
	m.pickerFilterSeq++
	m.pickerMultiSelect = false
	m.pickerChecked = nil
	m.pickerSessionRefs = nil
	m.pickerSessionPage = 0
	m.pickerSessionTotal = 0
	m.pickerSessionMore = false
	m.pickerSessionLoading = false
	m.pickerSessionLoadErr = ""
	m.pickerSessionLoadSeq++
	m.pickerLoadingAll = false
	m.pickerRefreshing = false
	m.input.Focus()
}

// modelPickerKeywords splits a model picker query into keywords, treating
// whitespace and dashes as separators so e.g. "gpt 4o" and "gpt-4o" both
// produce ["gpt", "4o"].
// modelPickerLabel renders a picker row label for a "provider/model" id.
// When the models.dev registry knows a display name for the model (e.g.
// "Ox Alpha Free" for the zen codename "opencode/x-preview-f-free"), it is
// appended after an em dash so codename/stealth ids stay recognizable. The
// name is part of the label, so the picker's fuzzy filter matches it too.
// The row's *value* stays the raw id — only the label is decorated.
func modelPickerLabel(id string) string {
	name := agent.ModelDisplayName(id)
	if name == "" || name == id {
		return id
	}
	if _, model := splitPickerModel(id); model != "" && name == model {
		return id // name is just the bare id restated — nothing to add
	}
	return id + " — " + name
}

func modelPickerKeywords(query string) []string {
	return strings.FieldsFunc(query, func(r rune) bool {
		return r == ' ' || r == '\t' || r == '\n' || r == '\r' || r == '-' || r == '_'
	})
}

// modelPickerMatches reports whether `candidate` matches the user's filter
// query using keyword-based AND-fuzzy matching: every whitespace/dash
// separated keyword in the query must fuzzy-match the candidate.
// `candidate` must already be lower-cased; the helper does not normalize it.
// We require a score >= 100_000 (the multi-token tier floor) to reject the
// subsequence fallback (tier 5, starting at 10_000). With 5 000+ provider
// models, subsequence matching produces hundreds of false positives because
// individual characters of the query (e.g. "claude") appear scattered across
// unrelated model IDs, making provider sections appear unfiltered.
func modelPickerMatches(lower, filter string) bool {
	keywords := modelPickerKeywords(filter)
	if len(keywords) == 0 {
		return true
	}
	for _, kw := range keywords {
		if fuzzyScore(lower, strings.ToLower(kw)) < 100_000 {
			return false
		}
	}
	return true
}

func (m model) pickerVisibleItems() ([]string, []string) {
	if (m.pickerKind == "model" || m.pickerKind == "advisor" || m.pickerKind == "small-model" || m.pickerKind == "permission-model" || m.pickerKind == "redaction-model" || m.pickerKind == "embedding-model" || m.pickerKind == "ocr-model" || m.pickerKind == "image-model") && m.pickerFilter != "" {
		items := make([]string, 0, len(m.pickerItems))
		values := make([]string, 0, len(m.pickerValues))
		for i, item := range m.pickerItems {
			if i < len(m.pickerIsHeader) && m.pickerIsHeader[i] {
				header := item
				sectionItems := []string{}
				sectionValues := []string{}
				for j := i + 1; j < len(m.pickerItems); j++ {
					if j < len(m.pickerIsHeader) && m.pickerIsHeader[j] {
						break
					}
					value := ""
					if j < len(m.pickerValues) {
						value = m.pickerValues[j]
					}
					candidate := strings.ToLower(m.pickerItems[j])
					if value != "" {
						candidate += " " + strings.ToLower(value)
					}
					if modelPickerMatches(candidate, m.pickerFilter) {
						sectionItems = append(sectionItems, m.pickerItems[j])
						sectionValues = append(sectionValues, value)
					}
				}
				if len(sectionItems) > 0 {
					items = append(items, header)
					values = append(values, "")
					items = append(items, sectionItems...)
					values = append(values, sectionValues...)
				}
			}
		}
		return items, values
	}

	valuesFor := func(items []string) []string {
		if len(m.pickerValues) != len(m.pickerItems) {
			return items
		}
		values := make([]string, 0, len(items))
		used := make(map[int]struct{})
		for _, item := range items {
			for i, original := range m.pickerItems {
				if item != original {
					continue
				}
				if _, ok := used[i]; ok {
					continue
				}
				used[i] = struct{}{}
				values = append(values, m.pickerValues[i])
				break
			}
		}
		return values
	}

	if m.pickerFilter == "" {
		return m.pickerItems, valuesFor(m.pickerItems)
	}

	items := fuzzyFilter(m.pickerItems, m.pickerFilter)
	return items, valuesFor(items)
}

func (m model) pickerVisibleRange() (int, int) {
	const maxRows = 15
	items, _ := m.pickerVisibleItems()
	start := 0
	if m.pickerIndex >= maxRows {
		start = m.pickerIndex - maxRows + 1
	}
	end := start + maxRows
	if end > len(items) {
		end = len(items)
	}
	return start, end
}

func (m model) pickerRowForY(y int) (int, bool) {
	if !m.showPicker {
		return 0, false
	}
	start, end := m.pickerVisibleRange()
	idx := y - 3 // border top + header + blank line
	if idx < 0 || start+idx >= end {
		return 0, false
	}
	row := start + idx
	isFiltered := (m.pickerKind == "model" || m.pickerKind == "advisor" || m.pickerKind == "permission-model" || m.pickerKind == "small-model" || m.pickerKind == "recap-model" || m.pickerKind == "autocontinue-model" || m.pickerKind == "explorer-model" || m.pickerKind == "context-model" || m.pickerKind == "redaction-model" || m.pickerKind == "embedding-model" || m.pickerKind == "ocr-model" || m.pickerKind == "image-model") && m.pickerFilter != ""
	if !isFiltered && row < len(m.pickerIsHeader) && m.pickerIsHeader[row] {
		return 0, false
	}
	return row, true
}

func (m model) selectPickerIndex(index int) (tea.Model, tea.Cmd) {
	items, values := m.pickerVisibleItems()
	if len(items) == 0 || index < 0 || index >= len(items) {
		if m.pickerKind == "session" && m.pickerSessionLoading {
			return m, nil
		}
		m.closePicker()
		return m, nil
	}
	isFiltered := (m.pickerKind == "model" || m.pickerKind == "advisor" || m.pickerKind == "permission-model" || m.pickerKind == "small-model" || m.pickerKind == "recap-model" || m.pickerKind == "autocontinue-model" || m.pickerKind == "explorer-model" || m.pickerKind == "context-model" || m.pickerKind == "redaction-model" || m.pickerKind == "embedding-model" || m.pickerKind == "ocr-model" || m.pickerKind == "image-model") && m.pickerFilter != ""
	if !isFiltered && index < len(m.pickerIsHeader) && m.pickerIsHeader[index] {
		m.closePicker()
		return m, nil
	}
	selected := values[index]
	kind := m.pickerKind
	m.closePicker()
	m.input.Reset()
	if kind == "session" {
		return m.handleCommand("/session load " + selected)
	}
	if kind == "message" {
		idx, _ := strconv.Atoi(selected)
		input := m.messages[idx].text
		m.messages = m.messages[:idx]
		m.input.SetValue(input)
		m.renderTranscript()
		m.viewport.GotoBottom()
		// Claude Code keeps its own history under a CLI session id. Drop it so
		// the restored message starts a fresh CLI conversation seeded with the
		// kept turns instead of resuming the ones just truncated. replaceSession
		// below persists the fresh-start marker from the agent's state.
		if m.agent != nil {
			m.agent.ResetClaudeCodeConversation()
			// The rewind is session-level: arm the marker even when the active
			// model is not Claude Code, so switching to it later starts fresh
			// and replays the kept turns instead of hard-erroring on the
			// missing CLI session id.
			m.agent.SetClaudeCodeRewindPending(true)
		}
		// Rewind (partial or to-empty) is an explicit transcript truncation:
		// it must go through the replace path — an ordinary save would now
		// conflict against the longer stored history instead of truncating.
		m.replaceSession()
		return m, nil
	}
	if kind == "theme" {
		return m.handleCommand("/themes " + selected)
	}
	if kind == "editor" {
		return m.handleCommand("/editor " + selected)
	}
	if kind == "editor-mode" {
		return m.handleCommand("/editor-mode " + selected)
	}
	if kind == "advisor" {
		return m.handleCommand("/advisor " + selected)
	}
	if kind == "permission-model" {
		if selected == "auto" {
			return m.handleCommand("/permissions model auto")
		}
		return m.handleCommand("/permissions model " + selected)
	}
	if kind == "redaction-model" {
		return m.handleCommand("/mask model " + selected)
	}
	if kind == "small-model" {
		return m.handleCommand("/small-model " + selected)
	}
	if kind == "recap-model" {
		return m.handleCommand("/recap model " + selected)
	}
	if kind == "explorer-model" {
		return m.handleCommand("/explorer-model " + selected)
	}
	if kind == "context-model" {
		return m.handleCommand("/context-model " + selected)
	}
	if kind == "autocontinue-model" {
		return m.handleCommand("/autocontinue model " + selected)
	}
	if kind == "embedding-model" {
		return m.handleCommand("/discover model " + selected)
	}
	if kind == "ocr-model" {
		return m.handleCommand("/ocr model " + selected)
	}
	if kind == "image-model" {
		return m.handleCommand("/image model " + selected)
	}
	return m.handleCommand("/models " + selected)
}

func (m model) renderPicker() string {
	hintLine := hintStyle.Render("↑/↓ select · Enter confirm · Esc cancel · type to filter")
	if isMultiSelectPickerKind(m.pickerKind) {
		hintLine = hintStyle.Render("↑/↓ move · Space toggle · Enter confirm · Esc cancel · type to filter")
	} else if m.pickerKind == "model" || m.pickerKind == "permission-model" || m.pickerKind == "small-model" || m.pickerKind == "recap-model" || m.pickerKind == "autocontinue-model" || m.pickerKind == "explorer-model" || m.pickerKind == "context-model" || m.pickerKind == "redaction-model" || m.pickerKind == "embedding-model" || m.pickerKind == "image-model" {
		hintLine = hintStyle.Render("↑/↓ select · Enter confirm · ctrl+f favorite · ctrl+r refresh · Esc cancel · type to filter")
	} else if m.pickerKind == "advisor" || m.pickerKind == "ocr-model" {
		hintLine = hintStyle.Render("↑/↓ select · Enter confirm · ctrl+r refresh · Esc cancel · type to filter")
	} else if m.pickerKind == "session" {
		hintLine = hintStyle.Render("↑/↓ select · Enter confirm · ctrl+d delete · Esc cancel · type to filter")
	}

	title := "Select model"
	if m.pickerKind == "session" {
		title = "Resume session"
	}
	if m.pickerKind == "message" {
		title = "Revert to message"
	}
	if m.pickerKind == "theme" {
		title = "Select theme"
	}
	if m.pickerKind == "editor" {
		title = "Select editor"
	}
	if m.pickerKind == "editor-mode" {
		title = "Select editor mode"
	}
	if m.pickerKind == "permission-model" {
		title = "Select permission model"
	}
	if m.pickerKind == "image-model" {
		title = "Select image model"
	}
	if m.pickerKind == "small-model" {
		title = "Select small model"
	}
	if m.pickerKind == "redaction-model" {
		title = "Select tier-2 scanning model"
	}
	if m.pickerKind == "autocontinue-model" {
		title = "Select auto-continue judge model"
	}
	if m.pickerKind == "advisor" {
		title = "Select advisor model"
	}
	if m.pickerKind == "embedding-model" {
		title = "Select query-embedding model"
	}
	if m.pickerKind == "ocr-model" {
		title = "Select OCR backend + model"
	}
	if m.pickerKind == "localmodel-enable" {
		title = "Enable local models (Space to toggle, Enter to confirm)"
	}
	if m.pickerKind == "localmodel-add" {
		title = "Add local models (Space to toggle, Enter to confirm)"
	}
	if m.pickerKind == "tanstack-intent-install" {
		title = "Install " + skill.IntentPackageName + " skills (Space to toggle, Enter to confirm)"
	}
	header := m.styles.Header.Render(title) + "  " + hintStyle.Render("filter: "+m.pickerFilterPending+"_")

	items, _ := m.pickerVisibleItems()
	var body strings.Builder
	if len(items) == 0 {
		empty := "(no models — check provider auth or network)"
		if m.pickerKind == "session" {
			if m.pickerSessionLoading {
				empty = "(loading sessions…)"
			} else if m.pickerSessionLoadErr != "" {
				empty = "(failed to load sessions: " + m.pickerSessionLoadErr + ")"
			} else {
				empty = "(no sessions)"
			}
		}
		if m.pickerKind == "message" {
			empty = "(no user messages)"
		}
		if m.pickerKind == "theme" {
			empty = "(no themes)"
		}
		if m.pickerKind == "editor" {
			empty = "(no editors available)"
		}
		if m.pickerKind == "editor-mode" {
			empty = "(no editor modes available)"
		}
		body.WriteString(hintStyle.Render(empty))
	} else {
		isFiltered := (m.pickerKind == "model" || m.pickerKind == "advisor" || m.pickerKind == "permission-model" || m.pickerKind == "small-model" || m.pickerKind == "recap-model" || m.pickerKind == "autocontinue-model" || m.pickerKind == "explorer-model" || m.pickerKind == "context-model" || m.pickerKind == "redaction-model" || m.pickerKind == "embedding-model" || m.pickerKind == "ocr-model" || m.pickerKind == "image-model") && m.pickerFilter != ""
		start, end := m.pickerVisibleRange()
		for i := start; i < end; i++ {
			line := items[i]
			isHeader := !isFiltered && i < len(m.pickerIsHeader) && m.pickerIsHeader[i]
			displayLine := line
			if m.pickerMultiSelect && line != "" && !isHeader {
				// Use pickerValues as checkbox key; skip decoration when
				// visible items diverge from values (e.g. filtered view).
				if i < len(m.pickerValues) {
					val := m.pickerValues[i]
					prefix := "[ ] "
					if val != "" && m.pickerChecked != nil && m.pickerChecked[val] {
						prefix = "[x] "
					}
					displayLine = prefix + line
				}
			}
			switch {
			case line == "":
				// spacer line
			case isHeader:
				body.WriteString(hintStyle.Render("  " + line))
			case i == m.pickerIndex:
				body.WriteString(m.styles.Selected.Render(" " + displayLine + " "))
			default:
				body.WriteString("  " + displayLine)
			}
			body.WriteString("\n")
		}
		const maxRows = 15
		if len(items) > maxRows {
			if m.pickerKind == "session" && m.pickerSessionMore {
				body.WriteString(hintStyle.Render(fmt.Sprintf("  …%d of %d shown ↓ scroll for more", end-start, m.pickerSessionTotal)))
			} else {
				body.WriteString(hintStyle.Render(fmt.Sprintf("  …%d of %d shown", end-start, len(items))))
			}
		} else if m.pickerKind == "session" && m.pickerSessionMore {
			body.WriteString(hintStyle.Render(fmt.Sprintf("  …%d of %d shown ↓ scroll for more", end-start, m.pickerSessionTotal)))
		}
		if m.pickerLoadingAll && (m.pickerKind == "model" || m.pickerKind == "advisor" || m.pickerKind == "permission-model" || m.pickerKind == "small-model" || m.pickerKind == "redaction-model" || m.pickerKind == "ocr-model" || m.pickerKind == "image-model") {
			body.WriteString(hintStyle.Render("  ~ loading all models\u2026"))
		}

	}
	width := m.width - 4
	if width < 40 {
		width = 40
	}
	if m.pickerKind == "session" && m.sessionDeleteConfirm {
		return borderStyle.Width(width).Render(m.renderSessionDeleteConfirmDialog(width))
	}

	filteredItems, _ := m.pickerVisibleItems()
	start, end := m.pickerVisibleRange()
	visibleCount := end - start
	if visibleCount < 1 {
		visibleCount = 1
	}
	totalForScrollbar := len(filteredItems)
	if m.pickerKind == "session" && m.pickerSessionTotal > totalForScrollbar {
		totalForScrollbar = m.pickerSessionTotal
	}
	sb := renderListScrollbar(visibleCount, totalForScrollbar, start, visibleCount)
	bodyStr := body.String()
	hintStr := hintLine
	sbLines := strings.Split(sb, "\n")
	bodyLines := strings.Split(strings.TrimRight(bodyStr, "\n"), "\n")
	for i, bLine := range bodyLines {
		sbCol := scrollbarTrackStyle.Render(scrollbarTrack)
		if i < len(sbLines) {
			sbCol = sbLines[i]
		}
		bodyLines[i] = bLine + sbCol
	}
	inner := header + "\n\n" + strings.Join(bodyLines, "\n")
	if m.pickerKind == "theme" {
		inner += "\n\n" + m.renderThemePreview(width)
	}
	inner += "\n" + hintStr
	return borderStyle.Width(width).Render(inner)
}

// renderThemePreview renders a compact chat-tab mockup using the current theme
// styles, shown at the bottom of the theme picker so the user can see how the
// selected theme looks on the actual chat UI.
func (m model) renderThemePreview(width int) string {
	// Clamp the preview to a reasonable size.
	pw := width - 6 // leave margin on each side
	if pw < 30 {
		pw = 30
	}
	if pw > 72 {
		pw = 72
	}

	// Build the preview pieces using the live theme styles.
	headerLine := m.styles.Header.Render(ocodeBrandIcon+" ocode") + "  " + m.styles.Hint.Render("/theme")

	userLabel := m.styles.User.Render("You")
	userMsg := m.styles.Text.Inline(true).Render(" what's new?")
	userBubble := borderStyle.Copy().
		BorderForeground(m.styles.User.GetForeground()).
		Width(pw - 2).
		Render(userLabel + " " + userMsg)

	asstLabel := m.styles.Assistant.Render("Assistant")
	asstMsg := m.styles.Text.Inline(true).Render(" I'm here to help!")
	asstBubble := lipgloss.NewStyle().
		Width(pw-2).
		Padding(0, 1).
		Render(asstLabel + " " + asstMsg)

	inputPlaceholder := m.styles.Hint.Render(" Type a message…")
	inputPreview := m.styles.Border.Copy().
		Width(pw - 2).
		Render(inputPlaceholder)

	// Status bar with auto-width — it should stretch to the full preview width.
	statusStyle := m.styles.Status.Copy().Width(pw)

	var preview strings.Builder
	preview.WriteString(headerLine)
	preview.WriteString("\n\n")
	preview.WriteString(userBubble)
	preview.WriteString("\n")
	preview.WriteString(asstBubble)
	preview.WriteString("\n")
	preview.WriteString(inputPreview)
	preview.WriteString("\n")
	preview.WriteString(statusStyle.Render(" build · idle   "))

	return m.styles.Dim.Render("Preview:") + "\n" + preview.String()
}

func (m *model) cycleAgentMode() {
	specs := agent.PrimaryAgentSpecs()
	if len(specs) == 0 {
		return
	}
	m.currentAgentIdx = (m.currentAgentIdx + 1) % len(specs)
	spec := specs[m.currentAgentIdx]
	if m.agent != nil {
		m.agent.SetSpec(&spec)
	}
}

func (m *model) openRedactionModelPicker() tea.Cmd {
	// Reuse the model picker listing with kind="redaction-model" so picker
	// selection saves the tier-2 redaction scanning model instead of the active model.
	cmd := m.openModelPicker()
	m.pickerKind = "redaction-model"
	// The tier-2 scanner is typically a local model — surface registered
	// /localmodel entries (e.g. local/bonsai-8b-mlx-1bit) so they can be
	// selected from the picker instead of only typed, mirroring the
	// permission-model picker. Only enabled entries are listed: a disabled
	// model cannot be started by the local-model lifecycle, so it could
	// never serve a scan.
	m.appendRedactionModelLocalModels()
	return cmd
}

func (m *model) openEmbeddingModelPicker() {
	m.input.Blur()
	var items, values []string
	var isHeader []bool
	appendH := func(l string) {
		items = append(items, l)
		values = append(values, "")
		isHeader = append(isHeader, true)
	}
	appendM := func(l, v string) {
		items = append(items, l)
		values = append(values, v)
		isHeader = append(isHeader, false)
	}

	appendH("HTTP embedding models")
	for _, em := range discovery.HTTPModels { // sorted by ID in the registry
		appendM("  "+em.ID, em.ID)
	}
	// The local backend offers one model per host manifest (e.g. BGE-M3 via
	// llama.cpp, LFM2.5-Embedding via MLX on Apple Silicon). We list them all
	// rather than hardcoding a name, and mark the recommended default so the
	// picker can't silently drift from the manifest. If the host has no local
	// manifest, skip the section so we don't show a model that will fail with
	// "not supported on this platform" at spawn time.
	if mans := discovery.LocalManifestsForHost(); len(mans) > 0 {
		appendH("Local (downloaded on first use)")
		def := discovery.DefaultLocalModelID()
		for _, man := range mans {
			localLabel := "  " + man.ModelID
			if man.ModelID == def {
				localLabel += " (default)"
			}
			if m.config != nil {
				if st := m.config.Ocode.Discovery.LocalModelStatus; st != "" && st != "none" {
					localLabel += " (" + st + ")"
				}
			}
			appendM(localLabel, man.ModelID)
		}
	}

	m.pickerKind = "embedding-model"
	m.pickerItems = items
	m.pickerValues = values
	m.pickerIsHeader = isHeader
	m.pickerIndex = 0
	m.pickerFilter = ""
	m.pickerFilterPending = ""
	m.showPicker = true
}

func (m *model) openSmallModelPicker() tea.Cmd {
	// Reuse the model picker listing with kind="small-model" so picker
	// selection saves the small model instead of switching the active model.
	cmd := m.openModelPicker()
	m.pickerKind = "small-model"
	m.prependSmallModelClearOption()
	return cmd
}

func (m *model) prependSmallModelClearOption() {
	if m.pickerKind != "small-model" {
		return
	}
	m.pickerItems = append([]string{"  auto (resolve from priority list)"}, m.pickerItems...)
	m.pickerValues = append([]string{"auto"}, m.pickerValues...)
	m.pickerIsHeader = append([]bool{false}, m.pickerIsHeader...)
}

func (m *model) openRecapModelPicker() tea.Cmd {
	// Reuse the model picker listing with kind="recap-model" so picker
	// selection saves the recap model instead of switching the active model.
	cmd := m.openModelPicker()
	m.pickerKind = "recap-model"
	m.prependRecapModelClearOption()
	return cmd
}

func (m *model) prependRecapModelClearOption() {
	if m.pickerKind != "recap-model" && m.pickerKind != "autocontinue-model" {
		return
	}
	m.pickerItems = append([]string{"  auto (resolve from priority list)"}, m.pickerItems...)
	m.pickerValues = append([]string{"auto"}, m.pickerValues...)
	m.pickerIsHeader = append([]bool{false}, m.pickerIsHeader...)
}

func (m *model) openExplorerModelPicker() tea.Cmd {
	// Reuse the model picker listing with kind="explorer-model" so picker
	// selection saves the explorer agent (explore/scout) model instead of
	// switching the active model.
	cmd := m.openModelPicker()
	m.pickerKind = "explorer-model"
	m.prependExplorerModelClearOption()
	return cmd
}

func (m *model) prependExplorerModelClearOption() {
	if m.pickerKind != "explorer-model" {
		return
	}
	m.pickerItems = append([]string{"  auto (fall back to small/main model)"}, m.pickerItems...)
	m.pickerValues = append([]string{"auto"}, m.pickerValues...)
	m.pickerIsHeader = append([]bool{false}, m.pickerIsHeader...)
}

func (m *model) openContextModelPicker() tea.Cmd {
	// Reuse the model picker listing with kind="context-model" so picker
	// selection saves the context agent (context/doc-sync) model instead of
	// switching the active model.
	cmd := m.openModelPicker()
	m.pickerKind = "context-model"
	m.prependContextModelClearOption()
	return cmd
}

func (m *model) prependContextModelClearOption() {
	if m.pickerKind != "context-model" {
		return
	}
	m.pickerItems = append([]string{"  auto (fall back to small/main model)"}, m.pickerItems...)
	m.pickerValues = append([]string{"auto"}, m.pickerValues...)
	m.pickerIsHeader = append([]bool{false}, m.pickerIsHeader...)
}

func (m *model) openAutoContinueModelPicker() tea.Cmd {
	// Reuse the model picker listing with kind="autocontinue-model" so
	// picker selection saves the auto-continue judge model instead of
	// switching the active model.
	cmd := m.openModelPicker()
	m.pickerKind = "autocontinue-model"
	// The judge is typically a local model, same rationale as
	// redaction-model — surface registered /localmodel entries.
	m.appendAutoContinueModelLocalModels()
	m.prependAutoContinueModelClearOption()
	return cmd
}

// appendAutoContinueModelLocalModels mirrors appendRedactionModelLocalModels
// for kind="autocontinue-model".
func (m *model) appendAutoContinueModelLocalModels() {
	if m.pickerKind != "autocontinue-model" || m.config == nil {
		return
	}
	ids := make([]string, 0, len(m.config.Ocode.LocalModels))
	for id, lm := range m.config.Ocode.LocalModels {
		if lm.Enabled {
			ids = append(ids, id)
		}
	}
	if len(ids) == 0 {
		return
	}
	sort.Strings(ids)
	m.pickerItems = append(m.pickerItems, "Local Models")
	m.pickerValues = append(m.pickerValues, "")
	m.pickerIsHeader = append(m.pickerIsHeader, true)
	for _, id := range ids {
		m.pickerItems = append(m.pickerItems, "  "+id)
		m.pickerValues = append(m.pickerValues, id)
		m.pickerIsHeader = append(m.pickerIsHeader, false)
	}
}

func (m *model) prependAutoContinueModelClearOption() {
	if m.pickerKind != "autocontinue-model" {
		return
	}
	m.pickerItems = append([]string{"  none (StepLimitHit only, no extra LLM call)"}, m.pickerItems...)
	m.pickerValues = append([]string{"none"}, m.pickerValues...)
	m.pickerIsHeader = append([]bool{false}, m.pickerIsHeader...)
}
