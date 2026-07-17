package candy

import (
	"math/rand"
	"testing"
)

// stubRand returns a fixed value for every draw, which makes refills
// deterministic when paired with a single-weight config.
type stubRand struct{ n int }

func (s stubRand) Intn(int) int { return s.n }

// scriptRand replays a fixed sequence of draws, then returns 0 forever.
type scriptRand struct {
	vals []int
	i    int
}

func (s *scriptRand) Intn(n int) int {
	if s.i >= len(s.vals) {
		return 0
	}
	v := s.vals[s.i]
	s.i++
	if v >= n {
		v = n - 1
	}
	return v
}

// bananaOnly makes every refilled cell a Banana, so tumbles are predictable.
func bananaOnly() *Engine {
	var cfg Config
	cfg.Weights[Banana] = 1
	return New(cfg)
}

func TestTierFor(t *testing.T) {
	cases := []struct {
		count, want int
	}{
		{0, -1}, {7, -1}, {8, 0}, {9, 0}, {10, 1}, {11, 1}, {12, 2}, {30, 2},
	}
	for _, c := range cases {
		if got := tierFor(c.count); got != c.want {
			t.Errorf("tierFor(%d) = %d, want %d", c.count, got, c.want)
		}
	}
}

// fill returns a grid of one symbol, which is a convenient base for tests.
func fill(s Symbol) Grid {
	var g Grid
	for row := 0; row < Rows; row++ {
		for col := 0; col < Cols; col++ {
			g[row][col] = s
		}
	}
	return g
}

// place overwrites the first n cells (row-major) with s.
func place(g *Grid, s Symbol, n int) {
	for i := 0; i < n; i++ {
		g[i/Cols][i%Cols] = s
	}
}

func TestEvaluateBelowMinClusterPaysNothing(t *testing.T) {
	g := fill(Apple)
	place(&g, Heart, 7) // 7 hearts is one short of paying
	wins, _, win := evaluate(g)
	for _, w := range wins {
		if w.Symbol == Heart {
			t.Fatalf("7 hearts paid %d, want no heart win", w.WinX100)
		}
	}
	if win == 0 {
		t.Fatal("expected the remaining 23 apples to pay")
	}
}

func TestEvaluateTiers(t *testing.T) {
	cases := []struct {
		count int
		want  int64
	}{
		{8, payTable[Heart][0]},
		{9, payTable[Heart][0]},
		{10, payTable[Heart][1]},
		{11, payTable[Heart][1]},
		{12, payTable[Heart][2]},
	}
	for _, c := range cases {
		// Bananas fill the rest and never reach 8 when hearts take 8+ of 30...
		// so use a filler that cannot pay: split the remainder between two symbols.
		g := fill(Banana)
		place(&g, Heart, c.count)
		// Break up the banana remainder so only the heart cluster pays.
		rest := Rows*Cols - c.count
		half := rest / 2
		for i := 0; i < half; i++ {
			idx := c.count + i
			g[idx/Cols][idx%Cols] = Grape
		}
		wins, _, _ := evaluate(g)
		var heartWin int64
		for _, w := range wins {
			if w.Symbol == Heart {
				heartWin = w.WinX100
				if w.Count != c.count {
					t.Errorf("count = %d, want %d", w.Count, c.count)
				}
			}
		}
		if heartWin != c.want {
			t.Errorf("%d hearts paid %d, want %d", c.count, heartWin, c.want)
		}
	}
}

func TestEvaluateMarksEveryWinningCell(t *testing.T) {
	g := fill(Banana)
	place(&g, Heart, 12)
	_, removed, _ := evaluate(g)
	count := 0
	for row := 0; row < Rows; row++ {
		for col := 0; col < Cols; col++ {
			if removed[row][col] {
				if g[row][col] != Heart && g[row][col] != Banana {
					t.Errorf("removed a non-winning symbol %v", g[row][col])
				}
				count++
			}
		}
	}
	// All 12 hearts and all 18 bananas pay, so the whole grid clears.
	if count != Rows*Cols {
		t.Errorf("removed %d cells, want %d", count, Rows*Cols)
	}
}

func TestEvaluateIgnoresScattersAndBombs(t *testing.T) {
	g := fill(Scatter)
	if wins, _, win := evaluate(g); win != 0 || len(wins) > 0 {
		t.Errorf("a grid of scatters paid %d via %v, want nothing", win, wins)
	}
	g = fill(Bomb)
	if wins, _, win := evaluate(g); win != 0 || len(wins) > 0 {
		t.Errorf("a grid of bombs paid %d via %v, want nothing", win, wins)
	}
}

