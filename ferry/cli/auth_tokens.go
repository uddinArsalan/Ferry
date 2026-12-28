package cli

import (
	"errors"

	"github.com/uddinArsalan/ferry/keyring"
	"golang.org/x/oauth2"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/oauth"
)

var ErrNotLoggedIn = errors.New("not logged in: run 'login' first")

// TokenSrc implements oauth2.TokenSource.
type TokenSrc struct{}

func (t TokenSrc) Token() (*oauth2.Token, error) {
	tokens, err := keyring.GetTokens()
	if err != nil {
		return nil, err
	}
	return tokens, nil
}

// HasTokens reports whether auth tokens exist in the keyring.
func HasTokens() bool {
	_, err := keyring.GetTokens()
	return err == nil
}

func AuthContext() (grpc.CallOption, error) {
	if _, err := keyring.GetTokens(); err != nil {
		return nil, ErrNotLoggedIn
	}
	tokenSrc := oauth.TokenSource{
		TokenSource: TokenSrc{},
	}
	return grpc.PerRPCCredentials(tokenSrc), nil
}
