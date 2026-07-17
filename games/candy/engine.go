// Package candy implements the Candy Cascade slot engine: a 6x5 "scatter pays"
// tumbling slot. Symbols pay on count anywhere on the grid (8 or more of a kind)
// rather than on paylines; winning symbols are removed and the grid tumbles until
// no further win lands.
//
// The package is deliberately free of HTTP and database concerns so the maths can
// be exercised directly by tests and by the RTP simulator in cmd/candysim.
package candy

import "math/rand"

// Grid geometry.
const (
	Rows = 5
	Cols = 6
	// MinCluster is how many of a symbol must land anywhere on the grid to pay.
	MinCluster = 8
)

// Symbol identifies a cell's contents.
type Symbol uint8

const (
	Banana Symbol = iota
	Grape
	Melon
	Plum
	Apple
	Blue
	Green
	Purple
	Heart
	Scatter
	Bomb
	Empty

	numSymbols = int(Empty) + 1
	// numPay is the count of ordinary paying symbols (Banana..Heart).
	numPay = int(Heart) + 1
)

var symbolNames = [numSymbols]string{
	Banana: "banana", Grape: "grape", Melon: "melon", Plum: "plum", Apple: "apple",
	Blue: "blue", Green: "green", Purple: "purple", Heart: "heart",
	Scatter: "scatter", Bomb: "bomb", Empty: "empty",
}

// String returns the wire name of the symbol, as consumed by the frontend.
func (s Symbol) String() string {
	if int(s) >= numSymbols {
		return "unknown"
	}
	return symbolNames[s]
}

// MarshalJSON emits the symbol's name rather than its numeric index, so the
// client can key artwork by "heart", "banana", etc. Without this a Symbol would
// serialize as a bare uint8 and every grid cell would be an unrenderable number.
func (s Symbol) MarshalJSON() ([]byte, error) {
	return []byte(`"` + s.String() + `"`), nil
}

// paying reports whether the symbol takes part in cluster wins.
func (s Symbol) paying() bool { return int(s) < numPay }

// Payouts are expressed in hundredths of the total bet, so 1000 == 10x bet.
// Index by tier: 0 => 8-9 symbols, 1 => 10-11, 2 => 12 or more.
var payTable = [numPay][3]int64{
	Banana: {25, 75, 300},
	Grape:  {40, 90, 400},
	Melon:  {50, 100, 500},
	Plum:   {80, 120, 800},
	Apple:  {100, 150, 1000},
	Blue:   {150, 200, 1200},
	Green:  {200, 500, 1500},
	Purple: {250, 1000, 2500},
	Heart:  {1000, 2500, 5000},
}

// scatterPay is indexed by scatter count; 4 pays 3x, 5 pays 5x, 6 pays 100x.
var scatterPay = [Cols + 1]int64{4: 300, 5: 500, 6: 10000}

const (
	// FreeSpinsAwarded is granted by 4 or more scatters on a spin's first drop.
	FreeSpinsAwarded = 10
	// FreeSpinsRetrigger is granted by 3 or more scatters during the bonus.
	FreeSpinsRetrigger = 5
	retriggerScatters  = 3
	triggerScatters    = 4
	// MaxWinX100 caps a round at 21,100x the bet, matching the genre standard.
	MaxWinX100 = 2_110_000

	// maxTumbles and maxFreeSpinsPlayed bound a round's work. With sane weights
	// neither is reachable in practice (a chain that long has vanishing
	// probability), but an unbounded loop driven by RNG is a way to hang the
	// server, so the engine refuses to run away.
	maxTumbles         = 200
	maxFreeSpinsPlayed = 1000
)

// tierFor maps a symbol count onto a payTable tier, or -1 when it does not pay.
func tierFor(count int) int {
	switch {
	case count >= 12:
		return 2
	case count >= 10:
		return 1
	case count >= MinCluster:
		return 0
	default:
		return -1
	}
}

