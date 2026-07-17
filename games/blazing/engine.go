// Package blazing implements the Blazing Fruits slot engine: a classic 5x3
// line slot with 5 fixed paylines, an expanding star wild that fills its whole
// reel, and a dollar scatter that pays on count anywhere. It has no HTTP or
// database concerns so the maths can be exercised by tests and the RTP simulator
// in cmd/blazingsim.
package blazing

// Grid geometry.
const (
	Rows  = 3
	Reels = 5
	Lines = 10
)

// Symbol identifies a cell's contents.
type Symbol uint8

const (
	Cherry Symbol = iota
	Lemon
	Orange
	Plum
	Grape
	Melon
	Bell
	Wild
	Scatter
	Empty

	numSymbols = int(Empty) + 1
	// numPay is the count of ordinary line-paying symbols (Cherry..Bell).
	numPay = int(Bell) + 1
)

var symbolNames = [numSymbols]string{
	Cherry: "cherry", Lemon: "lemon", Orange: "orange", Plum: "plum",
	Grape: "grape", Melon: "melon", Bell: "bell",
	Wild: "wild", Scatter: "scatter", Empty: "empty",
}

func (s Symbol) String() string {
	if int(s) >= numSymbols {
		return "unknown"
	}
	return symbolNames[s]
}

// MarshalJSON emits the symbol's name so the client keys artwork by "cherry",
// "wild", etc. rather than a bare number.
func (s Symbol) MarshalJSON() ([]byte, error) {
	return []byte(`"` + s.String() + `"`), nil
}

// paylines are the 10 fixed patterns (EGT "10 Burning Heart" style), each
// giving the row index per reel. 0 = top row, 2 = bottom row. All pay left to
// right from reel 0.
var paylines = [Lines][Reels]int{
	{1, 1, 1, 1, 1}, // 1: middle
	{0, 0, 0, 0, 0}, // 2: top
	{2, 2, 2, 2, 2}, // 3: bottom
	{0, 1, 2, 1, 0}, // 4: V
	{2, 1, 0, 1, 2}, // 5: inverted V
	{1, 0, 0, 0, 1}, // 6: top arch
	{1, 2, 2, 2, 1}, // 7: bottom arch
	{0, 0, 1, 2, 2}, // 8: descending stair
	{2, 2, 1, 0, 0}, // 9: ascending stair
	{1, 0, 1, 2, 1}, // 10: zigzag
}

// wildReels are the reels the wild can land on and expand across. Like the
// classic game, the wild never appears on the first or last reel, so it always
// substitutes rather than forming a standalone line.
var wildReels = [Reels]bool{false, true, true, true, false}

// linePay[symbol][n] is the payout for n matching symbols on a line, in
// hundredths of the TOTAL bet. Index 0..2 maps to 3, 4 and 5 of a kind; fewer
// than 3 never pays. These are half the classic 5-line values: doubling to 10
// paylines doubles the line-win contribution, so halving the per-line pay keeps
// the game at its measured ~96% RTP. Re-run cmd/blazingsim after any change.
var linePay = [numPay][3]int64{
	Cherry: {50, 200, 750},
	Lemon:  {50, 200, 750},
	Orange: {75, 300, 1000},
	Plum:   {75, 300, 1000},
	Grape:  {150, 625, 2000},
	Melon:  {150, 625, 2000},
	Bell:   {300, 1250, 5000},
}

// scatterPay[n] is the payout for n scatters anywhere, in hundredths of total
// bet. Fewer than 3 never pays.
var scatterPay = [Reels + 1]int64{3: 200, 4: 1000, 5: 5000}

// MaxWinX100 caps a round at 5,000x the bet.
const MaxWinX100 = 500_000

// Rand is the randomness source. Intn returns a uniform value in [0,n).
type Rand interface {
	Intn(n int) int
}

// Config holds the tunable maths. Per-cell weights are drawn independently for
// each of the 15 cells; wild only participates on the middle reels.
type Config struct {
	// Weights[s] is the relative frequency of line symbol s in any cell.
	Weights [numPay]int
	// WildWeight is the per-cell weight of the wild, applied only on wildReels.
	WildWeight int
	// ScatterWeight is the per-cell weight of the scatter, on every reel.
	ScatterWeight int
}

// Grid is the playfield indexed [row][reel], row 0 at the top.
type Grid [Rows][Reels]Symbol

// LineWin records one winning payline.
type LineWin struct {
	Line    int      `json:"line"`
	Symbol  Symbol   `json:"symbol"`
	Count   int      `json:"count"`
	WinX100 int64    `json:"win_x100"`
	Cells   [][2]int `json:"cells"` // [row,reel] positions that make up the win
}

// ScatterWin records the scatter payout.
type ScatterWin struct {
	Count   int   `json:"count"`
	WinX100 int64 `json:"win_x100"`
}

