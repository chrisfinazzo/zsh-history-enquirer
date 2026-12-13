package tui

// Viewport tracks the focused candidate index and visible slice bounds
// [Offset, end) for a variable-height candidate list without mutating or
// rotating the underlying slice.
type Viewport struct {
	Cursor   int
	Offset   int
	MaxItems int
}

// EffectiveHeight clamps a candidate's raw display row count to
// [1, max(1, heightBudget)] so a single oversized item can never stall
// navigation or exceed the visible row budget.
func EffectiveHeight(rawHeight, heightBudget int) int {
	budget := max(1, heightBudget)
	return min(budget, max(1, rawHeight))
}

// Reset restores the viewport focus and scroll offset to the newest entry.
func (v *Viewport) Reset() {
	v.Cursor = 0
	v.Offset = 0
}

// Reconcile normalizes Cursor and Offset against total candidates, maxItems,
// heightBudget, and per-item height callback heightOf, returning the reconciled
// (cursor, offset, end) bounds where [offset, end) is the visible half-open
// window. When total <= 0, it returns (0, 0, 0).
func (v *Viewport) Reconcile(total, maxItems, heightBudget int, heightOf func(idx int) int) (cursor, offset, end int) {
	limit := max(1, maxItems)
	budget := max(1, heightBudget)
	v.MaxItems = limit

	if total <= 0 {
		v.Cursor = 0
		v.Offset = 0
		return 0, 0, 0
	}

	eff := effectiveHeightFunc(budget, heightOf)

	// Step 1: clamp cursor into [0, total-1] and pull offset up if cursor moved above it.
	v.Cursor = min(total-1, max(0, v.Cursor))
	v.Offset = min(max(0, v.Offset), v.Cursor)

	// Step 2: advance offset until [offset..cursor] fits within both limit and budget.
	// Because every item occupies at least 1 row, offset must be at least
	// cursor - min(limit, budget) + 1; jumping directly avoids scanning all items
	// on End jumps in large histories.
	maxSpan := min(limit, budget)
	if v.Cursor-v.Offset+1 > maxSpan {
		v.Offset = v.Cursor - maxSpan + 1
	}

	rows := 0
	for i := v.Offset; i <= v.Cursor; i++ {
		rows += eff(i)
	}
	for v.Offset < v.Cursor && (v.Cursor-v.Offset+1 > limit || rows > budget) {
		rows -= eff(v.Offset)
		v.Offset++
	}

	// Step 3: greedily extend end forward while both item count and row budget permit.
	end = v.Cursor + 1
	count := end - v.Offset
	for end < total && count < limit {
		h := eff(end)
		if rows+h > budget {
			break
		}
		rows += h
		end++
		count++
	}

	// Step 4: backfill upward near the tail so the viewport stays full.
	for v.Offset > 0 && count < limit {
		h := eff(v.Offset - 1)
		if rows+h > budget {
			break
		}
		v.Offset--
		rows += h
		count++
	}

	return v.Cursor, v.Offset, end
}

// MoveDown advances focus by one candidate toward older history and reconciles.
func (v *Viewport) MoveDown(total, maxItems, heightBudget int, heightOf func(idx int) int) (cursor, offset, end int) {
	if total <= 0 {
		return v.Reconcile(0, maxItems, heightBudget, heightOf)
	}
	v.Cursor = min(total-1, max(0, v.Cursor))
	if v.Cursor < total-1 {
		v.Cursor++
	}
	return v.Reconcile(total, maxItems, heightBudget, heightOf)
}

// MoveUp moves focus by one candidate toward newer history and reconciles.
func (v *Viewport) MoveUp(total, maxItems, heightBudget int, heightOf func(idx int) int) (cursor, offset, end int) {
	if total <= 0 {
		return v.Reconcile(0, maxItems, heightBudget, heightOf)
	}
	v.Cursor = min(total-1, max(0, v.Cursor))
	if v.Cursor > 0 {
		v.Cursor--
	}
	return v.Reconcile(total, maxItems, heightBudget, heightOf)
}

// PageDown advances the viewport to the next full page starting immediately
// after the current visible window [Offset, end). When already on the final
// page, it moves focus to the last candidate.
func (v *Viewport) PageDown(total, maxItems, heightBudget int, heightOf func(idx int) int) (cursor, offset, end int) {
	if total <= 0 {
		return v.Reconcile(0, maxItems, heightBudget, heightOf)
	}
	limit := max(1, maxItems)
	budget := max(1, heightBudget)

	_, _, curEnd := v.Reconcile(total, limit, budget, heightOf)
	if curEnd < total {
		v.Offset = curEnd
		v.Cursor = curEnd
		return v.Reconcile(total, limit, budget, heightOf)
	}

	v.Cursor = total - 1
	return v.Reconcile(total, limit, budget, heightOf)
}

// PageUp scrolls the viewport backward by one full page preceding the current
// Offset (accumulating effective heights up to heightBudget and at most
// maxItems steps, always moving by at least 1 candidate unless already at 0).
func (v *Viewport) PageUp(total, maxItems, heightBudget int, heightOf func(idx int) int) (cursor, offset, end int) {
	if total <= 0 {
		return v.Reconcile(0, maxItems, heightBudget, heightOf)
	}
	limit := max(1, maxItems)
	budget := max(1, heightBudget)

	_, curOffset, _ := v.Reconcile(total, limit, budget, heightOf)
	if v.Cursor <= 0 {
		return v.Reconcile(total, limit, budget, heightOf)
	}
	if curOffset <= 0 {
		v.Offset = 0
		v.Cursor = 0
		return v.Reconcile(total, limit, budget, heightOf)
	}

	eff := effectiveHeightFunc(budget, heightOf)
	prevOffset := curOffset
	steps := 0
	rows := 0
	for prevOffset > 0 && steps < limit {
		h := eff(prevOffset - 1)
		if steps > 0 && rows+h > budget {
			break
		}
		rows += h
		prevOffset--
		steps++
	}
	v.Offset = prevOffset
	v.Cursor = prevOffset
	return v.Reconcile(total, limit, budget, heightOf)
}

// Home jumps focus to the newest match (index 0) and reconciles.
func (v *Viewport) Home(total, maxItems, heightBudget int, heightOf func(idx int) int) (cursor, offset, end int) {
	v.Cursor = 0
	v.Offset = 0
	return v.Reconcile(total, maxItems, heightBudget, heightOf)
}

// End jumps focus to the oldest match (index total-1) and reconciles.
func (v *Viewport) End(total, maxItems, heightBudget int, heightOf func(idx int) int) (cursor, offset, end int) {
	if total <= 0 {
		return v.Reconcile(0, maxItems, heightBudget, heightOf)
	}
	v.Cursor = total - 1
	return v.Reconcile(total, maxItems, heightBudget, heightOf)
}

func effectiveHeightFunc(budget int, heightOf func(idx int) int) func(int) int {
	return func(idx int) int {
		if heightOf == nil {
			return 1
		}
		return EffectiveHeight(heightOf(idx), budget)
	}
}
