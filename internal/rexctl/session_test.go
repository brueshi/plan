package rexctl

import (
	"context"
	"errors"
	"testing"
)

func TestSession(t *testing.T) {
	answer := func(out string, err error) Runner {
		return func(context.Context, ...string) ([]byte, error) { return []byte(out), err }
	}
	unused := answer("", errors.New("rex should not run"))

	tests := []struct {
		name, session, block string
		run                  Runner
		want                 string
		wantErr              bool
	}{
		{"set by an older server", "session:a", "block:1", unused, "session:a", false},
		{"looked up from the pane", "", "block:1", answer(`{"session_id":"session:b"}`, nil), "session:b", false},
		{"outside Rex", "", "", unused, "", false},
		{"rex fails", "", "block:1", answer("", errors.New("no server")), "", true},
		{"rex names no session", "", "block:1", answer(`{}`, nil), "", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("REX_SESSION", tt.session)
			t.Setenv("REX_BLOCK", tt.block)
			got, err := Session(context.Background(), tt.run)
			if got != tt.want || (err != nil) != tt.wantErr {
				t.Fatalf("Session = %q, %v; want %q, error %v", got, err, tt.want, tt.wantErr)
			}
		})
	}
}
