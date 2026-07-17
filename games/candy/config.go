package candy

import "sync"

var (
	defaultOnce   sync.Once
	defaultEngine *Engine
)

// Default returns the shared engine built from DefaultConfig. Building an engine
// constructs the reel strips, which is why it is done once and reused; the
// result is safe for concurrent Play calls as long as each caller passes its own
// Rand.
func Default() *Engine {
	defaultOnce.Do(func() { defaultEngine = New(DefaultConfig()) })
	return defaultEngine
}

// DefaultConfig is the shipped maths for Candy Cascade. The weights were tuned
// against cmd/candysim, which measures RTP and hit rates by Monte Carlo; see
// that command's output before changing any number here. Symbol weights fall as
// the payout rises, which is what keeps the high symbols scarce enough to pay
// 50x without wrecking the return.
func DefaultConfig() Config {
	var cfg Config
	cfg.Weights = [numPay]int{
		Banana: 200,
		Grape:  190,
		Melon:  180,
		Plum:   170,
		Apple:  160,
		Blue:   120,
		Green:  100,
		Purple: 80,
		Heart:  40,
	}
	// Run-length weights: most runs are short, but a meaningful tail of 3-5 long
	// runs is what lets 8+ of a symbol land often enough to pay the paytable.
	// This is the dominant RTP lever. StripSeed then selects which concrete reel
	// set gets built; different seeds bake in slightly different exact RTPs, the
	// way real fixed reel strips do. This combination measures 96.7% (+/-0.15%)
	// over 40M spins in cmd/candysim -- base 74.1%, free spins 22.6%, hit rate
	// 42%, bonus roughly 1 in 170 spins. Re-run the simulator before changing
	// any of these three numbers.
	cfg.RunWeights = []int{66, 22, 8, 3, 1}
	cfg.StripLen = 240
	cfg.StripSeed = 333
	cfg.ScatterChancePerMille = 150
	cfg.BombChancePerMille = 60
	cfg.BombValues = []BombValue{
		{Value: 2, Weight: 300},
		{Value: 3, Weight: 220},
		{Value: 4, Weight: 160},
		{Value: 5, Weight: 120},
		{Value: 6, Weight: 90},
		{Value: 8, Weight: 60},
		{Value: 10, Weight: 45},
		{Value: 12, Weight: 30},
		{Value: 15, Weight: 20},
		{Value: 20, Weight: 12},
		{Value: 25, Weight: 8},
		{Value: 50, Weight: 3},
		{Value: 100, Weight: 1},
	}
	return cfg
}
