package web

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"

	"jst_dev/server/games/hnefatafl/ai"

	"jst_dev/server/games/hnefatafl/rules"
)

// Two service instances share the same journal and computer consumer.
func TestComputerGame(t *testing.T) {
	srv := testGameServer(t, t.TempDir())
	host, visitor := gameHost(t, srv), guest(t, srv)
	const setup = `{"side":"defenders","computer":true}`
	visitor.post(t, "create", setup, 403)
	for _, mode := range []string{"link", "challenge"} {
		body := `{"side":"attackers","computer":true,"mode":"` + mode + `"}`
		visitor.post(t, "create", body, 403)
		host.post(t, "create", body, 400)
	}
	host.post(t, "create", `{"side":"attackers","computer":true,"username":"other"}`, 400)
	host.post(t, "create", `{"side":"defenders","computer":true,"member_key":"key"}`, 400)
	for _, side := range []rules.Side{rules.Defenders, rules.Attackers} {
		t.Run(string(side), func(t *testing.T) {
			var room struct{ ID string }
			body := host.post(t, "create", `{"side":"`+string(side)+`","computer":true}`, 200)
			if err := json.Unmarshal([]byte(body), &room); err != nil {
				t.Fatal(err)
			}
			id := room.ID
			socket := host.connect(t, id)
			v := readGame(t, socket)
			if !v.Computer || !v.Ready || !v.Host || v.Invite != "" || v.Watch == "" || v.Opponent != "Computer" || v.Role != string(side) {
				t.Fatalf("invalid computer seat: %+v", v.View)
			}
			token := `{"token":"` + v.Watch + `"}`
			visitor.post(t, id+"/join", token, 403)
			visitor.post(t, id+"/watch", token, 200)
			visitor.post(t, id+"/move", `{}`, 403)
			host.post(t, id+"/move", `{"computer":true}`, 400)
			plies := 1
			if side == rules.Defenders {
				if len(v.Legal) == 0 || len(v.History) != 1 {
					t.Fatal("human defender did not start")
				}
				move := `{"round":1,"from":"E3","to":"D3","expected_move":0,"command_id":"play"}`
				host.post(t, id+"/move", move, 200)
				host.post(t, id+"/move", move, 200)
				plies++
			}
			for len(v.History) <= plies {
				if len(v.History) == plies && len(v.Legal) != 0 {
					t.Fatal("human given legal moves on computer turn")
				}
				v = readGame(t, socket)
			}
			if len(v.History) != plies+1 || len(v.Legal) == 0 || v.History[plies].Turn != side {
				t.Fatal("expected exactly one computer move and a playable human turn")
			}
			last := v.History[plies]
			next, err := rules.Restore(v.History[:plies]).Apply(last.Move)
			if err != nil || !reflect.DeepEqual(next.Frame, last) {
				t.Fatal("invalid computer move", last, err)
			}
			if v.matchesReceipt(gameReceipt{Round: 1, Ply: plies}, false) {
				t.Fatal("computer games cannot receive browser receipts")
			}
			view := readGame(t, visitor.connect(t, id))
			if !view.Computer || view.Role != "spectator" || len(view.Legal) != 0 || !reflect.DeepEqual(v.History, view.History) {
				t.Fatal("spectator did not get the same read-only game")
			}
		})
	}
}

