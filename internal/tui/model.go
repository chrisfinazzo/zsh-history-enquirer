package tui

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
	"time"

	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"

	"github.com/zthxxx/zshireki/internal/config"
	"github.com/zthxxx/zshireki/internal/highlight"
	"github.com/zthxxx/zshireki/internal/history"
	"github.com/zthxxx/zshireki/internal/search"
	"github.com/zthxxx/zshireki/internal/theme"
)

const (
	defaultTermWidth  = 80
	defaultTermHeight = 24
	gutterWidth       = 2
	minFooterListRows = 4
	minFooterHintCols = 64
	minTailPeekRows   = 2
	minHangWrapWidth  = 10
	hangWrapIndent    = "  "

	gutterFocusedText   = "▎ "
	gutterUnfocusedText = "· "
	gutterRailStart     = "╭ "
	gutterRailMid       = "│ "
	gutterRailEnd       = "╰ "
	gutterBlankText     = "  "
	noMatchesText       = "(no matches)"
	footerHintText      = "^R/↓ next · ↵ insert · Esc keep"
)

// Result captures the final outcome emitted by the interactive TUI.
type Result struct {
	Text      string
	Confirmed bool
}

type uiStyles struct {
	gutterFocus lipgloss.Style
	dim         lipgloss.Style
	footer      lipgloss.Style
}

type modelDeps struct {
	entries               []history.Entry
	matcher               search.Matcher
	hl                    highlight.Highlighter
	limit                 int
	colorEnabled          bool
	altScreen             bool
	promptPrefix          string
	rawInitialQuery       string
	sanitizedInitialQuery string
	keys                  keyMap
	// styles, promptPrefix and the highlighter palette are re-resolved once,
	// when the terminal reports its background color (see applyTheme).
	styles        uiStyles
	opts          config.Options
	fallbackLight bool
}

type modelState struct {
	prefixLines []string
	input       textinput.Model
	matches     []search.Match
	vp          Viewport
	width       int
	height      int
	result      Result
	quitting    bool
	// themePending holds the first frame until the background color query
	// resolves, so a light terminal never flashes the dark palette.
	themePending bool
}

type wrappedRow struct {
	text       string
	isSoftWrap bool
}

// Model implements tea.Model for the inline zshireki history search widget.
// Immutable dependencies and copy-on-write state are held behind pointers so
// passing Model by value satisfies tea.Model cheaply while preserving Elm
// value semantics across Update calls.
type Model struct {
	deps  *modelDeps
	state *modelState
}

// NewModel constructs an initialized inline history search Model ready to run
// in a Bubble Tea v2 program.
func NewModel(
	entries []history.Entry,
	opts config.Options,
	matcher search.Matcher,
	hl highlight.Highlighter,
) Model {
	limit := opts.Limit
	if limit <= 0 {
		limit = config.DefaultLimit
	}

	colorEnabled := !opts.NoColor
	if hl != nil && !hl.Enabled() {
		colorEnabled = false
	}

	pal := theme.ForBackground(opts.Theme == theme.Light)
	if colorEnabled && hl != nil {
		hl.SetPalette(&pal)
	}
	fallbackLight, _ := theme.LightFromCOLORFGBG(os.Getenv("COLORFGBG"))
	promptPrefix := resolvePromptPrefix(opts, colorEnabled, &pal)
	prefixLines, activeLine := splitQueryLines(opts.Query)

	tiPrompt := ""
	if len(prefixLines) == 0 {
		tiPrompt = fitPromptPrefix(promptPrefix, defaultTermWidth, colorEnabled)
	}
	ti := newTextInput(activeLine, tiPrompt, inputWidthFor(defaultTermWidth, ansi.StringWidth(tiPrompt)))

	styles := newUIStyles(colorEnabled, &pal)

	m := Model{
		deps: &modelDeps{
			entries:               entries,
			matcher:               matcher,
			hl:                    hl,
			limit:                 limit,
			colorEnabled:          colorEnabled,
			altScreen:             opts.AltScreen,
			promptPrefix:          promptPrefix,
			rawInitialQuery:       opts.Query,
			sanitizedInitialQuery: joinQueryLines(prefixLines, ti.Value()),
			keys:                  defaultKeyMap(),
			styles:                styles,
			opts:                  opts,
			fallbackLight:         fallbackLight,
		},
		state: &modelState{
			prefixLines:  prefixLines,
			input:        ti,
			vp:           Viewport{},
			width:        defaultTermWidth,
			height:       defaultTermHeight,
			themePending: colorEnabled && opts.Theme == theme.Auto,
		},
	}

	m.refilter()
	return m
}

