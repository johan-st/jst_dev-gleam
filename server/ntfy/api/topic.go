package api

import "regexp"

var topicPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

// ValidTopic checks ntfy topic syntax and rejects reserved routes.
func ValidTopic(topic string) bool {
	// ntfy reserves these names for its own routes.
	switch topic {
	case "docs", "static", "file", "app", "metrics", "account", "settings", "signup", "login", "v1":
		return false
	}
	return topicPattern.MatchString(topic)
}
