package web

import (
	"encoding/json"
	"reflect"
	"testing"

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
