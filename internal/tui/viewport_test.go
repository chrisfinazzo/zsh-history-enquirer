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

func TestViewportOversizedItemNeverStalls(t *testing.T) {
	t.Parallel()

	// 30-row items inside an 8-row viewport must never stall MoveDown or PageDown.
	heights := []int{1, 30, 1, 30, 30, 2}
	heightOf := func(i int) int { return heights[i] }

	var vp Viewport
	const (
		limit  = 15
		budget = 8
	)

	c, o, e := vp.Reconcile(len(heights), limit, budget, heightOf)
	assertViewportInvariants(t, len(heights), limit, budget, heightOf, c, o, e)

	for want := 1; want < len(heights); want++ {
		c, o, e = vp.MoveDown(len(heights), limit, budget, heightOf)
		if c != want {
			t.Fatalf("step %d: cursor = %d, want %d", want, c, want)
		}
		assertViewportInvariants(t, len(heights), limit, budget, heightOf, c, o, e)
	}

	// Extra MoveDown at bottom stays clamped at last item.
	c, o, e = vp.MoveDown(len(heights), limit, budget, heightOf)
	if c != len(heights)-1 {
		t.Fatalf("MoveDown at end: cursor = %d, want %d", c, len(heights)-1)
	}
	assertViewportInvariants(t, len(heights), limit, budget, heightOf, c, o, e)

	// Walk all the way back up.
	for want := len(heights) - 2; want >= 0; want-- {
		c, o, e = vp.MoveUp(len(heights), limit, budget, heightOf)
		if c != want {
			t.Fatalf("up step: cursor = %d, want %d", c, want)
		}
		assertViewportInvariants(t, len(heights), limit, budget, heightOf, c, o, e)
	}
}

func TestViewportTailBackfill(t *testing.T) {
	t.Parallel()

	// 5 single-line items, budget=4, limit=15: jumping to End should backfill
	// offset to 1 so all 4 rows are filled ([1, 5)).
	var vp Viewport
	c, o, e := vp.End(5, 15, 4, func(int) int { return 1 })
	if c != 4 || o != 1 || e != 5 {
		t.Fatalf("End backfill = (%d, %d, %d), want (4, 1, 5)", c, o, e)
	}
}

