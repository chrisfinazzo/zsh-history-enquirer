package tui

// Viewport tracks the focused candidate index, visible candidate slice bounds
// [Offset, end), intra-item vertical scroll offset (ItemScroll), and sticky
// expanded row budget (ExpandedRows) for a variable-height candidate list
// without mutating or rotating the underlying slice.
type Viewport struct {
	Cursor       int
	Offset       int
	ItemScroll   int
	ExpandedRows int
}

// EffectiveHeight clamps a candidate's raw display row count to
// [1, max(1, heightBudget)] so a single oversized item can never stall
// navigation or exceed the visible row budget.
func EffectiveHeight(rawHeight, heightBudget int) int {
	budget := max(1, heightBudget)
	return min(budget, max(1, rawHeight))
}

// Reset restores focus and intra-item scroll to the newest entry on query
// edits while preserving sticky ExpandedRows until the terminal resizes.
func (v *Viewport) Reset() {
	v.Cursor = 0
	v.Offset = 0
	v.ItemScroll = 0
}

// ResetForResize clears sticky ExpandedRows so the next Reconcile recomputes
// height cleanly for the new terminal dimensions while keeping Cursor/Offset/ItemScroll
// to be clamped against the updated layout.
func (v *Viewport) ResetForResize() {
	v.ExpandedRows = 0
}

// ActiveBudget returns the effective candidate row budget for the current
// sticky state clamped within [max(1, baseBudget), max(baseBudget, maxBudget)].
func (v *Viewport) ActiveBudget(baseBudget, maxBudget int) int {
	base := max(1, baseBudget)
	capRows := max(base, maxBudget)
	if v.ExpandedRows <= 0 {
		return base
	}
	return min(capRows, max(base, v.ExpandedRows))
}

// Reconcile normalizes Cursor, ExpandedRows, ItemScroll, and Offset against
// total candidates, [baseBudget, maxBudget], and per-item height callback
// heightOf, returning the reconciled (cursor, offset, end) bounds where
// [offset, end) is the fully visible half-open window. When total <= 0, it
// returns (0, 0, 0) while keeping ExpandedRows clamped in [baseBudget, maxBudget].
func (v *Viewport) Reconcile(total, baseBudget, maxBudget int, heightOf func(idx int) int) (cursor, offset, end int) {
	base := max(1, baseBudget)
	capRows := max(base, maxBudget)

	if total <= 0 {
		v.Cursor = 0
		v.Offset = 0
		v.ItemScroll = 0
		v.ExpandedRows = v.ActiveBudget(base, capRows)
		return 0, 0, 0
	}

	// Step 1: clamp cursor into [0, total-1] and auto-expand sticky budget if
	// the focused candidate exceeds the current budget (up to capRows).
	v.Cursor = min(total-1, max(0, v.Cursor))
	budget := v.budgetFor(v.Cursor, base, capRows, heightOf)
	v.ExpandedRows = budget

	// Step 2: clamp intra-item scroll against the focused candidate's raw height.
	maxScroll := max(0, rawHeightOf(heightOf, v.Cursor)-budget)
	v.ItemScroll = min(maxScroll, max(0, v.ItemScroll))

	eff := effectiveHeightFunc(budget, heightOf)

	// Step 3: pull offset up if cursor moved above it, then advance offset until
	// [offset..cursor] fits within budget.
	v.Offset = min(max(0, v.Offset), v.Cursor)
	if v.Cursor-v.Offset+1 > budget {
		v.Offset = v.Cursor - budget + 1
	}

	rows := 0
	for i := v.Offset; i <= v.Cursor; i++ {
		rows += eff(i)
	}
	for v.Offset < v.Cursor && rows > budget {
		rows -= eff(v.Offset)
		v.Offset++
	}

	// Step 4: greedily extend end forward while row budget permits complete items.
	end = v.Cursor + 1
	for end < total {
		h := eff(end)
		if rows+h > budget {
			break
		}
		rows += h
		end++
	}

	// Step 5: when the window reaches the tail, backfill upward so no large
	// blank gap remains at the bottom. Mid-list slack is left for tail peek.
	if end == total {
		for v.Offset > 0 {
			h := eff(v.Offset - 1)
			if rows+h > budget {
				break
			}
			v.Offset--
			rows += h
		}
	}

	return v.Cursor, v.Offset, end
}

// MoveDown scrolls one visual line down inside an oversized focused candidate
// until its last line is visible; the next call advances focus to the next
// older candidate at line 0.
func (v *Viewport) MoveDown(total, baseBudget, maxBudget int, heightOf func(idx int) int) (cursor, offset, end int) {
	if total <= 0 {
		return v.Reconcile(0, baseBudget, maxBudget, heightOf)
	}
	v.Reconcile(total, baseBudget, maxBudget, heightOf)
	maxScroll := max(0, rawHeightOf(heightOf, v.Cursor)-v.ExpandedRows)
	if v.ItemScroll < maxScroll {
		v.ItemScroll++
		return v.Reconcile(total, baseBudget, maxBudget, heightOf)
	}
	if v.Cursor < total-1 {
		v.Cursor++
		v.ItemScroll = 0
	}
	return v.Reconcile(total, baseBudget, maxBudget, heightOf)
}