// Result returns the confirmed command or preserved query text once the model
// exits.
func (m Model) Result() Result {
	if m.state == nil {
		return Result{}
	}
	return m.state.result
}

// Init asks the terminal for its background color when the theme is auto:
// OSC 11 followed by DA1, which every terminal answers. Replies arrive in
// order, so DA1 without an OSC 11 reply first means OSC 11 is unsupported and
// no timeout has to elapse (the approach of github.com/bash/terminal-colorsaurus,
// which bat uses). Otherwise it starts no commands, timers or probes.
func (m Model) Init() tea.Cmd {
	if m.state == nil || !m.state.themePending {
		return nil
	}
	return tea.Batch(
		tea.Raw(ansi.RequestBackgroundColor+ansi.RequestPrimaryDeviceAttributes),
		tea.Tick(themeQueryTimeout, func(time.Time) tea.Msg { return themeTimeoutMsg{} }),
	)
}

// themeQueryTimeout bounds the wait for terminals answering neither query.
const themeQueryTimeout = 100 * time.Millisecond

type themeTimeoutMsg struct{}

// applyTheme switches every styled element to the palette for the
// background and releases the held first frame.
func (m *Model) applyTheme(light bool) {
	m.state.themePending = false
	pal := theme.ForBackground(light)
	m.deps.styles = newUIStyles(m.deps.colorEnabled, &pal)
	if m.deps.hl != nil {
		m.deps.hl.SetPalette(&pal)
	}
	m.deps.promptPrefix = resolvePromptPrefix(m.deps.opts, m.deps.colorEnabled, &pal)
	m.syncInputLayout()
}

func newUIStyles(colorEnabled bool, pal *theme.Palette) uiStyles {
	if !colorEnabled {
		return uiStyles{}
	}
	return uiStyles{
		gutterFocus: lipgloss.NewStyle().Bold(true).Foreground(pal.Gutter).Inline(true),
		dim:         lipgloss.NewStyle().Faint(true).Inline(true),
		footer:      lipgloss.NewStyle().Faint(true).Inline(true),
	}
}

// Update processes terminal resize, bracketed paste, and keyboard messages.
func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if m.deps == nil || m.state == nil {
		return m, nil
	}

	next := *m.state
	m.state = &next

	switch msg := msg.(type) {
	case tea.BackgroundColorMsg:
		if m.state.themePending {
			m.applyTheme(!msg.IsDark())
		}
		return m, nil

	case uv.PrimaryDeviceAttributesEvent:
		// DA1 before any OSC 11 reply: the terminal does not report its background.
		if m.state.themePending {
			m.applyTheme(m.deps.fallbackLight)
		}
		return m, nil

	case themeTimeoutMsg:
		if m.state.themePending {
			m.applyTheme(m.deps.fallbackLight)
		}
		return m, nil

	case tea.WindowSizeMsg:
		newW := defaultTermWidth
		if msg.Width > 0 {
			newW = max(1, msg.Width)
		}
		newH := defaultTermHeight
		if msg.Height > 0 {
			newH = max(1, msg.Height)
		}
		changed := newW != m.state.width || newH != m.state.height
		m.state.width = newW
		m.state.height = newH
		if changed {
			m.state.vp.ResetForResize()
		}
		m.syncInputLayout()
		m.reconcileViewport()
		return m, nil

	case tea.PasteMsg:
		cleaned := sanitizePaste(msg.Content)
		if cleaned == "" {
			return m, nil
		}
		prevVal := m.state.input.Value()
		updatedInput, cmd := m.state.input.Update(tea.PasteMsg{Content: cleaned})
		m.state.input = updatedInput
		if m.state.input.Value() != prevVal {
			m.refilter()
		}
		return m, cmd

	case tea.KeyPressMsg:
		return m.handleKeyPress(msg)
	}

	return m, nil
}