func TestComputerBranches(t *testing.T) {
	srv := testGameServer(t, t.TempDir())
	host, viewer := gameHost(t, srv), guest(t, srv)
	const settings = `{"time_ms":0,"steps":1200,"depth":16,"top":8,"odds":"log","coefficient":2.5,"seed":914}`
	const change = `{"round":1,"settings":` + settings + `}`
	const branch = `{"round":1,"source_round":1,"expected_move":1,"settings_version":1}`
	var room struct{ ID string }
	create := func(body string) string {
		t.Helper()
		if err := json.Unmarshal([]byte(host.post(t, "create", body, 200)), &room); err != nil {
			t.Fatal(err)
		}
		return room.ID
	}
	multiplayer := create(`{"side":"attackers"}`)
	host.post(t, multiplayer+"/computer", change, 403)
	host.post(t, multiplayer+"/branch", branch, 403)
	host.post(t, "create", `{"side":"attackers","settings":`+settings+`}`, 400)
	invalid := strings.Replace(settings, `"time_ms":0`, `"time_ms":5001`, 1)
	host.post(t, "create", `{"side":"attackers","computer":true,"settings":`+invalid+`}`, 400)
	id := create(`{"side":"defenders","computer":true}`)
	live := host.connect(t, id)
	initial := readGame(t, live)
	if initial.Settings == nil || *initial.Settings != ai.Default() {
		t.Fatal("missing defaults")
	}
	viewer.post(t, id+"/watch", `{"token":"`+initial.Watch+`"}`, 200)
	viewer.post(t, id+"/computer", change, 403)
	viewer.post(t, id+"/branch", branch, 403)
	host.post(t, id+"/computer", `{"round":1,"settings":`+invalid+`}`, 400)
	host.post(t, id+"/computer", change, 200)
	host.post(t, id+"/computer", change, 409)
	tuned := readGame(t, live)
	if tuned.SettingsVersion != 1 || tuned.Settings.Seed != 914 || len(tuned.History) != 1 {
		t.Fatal("settings changed the board")
	}
	host.post(t, id+"/branch", branch, 400)
	host.post(t, id+"/move", `{"round":1,"from":"E3","to":"D3","expected_move":0,"command_id":"play"}`, 200)
	waitForReply := func(round int) gameSnapshot {
		t.Helper()
		for range 6 {
			v := readGame(t, live)
			if v.Round == round && len(v.History) == 3 {
				if len(v.Reports) != 1 || v.Reports[0].Ply != 2 || v.Reports[0].Steps != 1200 || v.Reports[0].Stop != "steps" ||
					v.Reports[0].Settings != *tuned.Settings || v.Reports[0].ElapsedUS < 0 || len(v.Legal) == 0 || v.Role != "defenders" {
					t.Fatalf("wrong computer reply: %+v", v.View)
				}
				return v
			}
		}
		t.Fatal("no reply")
		return gameSnapshot{}
	}
	first := waitForReply(1)
	host.post(t, id+"/branch", branch, 200)
	second := waitForReply(2)
	if !reflect.DeepEqual(first.History, second.History) || first.Reports[0].Rank != second.Reports[0].Rank || second.Lines[1].Branch != 1 {
		t.Fatal("non-deterministic branch", second.View)
	}
	host.post(t, id+"/branch", branch, 409)
	host.post(t, id+"/branch", `{"round":2,"source_round":2,"expected_move":2,"settings_version":1}`, 200)
	third := waitForReply(3)
	if third.Lines[2].Number != 1 || third.Lines[2].Branch != 2 || third.Lines[2].Parent != 2 || !reflect.DeepEqual(third.Reports, second.Reports) {
		t.Fatalf("lost branch prefix %+v", third.View)
	}
	host.post(t, id+"/branch", `{"round":3,"source_round":1,"expected_move":0,"settings_version":1}`, 200)
	start := readGame(t, live)
	if start.Round != 4 || start.Lines[3].Branch != 3 || start.Lines[3].Parent != 1 || len(start.Reports) != 0 || len(start.History) != 1 || len(start.Legal) == 0 {
		t.Fatal("starting branch", start.View)
	}
	for _, old := range []gameSnapshot{first, second, third} {
		replay := readGame(t, host.connectRound(t, id, old.Round))
		if replay.CurrentRound != 4 || len(replay.Legal) != 0 || !reflect.DeepEqual(old.Reports, replay.Reports) || !reflect.DeepEqual(old.History, replay.History) {
			t.Fatal("incorrect replay", old.Round, replay.View)
		}
	}
}

func TestComputerHardCapCommits(t *testing.T) {
	if testing.Short() {
		t.Skip("real-time 5 second search")
	}
	srv := testGameServer(t, t.TempDir())
	host := gameHost(t, srv)
	var room struct{ ID string }
	body := `{"side":"attackers","computer":true,"settings":{"time_ms":5000,"steps":0,"top":1,"depth":16,"odds":"equal","coefficient":1,"seed":1}}`
	if err := json.Unmarshal([]byte(host.post(t, "create", body, 200)), &room); err != nil {
		t.Fatal(err)
	}
	socket := host.connect(t, room.ID)
	_ = socket.SetReadDeadline(time.Now().Add(10 * time.Second))
	var v gameSnapshot
	for {
		v = gameSnapshot{}
		if err := socket.ReadJSON(&v); err != nil || v.View == nil {
			t.Fatal("missing reply at hard cap", err)
		}
		if len(v.History) > 1 {
			break
		}
	}
	if len(v.History) != 2 || len(v.Legal) == 0 || len(v.Reports) != 1 || v.Reports[0].Stop != "cap" || v.Reports[0].ElapsedUS < 5_000_000 {
		t.Fatalf("missing cap report or legal reply: %+v", v.View)
	}
	t.Logf("cap after %d µs, %d steps, depth %d", v.Reports[0].ElapsedUS, v.Reports[0].Steps, v.Reports[0].Depth)
}
