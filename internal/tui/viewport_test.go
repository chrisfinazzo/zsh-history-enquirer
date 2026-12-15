package tui

import (
	"testing"

	"pgregory.net/rapid"
)

func TestViewportEmpty(t *testing.T) {
	t.Parallel()

	var vp Viewport
	c, o, e := vp.Reconcile(0, 15, 20, nil)
	if c != 0 || o != 0 || e != 0 {
		t.Fatalf("Reconcile(0) = (%d, %d, %d), want (0, 0, 0)", c, o, e)
	}

	c, o, e = vp.MoveDown(0, 15, 20, nil)
	if c != 0 || o != 0 || e != 0 {
		t.Fatalf("MoveDown(0) = (%d, %d, %d), want (0, 0, 0)", c, o, e)
	}

	c, o, e = vp.PageDown(0, 15, 20, nil)
	if c != 0 || o != 0 || e != 0 {
		t.Fatalf("PageDown(0) = (%d, %d, %d), want (0, 0, 0)", c, o, e)
	}

	c, o, e = vp.End(0, 15, 20, nil)
	if c != 0 || o != 0 || e != 0 {
		t.Fatalf("End(0) = (%d, %d, %d), want (0, 0, 0)", c, o, e)
	}
}

func TestViewportOversizedItemScrollsThenAdvances(t *testing.T) {
	t.Parallel()

	// Item 1 has 12 rows inside a fixed 8-row budget -> 4 intra-item scroll steps
	// (ItemScroll: 0 -> 1 -> 2 -> 3 -> 4), then the next MoveDown advances to item 2.
	heights := []int{1, 12, 1}
	heightOf := func(i int) int { return heights[i] }

	var vp Viewport
	const budget = 8

	c, o, e := vp.Reconcile(len(heights), budget, budget, heightOf)
	assertViewportInvariants(t, len(heights), budget, budget, &vp, heightOf, c, o, e)

	// Move from item 0 to item 1 (lands at top: ItemScroll == 0).
	c, o, e = vp.MoveDown(len(heights), budget, budget, heightOf)
	if c != 1 || vp.ItemScroll != 0 {
		t.Fatalf("enter oversized item: cursor=%d scroll=%d, want (1, 0)", c, vp.ItemScroll)
	}
	assertViewportInvariants(t, len(heights), budget, budget, &vp, heightOf, c, o, e)

	// Scroll line-by-line to the bottom of item 1 (scroll 1..4).
	for wantScroll := 1; wantScroll <= 4; wantScroll++ {
		c, o, e = vp.MoveDown(len(heights), budget, budget, heightOf)
		if c != 1 || vp.ItemScroll != wantScroll {
			t.Fatalf("intra-item MoveDown: cursor=%d scroll=%d, want (1, %d)", c, vp.ItemScroll, wantScroll)
		}
		assertViewportInvariants(t, len(heights), budget, budget, &vp, heightOf, c, o, e)
	}

	// One more MoveDown crosses into item 2 at line 0.
	c, o, e = vp.MoveDown(len(heights), budget, budget, heightOf)
	if c != 2 || vp.ItemScroll != 0 {
		t.Fatalf("leave oversized item: cursor=%d scroll=%d, want (2, 0)", c, vp.ItemScroll)
	}
	assertViewportInvariants(t, len(heights), budget, budget, &vp, heightOf, c, o, e)

	// Extra MoveDown at end stays clamped.
	c, _, _ = vp.MoveDown(len(heights), budget, budget, heightOf)
	if c != len(heights)-1 || vp.ItemScroll != 0 {
		t.Fatalf("MoveDown at end: cursor=%d scroll=%d, want (2, 0)", c, vp.ItemScroll)
	}

	// MoveUp from item 2 enters item 1 at its bottom (ItemScroll == 4).
	c, o, e = vp.MoveUp(len(heights), budget, budget, heightOf)
	if c != 1 || vp.ItemScroll != 4 {
		t.Fatalf("MoveUp into oversized item: cursor=%d scroll=%d, want (1, 4)", c, vp.ItemScroll)
	}
	assertViewportInvariants(t, len(heights), budget, budget, &vp, heightOf, c, o, e)

	// Scroll back up to line 0.
	for wantScroll := 3; wantScroll >= 0; wantScroll-- {
		c, o, e = vp.MoveUp(len(heights), budget, budget, heightOf)
		if c != 1 || vp.ItemScroll != wantScroll {
			t.Fatalf("intra-item MoveUp: cursor=%d scroll=%d, want (1, %d)", c, vp.ItemScroll, wantScroll)
		}
		assertViewportInvariants(t, len(heights), budget, budget, &vp, heightOf, c, o, e)
	}

	// One more MoveUp crosses into item 0.
	c, o, e = vp.MoveUp(len(heights), budget, budget, heightOf)
	if c != 0 || vp.ItemScroll != 0 {
		t.Fatalf("leave oversized item upward: cursor=%d scroll=%d, want (0, 0)", c, vp.ItemScroll)
	}
	assertViewportInvariants(t, len(heights), budget, budget, &vp, heightOf, c, o, e)
}

