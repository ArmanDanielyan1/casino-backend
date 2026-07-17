package blazing

import "testing"

// gridOf builds a grid from a 3-row, 5-reel layout of symbols for readability.
func gridOf(rows [Rows][Reels]Symbol) Grid { return Grid(rows) }

func TestExpandFillsMiddleReelButNotEdges(t *testing.T) {
	// A wild on reel 0 (an edge) must not expand; a wild on reel 2 must.
	base := gridOf([Rows][Reels]Symbol{
		{Cherry, Lemon, Wild, Lemon, Cherry},
		{Cherry, Lemon, Orange, Lemon, Cherry},
		{Cherry, Lemon, Orange, Lemon, Cherry},
	})
	out, expanded := expand(base)
	if len(expanded) != 1 || expanded[0] != 2 {
		t.Fatalf("expanded reels = %v, want [2]", expanded)
	}
	for row := 0; row < Rows; row++ {
		if out[row][2] != Wild {
			t.Errorf("reel 2 row %d = %v, want Wild after expansion", row, out[row][2])
		}
	}
}

func TestExpandNeverTriggersOnEdgeReels(t *testing.T) {
	// wildReels forbids reels 0 and 4; even if a wild is drawn there, no expand.
	base := gridOf([Rows][Reels]Symbol{
		{Wild, Lemon, Orange, Lemon, Wild},
		{Cherry, Lemon, Orange, Lemon, Cherry},
		{Cherry, Lemon, Orange, Lemon, Cherry},
	})
	_, expanded := expand(base)
	if len(expanded) != 0 {
		t.Errorf("edge reels expanded: %v", expanded)
	}
}

func TestExpandPreservesScatters(t *testing.T) {
	base := gridOf([Rows][Reels]Symbol{
		{Cherry, Wild, Orange, Lemon, Cherry},
		{Cherry, Scatter, Orange, Lemon, Cherry},
		{Cherry, Bell, Orange, Lemon, Cherry},
	})
	out, _ := expand(base)
	if out[1][1] != Scatter {
		t.Errorf("scatter on an expanding reel was overwritten: %v", out[1][1])
	}
	if out[0][1] != Wild || out[2][1] != Wild {
		t.Error("non-scatter cells on the reel should have become Wild")
	}
}

func TestEvalLineThreeOfAKind(t *testing.T) {
	// Middle line: cherry, cherry, cherry, lemon, ...
	g := gridOf([Rows][Reels]Symbol{
		{Bell, Bell, Bell, Bell, Bell},
		{Cherry, Cherry, Cherry, Lemon, Orange},
		{Bell, Bell, Bell, Bell, Bell},
	})
	win, ok := evalLine(g, 0)
	if !ok {
		t.Fatal("expected a middle-line win")
	}
	if win.Symbol != Cherry || win.Count != 3 {
		t.Errorf("got %v x%d, want cherry x3", win.Symbol, win.Count)
	}
	if win.WinX100 != linePay[Cherry][0] {
		t.Errorf("payout = %d, want %d", win.WinX100, linePay[Cherry][0])
	}
}

func TestEvalLineWildSubstitutes(t *testing.T) {
	// Middle line: cherry, wild, wild, wild, cherry -> 5 cherries via wilds.
	g := gridOf([Rows][Reels]Symbol{
		{Bell, Wild, Wild, Wild, Bell},
		{Cherry, Wild, Wild, Wild, Cherry},
		{Bell, Wild, Wild, Wild, Bell},
	})
	win, ok := evalLine(g, 0)
	if !ok {
		t.Fatal("expected a win")
	}
	if win.Count != 5 || win.Symbol != Cherry {
		t.Errorf("got %v x%d, want cherry x5 (wilds substitute)", win.Symbol, win.Count)
	}
	if win.WinX100 != linePay[Cherry][2] {
		t.Errorf("payout = %d, want %d for 5 of a kind", win.WinX100, linePay[Cherry][2])
	}
}

func TestEvalLineBreaksOnMismatch(t *testing.T) {
	// cherry, cherry, orange, cherry, cherry -> only 2 from the left, no win.
	g := gridOf([Rows][Reels]Symbol{
		{Bell, Bell, Bell, Bell, Bell},
		{Cherry, Cherry, Orange, Cherry, Cherry},
		{Bell, Bell, Bell, Bell, Bell},
	})
	if _, ok := evalLine(g, 0); ok {
		t.Error("2 of a kind should not pay")
	}
}

func TestEvalLineScatterOnReelOneIsNoLine(t *testing.T) {
	g := gridOf([Rows][Reels]Symbol{
		{Bell, Bell, Bell, Bell, Bell},
		{Scatter, Cherry, Cherry, Cherry, Cherry},
		{Bell, Bell, Bell, Bell, Bell},
	})
	if _, ok := evalLine(g, 0); ok {
		t.Error("a scatter on reel 0 must not start a line win")
	}
}

func TestScatterPaysByCountAnywhere(t *testing.T) {
	g := gridOf([Rows][Reels]Symbol{
		{Scatter, Cherry, Scatter, Lemon, Scatter},
		{Cherry, Lemon, Orange, Plum, Bell},
		{Cherry, Lemon, Orange, Plum, Bell},
	})
	if n := countScatters(g); n != 3 {
		t.Fatalf("scatter count = %d, want 3", n)
	}
	if scatterPay[3] == 0 {
		t.Error("3 scatters should pay")
	}
}

func TestVLineShape(t *testing.T) {
	// Line 3 is the V: rows 0,1,2,1,0. Put bells there, fillers elsewhere.
	g := gridOf([Rows][Reels]Symbol{
		{Bell, Lemon, Orange, Lemon, Bell},
		{Cherry, Bell, Orange, Bell, Cherry},
		{Cherry, Lemon, Bell, Lemon, Cherry},
	})
	win, ok := evalLine(g, 3)
	if !ok || win.Count != 5 || win.Symbol != Bell {
		t.Fatalf("V line: got ok=%v %v x%d, want bell x5", ok, win.Symbol, win.Count)
	}
	// Confirm the cells trace the V.
	want := [][2]int{{0, 0}, {1, 1}, {2, 2}, {1, 3}, {0, 4}}
	for i, c := range want {
		if win.Cells[i] != c {
			t.Errorf("cell %d = %v, want %v", i, win.Cells[i], c)
		}
	}
}

// stubRand always returns 0 (or a fixed value) for deterministic drawing.
type stubRand struct{ n int }

func (s stubRand) Intn(int) int { return s.n }

func TestPlayIsBoundedAndCaps(t *testing.T) {
	// Single-symbol config: every line is 5-of-a-kind, so every spin wins the
	// max lines. Confirms Play terminates and respects the cap.
	var cfg Config
	cfg.Weights[Bell] = 1
	e := New(cfg)
	spin := e.Play(stubRand{0})
	if spin.TotalWinX100 > MaxWinX100 {
		t.Errorf("win %d exceeds cap %d", spin.TotalWinX100, MaxWinX100)
	}
	if len(spin.Lines) == 0 {
		t.Error("all-bell grid should win every line")
	}
}