// Rand is the randomness source. Intn returns a uniform value in [0,n).
// Production uses a crypto/rand-backed source; the simulator uses math/rand.
type Rand interface {
	Intn(n int) int
}

// BombValue is a multiplier a bomb can carry, with its selection weight.
type BombValue struct {
	Value  int
	Weight int
}

// Config holds the tunable maths of the game. Weights are relative and only
// meaningful against one another.
type Config struct {
	// Weights[s] is the relative frequency of paying symbol s on a reel strip.
	Weights [numPay]int
	// RunWeights[i] is the relative frequency of a run of (i+1) identical
	// symbols when a strip is built. Runs are what make 8-of-a-kind reachable:
	// drawing each cell independently pins a symbol's count near its mean of
	// ~3.3 in 30 cells, and the game cannot pay its paytable. Longer runs widen
	// the distribution and are the primary RTP lever. Empty means all runs are
	// length 1, i.e. independent cells.
	RunWeights []int
	// StripLen is the minimum length of each reel strip.
	StripLen int
	// StripSeed fixes strip generation. Strips are part of the game's published
	// maths, so they are built once at startup and never vary per spin.
	StripSeed int64
	// ScatterChancePerMille is the chance, per reel, that the reel carries a
	// scatter on a spin's first drop. At most one scatter lands per reel, which
	// is what bounds the scatter count at 6.
	ScatterChancePerMille int
	// BombChancePerMille is the chance, per reel, that a bomb lands among the
	// cells refilled on a drop. Bombs only occur during free spins.
	BombChancePerMille int
	BombValues         []BombValue
}

// Grid is the playfield, indexed [row][col] with row 0 at the top.
type Grid [Rows][Cols]Symbol

// SymbolWin records one paying cluster.
type SymbolWin struct {
	Symbol  Symbol `json:"symbol"`
	Count   int    `json:"count"`
	WinX100 int64  `json:"win_x100"`
}

// BombDrop is a bomb resting on the grid, with the multiplier it contributes.
type BombDrop struct {
	Row   int `json:"row"`
	Col   int `json:"col"`
	Value int `json:"value"`
}

// spinForce describes guarantees layered onto a single free spin. It is only
// used by a purchased bonus (PlayBonus), to make the 100x buy price worthwhile;
// a triggered bonus and every base spin pass the zero value, which forces
// nothing. minBombs guarantees at least that many bombs land; force100
// guarantees at least one bomb carries the 100x value.
type spinForce struct {
	minBombs int
	force100 bool
}

// Drop is one settled grid within a tumble sequence, along with what it paid and
// which cells that win removes. The frontend animates one Drop per step.
type Drop struct {
	Grid    Grid             `json:"grid"`
	Wins    []SymbolWin      `json:"wins"`
	Removed [Rows][Cols]bool `json:"removed"`
	WinX100 int64            `json:"win_x100"`
	Bombs   []BombDrop       `json:"bombs"`
}

// Spin is a full tumble sequence: the first drop plus every cascade it caused.
type Spin struct {
	Drops []Drop `json:"drops"`
	// ScatterCount is measured on the first drop only; scatters do not
	// accumulate across tumbles.
	ScatterCount     int   `json:"scatter_count"`
	ScatterPayX100   int64 `json:"scatter_pay_x100"`
	FreeSpinsAwarded int   `json:"free_spins_awarded"`
	// SequenceWinX100 is the sum of the drops' wins, before bombs.
	SequenceWinX100 int64 `json:"sequence_win_x100"`
	// BombMult is the product of every bomb left on the grid when the sequence
	// ended, e.g. bombs of 3x and 6x give 18x. It multiplies SequenceWinX100.
	// Zero means no bombs remained, so the sequence win is paid straight.
	BombMult int `json:"bomb_mult"`
	// TotalWinX100 is what the spin actually paid, bombs and scatters included.
	TotalWinX100 int64 `json:"total_win_x100"`
}

