package lavalink

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
)

const loginPath = "/youtube"

// loginRequest is how the youtube-source plugin takes an account.
type loginRequest struct {
	// RefreshToken is null for no account.
	RefreshToken *string `json:"refreshToken"`
	// SkipInitialization is false to make the plugin ask YouTube for a code.
	SkipInitialization bool `json:"skipInitialization"`
}

// StartLogin makes Lavalink ask YouTube for a code, which it writes to its log.
func (client *Client) StartLogin(ctx context.Context) error {
	return client.sendLogin(ctx, loginRequest{})
}

// UseLoginToken switches to the account with this token, or to none. It fails when
// YouTube refuses the token.
func (client *Client) UseLoginToken(ctx context.Context, token string) error {
	wanted := loginRequest{SkipInitialization: true}
	if token != "" {
		wanted.RefreshToken = &token
	}
	return client.sendLogin(ctx, wanted)
}

// LoginToken returns the token of the account in use, or nothing.
func (client *Client) LoginToken(ctx context.Context) (string, error) {
	response, err := client.get(ctx, loginPath)
	if err != nil {
		return "", err
	}
	defer response.Body.Close()

	var reply struct {
		RefreshToken string `json:"refreshToken"`
	}
	if err := json.NewDecoder(response.Body).Decode(&reply); err != nil {
		return "", fmt.Errorf("read Lavalink's account: %w", err)
	}
	return reply.RefreshToken, nil
}

func (client *Client) sendLogin(ctx context.Context, wanted loginRequest) error {
	body, err := json.Marshal(wanted)
	if err != nil {
		return err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, client.baseURL+loginPath, bytes.NewReader(body))
	if err != nil {
		return err
	}
	request.Header.Set("Authorization", client.password)
	request.Header.Set("Content-Type", "application/json")

	response, err := client.http.Do(request)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusNoContent {
		return fmt.Errorf("lavalink answered %d", response.StatusCode)
	}
	return nil
}