func TestViewportStickyAutoExpandAndResizeRecompute(t *testing.T) {
	t.Parallel()

	// Item 0: 2 rows, Item 1: 20 rows, Item 2..25: 1 row each.
	heights := make([]int, 26)
	heights[0] = 2
	heights[1] = 20
	for i := 2; i < len(heights); i++ {
		heights[i] = 1
	}
	heightOf := func(i int) int { return heights[i] }

	var vp Viewport
	// Initial focus is item 0 (2 rows); unfocused item 1 (20 rows) must NOT trigger expansion.
	c, o, e := vp.Reconcile(len(heights), 15, 20, heightOf)
	if vp.ExpandedRows != 15 || c != 0 || o != 0 || e != 1 {
		t.Fatalf("initial = (c=%d o=%d e=%d exp=%d), want (0, 0, 1, 15)", c, o, e, vp.ExpandedRows)
	}

	// Focus item 1 (20 rows): auto-expands up to maxBudget=20 and fits with 0 scroll.
	c, o, e = vp.MoveDown(len(heights), 15, 20, heightOf)
	if vp.ExpandedRows != 20 || c != 1 || vp.ItemScroll != 0 {
		t.Fatalf("focus 20-row item = (c=%d scroll=%d exp=%d), want (1, 0, 20)", c, vp.ItemScroll, vp.ExpandedRows)
	}
	assertViewportInvariants(t, len(heights), 15, 20, &vp, heightOf, c, o, e)

	// Move to 1-row item 2: ExpandedRows MUST stay sticky at 20 (shows 20 single-row items).
	c, o, e = vp.MoveDown(len(heights), 15, 20, heightOf)
	if vp.ExpandedRows != 20 || c != 2 || e-o != 20 {
		t.Fatalf("sticky after shorter item = (c=%d o=%d e=%d exp=%d), want exp=20 windowLen=20", c, o, e, vp.ExpandedRows)
	}
	assertViewportInvariants(t, len(heights), 15, 20, &vp, heightOf, c, o, e)

	// Reset (query change) preserves sticky ExpandedRows=20.
	vp.Reset()
	c, _, _ = vp.Reconcile(len(heights), 15, 20, heightOf)
	if vp.ExpandedRows != 20 || c != 0 {
		t.Fatalf("after Reset = (c=%d exp=%d), want (0, 20)", c, vp.ExpandedRows)
	}

	// ResetForResize recomputes ExpandedRows cleanly for the new terminal size.
	vp.ResetForResize()
	c, _, _ = vp.Reconcile(len(heights), 15, 24, heightOf)
	if vp.ExpandedRows != 15 || c != 0 {
		t.Fatalf("after ResetForResize on 2-row item = (c=%d exp=%d), want (0, 15)", c, vp.ExpandedRows)
	}
}

func TestViewportTailBackfillOnlyAtEnd(t *testing.T) {
	t.Parallel()

	// 5 single-line items, budget=4: jumping to End reaches tail (end==5),
	// so Step 5 backfills offset to 1 filling all 4 rows ([1, 5)).
	var vp Viewport
	c, o, e := vp.End(5, 4, 4, func(int) int { return 1 })
	if c != 4 || o != 1 || e != 5 {
		t.Fatalf("End backfill = (%d, %d, %d), want (4, 1, 5)", c, o, e)
	}

	// Mid-list slack before a tall item must NOT backfill upward so tail peek
	// can preview the upcoming tall item in the remaining rows.
	heights := []int{2, 2, 20, 1}
	heightOf := func(i int) int { return heights[i] }
	vp = Viewport{Cursor: 1, Offset: 1}
	c, o, e = vp.Reconcile(len(heights), 15, 15, heightOf)
	if c != 1 || o != 1 || e != 2 {
		t.Fatalf("mid-list slack = (%d, %d, %d), want (1, 1, 2) leaving slack for tail peek", c, o, e)
	}
}