// View renders the inline prompt (single-line or multiline), bounded candidate
// list (with sticky auto-expand, intra-item scroll, structural rail boundaries,
// and tail peek), and adaptive footer. On the quitting frame it returns a
// single-space view so Bubble Tea v2.3.0 erases cleanly from the anchored top
// row without moving to row -1.
func (m Model) View() tea.View {
	if m.deps == nil || m.state == nil || m.state.quitting {
		if m.deps != nil && m.deps.altScreen {
			v := tea.NewView("")
			v.AltScreen = true
			v.MouseMode = tea.MouseModeNone
			v.Cursor = nil
			return v
		}
		// Bubble Tea v2.3.0's cursedRenderer.close moves to cellbuf.Height()-1;
		// an empty view yields height 0 -> MoveTo(0, -1) and erases row R-1.
		// A single space keeps height == 1 so teardown erases strictly from row R.
		v := tea.NewView(" ")
		v.AltScreen = false
		v.MouseMode = tea.MouseModeNone
		v.Cursor = nil
		return v
	}

	if m.state.themePending {
		v := tea.NewView("")
		v.AltScreen = m.deps.altScreen
		v.MouseMode = tea.MouseModeNone
		v.Cursor = nil
		return v
	}

	inputLines, cursorY := m.renderInputLines()
	footerRows := m.footerRowCount()
	baseBudget, maxBudget := m.listHeightBudgets(footerRows)
	contentWidth := m.contentWidth()
	query := m.currentQuery()
	maxRows := m.maxWidgetRows()

	lines := make([]string, 0, maxRows)
	lines = append(lines, inputLines...)

	cursor := 0
	focusedScroll := 0
	focusedTotalRows := 0
	listBudget := baseBudget

	if len(m.state.matches) == 0 {
		lines = append(lines, m.renderNoMatchesLine(contentWidth))
	} else {
		vp := m.state.vp
		heightOf := m.heightFunc(contentWidth)
		var offset, end int
		cursor, offset, end = vp.Reconcile(
			len(m.state.matches),
			baseBudget,
			maxBudget,
			heightOf,
		)
		listBudget = vp.ExpandedRows
		focusedScroll = vp.ItemScroll
		focusedTotalRows = heightOf(cursor)

		remaining := listBudget
		for idx := offset; idx < end && remaining > 0; idx++ {
			scroll := 0
			if idx == cursor {
				scroll = focusedScroll
			}
			candLines := m.renderCandidateLines(m.state.matches[idx], query, idx == cursor, contentWidth, listBudget, scroll)
			if len(candLines) > remaining {
				candLines = candLines[:remaining]
			}
			lines = append(lines, candLines...)
			remaining -= len(candLines)
		}
		if end < len(m.state.matches) && remaining >= minTailPeekRows {
			peekLines := m.renderCandidateLines(m.state.matches[end], query, false, contentWidth, remaining, 0)
			lines = append(lines, peekLines...)
		}
	}

	if footerRows > 0 {
		lines = append(lines, m.renderFooterLine(cursor, focusedScroll, focusedTotalRows, listBudget))
	}

	if len(lines) > maxRows {
		lines = lines[:maxRows]
	}

	v := tea.NewView(strings.Join(lines, "\n"))
	v.AltScreen = m.deps.altScreen
	v.MouseMode = tea.MouseModeNone
	if cur := m.state.input.Cursor(); cur != nil {
		cur.Y += cursorY
		if cur.X >= m.state.width {
			cur.X = max(0, m.state.width-1)
		}
		v.Cursor = cur
	}
	return v
}

