package jst_log

import (
	"os"
	"regexp"
)

var (
	releaseTag  = regexp.MustCompile(`^v[0-9]{1,10}$`)
	imageDigest = regexp.MustCompile(`@sha256:([a-f0-9]{12})[a-f0-9]{52}$`)
	shortDigest = regexp.MustCompile(`^sha256:[a-f0-9]{12}$`)
	version     = deployVersion(os.Getenv("JST_DEPLOY_VERSION"), os.Getenv("FLY_IMAGE_REF"), os.Getenv("FLY_APP_NAME"))
)

// Version identifies the emitting application image, including during rolling deploys.
func Version() string { return version }

func deployVersion(tag, image, app string) string {
	if releaseTag.MatchString(tag) {
		return tag
	}
	// Preview and older build recipes may only provide a content digest.
	if match := imageDigest.FindStringSubmatch(image); match != nil {
		return "sha256:" + match[1]
	}
	if app != "" || image != "" || tag != "" {
		return "unknown"
	}
	return "development"
}

// ValidVersion restricts values forwarded from other machines over NATS.
func ValidVersion(value string) bool {
	return value == "development" || value == "unknown" || releaseTag.MatchString(value) || shortDigest.MatchString(value)
}
