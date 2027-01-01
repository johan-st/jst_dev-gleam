package ai

import (
	"encoding/csv"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"testing"

	"jst_dev/server/games/hnefatafl/rules"
)

func replayLine(line string) rules.Game {
	g := rules.New()
	for _, m := range strings.Fields(line) {
		g = after(g, rules.Move{From: m[:2], To: m[2:]})
	}
	return g
}

func TestArticleFollowup(t *testing.T) {
	folder := os.Getenv("TAFL_OUT")
	file, err := os.Open(filepath.Join(folder, "d2.csv"))
	if err != nil {
		t.Fatal(err)
	}
	data, err := csv.NewReader(file).ReadAll()
	file.Close()
	if err != nil || len(data) != 4409 {
		t.Fatalf("incomplete input %d %v", len(data), err)
	}
	work := make(chan []string, len(data))
	for _, row := range data[1:] {
		if row[4] == "limit" {
			work <- row
		}
	}
	close(work)
	var wg sync.WaitGroup
	for range runtime.GOMAXPROCS(0) {
		wg.Go(func() {
			for row := range work {
				g := replayLine(row[10])
				ply := limit
				var line strings.Builder
				line.WriteString(row[10])
				for ; g.End == "" && ply < 600; ply++ {
					m := fixed(g, 2)
					g = after(g, m)
					line.WriteString(" " + m.From + m.To)
				}
				row[3], row[4], row[5], row[10] = string(g.Winner), g.End, strconv.Itoa(ply), line.String()
				if g.End == "" {
					row[4] = "limit"
				}
			}
		})
	}
	wg.Wait()
	out, err := os.Create(filepath.Join(folder, "extended.csv"))
	if err != nil {
		t.Fatal(err)
	}
	defer out.Close()
	if err := csv.NewWriter(out).WriteAll(data); err != nil {
		t.Fatal(err)
	}
}