func (m Model) handleKeyPress(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	keys := m.deps.keys

	// Priority 1: Confirm (Enter / Tab / Ctrl+J). Zero matches never sets Confirmed=true
	// so ZLE preserves $RBUFFER instead of overwriting $BUFFER.
	if key.Matches(msg, keys.confirm) {
		if len(m.state.matches) > 0 && m.state.vp.Cursor < len(m.state.matches) {
			m.state.result = Result{
				Text:      m.state.matches[m.state.vp.Cursor].Command,
				Confirmed: true,
			}
		} else {
			m.state.result = Result{
				Text:      m.cancelText(),
				Confirmed: false,
			}
		}
		m.state.quitting = true
		return m, tea.Quit
	}

	// Priority 2: Cancel (strict Esc, Ctrl+C, Ctrl+G). Always uses tea.Quit
	// (never tea.Interrupt) so Bubble Tea renders the quitting frame and erases cleanly.
	if isStrictEscape(msg) || key.Matches(msg, keys.cancel) {
		m.state.result = Result{
			Text:      m.cancelText(),
			Confirmed: false,
		}
		m.state.quitting = true
		return m, tea.Quit
	}

	// Priority 3: List navigation (intercepted before textinput).
	if m.handleNavigationKey(msg) {
		return m, nil
	}

	// Priority 4: Ignore unbound function keys, empty-input Ctrl+D, and
	// unbound Ctrl/Alt/Meta combos so they never cancel or emit garbage.
	if isFunctionKey(msg) {
		return m, nil
	}
	if isCtrlD(msg) && m.state.input.Value() == "" {
		return m, nil
	}
	if hasNonShiftModifier(msg.Mod) && !isAllowedInputEditKey(msg, &m.state.input.KeyMap) {
		return m, nil
	}

	// Priority 5: Join active line with preceding prefix line on Backspace at col 0.
	if len(m.state.prefixLines) > 0 &&
		m.state.input.Position() == 0 &&
		key.Matches(msg, m.state.input.KeyMap.DeleteCharacterBackward) {
		m.joinPreviousLine()
		return m, nil
	}

	// Priority 6: Delegate remaining printable input and whitelisted line editing.
	prevVal := m.state.input.Value()
	updatedInput, cmd := m.state.input.Update(msg)
	m.state.input = updatedInput
	if m.state.input.Value() != prevVal {
		m.refilter()
	}
	return m, cmd
}

func (m Model) joinPreviousLine() {
	lastIdx := len(m.state.prefixLines) - 1
	prevLine := m.state.prefixLines[lastIdx]
	if lastIdx == 0 {
		m.state.prefixLines = nil
	} else {
		m.state.prefixLines = slices.Clone(m.state.prefixLines[:lastIdx])
	}

	curActive := m.state.input.Value()
	m.state.input.Reset()
	m.state.input.SetValue(prevLine)
	sanitizedPrev := m.state.input.Value()
	joinPos := len([]rune(sanitizedPrev))

	m.syncInputLayoutWithValue(sanitizedPrev+curActive, joinPos)
	m.refilter()
}

func (m Model) syncInputLayout() {
	m.syncInputLayoutWithValue(m.state.input.Value(), m.state.input.Position())
}

// syncInputLayoutWithValue updates prompt and width and forces bubbles/v2/textinput
// to recompute its horizontal scroll window (offset/offsetRight), which SetWidth
// alone skips.
func (m Model) syncInputLayoutWithValue(val string, pos int) {
	prompt := ""
	if len(m.state.prefixLines) == 0 {
		prompt = fitPromptPrefix(m.deps.promptPrefix, m.state.width, m.deps.colorEnabled)
	}
	m.state.input.Prompt = prompt
	width := inputWidthFor(m.state.width, ansi.StringWidth(prompt))
	m.state.input.Reset()
	m.state.input.SetWidth(width)
	m.state.input.SetValue(val)
	m.state.input.SetCursor(pos)
}

