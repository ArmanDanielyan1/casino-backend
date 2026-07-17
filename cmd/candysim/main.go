// Command candysim measures the Candy Cascade maths by Monte Carlo: RTP, hit
// rate, bonus frequency and the win distribution. It is the tool used to tune
// games/candy.DefaultConfig, and exists so the numbers are measured rather than
// guessed.
//
// Usage:
//
//	go run ./cmd/candysim -spins 20000000
//	go run ./cmd/candysim -spins 5000000 -heart 45 -scatter 150
package main

import (
	"flag"
	"fmt"
	"math/rand"
	"os"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"

	"casino-backend/games/candy"
)

type stats struct {
	spins        int64
	totalWinX100 int64
	baseWinX100  int64
	freeWinX100  int64
	hits         int64
	bonuses      int64
	freeSpins    int64
	capped       int64
	maxWinX100   int64
	// wins holds every round win in x100 units, for percentile reporting.
	// Sampled to keep memory sane on long runs.
	sample []int64
}

func (s *stats) merge(o *stats) {
	s.spins += o.spins
	s.totalWinX100 += o.totalWinX100
	s.baseWinX100 += o.baseWinX100
	s.freeWinX100 += o.freeWinX100
	s.hits += o.hits
	s.bonuses += o.bonuses
	s.freeSpins += o.freeSpins
	s.capped += o.capped
	if o.maxWinX100 > s.maxWinX100 {
		s.maxWinX100 = o.maxWinX100
	}
	s.sample = append(s.sample, o.sample...)
}

func main() {
	spins := flag.Int64("spins", 5_000_000, "number of base spins to simulate")
	seed := flag.Int64("seed", 1, "base RNG seed")
	workers := flag.Int("workers", runtime.NumCPU(), "parallel workers")
	// Tuning overrides; empty/-1 leaves the shipped value alone.
	weights := flag.String("weights", "", "override all 9 weights, comma separated in paytable order: banana,grape,melon,plum,apple,blue,green,purple,heart")
	runs := flag.String("runs", "", "override run-length weights, comma separated (run of 1,2,3,...)")
	scatter := flag.Int("scatter", -1, "override scatter chance per mille")
	bomb := flag.Int("bomb", -1, "override bomb chance per mille")
	stripSeed := flag.Int64("stripseed", -1, "override reel-strip seed (selects the fixed reel set)")
	quiet := flag.Bool("quiet", false, "print one summary line only (for sweeps)")
	buy := flag.Bool("buy", false, "measure the purchased free-spins bonus (PlayBonus) instead of base play")
	buyCost := flag.Float64("buycost", 100, "buy price as a multiple of the bet, for buy-mode RTP")
	flag.Parse()

	parseInts := func(name, csv string) []int {
		parts := strings.Split(csv, ",")
		out := make([]int, len(parts))
		for i, p := range parts {
			v, err := strconv.Atoi(strings.TrimSpace(p))
			if err != nil || v < 0 {
				fmt.Fprintf(os.Stderr, "bad %s value %q\n", name, p)
				os.Exit(1)
			}
			out[i] = v
		}
		return out
	}

	cfg := candy.DefaultConfig()
	if *weights != "" {
		vs := parseInts("weight", *weights)
		if len(vs) != 9 {
			fmt.Fprintf(os.Stderr, "-weights needs 9 values, got %d\n", len(vs))
			os.Exit(1)
		}
		copy(cfg.Weights[:], vs)
	}
	if *runs != "" {
		cfg.RunWeights = parseInts("run", *runs)
	}
	if *scatter >= 0 {
		cfg.ScatterChancePerMille = *scatter
	}
	if *bomb >= 0 {
		cfg.BombChancePerMille = *bomb
	}
	if *stripSeed >= 0 {
		cfg.StripSeed = *stripSeed
	}

	engine := candy.New(cfg)

	if *buy {
		measureBuy(engine, *spins, *seed, *workers, *buyCost)
		return
	}

	per := *spins / int64(*workers)
	if per == 0 {
		per = 1
	}
	var wg sync.WaitGroup
	results := make([]stats, *workers)
	for w := 0; w < *workers; w++ {
		wg.Add(1)
		go func(w int) {
			defer wg.Done()
			r := rand.New(rand.NewSource(*seed + int64(w)*7919))
			st := &results[w]
			// Sample roughly 200k wins per worker for percentiles.
			sampleEvery := per/200_000 + 1
			for i := int64(0); i < per; i++ {
				round := engine.Play(r)
				win := round.TotalWinX100
				st.spins++
				st.totalWinX100 += win
				st.baseWinX100 += round.Base.TotalWinX100
				for _, f := range round.Free {
					st.freeWinX100 += f.TotalWinX100
				}
				if win > 0 {
					st.hits++
				}
				if round.Base.FreeSpinsAwarded > 0 {
					st.bonuses++
					st.freeSpins += int64(round.FreeSpinsPlayed)
				}
				if round.Capped {
					st.capped++
				}
				if win > st.maxWinX100 {
					st.maxWinX100 = win
				}
				if i%sampleEvery == 0 {
					st.sample = append(st.sample, win)
				}
			}
		}(w)
	}
	wg.Wait()

	var total stats
	for i := range results {
		total.merge(&results[i])
	}
	if total.spins == 0 {
		fmt.Fprintln(os.Stderr, "no spins simulated")
		os.Exit(1)
	}

	// Each spin stakes 1x bet == 100 x100-units.
	staked := float64(total.spins) * 100
	rtp := float64(total.totalWinX100) / staked * 100
	baseRTP := float64(total.baseWinX100) / staked * 100
	freeRTP := float64(total.freeWinX100) / staked * 100

	if *quiet {
		bonusFreq := 0.0
		if total.bonuses > 0 {
			bonusFreq = float64(total.spins) / float64(total.bonuses)
		}
		fmt.Printf("seed=%d runs=%v -> RTP %.2f%% (base %.2f%% free %.2f%%) hit %.1f%% bonus 1/%.0f max %.0fx\n",
			cfg.StripSeed, cfg.RunWeights,
			rtp, baseRTP, freeRTP, float64(total.hits)/float64(total.spins)*100,
			bonusFreq, float64(total.maxWinX100)/100)
		return
	}

	fmt.Printf("spins            %d\n", total.spins)
	fmt.Printf("RTP              %.3f%%\n", rtp)
	fmt.Printf("  base game      %.3f%%\n", baseRTP)
	fmt.Printf("  free spins     %.3f%%  (%.1f%% of RTP)\n", freeRTP, freeRTP/rtp*100)
	fmt.Printf("hit rate         %.2f%%  (1 in %.1f)\n",
		float64(total.hits)/float64(total.spins)*100, float64(total.spins)/float64(total.hits))
	if total.bonuses > 0 {
		fmt.Printf("bonus frequency  1 in %.0f spins\n", float64(total.spins)/float64(total.bonuses))
		fmt.Printf("avg free spins   %.2f per bonus\n", float64(total.freeSpins)/float64(total.bonuses))
	} else {
		fmt.Printf("bonus frequency  never triggered\n")
	}
	fmt.Printf("max win          %.1fx\n", float64(total.maxWinX100)/100)
	fmt.Printf("capped rounds    %d (1 in %s)\n", total.capped, oneIn(total.spins, total.capped))

	sort.Slice(total.sample, func(i, j int) bool { return total.sample[i] < total.sample[j] })
	if len(total.sample) > 0 {
		fmt.Printf("win percentiles  ")
		for _, p := range []float64{50, 90, 99, 99.9, 99.99} {
			idx := int(float64(len(total.sample)) * p / 100)
			if idx >= len(total.sample) {
				idx = len(total.sample) - 1
			}
			fmt.Printf("p%.4g=%.2fx  ", p, float64(total.sample[idx])/100)
		}
		fmt.Println()
	}
}