func TestTumbleDropsSurvivorsAndRefills(t *testing.T) {
	e := bananaOnly()
	var g Grid
	for row := 0; row < Rows; row++ {
		for col := 0; col < Cols; col++ {
			g[row][col] = Apple
		}
	}
	// Column 0: mark the bottom two cells; the survivors above must fall into
	// them and the top must refill.
	g[0][0], g[1][0], g[2][0] = Heart, Green, Blue
	var removed [Rows][Cols]bool
	removed[3][0], removed[4][0] = true, true

	var cur [Cols]int
	out, _ := e.tumble(stubRand{0}, &cur, g, removed, false)

	if out[4][0] != Blue || out[3][0] != Green || out[2][0] != Heart {
		t.Errorf("survivors did not fall in order: got %v %v %v, want Blue Green Heart",
			out[4][0], out[3][0], out[2][0])
	}
	if out[0][0] != Banana || out[1][0] != Banana {
		t.Errorf("refill = %v,%v, want Banana,Banana", out[0][0], out[1][0])
	}
	// An untouched column must be left exactly as it was.
	for row := 0; row < Rows; row++ {
		if out[row][1] != g[row][1] {
			t.Errorf("untouched column changed at row %d", row)
		}
	}
}

func TestTumbleNeverDealsNewScatters(t *testing.T) {
	var cfg Config
	cfg.Weights[Banana] = 1
	cfg.ScatterChancePerMille = 1000 // would always scatter, if tumbles dealt them
	e := New(cfg)

	g := fill(Apple)
	var removed [Rows][Cols]bool
	for row := 0; row < Rows; row++ {
		for col := 0; col < Cols; col++ {
			removed[row][col] = true
		}
	}
	var cur [Cols]int
	out, _ := e.tumble(stubRand{0}, &cur, g, removed, false)
	for row := 0; row < Rows; row++ {
		for col := 0; col < Cols; col++ {
			if out[row][col] == Scatter {
				t.Fatalf("tumble dealt a scatter at %d,%d", row, col)
			}
		}
	}
}

func TestTumbleKeepsScattersOnTheGrid(t *testing.T) {
	e := bananaOnly()
	g := fill(Apple)
	g[0][0] = Scatter
	var removed [Rows][Cols]bool
	removed[4][0] = true // one cell below the scatter clears

	var cur [Cols]int
	out, _ := e.tumble(stubRand{0}, &cur, g, removed, false)

	found := false
	for row := 0; row < Rows; row++ {
		if out[row][0] == Scatter {
			found = true
			if row != 1 {
				t.Errorf("scatter fell to row %d, want row 1", row)
			}
		}
	}
	if !found {
		t.Error("scatter vanished during a tumble; it is never part of a win")
	}
}

func TestRetrackBombsFollowsThemDown(t *testing.T) {
	g := fill(Apple)
	g[1][2] = Bomb
	tracked := []BombDrop{{Row: 1, Col: 2, Value: 25}}
	var removed [Rows][Cols]bool
	removed[4][2], removed[3][2] = true, true // two cells below the bomb clear

	got := retrackBombs(g, removed, tracked)

	if len(got) != 1 {
		t.Fatalf("tracked %d bombs, want 1", len(got))
	}
	if got[0].Row != 3 || got[0].Col != 2 {
		t.Errorf("bomb landed at %d,%d; want 3,2", got[0].Row, got[0].Col)
	}
	if got[0].Value != 25 {
		t.Errorf("bomb value = %d, want 25 to survive the fall", got[0].Value)
	}
}

func TestRetrackBombsDropsRemovedBombs(t *testing.T) {
	g := fill(Apple)
	g[2][1] = Bomb
	tracked := []BombDrop{{Row: 2, Col: 1, Value: 10}}
	var removed [Rows][Cols]bool
	removed[2][1] = true // the bomb's own cell clears

	if got := retrackBombs(g, removed, tracked); len(got) != 0 {
		t.Errorf("removed bomb survived: %v", got)
	}
}

func TestScatterCountComesFromFirstDropOnly(t *testing.T) {
	var cfg Config
	cfg.Weights[Banana] = 1
	cfg.ScatterChancePerMille = 1000
	e := New(cfg)

	var cur [Cols]int
	g, _ := e.firstDrop(stubRand{0}, &cur, false, spinForce{})
	count := 0
	for row := 0; row < Rows; row++ {
		for col := 0; col < Cols; col++ {
			if g[row][col] == Scatter {
				count++
			}
		}
	}
	if count != Cols {
		t.Errorf("scatter count = %d, want %d (one per reel maximum)", count, Cols)
	}
}