func TestViewportPageDownAndPageUpFullPages(t *testing.T) {
	t.Parallel()

	t.Run("uniform single-row items flip full non-overlapping 15-row pages", func(t *testing.T) {
		t.Parallel()

		const (
			total  = 38
			budget = 15
		)
		unitHeight := func(int) int { return 1 }

		var vp Viewport
		c, o, e := vp.Reconcile(total, budget, budget, unitHeight)
		if c != 0 || o != 0 || e != 15 {
			t.Fatalf("initial = (%d, %d, %d), want (0, 0, 15)", c, o, e)
		}

		// First PageDown flips to [15, 30) with cursor at 15.
		c, o, e = vp.PageDown(total, budget, budget, unitHeight)
		if c != 15 || o != 15 || e != 30 {
			t.Fatalf("PageDown #1 = (%d, %d, %d), want (15, 15, 30)", c, o, e)
		}
		assertViewportInvariants(t, total, budget, budget, &vp, unitHeight, c, o, e)

		// Second PageDown moves to next page start 30, with tail backfill filling [23, 38).
		c, o, e = vp.PageDown(total, budget, budget, unitHeight)
		if c != 30 || o != 23 || e != 38 {
			t.Fatalf("PageDown #2 = (%d, %d, %d), want (30, 23, 38)", c, o, e)
		}
		assertViewportInvariants(t, total, budget, budget, &vp, unitHeight, c, o, e)

		// Third PageDown on final page lands on the oldest item 37.
		c, o, e = vp.PageDown(total, budget, budget, unitHeight)
		if c != 37 || o != 23 || e != 38 {
			t.Fatalf("PageDown #3 = (%d, %d, %d), want (37, 23, 38)", c, o, e)
		}
		assertViewportInvariants(t, total, budget, budget, &vp, unitHeight, c, o, e)

		// PageUp from [23, 38) flips a full page backward to [8, 23).
		c, o, e = vp.PageUp(total, budget, budget, unitHeight)
		if c != 8 || o != 8 || e != 23 {
			t.Fatalf("PageUp #1 = (%d, %d, %d), want (8, 8, 23)", c, o, e)
		}
		assertViewportInvariants(t, total, budget, budget, &vp, unitHeight, c, o, e)

		// Next PageUp flips back to top page [0, 15).
		c, o, e = vp.PageUp(total, budget, budget, unitHeight)
		if c != 0 || o != 0 || e != 15 {
			t.Fatalf("PageUp #2 = (%d, %d, %d), want (0, 0, 15)", c, o, e)
		}
		assertViewportInvariants(t, total, budget, budget, &vp, unitHeight, c, o, e)
	})

	t.Run("oversized item pages internally before switching items", func(t *testing.T) {
		t.Parallel()

		// Item 0: 2 rows, Item 1: 45 rows (exceeds maxBudget=20 -> maxScroll=25), Item 2: 3 rows.
		heights := []int{2, 45, 3}
		heightOf := func(i int) int { return heights[i] }

		var vp Viewport
		c, _, _ := vp.Reconcile(len(heights), 15, 20, heightOf)
		if c != 0 || vp.ExpandedRows != 15 {
			t.Fatalf("initial = (c=%d exp=%d), want (0, 15)", c, vp.ExpandedRows)
		}

		// PageDown #1 lands on item 1 at line 0 and expands sticky budget to 20.
		c, o, e := vp.PageDown(len(heights), 15, 20, heightOf)
		if c != 1 || vp.ExpandedRows != 20 || vp.ItemScroll != 0 {
			t.Fatalf("PageDown #1 = (c=%d exp=%d scroll=%d), want (1, 20, 0)", c, vp.ExpandedRows, vp.ItemScroll)
		}
		assertViewportInvariants(t, len(heights), 15, 20, &vp, heightOf, c, o, e)

		// PageDown #2 scrolls inside item 1 by step = 20-1 = 19.
		c, o, e = vp.PageDown(len(heights), 15, 20, heightOf)
		if c != 1 || vp.ItemScroll != 19 {
			t.Fatalf("PageDown #2 = (c=%d scroll=%d), want (1, 19)", c, vp.ItemScroll)
		}
		assertViewportInvariants(t, len(heights), 15, 20, &vp, heightOf, c, o, e)

		// PageDown #3 scrolls to bottom of item 1 (maxScroll = 45-20 = 25).
		c, o, e = vp.PageDown(len(heights), 15, 20, heightOf)
		if c != 1 || vp.ItemScroll != 25 {
			t.Fatalf("PageDown #3 = (c=%d scroll=%d), want (1, 25)", c, vp.ItemScroll)
		}
		assertViewportInvariants(t, len(heights), 15, 20, &vp, heightOf, c, o, e)

		// PageDown #4 switches to item 2 at scroll 0 (sticky budget remains 20).
		c, o, e = vp.PageDown(len(heights), 15, 20, heightOf)
		if c != 2 || vp.ItemScroll != 0 || vp.ExpandedRows != 20 {
			t.Fatalf("PageDown #4 = (c=%d scroll=%d exp=%d), want (2, 0, 20)", c, vp.ItemScroll, vp.ExpandedRows)
		}
		assertViewportInvariants(t, len(heights), 15, 20, &vp, heightOf, c, o, e)

		// PageUp #1 moves back into item 1 at its bottom (scroll 25).
		c, o, e = vp.PageUp(len(heights), 15, 20, heightOf)
		if c != 1 || vp.ItemScroll != 25 {
			t.Fatalf("PageUp #1 = (c=%d scroll=%d), want (1, 25)", c, vp.ItemScroll)
		}
		assertViewportInvariants(t, len(heights), 15, 20, &vp, heightOf, c, o, e)

		// PageUp #2 scrolls up by 19 -> scroll 6.
		c, o, e = vp.PageUp(len(heights), 15, 20, heightOf)
		if c != 1 || vp.ItemScroll != 6 {
			t.Fatalf("PageUp #2 = (c=%d scroll=%d), want (1, 6)", c, vp.ItemScroll)
		}
		assertViewportInvariants(t, len(heights), 15, 20, &vp, heightOf, c, o, e)

		// PageUp #3 clamps to top of item 1 (scroll 0).
		c, o, e = vp.PageUp(len(heights), 15, 20, heightOf)
		if c != 1 || vp.ItemScroll != 0 {
			t.Fatalf("PageUp #3 = (c=%d scroll=%d), want (1, 0)", c, vp.ItemScroll)
		}
		assertViewportInvariants(t, len(heights), 15, 20, &vp, heightOf, c, o, e)

		// PageUp #4 switches back to item 0 at scroll 0.
		c, o, e = vp.PageUp(len(heights), 15, 20, heightOf)
		if c != 0 || vp.ItemScroll != 0 {
			t.Fatalf("PageUp #4 = (c=%d scroll=%d), want (0, 0)", c, vp.ItemScroll)
		}
		assertViewportInvariants(t, len(heights), 15, 20, &vp, heightOf, c, o, e)
	})
}