// Round is one press of the spin button: the base spin plus any bonus it won.
type Round struct {
	Base            Spin   `json:"base"`
	Free            []Spin `json:"free"`
	FreeSpinsPlayed int    `json:"free_spins_played"`
	TotalWinX100    int64  `json:"total_win_x100"`
	// Capped reports that the round hit MaxWinX100 and was truncated.
	Capped bool `json:"capped"`
}

// Engine plays rounds against a configuration.
type Engine struct {
	cfg         Config
	totalWeight int
	runWeight   int
	bombWeight  int
	// strips[col] is the reel strip for that column. A spin reads a window of
	// Rows consecutive cells; a tumble pulls further symbols from above.
	strips [Cols][]Symbol
}

// New returns an Engine using cfg, building the reel strips. It panics on a
// configuration that cannot produce a grid, since that is a programming error
// rather than a runtime one.
func New(cfg Config) *Engine {
	e := &Engine{cfg: cfg}
	for _, w := range cfg.Weights {
		e.totalWeight += w
	}
	if e.totalWeight <= 0 {
		panic("candy: symbol weights must sum to a positive value")
	}
	for _, b := range cfg.BombValues {
		e.bombWeight += b.Weight
	}
	if len(e.cfg.RunWeights) == 0 {
		e.cfg.RunWeights = []int{1} // independent cells
	}
	for _, w := range e.cfg.RunWeights {
		e.runWeight += w
	}
	if e.runWeight <= 0 {
		panic("candy: run weights must sum to a positive value")
	}
	if e.cfg.StripLen < Rows*4 {
		e.cfg.StripLen = Rows * 40
	}
	strip := rand.New(rand.NewSource(e.cfg.StripSeed))
	for col := 0; col < Cols; col++ {
		e.strips[col] = e.buildStrip(strip)
	}
	return e
}

// buildStrip lays down runs of identical symbols until the strip is long enough.
// Adjacent runs never share a symbol, since that would silently merge them into
// one longer run and skew the run-length distribution.
func (e *Engine) buildStrip(r Rand) []Symbol {
	for attempt := 0; ; attempt++ {
		strip := make([]Symbol, 0, e.cfg.StripLen+4)
		last := Symbol(255)
		for len(strip) < e.cfg.StripLen {
			// Prefer a symbol different from the previous run so runs stay
			// distinct, but give up after a few tries: a heavily skewed (or
			// single-symbol) config may be unable to offer an alternative, and
			// an unbounded retry would hang. Accepting the repeat just extends
			// the run, which is harmless.
			s := e.randomPaySymbol(r)
			for tries := 0; s == last && tries < 8; tries++ {
				s = e.randomPaySymbol(r)
			}
			last = s
			for n := e.randomRunLength(r); n > 0; n-- {
				strip = append(strip, s)
			}
		}
		// The strip is read circularly, so a shared symbol across the seam
		// merges the first and last runs. Rebuild rather than accept it.
		if strip[0] != strip[len(strip)-1] || attempt > 100 {
			return strip
		}
	}
}

func (e *Engine) randomRunLength(r Rand) int {
	n := r.Intn(e.runWeight)
	for i, w := range e.cfg.RunWeights {
		if n < w {
			return i + 1
		}
		n -= w
	}
	return 1
}

// at reads a strip position, wrapping around.
func (e *Engine) at(col, pos int) Symbol {
	strip := e.strips[col]
	return strip[((pos%len(strip))+len(strip))%len(strip)]
}

// randomPaySymbol draws a paying symbol according to the configured weights.
func (e *Engine) randomPaySymbol(r Rand) Symbol {
	n := r.Intn(e.totalWeight)
	for s, w := range e.cfg.Weights {
		if n < w {
			return Symbol(s)
		}
		n -= w
	}
	return Heart // unreachable while totalWeight is consistent
}

