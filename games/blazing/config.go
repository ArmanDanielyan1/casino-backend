package blazing

import "sync"

// DefaultConfig is the shipped maths for Blazing Fruits. Weights were tuned
// against cmd/blazingsim, which measures RTP and hit rates by Monte Carlo; run
// that command before changing any number here. Higher symbols are scarcer, and
// the wild weight is the main RTP lever since an expanding wild lifts many lines
// at once.
func DefaultConfig() Config {
	// Measures ~95.8% RTP (+/-0.2%) over millions of spins in cmd/blazingsim with
	// the 10-payline layout: lines ~93.0%, scatter ~2.8%, hit rate ~28.7%
	// (1 in 3.5), an expanding wild on ~28% of spins. Weights are scaled up so
	// the wild weight — the dominant lever — can be tuned finely. The per-line
	// pay in engine.go is halved from the classic 5-line values to hold RTP at
	// ~96% across 10 lines. Re-run the simulator before changing any number.
	var cfg Config
	cfg.Weights = [numPay]int{
		Cherry: 1000,
		Lemon:  1000,
		Orange: 900,
		Plum:   900,
		Grape:  700,
		Melon:  700,
		Bell:   450,
	}
	cfg.WildWeight = 214
	cfg.ScatterWeight = 180
	return cfg
}

var (
	defaultOnce   sync.Once
	defaultEngine *Engine
)

// Default returns the shared engine built from DefaultConfig. It is safe for
// concurrent Play calls as long as each caller passes its own Rand.
func Default() *Engine {
	defaultOnce.Do(func() { defaultEngine = New(DefaultConfig()) })
	return defaultEngine
}