func oneIn(spins, count int64) string {
	if count == 0 {
		return "never"
	}
	return fmt.Sprintf("%.0f", float64(spins)/float64(count))
}

// measureBuy Monte-Carlos the purchased bonus: it plays n PlayBonus rounds and
// reports the average payout (x bet) and the resulting buy RTP against the buy
// price. This is how the 100x buy is priced honestly rather than guessed.
func measureBuy(engine *candy.Engine, n, seed int64, workers int, cost float64) {
	per := n / int64(workers)
	if per == 0 {
		per = 1
	}
	type acc struct {
		bonuses    int64
		winX100    int64
		maxWinX100 int64
	}
	var wg sync.WaitGroup
	res := make([]acc, workers)
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func(w int) {
			defer wg.Done()
			r := rand.New(rand.NewSource(seed + int64(w)*7919))
			a := &res[w]
			for i := int64(0); i < per; i++ {
				win := engine.PlayBonus(r).TotalWinX100
				a.bonuses++
				a.winX100 += win
				if win > a.maxWinX100 {
					a.maxWinX100 = win
				}
			}
		}(w)
	}
	wg.Wait()

	var total acc
	for i := range res {
		total.bonuses += res[i].bonuses
		total.winX100 += res[i].winX100
		if res[i].maxWinX100 > total.maxWinX100 {
			total.maxWinX100 = res[i].maxWinX100
		}
	}
	if total.bonuses == 0 {
		fmt.Fprintln(os.Stderr, "no bonuses simulated")
		os.Exit(1)
	}
	avgX := float64(total.winX100) / float64(total.bonuses) / 100
	rtp := avgX / cost * 100
	fmt.Printf("bought bonuses   %d\n", total.bonuses)
	fmt.Printf("buy price        %.0fx bet\n", cost)
	fmt.Printf("avg bonus payout %.2fx bet\n", avgX)
	fmt.Printf("buy RTP          %.2f%%\n", rtp)
	fmt.Printf("max bonus payout %.1fx bet\n", float64(total.maxWinX100)/100)
}