func (e *Engine) randomBombValue(r Rand) int {
	if e.bombWeight <= 0 {
		return 0
	}
	n := r.Intn(e.bombWeight)
	for _, b := range e.cfg.BombValues {
		if n < b.Weight {
			return b.Value
		}
		n -= b.Weight
	}
	return e.cfg.BombValues[len(e.cfg.BombValues)-1].Value
}

// firstDrop spins each reel to a random strip position and reads the window.
// cursors[col] holds the strip index shown in row 0, so a tumble can keep
// pulling symbols from above. Scatters land at most once per reel; bombs are
// only dealt during free spins.
func (e *Engine) firstDrop(r Rand, cursors *[Cols]int, freeSpins bool, force spinForce) (Grid, []BombDrop) {
	var g Grid
	for col := 0; col < Cols; col++ {
		cursors[col] = r.Intn(len(e.strips[col]))
		for row := 0; row < Rows; row++ {
			g[row][col] = e.at(col, cursors[col]+row)
		}
	}
	for col := 0; col < Cols; col++ {
		if r.Intn(1000) < e.cfg.ScatterChancePerMille {
			g[r.Intn(Rows)][col] = Scatter
		}
	}
	bombs := []BombDrop{}
	if freeSpins {
		for col := 0; col < Cols; col++ {
			if r.Intn(1000) >= e.cfg.BombChancePerMille {
				continue
			}
			// Never overwrite a scatter: that would silently eat a trigger.
			row := r.Intn(Rows)
			if g[row][col] == Scatter {
				continue
			}
			g[row][col] = Bomb
			bombs = append(bombs, BombDrop{Row: row, Col: col, Value: e.randomBombValue(r)})
		}
		bombs = e.applyForce(r, &g, bombs, force)
	}
	return g, bombs
}

// applyForce tops up the bombs dealt on a first drop so a purchased bonus meets
// its guarantees. Bombs are laid on the first drop specifically because they are
// never part of a cluster and so survive every tumble, which means a guarantee
// met here still holds when the sequence settles. Placement avoids scatters (so
// a retrigger is never eaten) and cells already carrying a bomb.
func (e *Engine) applyForce(r Rand, g *Grid, bombs []BombDrop, force spinForce) []BombDrop {
	placeBomb := func(value int) bool {
		for tries := 0; tries < Rows*Cols*3; tries++ {
			row, col := r.Intn(Rows), r.Intn(Cols)
			if g[row][col] == Scatter || g[row][col] == Bomb {
				continue
			}
			g[row][col] = Bomb
			bombs = append(bombs, BombDrop{Row: row, Col: col, Value: value})
			return true
		}
		return false // grid saturated with scatters/bombs; give up
	}

	for len(bombs) < force.minBombs {
		if !placeBomb(e.randomBombValue(r)) {
			break
		}
	}

	if force.force100 {
		has100 := false
		for _, b := range bombs {
			if b.Value == 100 {
				has100 = true
				break
			}
		}
		if !has100 {
			if len(bombs) > 0 {
				// Upgrade an existing bomb rather than crowd the grid further.
				bombs[r.Intn(len(bombs))].Value = 100
			} else {
				placeBomb(100)
			}
		}
	}
	return bombs
}

// evaluate finds every paying cluster on the grid. Scatters and bombs never form
// clusters, so they are skipped.
func evaluate(g Grid) (wins []SymbolWin, removed [Rows][Cols]bool, winX100 int64) {
	var counts [numPay]int
	for row := 0; row < Rows; row++ {
		for col := 0; col < Cols; col++ {
			if s := g[row][col]; s.paying() {
				counts[s]++
			}
		}
	}
	for s := 0; s < numPay; s++ {
		tier := tierFor(counts[s])
		if tier < 0 {
			continue
		}
		pay := payTable[s][tier]
		wins = append(wins, SymbolWin{Symbol: Symbol(s), Count: counts[s], WinX100: pay})
		winX100 += pay
		for row := 0; row < Rows; row++ {
			for col := 0; col < Cols; col++ {
				if g[row][col] == Symbol(s) {
					removed[row][col] = true
				}
			}
		}
	}
	return wins, removed, winX100
}

