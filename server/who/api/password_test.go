package api

import (
	"errors"
	"strings"
	"testing"
)

func TestNewPasswordPolicy(t *testing.T) {
	for _, tc := range []struct {
		value string
		want  error
	}{
		{"", PasswordRequired},
		{"abcde1!", PasswordShort},
		{"ååååå1!", PasswordShort},
		{"abcdefgh", PasswordNeedsBoth},
		{"abcdefg!", PasswordNeedsNumber},
		{"abcdefg1", PasswordNeedsSpecial},
		{"abcdef 1", PasswordNeedsSpecial},
		{"abcdef1+", nil},
		{"1234567_", nil},
		{"åäöabc٢🔑", nil},
		{strings.Repeat("å", 127) + "1!", nil},
		{strings.Repeat("å", 128) + "1!", PasswordLong},
	} {
		create := UserCreateRequest{Username: "tester", Password: tc.value}
		change := UserUpdateRequest{ID: "tester", OldPassword: "old", Password: tc.value}
		for _, err := range []error{create.Validate(), change.Validate()} {
			if !errors.Is(err, tc.want) {
				t.Errorf("got %v, want %v", err, tc.want)
			}
		}
	}
}