func (m Model) handleNavigationKey(msg tea.KeyPressMsg) bool {
	keys := m.deps.keys
	total := len(m.state.matches)
	baseBudget, maxBudget := m.listHeightBudgets(m.footerRowCount())
	heightOf := m.heightFunc(m.contentWidth())

	switch {
	case key.Matches(msg, keys.down):
		m.state.vp.MoveDown(total, baseBudget, maxBudget, heightOf)
		return true
	case key.Matches(msg, keys.up):
		m.state.vp.MoveUp(total, baseBudget, maxBudget, heightOf)
		return true
	case key.Matches(msg, keys.pageDown):
		m.state.vp.PageDown(total, baseBudget, maxBudget, heightOf)
		return true
	case key.Matches(msg, keys.pageUp):
		m.state.vp.PageUp(total, baseBudget, maxBudget, heightOf)
		return true
	case key.Matches(msg, keys.home):
		m.state.vp.Home(total, baseBudget, maxBudget, heightOf)
		return true
	case key.Matches(msg, keys.end):
		m.state.vp.End(total, baseBudget, maxBudget, heightOf)
		return true
	default:
		return false
	}
}

func (m Model) currentQuery() string {
	return joinQueryLines(m.state.prefixLines, m.state.input.Value())
}

func (m Model) refilter() {
	query := m.currentQuery()
	if m.deps.matcher != nil {
		m.state.matches = m.deps.matcher.Filter(m.deps.entries, query)
	} else {
		m.state.matches = make([]search.Match, len(m.deps.entries))
		for i, e := range m.deps.entries {
			m.state.matches[i] = search.Match{EntryIndex: i, Command: e.Command}
		}
	}
	m.state.vp.Reset()
	m.reconcileViewport()
}

func (m Model) reconcileViewport() {
	baseBudget, maxBudget := m.listHeightBudgets(m.footerRowCount())
	m.state.vp.Reconcile(
		len(m.state.matches),
		baseBudget,
		maxBudget,
		m.heightFunc(m.contentWidth()),
	)
}

func (m Model) cancelText() string {
	cur := m.currentQuery()
	if cur == m.deps.sanitizedInitialQuery {
		return m.deps.rawInitialQuery
	}
	return cur
}

// topReserveRows preserves the row immediately above line 0 of the input prompt
// in inline mode (e.g. the upper line of a two-line theme prompt or prior shell
// output) whenever the terminal has at least 3 rows.
func (m Model) topReserveRows() int {
	if m.deps.altScreen || m.state.height < 3 {
		return 0
	}
	return 1
}

func (m Model) maxWidgetRows() int {
	return max(1, m.state.height-m.topReserveRows())
}

func (m Model) renderedInputRowCount() int {
	if len(m.state.prefixLines) == 0 {
		return 1
	}
	maxInputRows := max(1, m.maxWidgetRows()/2)
	return min(len(m.state.prefixLines)+1, maxInputRows)
}

func (m Model) footerRowCount() int {
	avail := max(0, m.maxWidgetRows()-m.renderedInputRowCount())
	if len(m.state.matches) == 0 || m.deps.limit <= minFooterListRows || avail < 2 {
		return 0
	}
	return 1
}

// listHeightBudgets returns the initial candidate row budget (baseBudget) and
// the maximum auto-expand row budget (maxBudget). For tall terminals
// (height >= limit+2), auto-expand caps at floor(2/3 * height) bounded by the
// remaining rows below input and above footer. For short terminals, it uses the
// remaining rows while preserving topReserve + input + footer (when space fits).
func (m Model) listHeightBudgets(footerRows int) (baseBudget, maxBudget int) {
	avail := max(0, m.maxWidgetRows()-m.renderedInputRowCount())
	maxListRows := max(1, avail-footerRows)
	baseBudget = min(m.deps.limit, maxListRows)

	var expandCap int
	if m.state.height < m.deps.limit+2 {
		expandCap = maxListRows
	} else {
		expandCap = min((m.state.height*2)/3, maxListRows)
	}
	maxBudget = max(baseBudget, expandCap)
	return baseBudget, maxBudget
}