func TestViewportEndLargeHistoryBoundedCallbacks(t *testing.T) {
	t.Parallel()

	const total = 100_000
	calls := 0
	heightOf := func(int) int {
		calls++
		return 1
	}

	var vp Viewport
	c, o, e := vp.End(total, 15, 20, heightOf)
	if c != total-1 || o != total-15 || e != total {
		t.Fatalf("End(%d) = (%d, %d, %d), want (%d, %d, %d)", total, c, o, e, total-1, total-15, total)
	}
	if calls > 40 {
		t.Fatalf("End(%d) invoked heightOf %d times, expected O(budget)", total, calls)
	}
}

func TestViewportPropertyInvariants(t *testing.T) {
	t.Parallel()

	rapid.Check(t, func(rt *rapid.T) {
		total := rapid.IntRange(0, 60).Draw(rt, "total")
		heights := make([]int, total)
		for i := range total {
			heights[i] = rapid.IntRange(0, 45).Draw(rt, "height")
		}
		heightOf := func(i int) int { return heights[i] }

		var vp Viewport
		baseBudget := rapid.IntRange(1, 15).Draw(rt, "baseBudget")
		maxBudget := rapid.IntRange(baseBudget, baseBudget+15).Draw(rt, "maxBudget")

		steps := rapid.IntRange(1, 60).Draw(rt, "steps")
		for range steps {
			op := rapid.IntRange(0, 8).Draw(rt, "op")
			prevExp := vp.ExpandedRows

			var c, o, e int
			switch op {
			case 0:
				c, o, e = vp.Reconcile(total, baseBudget, maxBudget, heightOf)
			case 1:
				c, o, e = vp.MoveDown(total, baseBudget, maxBudget, heightOf)
			case 2:
				c, o, e = vp.MoveUp(total, baseBudget, maxBudget, heightOf)
			case 3:
				c, o, e = vp.PageDown(total, baseBudget, maxBudget, heightOf)
			case 4:
				c, o, e = vp.PageUp(total, baseBudget, maxBudget, heightOf)
			case 5:
				c, o, e = vp.Home(total, baseBudget, maxBudget, heightOf)
				if c != 0 || o != 0 || vp.ItemScroll != 0 {
					rt.Fatalf("Home = (%d, %d, %d, scroll=%d), want (0, 0, _, 0)", c, o, e, vp.ItemScroll)
				}
			case 6:
				c, o, e = vp.End(total, baseBudget, maxBudget, heightOf)
				if total > 0 && (c != total-1 || vp.ItemScroll != 0) {
					rt.Fatalf("End = (%d, %d, %d, scroll=%d), want cursor=%d scroll=0", c, o, e, vp.ItemScroll, total-1)
				}
			case 7:
				// Simulate query refilter: Reset must preserve sticky ExpandedRows.
				vp.Reset()
				c, o, e = vp.Reconcile(total, baseBudget, maxBudget, heightOf)
			case 8:
				// Simulate terminal resize: ResetForResize recomputes sticky ExpandedRows.
				baseBudget = rapid.IntRange(1, 15).Draw(rt, "newBaseBudget")
				maxBudget = rapid.IntRange(baseBudget, baseBudget+15).Draw(rt, "newMaxBudget")
				vp.ResetForResize()
				prevExp = 0
				c, o, e = vp.Reconcile(total, baseBudget, maxBudget, heightOf)
			}

			if prevExp > 0 && vp.ExpandedRows < prevExp {
				rt.Fatalf("sticky ExpandedRows shrank without resize: prev=%d got=%d", prevExp, vp.ExpandedRows)
			}
			assertViewportInvariants(rt, total, baseBudget, maxBudget, &vp, heightOf, c, o, e)
		}
	})
}

