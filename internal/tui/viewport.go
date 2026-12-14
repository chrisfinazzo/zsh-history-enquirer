package tui

// Viewport tracks the focused candidate index and visible slice bounds
// [Offset, end) for a variable-height candidate list without mutating or
// rotating the underlying slice.
type Viewport struct {
	Cursor int
	Offset int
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

// Reconcile normalizes Cursor and Offset against total candidates,
// heightBudget (in terminal rows), and per-item height callback heightOf,
// returning the reconciled (cursor, offset, end) bounds where [offset, end) is
// the fully visible half-open window. When total <= 0, it returns (0, 0, 0).
func (v *Viewport) Reconcile(total, heightBudget int, heightOf func(idx int) int) (cursor, offset, end int) {
	budget := max(1, heightBudget)

	if total <= 0 {
		v.Cursor = 0
		v.Offset = 0
		return 0, 0, 0
	}

	eff := effectiveHeightFunc(budget, heightOf)

	// Step 1: clamp cursor into [0, total-1] and pull offset up if cursor moved above it.
	v.Cursor = min(total-1, max(0, v.Cursor))
	v.Offset = min(max(0, v.Offset), v.Cursor)

	// Step 2: advance offset until [offset..cursor] fits within budget.
	// Because every item occupies at least 1 row, offset must be at least
	// cursor - budget + 1; jumping directly avoids scanning all items on End
	// jumps in large histories.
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

	// Step 3: greedily extend end forward while row budget permits complete items.
	end = v.Cursor + 1
	for end < total {
		h := eff(end)
		if rows+h > budget {
			break
		}
		rows += h
		end++
	}

	// Step 4: when the window reaches the tail, backfill upward so no large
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

// MoveDown advances focus by one candidate toward older history and reconciles.
func (v *Viewport) MoveDown(total, heightBudget int, heightOf func(idx int) int) (cursor, offset, end int) {
	if total <= 0 {
		return v.Reconcile(0, heightBudget, heightOf)
	}
	v.Cursor = min(total-1, max(0, v.Cursor))
	if v.Cursor < total-1 {
		v.Cursor++
	}
	return v.Reconcile(total, heightBudget, heightOf)
}

// MoveUp moves focus by one candidate toward newer history and reconciles.
func (v *Viewport) MoveUp(total, heightBudget int, heightOf func(idx int) int) (cursor, offset, end int) {
	if total <= 0 {
		return v.Reconcile(0, heightBudget, heightOf)
	}
	v.Cursor = min(total-1, max(0, v.Cursor))
	if v.Cursor > 0 {
		v.Cursor--
	}
	return v.Reconcile(total, heightBudget, heightOf)
}

// PageDown advances the viewport to the next full page starting immediately
// after the current complete window [Offset, end) (bringing any tail-peeked
// oversized entry cleanly to the top). When already on the final page, it moves
// focus to the last candidate.
func (v *Viewport) PageDown(total, heightBudget int, heightOf func(idx int) int) (cursor, offset, end int) {
	if total <= 0 {
		return v.Reconcile(0, heightBudget, heightOf)
	}
	budget := max(1, heightBudget)

	_, _, curEnd := v.Reconcile(total, budget, heightOf)
	if curEnd < total {
		v.Offset = curEnd
		v.Cursor = curEnd
		return v.Reconcile(total, budget, heightOf)
	}

	v.Cursor = total - 1
	return v.Reconcile(total, budget, heightOf)
}

// PageUp scrolls the viewport backward by one full page preceding the current
// Offset (accumulating effective heights up to heightBudget, always moving by
// at least 1 candidate unless already at 0).
func (v *Viewport) PageUp(total, heightBudget int, heightOf func(idx int) int) (cursor, offset, end int) {
	if total <= 0 {
		return v.Reconcile(0, heightBudget, heightOf)
	}
	budget := max(1, heightBudget)

	_, curOffset, _ := v.Reconcile(total, budget, heightOf)
	if v.Cursor <= 0 {
		return v.Reconcile(total, budget, heightOf)
	}
	if curOffset <= 0 {
		v.Offset = 0
		v.Cursor = 0
		return v.Reconcile(total, budget, heightOf)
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
	return v.Reconcile(total, budget, heightOf)
}

// Home jumps focus to the newest match (index 0) and reconciles.
func (v *Viewport) Home(total, heightBudget int, heightOf func(idx int) int) (cursor, offset, end int) {
	v.Cursor = 0
	v.Offset = 0
	return v.Reconcile(total, heightBudget, heightOf)
}

// End jumps focus to the oldest match (index total-1) and reconciles.
func (v *Viewport) End(total, heightBudget int, heightOf func(idx int) int) (cursor, offset, end int) {
	if total <= 0 {
		return v.Reconcile(0, heightBudget, heightOf)
	}
	v.Cursor = total - 1
	return v.Reconcile(total, heightBudget, heightOf)
}

func effectiveHeightFunc(budget int, heightOf func(idx int) int) func(int) int {
	return func(idx int) int {
		if heightOf == nil {
			return 1
		}
		return EffectiveHeight(heightOf(idx), budget)
	}
}