// tumble removes the marked cells, drops survivors down their column, and refills
// the gaps from the top. Scatters and bombs survive (they are never part of a
// win) and fall like anything else; no new scatter is dealt mid-sequence, so a
// spin's scatter count is fixed by its first drop.
func (e *Engine) tumble(r Rand, cursors *[Cols]int, g Grid, removed [Rows][Cols]bool, freeSpins bool) (Grid, []BombDrop) {
	var out Grid
	bombs := []BombDrop{}
	for col := 0; col < Cols; col++ {
		survivors := make([]Symbol, 0, Rows)
		for row := Rows - 1; row >= 0; row-- {
			if !removed[row][col] {
				survivors = append(survivors, g[row][col])
			}
		}
		// Place survivors against the bottom of the column, preserving order.
		row := Rows - 1
		for _, s := range survivors {
			out[row][col] = s
			row--
		}
		gaps := row + 1 // rows 0..row are the freshly opened cells
		// Refills come from further up the same strip, so a reel keeps its
		// run structure as it cascades.
		cursors[col] -= gaps
		for i := 0; i <= row; i++ {
			out[i][col] = e.at(col, cursors[col]+i)
		}
		if freeSpins && gaps > 0 && r.Intn(1000) < e.cfg.BombChancePerMille {
			br := r.Intn(gaps)
			out[br][col] = Bomb
			bombs = append(bombs, BombDrop{Row: br, Col: col, Value: e.randomBombValue(r)})
		}
	}
	return out, bombs
}

// bombsOnGrid collects every bomb resting on the grid. Bombs are tracked by
// position so a tumble that moves them keeps their values attached.
func bombsOnGrid(g Grid, tracked []BombDrop) []BombDrop {
	out := make([]BombDrop, 0, len(tracked))
	for _, b := range tracked {
		if g[b.Row][b.Col] == Bomb {
			out = append(out, b)
		}
	}
	return out
}

// retrackBombs recomputes bomb positions after a tumble by walking each column
// the same way tumble() does, so a bomb's multiplier follows it as it falls.
func retrackBombs(before Grid, removed [Rows][Cols]bool, tracked []BombDrop) []BombDrop {
	byPos := make(map[[2]int]int, len(tracked))
	for _, b := range tracked {
		byPos[[2]int{b.Row, b.Col}] = b.Value
	}
	out := make([]BombDrop, 0, len(tracked))
	for col := 0; col < Cols; col++ {
		row := Rows - 1
		for src := Rows - 1; src >= 0; src-- {
			if removed[src][col] {
				continue
			}
			if before[src][col] == Bomb {
				if v, ok := byPos[[2]int{src, col}]; ok {
					out = append(out, BombDrop{Row: row, Col: col, Value: v})
				}
			}
			row--
		}
	}
	return out
}

// playSpin runs one spin to completion: the first drop, every tumble it causes,
// and the bomb multiplier applied at the end of the sequence.
func (e *Engine) playSpin(r Rand, freeSpins bool, force spinForce) Spin {
	var spin Spin
	var cursors [Cols]int
	grid, bombs := e.firstDrop(r, &cursors, freeSpins, force)

	for row := 0; row < Rows; row++ {
		for col := 0; col < Cols; col++ {
			if grid[row][col] == Scatter {
				spin.ScatterCount++
			}
		}
	}

	for tumbles := 0; ; tumbles++ {
		wins, removed, winX100 := evaluate(grid)
		spin.Drops = append(spin.Drops, Drop{
			Grid:    grid,
			Wins:    wins,
			Removed: removed,
			WinX100: winX100,
			Bombs:   append([]BombDrop(nil), bombs...),
		})
		spin.SequenceWinX100 += winX100
		if winX100 == 0 || tumbles >= maxTumbles {
			break
		}
		next, newBombs := e.tumble(r, &cursors, grid, removed, freeSpins)
		bombs = append(retrackBombs(grid, removed, bombs), newBombs...)
		grid = next
	}

	if freeSpins {
		// Bomb multipliers compound: every bomb left on the grid multiplies the
		// sequence win by its value, so 3x and 6x together give 18x, not 9x.
		for _, b := range bombsOnGrid(grid, bombs) {
			if spin.BombMult == 0 {
				spin.BombMult = 1
			}
			spin.BombMult *= b.Value
		}
	}

	spin.TotalWinX100 = spin.SequenceWinX100
	if spin.BombMult > 0 {
		spin.TotalWinX100 *= int64(spin.BombMult)
	}

	if spin.ScatterCount >= 4 {
		spin.ScatterPayX100 = scatterPay[spin.ScatterCount]
		spin.TotalWinX100 += spin.ScatterPayX100
	}
	return spin
}

