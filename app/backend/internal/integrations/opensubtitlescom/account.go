package opensubtitlescom

import (
	"context"
	"net/http"

	"github.com/antoine-bouteiller/armadarr/app/backend/internal/integrations/indexerhttp"
)

type identity struct {
	ID int64 `json:"user_id"`
}

type loginSession struct {
	Token string   `json:"token"`
	User  identity `json:"user"`
}

func (c *Client) login(ctx context.Context, withAuth func(context.Context, func(context.Context) error) error) (*loginSession, error) {
	if c.creds.Username == "" {
		return nil, &indexerhttp.Error{Failure: indexerhttp.Unauthorized}
	}
	request := struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}{c.creds.Username, c.creds.Password}
	session := new(loginSession)
	err := withAuth(ctx, func(ctx context.Context) error {
		// Ignore advertised base URLs; the only qualified account API is the fixed origin.
		if _, err := c.api(ctx, "login", request, "", session); err != nil {
			return err
		}
		if !validHeaderToken(session.Token) || session.User.ID <= 0 {
			return &indexerhttp.Error{Failure: indexerhttp.InvalidResponse}
		}
		return nil
	})
	return session, err
}

// Test checks saved account credentials without downloading. withAuth marks each actual login
// separately for the caller. A login token lives only for this Test. Without an account, it
// checks only the application key.
func (c *Client) Test(ctx context.Context, withAuth func(context.Context, func(context.Context) error) error) error {
	if c.creds.Username == "" {
		var formats struct {
			Data *struct{} `json:"data"`
		}
		_, err := c.api(ctx, "infos/formats", nil, "", &formats)
		if err == nil && formats.Data == nil {
			return &indexerhttp.Error{Failure: indexerhttp.InvalidResponse}
		}
		return err
	}
	for refreshed := false; ; refreshed = true {
		session, err := c.login(ctx, withAuth)
		if err != nil {
			return err
		}
		var user struct {
			Data identity `json:"data"`
		}
		status, err := c.api(ctx, "infos/user", nil, session.Token, &user)
		if status == http.StatusUnauthorized && !refreshed {
			continue
		}
		if err == nil && user.Data.ID != session.User.ID {
			return &indexerhttp.Error{Failure: indexerhttp.InvalidResponse}
		}
		return err
	}
}
