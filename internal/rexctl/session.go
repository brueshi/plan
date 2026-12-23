package rexctl

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
)

// Session returns the ID of the Rex session this program runs in, or
// "" outside Rex. Rex 1.0 stopped setting REX_SESSION, because a pane
// can move to another session, so Rex is asked which one holds it now.
func Session(ctx context.Context, run Runner) (string, error) {
	if s := os.Getenv("REX_SESSION"); s != "" {
		return s, nil
	}
	if os.Getenv("REX_BLOCK") == "" {
		return "", nil
	}
	out, err := run(ctx, "whoami", "--json")
	if err != nil {
		return "", fmt.Errorf("finding this Rex session: %w", err)
	}
	var who struct {
		SessionID string `json:"session_id"`
	}
	if err := json.Unmarshal(out, &who); err != nil {
		return "", fmt.Errorf("finding this Rex session: %w", err)
	}
	if who.SessionID == "" {
		return "", errors.New("finding this Rex session: rex whoami named none")
	}
	return who.SessionID, nil
}