type testReporter interface {
	Helper()
	Fatalf(format string, args ...any)
}

func assertViewportInvariants(
	tb testReporter,
	total, baseBudget, maxBudget int,
	vp *Viewport,
	heightOf func(idx int) int,
	cursor, offset, end int,
) {
	tb.Helper()

	base := max(1, baseBudget)
	capRows := max(base, maxBudget)
	if vp.ExpandedRows < base || vp.ExpandedRows > capRows {
		tb.Fatalf("ExpandedRows=%d out of [%d, %d]", vp.ExpandedRows, base, capRows)
	}

	if total <= 0 {
		if cursor != 0 || offset != 0 || end != 0 || vp.ItemScroll != 0 {
			tb.Fatalf("empty total=%d produced non-empty window (%d, %d, %d, scroll=%d)", total, cursor, offset, end, vp.ItemScroll)
		}
		return
	}

	budget := vp.ExpandedRows
	if offset < 0 || offset > cursor || cursor >= end || end > total {
		tb.Fatalf("broken window bounds: offset=%d cursor=%d end=%d total=%d", offset, cursor, end, total)
	}

	rawFocused := rawHeightOf(heightOf, cursor)
	maxScroll := max(0, rawFocused-budget)
	if vp.ItemScroll < 0 || vp.ItemScroll > maxScroll {
		tb.Fatalf("ItemScroll=%d out of [0, %d] (raw=%d budget=%d)", vp.ItemScroll, maxScroll, rawFocused, budget)
	}

	rows := 0
	for i := offset; i < end; i++ {
		rows += EffectiveHeight(heightOf(i), budget)
	}
	if rows > budget {
		tb.Fatalf("rendered rows %d exceeds budget %d (offset=%d cursor=%d end=%d)", rows, budget, offset, cursor, end)
	}
}
