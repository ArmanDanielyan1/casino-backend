// Command blazingsim measures the Blazing Fruits maths by Monte Carlo: RTP, hit
// rate, and how much comes from lines vs the scatter. It tunes
// games/blazing.DefaultConfig so the numbers are measured, not guessed.
//
// Usage:
//
//	go run ./cmd/blazingsim -spins 20000000
//	go run ./cmd/blazingsim -spins 5000000 -weights 100,100,90,90,70,70,45 -wild 22 -scatter 18
package main

import (
	"flag"
	"fmt"
	"math/rand"
	"os"
	"runtime"
	"strconv"
	"strings"
	"sync"

	"casino-backend/games/blazing"
)

type stats struct {
	spins      int64
	winX100    int64
	lineX100   int64
	scatX100   int64
	hits       int64
	scatterHit int64
	expandHit  int64
	capped     int64
	maxX100    int64
}

func (s *stats) merge(o *stats) {
	s.spins += o.spins
	s.winX100 += o.winX100
	s.lineX100 += o.lineX100
	s.scatX100 += o.scatX100
	s.hits += o.hits
	s.scatterHit += o.scatterHit
	s.expandHit += o.expandHit
	s.capped += o.capped
	if o.maxX100 > s.maxX100 {
		s.maxX100 = o.maxX100
	}
}

func main() {
	spins := flag.Int64("spins", 5_000_000, "number of spins to simulate")
	seed := flag.Int64("seed", 1, "base RNG seed")
	workers := flag.Int("workers", runtime.NumCPU(), "parallel workers")
	weights := flag.String("weights", "", "override 7 weights: cherry,lemon,orange,plum,grape,melon,bell")
	wild := flag.Int("wild", -1, "override wild weight")
	scatter := flag.Int("scatter", -1, "override scatter weight")
	quiet := flag.Bool("quiet", false, "one summary line only (for sweeps)")
	flag.Parse()

	cfg := blazing.DefaultConfig()
	if *weights != "" {
		parts := strings.Split(*weights, ",")
		if len(parts) != 7 {
			fmt.Fprintf(os.Stderr, "-weights needs 7 values, got %d\n", len(parts))
			os.Exit(1)
		}
		vs := [7]int{}
		for i, p := range parts {
			v, err := strconv.Atoi(strings.TrimSpace(p))
			if err != nil || v < 0 {
				fmt.Fprintf(os.Stderr, "bad weight %q\n", p)
				os.Exit(1)
			}
			vs[i] = v
		}
		cfg.Weights = vs
	}
	if *wild >= 0 {
		cfg.WildWeight = *wild
	}
	if *scatter >= 0 {
		cfg.ScatterWeight = *scatter
	}
	engine := blazing.New(cfg)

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
			for i := int64(0); i < per; i++ {
				spin := engine.Play(r)
				st.spins++
				st.winX100 += spin.TotalWinX100
				for _, l := range spin.Lines {
					st.lineX100 += l.WinX100
				}
				st.scatX100 += spin.Scatter.WinX100
				if spin.TotalWinX100 > 0 {
					st.hits++
				}
				if spin.Scatter.Count >= 3 {
					st.scatterHit++
				}
				if len(spin.ExpandedReels) > 0 {
					st.expandHit++
				}
				if spin.Capped {
					st.capped++
				}
				if spin.TotalWinX100 > st.maxX100 {
					st.maxX100 = spin.TotalWinX100
				}
			}
		}(w)
	}
	wg.Wait()

	var t stats
	for i := range results {
		t.merge(&results[i])
	}
	if t.spins == 0 {
		fmt.Fprintln(os.Stderr, "no spins simulated")
		os.Exit(1)
	}

	staked := float64(t.spins) * 100
	rtp := float64(t.winX100) / staked * 100
	lineRTP := float64(t.lineX100) / staked * 100
	scatRTP := float64(t.scatX100) / staked * 100

	if *quiet {
		fmt.Printf("weights=%v wild=%d scatter=%d -> RTP %.2f%% (lines %.2f%% scatter %.2f%%) hit %.1f%% expand %.1f%% maxwin %.0fx\n",
			cfg.Weights, cfg.WildWeight, cfg.ScatterWeight, rtp, lineRTP, scatRTP,
			float64(t.hits)/float64(t.spins)*100, float64(t.expandHit)/float64(t.spins)*100,
			float64(t.maxX100)/100)
		return
	}

	fmt.Printf("spins           %d\n", t.spins)
	fmt.Printf("RTP             %.3f%%\n", rtp)
	fmt.Printf("  lines         %.3f%%\n", lineRTP)
	fmt.Printf("  scatter       %.3f%%\n", scatRTP)
	fmt.Printf("hit rate        %.2f%%  (1 in %.1f)\n", float64(t.hits)/float64(t.spins)*100, float64(t.spins)/float64(t.hits))
	fmt.Printf("expanding wild  %.2f%% of spins\n", float64(t.expandHit)/float64(t.spins)*100)
	fmt.Printf("scatter win     1 in %.0f spins\n", float64(t.spins)/float64(t.scatterHit))
	fmt.Printf("max win         %.1fx\n", float64(t.maxX100)/100)
	fmt.Printf("capped rounds   %d\n", t.capped)
}