// Play runs a complete round: the base spin, then the bonus if it triggered.
// The returned win is in hundredths of the bet. The base spin passes an empty
// spinForce, so a normally-spinning player never sees a bomb: bombs belong to
// free spins alone.
func (e *Engine) Play(r Rand) Round {
	var round Round
	round.Base = e.playSpin(r, false, spinForce{})
	round.TotalWinX100 = round.Base.TotalWinX100

	if round.Base.ScatterCount >= triggerScatters {
		round.Base.FreeSpinsAwarded = FreeSpinsAwarded
		e.runFreeSpins(r, &round, false)
	}

	if round.TotalWinX100 >= MaxWinX100 {
		round.TotalWinX100 = MaxWinX100
		round.Capped = true
	}
	return round
}

// PlayBonus runs a purchased free-spins bonus with no base spin: the player has
// paid the buy price (100x the bet, charged by the handler) to enter the bonus
// directly. It is otherwise identical to a triggered bonus, save for the bomb
// guarantees applied per free spin, which is what earns back the buy price.
func (e *Engine) PlayBonus(r Rand) Round {
	var round Round
	round.Base.FreeSpinsAwarded = FreeSpinsAwarded
	e.runFreeSpins(r, &round, true)

	if round.TotalWinX100 >= MaxWinX100 {
		round.TotalWinX100 = MaxWinX100
		round.Capped = true
	}
	return round
}

// runFreeSpins plays the bonus loop into round: FreeSpinsAwarded spins with
// bombs enabled, honouring retriggers and the max-win cap. It is shared by a
// triggered bonus (Play) and a purchased one (PlayBonus); only the latter passes
// bought=true, which layers on the per-spin bomb guarantees.
func (e *Engine) runFreeSpins(r Rand, round *Round, bought bool) {
	remaining := FreeSpinsAwarded
	for remaining > 0 && round.FreeSpinsPlayed < maxFreeSpinsPlayed {
		remaining--
		var force spinForce
		if bought {
			force = boughtForce(round.FreeSpinsPlayed + 1)
		}
		spin := e.playSpin(r, true, force)
		if spin.ScatterCount >= retriggerScatters {
			spin.FreeSpinsAwarded = FreeSpinsRetrigger
			remaining += FreeSpinsRetrigger
		}
		round.Free = append(round.Free, spin)
		round.FreeSpinsPlayed++
		round.TotalWinX100 += spin.TotalWinX100
		if round.TotalWinX100 >= MaxWinX100 {
			break
		}
	}
}

// boughtForce is the guarantee schedule for a purchased bonus, keyed by 1-based
// free-spin number: every 5th spin lands at least two bombs, and the 8th spin
// carries a guaranteed 100x bomb. Retrigger spins continue the every-5th cadence.
func boughtForce(spin int) spinForce {
	var f spinForce
	if spin%5 == 0 {
		f.minBombs = 2
	}
	if spin == 8 {
		f.force100 = true
	}
	return f
}