func TestFirstDropNeverPutsABombOverAScatter(t *testing.T) {
	var cfg Config
	cfg.Weights[Banana] = 1
	cfg.ScatterChancePerMille = 1000
	cfg.BombChancePerMille = 1000
	cfg.BombValues = []BombValue{{Value: 100, Weight: 1}}
	e := New(cfg)

	var cur [Cols]int
	g, bombs := e.firstDrop(stubRand{0}, &cur, true, spinForce{})
	scatters := 0
	for row := 0; row < Rows; row++ {
		for col := 0; col < Cols; col++ {
			if g[row][col] == Scatter {
				scatters++
			}
		}
	}
	if scatters != Cols {
		t.Errorf("bombs ate %d scatters; a trigger must never be overwritten", Cols-scatters)
	}
	if len(bombs) != 0 {
		t.Errorf("bombs = %v, want none: every target cell held a scatter", bombs)
	}
}

func TestBombMultCompoundsAcrossBombs(t *testing.T) {
	// Bomb multipliers compound: the total win must equal the sequence win times
	// the product of every bomb on the final grid (e.g. 3x and 6x -> 18x), plus
	// any scatter pay. Checked against real purchased bonuses so the engine's own
	// bomb accounting is exercised, not a hand-built number.
	e := Default()
	checked := 0
	for seed := int64(0); seed < 400 && checked < 50; seed++ {
		for _, spin := range e.PlayBonus(rand.New(rand.NewSource(seed))).Free {
			bombs := bombsOnLastDrop(spin)
			if len(bombs) < 2 || spin.SequenceWinX100 == 0 {
				continue
			}
			product := int64(1)
			for _, b := range bombs {
				product *= int64(b.Value)
			}
			want := spin.SequenceWinX100*product + spin.ScatterPayX100
			if spin.TotalWinX100 != want {
				t.Fatalf("seed %d: total %d, want seq(%d)*prod(%d)+scatter(%d)=%d",
					seed, spin.TotalWinX100, spin.SequenceWinX100, product, spin.ScatterPayX100, want)
			}
			checked++
		}
	}
	if checked == 0 {
		t.Fatal("no multi-bomb winning spins found to verify")
	}
}

func TestPlayRoundIsBounded(t *testing.T) {
	// A pathological single-symbol config would tumble forever without the
	// guard, since every refill re-wins. This must terminate; if the guard
	// regresses the test hangs and fails on timeout, which is the signal we want.
	e := bananaOnly()
	r := e.Play(&scriptRand{})
	if len(r.Base.Drops) > maxTumbles+1 {
		t.Errorf("base spin ran %d drops, want the guard to stop it at %d", len(r.Base.Drops), maxTumbles+1)
	}
}

func TestPlayCapsTheRoundWin(t *testing.T) {
	e := bananaOnly()
	r := e.Play(&scriptRand{})
	if r.TotalWinX100 > MaxWinX100 {
		t.Errorf("round paid %d, above the %d cap", r.TotalWinX100, MaxWinX100)
	}
	if !r.Capped {
		t.Log("note: single-symbol config did not reach the cap")
	}
}

// bombsOnLastDrop returns the bombs resting on a settled spin: every bomb is on
// the final drop's grid, since bombs are never cleared by a win.
func bombsOnLastDrop(s Spin) []BombDrop {
	if len(s.Drops) == 0 {
		return nil
	}
	return s.Drops[len(s.Drops)-1].Bombs
}

func TestPlayBonusMeetsBombGuarantees(t *testing.T) {
	e := Default()
	// Run many purchased bonuses against distinct seeds so the guarantee is
	// checked across a wide spread of outcomes, not one lucky board.
	for seed := int64(0); seed < 500; seed++ {
		round := e.PlayBonus(rand.New(rand.NewSource(seed)))
		for i, spin := range round.Free {
			n := i + 1 // 1-based free-spin number
			bombs := bombsOnLastDrop(spin)
			if n%5 == 0 && len(bombs) < 2 {
				t.Fatalf("seed %d spin %d: %d bombs, want >= 2", seed, n, len(bombs))
			}
			if n == 8 {
				has100 := false
				for _, b := range bombs {
					if b.Value == 100 {
						has100 = true
					}
				}
				if !has100 {
					t.Fatalf("seed %d spin 8: no 100x bomb among %d bombs", seed, len(bombs))
				}
			}
		}
	}
}

func TestBaseSpinNeverHasBombs(t *testing.T) {
	e := Default()
	// A normal spin must never place a bomb: bombs belong to free spins only.
	for seed := int64(0); seed < 2000; seed++ {
		round := e.Play(rand.New(rand.NewSource(seed)))
		for _, drop := range round.Base.Drops {
			if len(drop.Bombs) != 0 {
				t.Fatalf("seed %d: base spin carried %d bombs, want 0", seed, len(drop.Bombs))
			}
			for row := 0; row < Rows; row++ {
				for col := 0; col < Cols; col++ {
					if drop.Grid[row][col] == Bomb {
						t.Fatalf("seed %d: base spin grid has a bomb at %d,%d", seed, row, col)
					}
				}
			}
		}
	}
}