func (m Model) contentWidth() int {
	return max(1, m.state.width-gutterWidth)
}

func (m Model) heightFunc(contentWidth int) func(idx int) int {
	return func(idx int) int {
		if idx < 0 || idx >= len(m.state.matches) {
			return 1
		}
		displayText := highlight.SanitizeDisplay(m.state.matches[idx].Command)
		return wrappedLineCount(displayText, contentWidth)
	}
}

func (m Model) renderInputLines() (lines []string, cursorY int) {
	if len(m.state.prefixLines) == 0 {
		return []string{m.renderActiveInputLine()}, 0
	}

	maxInputRows := max(1, m.maxWidgetRows()/2)
	visiblePrefix := min(len(m.state.prefixLines), maxInputRows-1)
	startIdx := len(m.state.prefixLines) - visiblePrefix

	lines = make([]string, 0, visiblePrefix+1)
	for idx := startIdx; idx < len(m.state.prefixLines); idx++ {
		text := sanitizeSingleDisplayLine(m.state.prefixLines[idx])
		if idx == 0 {
			text = m.deps.promptPrefix + text
		}
		lines = append(lines, truncateDisplayLine(text, m.state.width, m.deps.colorEnabled))
	}
	lines = append(lines, m.renderActiveInputLine())
	return lines, visiblePrefix
}

func (m Model) renderActiveInputLine() string {
	raw := m.state.input.View()
	prefix := m.state.input.Prompt
	var line string
	if prefix == "" || len(raw) <= len(prefix) || !strings.HasPrefix(raw, prefix) {
		line = strings.TrimRight(raw, " ")
	} else {
		// Strip textinput's right-padding spaces while keeping the prompt prefix intact.
		body := strings.TrimRight(raw[len(prefix):], " ")
		line = prefix + body
	}
	return truncateDisplayLine(line, m.state.width, m.deps.colorEnabled)
}

func (m Model) renderNoMatchesLine(contentWidth int) string {
	text := ansi.Truncate(noMatchesText, contentWidth, "…")
	if m.deps.colorEnabled {
		return gutterBlankText + m.deps.styles.dim.Render(text)
	}
	return gutterBlankText + text
}

func (m Model) renderCandidateLines(
	match search.Match,
	query string,
	focused bool,
	contentWidth int,
	maxRows int,
	itemScroll int,
) []string {
	displayText := highlight.SanitizeDisplay(match.Command)

	var spans []search.Span
	if m.deps.matcher != nil {
		spans = m.deps.matcher.MatchSpans(displayText, query)
	}

	styled := displayText
	if m.deps.hl != nil {
		styled = m.deps.hl.Render(displayText, spans, focused)
	}
	if !m.deps.colorEnabled {
		styled = ansi.Strip(styled)
	}

	wrapped := wrapStyledLines(styled, contentWidth, m.deps.colorEnabled)
	totalRows := len(wrapped)
	maxRows = max(1, maxRows)

	start := 0
	if focused && totalRows > maxRows {
		start = min(max(0, itemScroll), totalRows-maxRows)
	}
	end := min(totalRows, start+maxRows)
	visible := wrapped[start:end]
	hiddenTop := start
	hiddenBottom := totalRows - end

	body := make([]string, len(visible))
	for i, row := range visible {
		if row.isSoftWrap {
			body[i] = hangWrapIndent + row.text
		} else {
			body[i] = row.text
		}
	}

	if len(body) == 1 && hiddenTop > 0 && hiddenBottom > 0 {
		body[0] = m.appendLineSuffix(body[0], fmt.Sprintf("↑+%d … (+%d)", hiddenTop, hiddenBottom), contentWidth)
	} else {
		if hiddenTop > 0 {
			body[0] = m.appendLineSuffix(body[0], fmt.Sprintf("↑ (+%d lines)", hiddenTop), contentWidth)
		}
		if hiddenBottom > 0 {
			body[len(body)-1] = m.appendLineSuffix(body[len(body)-1], fmt.Sprintf("… (+%d lines)", hiddenBottom), contentWidth)
		}
	}

	out := make([]string, len(body))
	for i, line := range body {
		gutter := m.gutterForRow(focused, i, len(body), totalRows, hiddenTop, hiddenBottom)
		out[i] = gutter + line
	}
	return out
}

