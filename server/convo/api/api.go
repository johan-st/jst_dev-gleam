package api

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"
)

const (
	SubjConvoGroup    = "svc.convo"
	SubjRoomCreate    = "room.create"
	SubjRoomDelete    = "room.delete"
	SubjRoomJoin      = "room.join"
	SubjRoomLeave     = "room.leave"
	SubjRoomByUser    = "room.by_user"
	SubjRequestCreate = "request.create"
	SubjRequestReply  = "request.reply"

	// MessageStream is the stream name and subject prefix for room messages.
	MessageStream = "convo_message"
)

type Room struct {
	Id     string   `json:"id"`
	Name   string   `json:"name"`
	Public bool     `json:"public"`
	Users  []string `json:"users"`
}

type Request struct {
	Id          string `json:"id"`
	From        string `json:"from"`
	To          string `json:"to"`
	Room        string `json:"room"`
	Message     string `json:"message"`
	TimestampMs int    `json:"timestamp_ms"`
}

type Message struct {
	Id          string `json:"id"`
	User        string `json:"user_id"`
	Room        string `json:"room_id"`
	Content     string `json:"content"`
	TimestampMs int    `json:"timestamp_ms"`
}

// MessagePub waits for JetStream to confirm storage. Reusing the same message
// ID on retry lets JetStream deduplicate within its duplicate window.
func MessagePub(ctx context.Context, nc *nats.Conn, message Message) error {
	if message.Room == "" {
		return fmt.Errorf("room is required")
	}
	if message.User == "" {
		return fmt.Errorf("user is required")
	}
	if message.Content == "" {
		return fmt.Errorf("content is required")
	}
	if message.Id == "" {
		id, err := uuid.NewRandom()
		if err != nil {
			return fmt.Errorf("failed to generate uuid: %w", err)
		}
		message.Id = id.String()
	}
	message.TimestampMs = (int)(time.Now().UnixMilli())
	messageBytes, err := json.Marshal(message)
	if err != nil {
		return err
	}
	js, err := jetstream.New(nc)
	if err != nil {
		return fmt.Errorf("initialize chat publisher: %w", err)
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	ack, err := js.Publish(ctx, MessageStream+"."+message.Room, messageBytes,
		jetstream.WithExpectStream(MessageStream), jetstream.WithMsgID(message.Id))
	if err != nil {
		return fmt.Errorf("publish chat message %s: %w", message.Id, err)
	}
	if ack.Stream != MessageStream || ack.Sequence == 0 {
		return fmt.Errorf("invalid JetStream acknowledgement for chat message %s", message.Id)
	}
	return nil
}

// ROOM

type RoomCreateRequest struct {
	Name   string   `json:"name"`
	Public bool     `json:"public"`
	Users  []string `json:"users"`
}

type RoomCreateResponse struct {
	ID string `json:"id"`
}

type RoomGetByUserRequest struct {
	UserID string `json:"user_id"`
}

type RoomGetByUserResponse struct {
	Rooms []Room `json:"rooms"`
}

// REQUEST
// create

type RequestCreateRequest struct {
	RoomID  string `json:"room_id"`
	UserID  string `json:"user_id"`
	Message string `json:"message"`
}

type RequestCreateResponse struct {
	ID string `json:"id"`
}

//reply

type RequestStatus string

const (
	RequestStatusAccepted RequestStatus = "accepted"
	RequestStatusRejected RequestStatus = "rejected"
)

type RequestAction string

const (
	RequestActionAccept RequestAction = "accept"
	RequestActionReject RequestAction = "reject"
)

type RequestReplyRequest struct {
	RequestID  string        `json:"request_id"`
	UserIDFrom string        `json:"user_id_from"`
	UserIDTo   string        `json:"user_id_to"`
	RoomID     string        `json:"room_id"`
	Message    string        `json:"message"`
	Action     RequestAction `json:"action"` // "accept" or "reject"
}

type RequestReplyResponse struct {
	ID     string        `json:"id"`
	Status RequestStatus `json:"status"` // "accepted" or "rejected"
}
