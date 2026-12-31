package convo

import (
	"errors"
	"testing"

	"github.com/google/uuid"

	"jst_dev/server/convo/api"
	"jst_dev/server/internal/testbroker"
)

func TestContactConcurrentGateways(t *testing.T) {
	ctx := t.Context()
	connect := testbroker.Start(t)
	first, err := Open(ctx, connect())
	if err != nil {
		t.Fatal(err)
	}
	id := uuid.NewString()
	if _, err := first.Contact(ctx, id, "guest-owner", "", "secret"); err != nil {
		t.Fatal(err)
	}
	second, err := Open(ctx, connect())
	if err != nil {
		t.Fatal(err)
	}
	gateways := []*Store{first, second}
	results := make(chan error, api.MaxMembers-1)
	start := make(chan struct{})
	for i := range api.MaxMembers - 1 {
		go func() {
			<-start
			user := uuid.NewString()
			results <- gateways[i%2].JoinContact(ctx, id, user, user, "secret")
		}()
	}
	close(start)
	for range api.MaxMembers - 1 {
		if err := <-results; err != nil {
			t.Fatal(err)
		}
	}
	replayed, err := Open(ctx, connect())
	if err != nil {
		t.Fatal(err)
	}
	room, err := replayed.Read(ctx, id)
	if err != nil || len(room.Members) != api.MaxMembers {
		t.Fatal("incomplete concurrent roster", len(room.Members), err)
	}
}

func TestContactConcurrentMembership(t *testing.T) {
	ctx := t.Context()
	connect := testbroker.Start(t)
	s, err := Open(ctx, connect())
	if err != nil {
		t.Fatal(err)
	}
	id := uuid.NewString()
	if ok, err := s.Contact(ctx, id, "guest-owner", "", "secret"); !ok || err != nil {
		t.Fatal(err)
	}
	if ok, err := s.Contact(ctx, id, "guest-owner", "", "different"); ok || err != nil {
		t.Fatal("request retry", err)
	}
	for _, user := range []string{"guest-other", ""} {
		if err := s.JoinContact(ctx, id, user, "Guest", "secret"); !errors.Is(err, api.ErrDenied) {
			t.Fatal("guest responder")
		}
	}
	results := make(chan error, 3)
	for _, user := range []string{"sam", "lee", "pat"} {
		go func() { results <- s.JoinContact(ctx, id, user, user, "secret") }()
	}
	for range 3 {
		if err := <-results; err != nil {
			t.Fatal(err)
		}
	}
	if err := s.JoinContact(ctx, id, "lee", "lee", "secret"); err != nil {
		t.Fatal(err)
	}
	r, err := s.Read(ctx, id)
	if err != nil || len(r.Members) != 4 || len(r.Activity) != 3 || r.Waiting() {
		t.Fatal("bad roster", r.Members, err)
	}
	if err = s.Change(ctx, id, "lee", "mute", 0, "", ""); err != nil {
		t.Fatal(err)
	}
	targets, err := s.Send(ctx, id, api.Message{ID: uuid.NewString(), Sender: "guest-owner", Text: "hi"})
	if err != nil || len(targets) != 2 {
		t.Fatal("destinations", targets, err)
	}
	r, _ = s.Read(ctx, id)
	seq := r.Posts[0].Seq
	for _, user := range []string{"lee", "pat"} {
		if err := s.MarkRead(ctx, id, user, seq); err != nil {
			t.Fatal(err)
		}
		if err := s.Change(ctx, id, user, "react", seq, "", "👍"); err != nil {
			t.Fatal(err)
		}
	}
	if err = s.Leave(ctx, id, "sam"); err != nil {
		t.Fatal(err)
	}
	if err = s.Post(ctx, id, api.Message{ID: uuid.NewString(), Sender: "sam", Text: "later"}); !errors.Is(err, api.ErrDenied) {
		t.Fatal("still a member")
	}
	other, err := Open(ctx, connect())
	if err != nil {
		t.Fatal(err)
	}
	r, err = other.Read(ctx, id)
	if err != nil || r.Member("sam") || len(r.Members) != 3 {
		t.Fatal("membership replay", err)
	}
	positions, err := other.Positions(ctx, r)
	if err != nil {
		t.Fatal(err)
	}
	for i, user := range r.Members {
		if i != 0 && (positions[i] != seq || r.Muted[i] != (user == "lee") || r.Reactions[seq][i] != "👍") {
			t.Fatal("member data changed", user)
		}
	}
	if err = s.Close(ctx, id, "guest-owner"); err != nil {
		t.Fatal(err)
	}
	if err = s.Change(ctx, id, "guest-owner", "reopen", 0, "", ""); err != nil {
		t.Fatal(err)
	}
	if err = s.JoinContact(ctx, id, "other", "Other", "secret"); !errors.Is(err, api.ErrDenied) {
		t.Fatal("old link accepted")
	}
}

