package phos

import (
	"encoding/json"
	"regexp"
	"strings"

	"github.com/google/uuid"

	"jst_dev/server/jst_log"
	"jst_dev/server/phos/api"
)

var (
	requestID   = regexp.MustCompile(`^[A-Z2-7]{16}$`)
	supportRef  = regexp.MustCompile(`^[A-Z2-7]{10}$`)
	serverError = regexp.MustCompile(`^5[0-9]{2}$`)
)

// The shared dashboard receives spans from every machine, including older
// versions. Accept only known attributes of the expected type and shape.
func dashboardAttribute(name, key string, raw json.RawMessage) (nativeAttr, bool) {
	if len(raw) == 0 || string(raw) == "null" {
		return nativeAttr{}, false
	}
	switch key {
	case "http.response.status_code":
		var status int
		ok := json.Unmarshal(raw, &status) == nil && status >= 100 && status < 600
		return nativeAttr{key, "int64", status}, ok
	case "http.request.body.size", "http.response.body.size", "first_byte_ms",
		"access_checks", "access_ms", "access_denied", "access_canceled", "access_errors",
		"nats_calls", "nats_errors", "nats_ms", "game.invite_version", "game.round",
		"game.expected_move", "game.rematch_version", "client.elapsed_ms", "client.retries":
		var n int64
		ok := json.Unmarshal(raw, &n) == nil && n >= 0
		return nativeAttr{key, "int64", n}, ok
	case "client.online", "client.hidden":
		var b bool
		ok := json.Unmarshal(raw, &b) == nil
		return nativeAttr{key, "bool", b}, ok
	}

	var value string
	if json.Unmarshal(raw, &value) != nil || value == "" {
		return nativeAttr{}, false
	}
	attr := nativeAttr{key, "string", value}
	method, route, _ := strings.Cut(name, " ")
	switch key {
	case "service.version":
		return attr, jst_log.ValidVersion(value)
	case "jst.component":
		return attr, api.ValidComponent(value)
	case "http.request.method":
		return attr, api.HTTPMethod(value) == value && (value == method || value == "HEAD" && method == "GET")
	case "http.route":
		return attr, value == route
	case "network.protocol.version":
		return attr, value == "1.0" || value == "1.1" || value == "2" || value == "3"
	case "http.request.content_type", "http.response.content_type":
		return attr, api.HTTPMediaType(value) == value
	case "error.type":
		return attr, serverError.MatchString(value)
	case "access_failure", "nats_failure":
		// Share fixed classifications only. ErrorCode can also return Go type names.
		switch value {
		case "canceled", "timeout", "no_responders", "disconnected", "slow_consumer",
			"payload_too_large", "unexpected_eof", "closed", "invalid_json", "invalid_type", "service_rejected":
			return attr, true
		}
	case "request_id":
		return attr, requestID.MatchString(value)
	case "ref":
		return attr, supportRef.MatchString(value)
	case "account_id", "attempt":
		id, err := uuid.Parse(value)
		return attr, err == nil && value == id.String() && (key == "account_id" || id.Version() == 4 && id.Variant() == uuid.RFC4122)
	case "actor":
		return attr, value == "anonymous" || value == "guest" || value == "member" || value == "invalid_session"
	case "session.action":
		return attr, value == "issued" || value == "reused" || value == "migrated"
	case "outcome":
		switch value {
		case "ok", "failed", "rejected", "interrupted", "reported_issue":
			return attr, true
		}
	case "mode":
		switch value {
		case "computer", "member", "challenge", "link", "assign", "role", "remove", "invite", "cancel", "invalid":
			return attr, true
		}
	case "reason":
		return attr, knownReason(value)
	case "client.event":
		return attr, jst_log.ValidBrowserEvent(value)
	case "client.source":
		return attr, jst_log.ValidBrowserSource(value)
	}
	return nativeAttr{}, false
}

// Never promote an arbitrary downstream error (even a single word) to a reason.
func knownReason(value string) bool {
	switch value {
	case "aborted", "panic", "canceled", "write_failed", "invalid_origin_or_media", "invalid_session",
		"session_missing", "session_unavailable", "invalid_body", "rate_limited", "access_denied", "game_service_failed",
		"private_game", "room_closed", "invalid_round", "rematch_unavailable", "stale_rematch", "invalid_rematch_action",
		"seat_taken", "invitation_unavailable", "already_host", "invalid_request", "invalid_invitation", "invalid_setup",
		"not_reported", "invalid_move_request", "stale_round", "waiting_for_opponent", "duplicate_command",
		"stale_move", "wrong_turn", "service_unavailable", "illegal_move", "link_too_large", "short_code_taken",
		"not_found", "held", "service_rejected", "missing_credentials", "invalid_credentials", "refresh_rejected",
		"unavailable", "invalid_id", "id_taken", "revision_conflict", "permission_denied", "account_save", "account_save_and_grant_cleanup",
		"token_missing", "token_unknown", "already_used", "revoked", "expired", "issuer_grant_changed", "issuer_permission_lost",
		"issuer_inactive", "legacy_email_mismatch", "invitation_incomplete", "role_missing", "role_denied",
		"username_required", "username_invalid", "username_taken", "password_required", "password_too_short",
		"password_too_long", "password_missing_number", "password_missing_special", "password_missing_number_and_special",
		"email_invalid", "email_taken", "first_name_invalid", "last_name_invalid", "birthday_invalid", "birthday_future":
		return true
	}
	switch strings.TrimSuffix(strings.TrimSuffix(value, "_timeout"), "_canceled") {
	case "unexpected", "issuer_lookup", "invitation_read", "issuer_authorization", "grant_assignment",
		"account_preparation", "clock_check", "invitation_commit":
		return true
	}
	return false
}