// MoveUp scrolls one visual line up inside an oversized focused candidate until
// its first line is visible; the next call moves focus to the previous newer
// candidate (landing at its bottom if that candidate is itself oversized).
func (v *Viewport) MoveUp(total, baseBudget, maxBudget int, heightOf func(idx int) int) (cursor, offset, end int) {
	if total <= 0 {
		return v.Reconcile(0, baseBudget, maxBudget, heightOf)
	}
	v.Reconcile(total, baseBudget, maxBudget, heightOf)
	if v.ItemScroll > 0 {
		v.ItemScroll--
		return v.Reconcile(total, baseBudget, maxBudget, heightOf)
	}
	if v.Cursor > 0 {
		v.Cursor--
		newBudget := v.budgetFor(v.Cursor, baseBudget, maxBudget, heightOf)
		v.ItemScroll = max(0, rawHeightOf(heightOf, v.Cursor)-newBudget)
	}
	return v.Reconcile(total, baseBudget, maxBudget, heightOf)
}

// PageDown pages downward through an oversized focused candidate (with 1-line
// reading overlap) until its bottom is reached; once at the bottom, it advances
// to the next full page starting immediately after [Offset, end).
func (v *Viewport) PageDown(total, baseBudget, maxBudget int, heightOf func(idx int) int) (cursor, offset, end int) {
	if total <= 0 {
		return v.Reconcile(0, baseBudget, maxBudget, heightOf)
	}
	_, _, curEnd := v.Reconcile(total, baseBudget, maxBudget, heightOf)
	budget := v.ExpandedRows
	maxScroll := max(0, rawHeightOf(heightOf, v.Cursor)-budget)
	if v.ItemScroll < maxScroll {
		step := max(1, budget-1)
		v.ItemScroll = min(maxScroll, v.ItemScroll+step)
		return v.Reconcile(total, baseBudget, maxBudget, heightOf)
	}

	if curEnd < total {
		v.Offset = curEnd
		v.Cursor = curEnd
		v.ItemScroll = 0
		return v.Reconcile(total, baseBudget, maxBudget, heightOf)
	}

	if v.Cursor < total-1 {
		v.Cursor = total - 1
		v.ItemScroll = 0
	}
	return v.Reconcile(total, baseBudget, maxBudget, heightOf)
}

// PageUp pages upward through an oversized focused candidate (with 1-line
// reading overlap) until its top is reached; once at the top, it scrolls
// backward by one full page preceding the current Offset (landing at the bottom
// if the newly focused candidate is itself oversized).
func (v *Viewport) PageUp(total, baseBudget, maxBudget int, heightOf func(idx int) int) (cursor, offset, end int) {
	if total <= 0 {
		return v.Reconcile(0, baseBudget, maxBudget, heightOf)
	}
	_, curOffset, _ := v.Reconcile(total, baseBudget, maxBudget, heightOf)
	budget := v.ExpandedRows
	if v.ItemScroll > 0 {
		step := max(1, budget-1)
		v.ItemScroll = max(0, v.ItemScroll-step)
		return v.Reconcile(total, baseBudget, maxBudget, heightOf)
	}

	if v.Cursor <= 0 {
		return v.Reconcile(total, baseBudget, maxBudget, heightOf)
	}
	if curOffset <= 0 {
		v.Offset = 0
		v.Cursor = 0
		v.ItemScroll = 0
		return v.Reconcile(total, baseBudget, maxBudget, heightOf)
	}

	eff := effectiveHeightFunc(budget, heightOf)
	prevOffset := curOffset
	rows := 0
	for prevOffset > 0 {
		h := eff(prevOffset - 1)
		if prevOffset < curOffset && rows+h > budget {
			break
		}
		rows += h
		prevOffset--
	}
	v.Offset = prevOffset
	v.Cursor = prevOffset
	newBudget := v.budgetFor(v.Cursor, baseBudget, maxBudget, heightOf)
	v.ItemScroll = max(0, rawHeightOf(heightOf, v.Cursor)-newBudget)
	return v.Reconcile(total, baseBudget, maxBudget, heightOf)
}

// Home jumps focus to the newest match (index 0, line 0) and reconciles.
func (v *Viewport) Home(total, baseBudget, maxBudget int, heightOf func(idx int) int) (cursor, offset, end int) {
	v.Cursor = 0
	v.Offset = 0
	v.ItemScroll = 0
	return v.Reconcile(total, baseBudget, maxBudget, heightOf)
}

// End jumps focus to the oldest match (index total-1, line 0) and reconciles.
func (v *Viewport) End(total, baseBudget, maxBudget int, heightOf func(idx int) int) (cursor, offset, end int) {
	if total <= 0 {
		return v.Reconcile(0, baseBudget, maxBudget, heightOf)
	}
	v.Cursor = total - 1
	v.ItemScroll = 0
	return v.Reconcile(total, baseBudget, maxBudget, heightOf)
}

func (v *Viewport) budgetFor(idx, baseBudget, maxBudget int, heightOf func(idx int) int) int {
	base := max(1, baseBudget)
	capRows := max(base, maxBudget)
	budget := v.ActiveBudget(base, capRows)
	if raw := rawHeightOf(heightOf, idx); raw > budget {
		budget = min(raw, capRows)
	}
	return budget
}

func rawHeightOf(heightOf func(idx int) int, idx int) int {
	if heightOf == nil {
		return 1
	}
	return max(1, heightOf(idx))
}

func effectiveHeightFunc(budget int, heightOf func(idx int) int) func(int) int {
	return func(idx int) int {
		if heightOf == nil {
			return 1
		}
		return EffectiveHeight(heightOf(idx), budget)
	}
}