func TestViewportPageDownAndPageUpFullPages(t *testing.T) {
	t.Parallel()

	t.Run("uniform single-row items flip full non-overlapping pages", func(t *testing.T) {
		t.Parallel()

		const (
			total  = 38
			limit  = 15
			budget = 22
		)
		unitHeight := func(int) int { return 1 }

		var vp Viewport
		c, o, e := vp.Reconcile(total, limit, budget, unitHeight)
		if c != 0 || o != 0 || e != 15 {
			t.Fatalf("initial = (%d, %d, %d), want (0, 0, 15)", c, o, e)
		}

		// First PageDown must flip to [15, 30) with cursor at 15 (not [1, 16)!).
		c, o, e = vp.PageDown(total, limit, budget, unitHeight)
		if c != 15 || o != 15 || e != 30 {
			t.Fatalf("PageDown #1 = (%d, %d, %d), want (15, 15, 30)", c, o, e)
		}
		assertViewportInvariants(t, total, limit, budget, unitHeight, c, o, e)

		// Second PageDown moves to next page start 30, with tail backfill filling [23, 38).
		c, o, e = vp.PageDown(total, limit, budget, unitHeight)
		if c != 30 || o != 23 || e != 38 {
			t.Fatalf("PageDown #2 = (%d, %d, %d), want (30, 23, 38)", c, o, e)
		}
		assertViewportInvariants(t, total, limit, budget, unitHeight, c, o, e)

		// Third PageDown on final page lands on the oldest item 37.
		c, o, e = vp.PageDown(total, limit, budget, unitHeight)
		if c != 37 || o != 23 || e != 38 {
			t.Fatalf("PageDown #3 = (%d, %d, %d), want (37, 23, 38)", c, o, e)
		}
		assertViewportInvariants(t, total, limit, budget, unitHeight, c, o, e)

		// PageUp from [23, 38) flips a full page backward to [8, 23).
		c, o, e = vp.PageUp(total, limit, budget, unitHeight)
		if c != 8 || o != 8 || e != 23 {
			t.Fatalf("PageUp #1 = (%d, %d, %d), want (8, 8, 23)", c, o, e)
		}
		assertViewportInvariants(t, total, limit, budget, unitHeight, c, o, e)

		// Next PageUp flips back to top page [0, 15).
		c, o, e = vp.PageUp(total, limit, budget, unitHeight)
		if c != 0 || o != 0 || e != 15 {
			t.Fatalf("PageUp #2 = (%d, %d, %d), want (0, 0, 15)", c, o, e)
		}
		assertViewportInvariants(t, total, limit, budget, unitHeight, c, o, e)

		// Symmetric round-trip from page 0 -> page 1 -> page 0.
		c, o, e = vp.PageDown(total, limit, budget, unitHeight)
		if c != 15 || o != 15 || e != 30 {
			t.Fatalf("roundtrip PageDown = (%d, %d, %d), want (15, 15, 30)", c, o, e)
		}
		c, o, e = vp.PageUp(total, limit, budget, unitHeight)
		if c != 0 || o != 0 || e != 15 {
			t.Fatalf("roundtrip PageUp = (%d, %d, %d), want (0, 0, 15)", c, o, e)
		}
	})

	t.Run("variable-height items and maxItems cap", func(t *testing.T) {
		t.Parallel()

		heights := make([]int, 30)
		for i := range heights {
			heights[i] = 2
		}
		heightOf := func(i int) int { return heights[i] }

		var vp Viewport
		// Budget=7, height=2 each => 3 items per page ([0,3) -> [3,6)).
		c, o, e := vp.PageDown(len(heights), 15, 7, heightOf)
		if c != 3 || o != 3 || e != 6 {
			t.Fatalf("PageDown = (%d, %d, %d), want (3, 3, 6)", c, o, e)
		}
		assertViewportInvariants(t, len(heights), 15, 7, heightOf, c, o, e)

		// PageUp flips symmetrically back to [0, 3).
		c, o, e = vp.PageUp(len(heights), 15, 7, heightOf)
		if c != 0 || o != 0 || e != 3 {
			t.Fatalf("PageUp = (%d, %d, %d), want (0, 0, 3)", c, o, e)
		}
		assertViewportInvariants(t, len(heights), 15, 7, heightOf, c, o, e)

		// MaxItems cap overrides budget when maxItems < budget.
		vp.Reset()
		c, o, e = vp.PageDown(len(heights), 2, 20, func(int) int { return 1 })
		if c != 2 || o != 2 || e != 4 {
			t.Fatalf("PageDown capped by maxItems = (%d, %d, %d), want (2, 2, 4)", c, o, e)
		}
		assertViewportInvariants(t, len(heights), 2, 20, func(int) int { return 1 }, c, o, e)

		c, o, e = vp.PageUp(len(heights), 2, 20, func(int) int { return 1 })
		if c != 0 || o != 0 || e != 2 {
			t.Fatalf("PageUp capped by maxItems = (%d, %d, %d), want (0, 0, 2)", c, o, e)
		}
		assertViewportInvariants(t, len(heights), 2, 20, func(int) int { return 1 }, c, o, e)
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
		t.Fatalf("End(%d) invoked heightOf %d times, expected O(limit)", total, calls)
	}
}

func TestViewportPropertyInvariants(t *testing.T) {
	t.Parallel()

	rapid.Check(t, func(rt *rapid.T) {
		total := rapid.IntRange(0, 60).Draw(rt, "total")
		heights := make([]int, total)
		for i := range total {
			// Include pathological 0, normal 1..4, and giant 10..40 heights.
			heights[i] = rapid.IntRange(0, 40).Draw(rt, "height")
		}
		heightOf := func(i int) int { return heights[i] }

		var vp Viewport
		steps := rapid.IntRange(1, 50).Draw(rt, "steps")
		for range steps {
			maxItems := rapid.IntRange(0, 20).Draw(rt, "maxItems")
			heightBudget := rapid.IntRange(0, 25).Draw(rt, "heightBudget")
			op := rapid.IntRange(0, 6).Draw(rt, "op")

			prevCursor := vp.Cursor
			var c, o, e int
			switch op {
			case 0:
				c, o, e = vp.Reconcile(total, maxItems, heightBudget, heightOf)
			case 1:
				c, o, e = vp.MoveDown(total, maxItems, heightBudget, heightOf)
				if total > 0 && prevCursor >= 0 && prevCursor < total-1 && c != prevCursor+1 {
					rt.Fatalf("MoveDown stalled: prev=%d got=%d total=%d", prevCursor, c, total)
				}
			case 2:
				c, o, e = vp.MoveUp(total, maxItems, heightBudget, heightOf)
			case 3:
				_, beforeOffset, beforeEnd := vp.Reconcile(total, maxItems, heightBudget, heightOf)
				c, o, e = vp.PageDown(total, maxItems, heightBudget, heightOf)
				if total > 0 && prevCursor >= 0 && prevCursor < total-1 && c <= prevCursor {
					rt.Fatalf("PageDown failed to advance: prev=%d got=%d total=%d", prevCursor, c, total)
				}
				if total > 0 && beforeEnd < total {
					if c != beforeEnd {
						rt.Fatalf("PageDown cursor = %d, want next page start %d", c, beforeEnd)
					}
					if o <= beforeOffset && e < total {
						rt.Fatalf("PageDown failed to shift page window: before=[%d,%d) after=[%d,%d)", beforeOffset, beforeEnd, o, e)
					}
				}
			case 4:
				_, beforeOffset, _ := vp.Reconcile(total, maxItems, heightBudget, heightOf)
				c, o, e = vp.PageUp(total, maxItems, heightBudget, heightOf)
				if total > 0 && prevCursor > 0 && prevCursor < total && c >= prevCursor {
					rt.Fatalf("PageUp failed to move up: prev=%d got=%d total=%d", prevCursor, c, total)
				}
				if total > 0 && beforeOffset > 0 && o >= beforeOffset {
					rt.Fatalf("PageUp failed to shift page offset upward: beforeOffset=%d afterOffset=%d", beforeOffset, o)
				}
			case 5:
				c, o, e = vp.Home(total, maxItems, heightBudget, heightOf)
				if c != 0 || o != 0 {
					rt.Fatalf("Home = (%d, %d, %d), want cursor=0 offset=0", c, o, e)
				}
			case 6:
				c, o, e = vp.End(total, maxItems, heightBudget, heightOf)
				if total > 0 && c != total-1 {
					rt.Fatalf("End = (%d, %d, %d), want cursor=%d", c, o, e, total-1)
				}
			}

			assertViewportInvariants(rt, total, maxItems, heightBudget, heightOf, c, o, e)
		}
	})
}

type testReporter interface {
	Helper()
	Fatalf(format string, args ...any)
}

func assertViewportInvariants(
	tb testReporter,
	total, maxItems, heightBudget int,
	heightOf func(idx int) int,
	cursor, offset, end int,
) {
	tb.Helper()

	if total <= 0 {
		if cursor != 0 || offset != 0 || end != 0 {
			tb.Fatalf("empty total=%d produced non-empty window (%d, %d, %d)", total, cursor, offset, end)
		}
		return
	}

	limit := max(1, maxItems)
	budget := max(1, heightBudget)

	if offset < 0 || offset > cursor || cursor >= end || end > total {
		tb.Fatalf("broken window bounds: offset=%d cursor=%d end=%d total=%d", offset, cursor, end, total)
	}
	if end-offset > limit {
		tb.Fatalf("window item count %d exceeds limit %d (offset=%d end=%d)", end-offset, limit, offset, end)
	}

	rows := 0
	for i := offset; i < end; i++ {
		rows += EffectiveHeight(heightOf(i), budget)
	}
	if rows > budget {
		tb.Fatalf("rendered rows %d exceeds budget %d (offset=%d cursor=%d end=%d)", rows, budget, offset, cursor, end)
	}
}