func (m Model) gutterForRow(
	focused bool,
	rowIdx, visibleCount, totalRows, hiddenTop, hiddenBottom int,
) string {
	if focused {
		if m.deps.colorEnabled {
			return m.deps.styles.gutterFocus.Render(gutterFocusedText)
		}
		return gutterFocusedText
	}

	var raw string
	switch {
	case totalRows <= 1:
		raw = gutterUnfocusedText
	case rowIdx == 0 && hiddenTop == 0:
		raw = gutterRailStart
	case rowIdx == visibleCount-1 && hiddenBottom == 0:
		raw = gutterRailEnd
	default:
		raw = gutterRailMid
	}

	if m.deps.colorEnabled {
		return m.deps.styles.dim.Render(raw)
	}
	return raw
}

func (m Model) appendLineSuffix(line, suffixPlain string, contentWidth int) string {
	suffixWidth := ansi.StringWidth(suffixPlain)
	suffixStyled := suffixPlain
	if m.deps.colorEnabled {
		suffixStyled = m.deps.styles.dim.Render(suffixPlain)
	}

	avail := contentWidth - suffixWidth
	if avail <= 0 {
		return ansi.Truncate(suffixStyled, contentWidth, "…")
	}

	prefix := line
	if ansi.StringWidth(prefix) > avail {
		prefix = ansi.Truncate(prefix, avail, "")
	}
	if prefix != "" && ansi.StringWidth(prefix)+1 <= avail {
		return prefix + " " + suffixStyled
	}
	return prefix + suffixStyled
}

func (m Model) renderFooterLine(cursor, focusedScroll, focusedTotalRows, listBudget int) string {
	matched := len(m.state.matches)
	total := len(m.deps.entries)
	pos := cursor + 1

	left := fmt.Sprintf("  %d/%d", pos, matched)
	if total > matched {
		left = fmt.Sprintf("  %d/%d · %d", pos, matched, total)
	}
	if focusedTotalRows > listBudget && listBudget > 0 {
		startLine := focusedScroll + 1
		endLine := min(focusedTotalRows, focusedScroll+listBudget)
		left = fmt.Sprintf("%s · L%d-%d/%d", left, startLine, endLine, focusedTotalRows)
	}

	line := left
	if m.state.width >= minFooterHintCols {
		leftWidth := ansi.StringWidth(left)
		hintWidth := ansi.StringWidth(footerHintText)
		if leftWidth+2+hintWidth <= m.state.width {
			gap := m.state.width - leftWidth - hintWidth
			line = left + strings.Repeat(" ", gap) + footerHintText
		} else {
			line = ansi.Truncate(left, m.state.width, "…")
		}
	} else if ansi.StringWidth(left) > m.state.width {
		line = ansi.Truncate(left, m.state.width, "…")
	}

	if m.deps.colorEnabled {
		return m.deps.styles.footer.Render(line)
	}
	return line
}

func inputWidthFor(termWidth, promptWidth int) int {
	// textinput.View renders promptWidth + width + 1 columns (1 extra cell
	// for the cursor at end of input), so subtract promptWidth+1 to prevent wrap.
	return max(1, termWidth-promptWidth-1)
}

