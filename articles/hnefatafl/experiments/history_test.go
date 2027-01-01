package ai

import (
	"fmt"
	"testing"
)

func BenchmarkArticle(b *testing.B) {
	for _, length := range []int{0, 17, 128} {
		g := benchmarkGame(b, length)
		b.Run(fmt.Sprintf("Lookup/%d", length), func(b *testing.B) {
			check := g.ArticleLookup()
			b.ReportAllocs()
			for b.Loop() {
				if check() {
					b.Fatal("unexpected repetition")
				}
			}
		})
		b.Run(fmt.Sprintf("Search/%d", length), func(b *testing.B) {
			b.ReportAllocs()
			var sample search
			var value int
			for b.Loop() {
				s := search{ctx: b.Context()}
				score, err := s.negamax(g, 2, 0, -win, win)
				if err != nil {
					b.Fatal(err)
				}
				sample, value = s, score
			}
			b.ReportMetric(float64(sample.nodes), "moves/op")
			b.ReportMetric(float64(value), "score")
			b.ReportMetric(1, "best_"+sample.preferred[0].From+sample.preferred[0].To)
		})
	}
}
