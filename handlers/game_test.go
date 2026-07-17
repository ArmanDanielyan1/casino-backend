package handlers

import "testing"

func TestWinningSymbol(t *testing.T) {
	cases := []struct {
		name   string
		values [3]string
		want   string
		ok     bool
	}{
		{name: "all same", values: [3]string{"star", "star", "star"}, want: "star", ok: true},
		{name: "wild plus two same sevens", values: [3]string{"wild", "seven", "seven"}, want: "seven", ok: true},
		{name: "wild plus two same sevens reversed", values: [3]string{"seven", "seven", "wild"}, want: "seven", ok: true},
		{name: "wild plus same crown", values: [3]string{"wild", "crown", "crown"}, want: "crown", ok: true},
		{name: "wild plus same bell diagonal", values: [3]string{"bell", "wild", "wild"}, want: "bell", ok: true},
		{name: "wild plus two different", values: [3]string{"wild", "seven", "star"}, want: "", ok: false},
		{name: "different symbols", values: [3]string{"gem", "crown", "seven"}, want: "", ok: false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := winningSymbol(tc.values)
			if ok != tc.ok {
				t.Fatalf("expected ok=%v, got ok=%v", tc.ok, ok)
			}
			if got != tc.want {
				t.Fatalf("expected symbol=%q, got %q", tc.want, got)
			}
		})
	}
}

func TestPayoutMultiplier(t *testing.T) {
	cases := []struct {
		symbol string
		want   int64
	}{
		{symbol: "crown", want: 25},
		{symbol: "bell", want: 4},
		{symbol: "star", want: 10},
		{symbol: "seven", want: 10},
		{symbol: "wild", want: 10},
	}

	for _, tc := range cases {
		t.Run(tc.symbol, func(t *testing.T) {
			got := payoutMultiplier(tc.symbol)
			if got != tc.want {
				t.Fatalf("symbol %q expected %d, got %d", tc.symbol, tc.want, got)
			}
		})
	}
}