func TestPrivateThreadInvitations(t *testing.T) {
	ctx := t.Context()
	s, err := Open(ctx, testbroker.Start(t)())
	if err != nil {
		t.Fatal(err)
	}
	id, created, err := s.Thread(ctx, uuid.NewString(), "sam", "Sam", map[string]string{"lee": "Lee"})
	if err != nil || !created {
		t.Fatal(err)
	}
	if err = s.Post(ctx, id, api.Message{ID: uuid.NewString(), Sender: "sam", Text: "before accepting"}); err != nil {
		t.Fatal(err)
	}
	state, _ := s.Read(ctx, id)
	if state.Waiting() || state.Readable("lee") || state.Readable("other") {
		t.Fatal("exposed pending room")
	}
	if err = s.Answer(ctx, id, "other", true); !errors.Is(err, api.ErrDenied) {
		t.Fatal(err)
	}
	if err = s.Answer(ctx, id, "lee", true); err != nil {
		t.Fatal(err)
	}
	same, created, err := s.Thread(ctx, uuid.NewString(), "lee", "Lee", map[string]string{"sam": "Sam"})
	if err != nil || created || id != same {
		t.Fatal("duplicate direct conversation", err)
	}
	group, created, err := s.Thread(ctx, uuid.NewString(), "sam", "Sam", map[string]string{"lee": "Lee", "pat": "Pat", "max": "Max"})
	if err != nil || !created || group == id {
		t.Fatal(err)
	}
	for _, user := range []string{"lee", "pat", "max"} {
		if err = s.Answer(ctx, group, user, user != "pat"); err != nil {
			t.Fatal(err)
		}
	}
	if err = s.Answer(ctx, group, "pat", true); !errors.Is(err, api.ErrDenied) {
		t.Fatal("late acceptance")
	}
	if err = s.Leave(ctx, group, "sam"); err != nil {
		t.Fatal(err)
	}
	state, _ = s.Read(ctx, group)
	if state.Readable("sam") || state.Readable("pat") || !state.Readable("lee") || !state.Readable("max") || len(state.Invited) != 0 || len(state.Posts) > 0 {
		t.Fatal("wrong group membership or history")
	}
	for _, user := range []string{"lee", "max"} {
		if err = s.Leave(ctx, group, user); err != nil {
			t.Fatal(err)
		}
	}
	empty, err := s.Read(ctx, group)
	if err != nil || !empty.Closed || len(empty.Members) != 0 {
		t.Fatal("last departure did not close the room", err)
	}
	if err = s.Change(ctx, id, "sam", "block", 0, "", ""); err != nil {
		t.Fatal(err)
	}
	if _, _, err = s.Thread(ctx, uuid.NewString(), "lee", "Lee", map[string]string{"sam": "Sam"}); !errors.Is(err, api.ErrDenied) {
		t.Fatal("ignored block")
	}
}