func wrappedLineCount(displayText string, contentWidth int) int {
	if displayText == "" {
		return 1
	}
	total := 0
	for logicalLine := range strings.SplitSeq(displayText, "\n") {
		total += len(wrapLogicalLine(logicalLine, contentWidth, false))
	}
	return max(1, total)
}

func wrapStyledLines(styled string, contentWidth int, withANSI bool) []wrappedRow {
	if styled == "" {
		return []wrappedRow{{text: ""}}
	}
	var out []wrappedRow
	for logicalLine := range strings.SplitSeq(styled, "\n") {
		out = append(out, wrapLogicalLine(logicalLine, contentWidth, withANSI)...)
	}
	if len(out) == 0 {
		return []wrappedRow{{text: ""}}
	}
	return out
}

func wrapLogicalLine(logicalLine string, contentWidth int, withANSI bool) []wrappedRow {
	if logicalLine == "" {
		return []wrappedRow{{text: ""}}
	}

	wrapWidth := contentWidth
	useHang := contentWidth >= minHangWrapWidth && ansi.StringWidth(logicalLine) > contentWidth
	if useHang {
		wrapWidth = contentWidth - len(hangWrapIndent)
	}

	parts := wrapAtWidth(logicalLine, wrapWidth, withANSI)
	rows := make([]wrappedRow, len(parts))
	for i, part := range parts {
		rows[i] = wrappedRow{
			text:       part,
			isSoftWrap: useHang && i > 0,
		}
	}
	return rows
}

func wrapAtWidth(logicalLine string, width int, withANSI bool) []string {
	wrapped := applyWrapStyle(ansi.Wrap(logicalLine, width, ""), withANSI)
	parts := strings.Split(wrapped, "\n")
	if len(parts) <= 1 || !isBlankVisible(parts[0], withANSI) || isBlankVisible(logicalLine, withANSI) {
		return parts
	}

	// ansi.Wrap inserts a leading empty line when a logical line begins with
	// indentation followed by a token wider than (width - leadingSpaces).
	// Retry with Hardwrap to preserve leading indentation; if indentation alone
	// fills the first row, strip the phantom empty line(s) from ansi.Wrap.
	hard := applyWrapStyle(ansi.Hardwrap(logicalLine, width, true), withANSI)
	hardParts := strings.Split(hard, "\n")
	if len(hardParts) > 0 && !isBlankVisible(hardParts[0], withANSI) {
		return hardParts
	}

	for len(parts) > 1 && isBlankVisible(parts[0], withANSI) {
		parts = parts[1:]
	}
	return parts
}

func applyWrapStyle(wrapped string, withANSI bool) string {
	if !withANSI {
		return wrapped
	}
	var buf bytes.Buffer
	buf.Grow(len(wrapped) + len(wrapped)/8)
	w := lipgloss.NewWrapWriter(&buf)
	if _, err := io.WriteString(w, wrapped); err != nil {
		return wrapped
	}
	if err := w.Close(); err != nil {
		return wrapped
	}
	return buf.String()
}

func isBlankVisible(s string, withANSI bool) bool {
	if withANSI {
		s = ansi.Strip(s)
	}
	return strings.TrimSpace(s) == ""
}

// sanitizePaste normalizes bracketed-paste content to safe single-line query text:
// CRLF, CR, LF, and HT become spaces; all other C0, DEL, and C1 control runes
// (including \x03 and \x1b) are stripped.
func sanitizePaste(raw string) string {
	var b strings.Builder
	b.Grow(len(raw))
	prevCR := false
	for _, r := range raw {
		if prevCR && r == '\n' {
			prevCR = false
			continue
		}
		prevCR = r == '\r'
		switch {
		case r == '\r' || r == '\n' || r == '\t':
			b.WriteByte(' ')
		case r < 0x20 || r == 0x7f || (r >= 0x80 && r <= 0x9f):
			// Strip control bytes such as ETX (\x03) and ESC (\x1b).
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}
