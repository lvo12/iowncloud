package main

import "testing"

func TestRedactURL(t *testing.T) {
	for in, want := range map[string]string{
		"telegram://123:ABC@telegram?chats=-100123":       "telegram://•••@telegram?chats=-100123",
		"ntfy://ntfy.sh/my-topic":                         "ntfy://ntfy.sh/my-topic",
		"pushover://shoutrrr:apitoken@userkey/?devices=a": "pushover://•••@userkey/?devices=a",
		"generic://example.com/hook?token=s3cret&x=1":     "generic://example.com/hook?token=•••&x=1",
		"%%bad": "…",
	} {
		if got := redactURL(in); got != want {
			t.Errorf("redactURL(%q) = %q, want %q", in, got, want)
		}
	}
}
