package jst_log

// ValidBrowserEvent restricts client reports and dashboard attributes to known events.
func ValidBrowserEvent(event string) bool {
	switch event {
	case "script_error", "unhandled_rejection", "visitor_lock_timeout", "visitor_session_failed",
		"accept_unconfirmed", "accept_check_timeout", "game_admission_failed", "game_socket_failed", "game_socket_timeout",
		"game_socket_closed", "game_decode_failed", "game_ready", "game_directory_offline",
		"chat_socket_timeout", "chat_socket_closed", "chat_admission_failed", "chat_command_timeout",
		"access_feed_failed", "member_feed_failed", "game_move_unconfirmed", "http_network_failed",
		"site_decode_failed", "site_unknown_frame", "site_socket_closed":
		return true
	default:
		return false
	}
}

// ValidBrowserSource accepts only coarse feature names, never URLs or resource IDs.
func ValidBrowserSource(source string) bool {
	switch source {
	case "game", "chat", "inbox", "room", "member", "link", "watch", "direct",
		"auth", "article", "users", "url", "notifications", "site":
		return true
	default:
		return false
	}
}