// Spin is the full result of one spin.
type Spin struct {
	// Base is the grid as first drawn, before wild reels expand.
	Base Grid `json:"base"`
	// Grid is the settled grid after expansion; wins are evaluated on it.
	Grid Grid `json:"grid"`
	// ExpandedReels lists reels where a wild landed and filled the reel.
	ExpandedReels []int      `json:"expanded_reels"`
	Lines         []LineWin  `json:"lines"`
	Scatter       ScatterWin `json:"scatter"`
	TotalWinX100  int64      `json:"total_win_x100"`
	Capped        bool       `json:"capped"`
}

// Engine plays spins against a configuration.
type Engine struct {
	cfg        Config
	baseWeight int // Cherry..Bell
	scatterW   int
	wildW      int
}

// New returns an Engine using cfg. It panics on a configuration that cannot
// produce a grid, since that is a programming error, not a runtime one.
func New(cfg Config) *Engine {
	e := &Engine{cfg: cfg}
	for _, w := range cfg.Weights {
		e.baseWeight += w
	}
	if e.baseWeight <= 0 {
		panic("blazing: symbol weights must sum to a positive value")
	}
	e.scatterW = cfg.ScatterWeight
	e.wildW = cfg.WildWeight
	return e
}

// drawCell picks a symbol for a cell on the given reel. Wild is only possible on
// the middle reels; scatter is possible everywhere.
func (e *Engine) drawCell(r Rand, reel int) Symbol {
	total := e.baseWeight + e.scatterW
	wildHere := wildReels[reel]
	if wildHere {
		total += e.wildW
	}
	n := r.Intn(total)
	if wildHere {
		if n < e.wildW {
			return Wild
		}
		n -= e.wildW
	}
	if n < e.scatterW {
		return Scatter
	}
	n -= e.scatterW
	for s, w := range e.cfg.Weights {
		if n < w {
			return Symbol(s)
		}
		n -= w
	}
	return Bell // unreachable while weights are consistent
}

// expand fills every non-scatter cell of a reel with wild, whenever that reel
// holds at least one wild. Scatters survive so they still count. Returns the
// expanded grid and the list of reels that expanded.
func expand(base Grid) (Grid, []int) {
	out := base
	expanded := []int{}
	for reel := 0; reel < Reels; reel++ {
		if !wildReels[reel] {
			continue
		}
		has := false
		for row := 0; row < Rows; row++ {
			if base[row][reel] == Wild {
				has = true
				break
			}
		}
		if !has {
			continue
		}
		for row := 0; row < Rows; row++ {
			if out[row][reel] != Scatter {
				out[row][reel] = Wild
			}
		}
		expanded = append(expanded, reel)
	}
	return out, expanded
}

// evalLine returns the win for one payline: the leftmost run of a single symbol
// (with wild substituting) from reel 0. Reel 0 never holds a wild, so the line
// symbol is unambiguous.
func evalLine(g Grid, line int) (LineWin, bool) {
	pattern := paylines[line]
	first := g[pattern[0]][0]
	if !first.paying() {
		return LineWin{}, false // scatter or wild on reel 0: no line symbol
	}
	cells := [][2]int{{pattern[0], 0}}
	count := 1
	for reel := 1; reel < Reels; reel++ {
		row := pattern[reel]
		s := g[row][reel]
		if s == first || s == Wild {
			count++
			cells = append(cells, [2]int{row, reel})
			continue
		}
		break
	}
	if count < 3 {
		return LineWin{}, false
	}
	return LineWin{
		Line:    line,
		Symbol:  first,
		Count:   count,
		WinX100: linePay[first][count-3],
		Cells:   cells,
	}, true
}

// paying reports whether the symbol takes part in line wins.
func (s Symbol) paying() bool { return int(s) < numPay }

// countScatters counts scatter symbols anywhere on the grid.
func countScatters(g Grid) int {
	n := 0
	for row := 0; row < Rows; row++ {
		for reel := 0; reel < Reels; reel++ {
			if g[row][reel] == Scatter {
				n++
			}
		}
	}
	return n
}

// Play runs one spin and returns the settled result. Win is in hundredths of
// the total bet.
func (e *Engine) Play(r Rand) Spin {
	var spin Spin
	for row := 0; row < Rows; row++ {
		for reel := 0; reel < Reels; reel++ {
			spin.Base[row][reel] = e.drawCell(r, reel)
		}
	}

	spin.Grid, spin.ExpandedReels = expand(spin.Base)

	for line := 0; line < Lines; line++ {
		if win, ok := evalLine(spin.Grid, line); ok {
			spin.Lines = append(spin.Lines, win)
			spin.TotalWinX100 += win.WinX100
		}
	}

	if sc := countScatters(spin.Grid); sc >= 3 {
		// Cells are drawn independently, so more than five scatters can land;
		// the paytable tops out at five, so clamp the lookup while still
		// reporting the true count.
		payIdx := sc
		if payIdx > Reels {
			payIdx = Reels
		}
		spin.Scatter = ScatterWin{Count: sc, WinX100: scatterPay[payIdx]}
		spin.TotalWinX100 += spin.Scatter.WinX100
	}

	if spin.TotalWinX100 >= MaxWinX100 {
		spin.TotalWinX100 = MaxWinX100
		spin.Capped = true
	}
	return spin
}
